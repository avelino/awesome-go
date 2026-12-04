package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// MinRepoAge is how old a listed repository must be before its PR can merge
// without a human pressing the button.
const minRepoAgeMonths = 5

var (
	reEntry    = regexp.MustCompile(`^[-*] \[[^\]]+\]\((https://github\.com/[^)\s]+)\) - \S.*$`)
	reRepoPath = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+)/([A-Za-z0-9._-]+?)/?$`)
)

// reReportTitle matches the run name of the PR Quality Report workflow, which
// carries the head SHA of the pull request it reported on. Keep the prefix in
// sync with run-name in .github/workflows/pr-quality-report.yaml.
var reReportTitle = regexp.MustCompile(`^PR Quality Report for ([0-9a-f]{40})$`)

type repoRef struct{ Owner, Name string }

func (r repoRef) String() string { return r.Owner + "/" + r.Name }

// reportHeadSHA returns the pull request head SHA named by the run name of a
// PR Quality Report run. The run's own head_sha is the tip of main, so the
// title is the only place that says which pull request was reported.
func reportHeadSHA(title string) (string, bool) {
	m := reReportTitle.FindStringSubmatch(title)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// onlyReadme reports whether the changed file list is exactly README.md.
func onlyReadme(files []string) bool {
	return len(files) == 1 && files[0] == "README.md"
}

// addedRepos reads a unified diff patch and returns the GitHub repositories
// added by it. Anything other than pure additions of well formed entries is
// an error, so the caller does nothing.
func addedRepos(patch string) ([]repoRef, error) {
	var repos []repoRef
	seen := map[string]bool{}
	for _, line := range strings.Split(patch, "\n") {
		switch {
		case line == "", strings.HasPrefix(line, "@@"), strings.HasPrefix(line, " "),
			line == `\ No newline at end of file`:
			continue
		case strings.HasPrefix(line, "-"):
			return nil, fmt.Errorf("patch removes a line: %q", line)
		case strings.HasPrefix(line, "+"):
			entry := strings.TrimPrefix(line, "+")
			if strings.TrimSpace(entry) == "" {
				return nil, fmt.Errorf("patch adds a blank line")
			}
			m := reEntry.FindStringSubmatch(entry)
			if m == nil {
				return nil, fmt.Errorf("added line is not a GitHub package entry: %q", entry)
			}
			p := reRepoPath.FindStringSubmatch(m[1])
			if p == nil {
				return nil, fmt.Errorf("link is not a repository root: %q", m[1])
			}
			ref := repoRef{p[1], strings.TrimSuffix(p[2], ".git")}
			key := strings.ToLower(ref.String())
			if seen[key] {
				return nil, fmt.Errorf("repository %s added twice", ref)
			}
			seen[key] = true
			repos = append(repos, ref)
		default:
			return nil, fmt.Errorf("unexpected patch line: %q", line)
		}
	}
	if len(repos) == 0 {
		return nil, fmt.Errorf("patch adds no package entry")
	}
	return repos, nil
}

// oldEnough reports whether a repository created at createdAt is at least
// minRepoAgeMonths calendar months old at now.
func oldEnough(createdAt, now time.Time) bool {
	if createdAt.IsZero() || createdAt.After(now) {
		return false
	}
	return !now.Before(addMonthsClamped(createdAt, minRepoAgeMonths))
}

// addMonthsClamped adds calendar months to t, clamping to the last day of the
// target month instead of rolling over (Sep 30 + 5 months is Feb 28, not Mar 2).
func addMonthsClamped(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(months), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := first.AddDate(0, 1, -1).Day()
	if d > last {
		d = last
	}
	return first.AddDate(0, 0, d-1)
}

type review struct {
	User     string
	State    string
	CommitID string
}

// approvalStatus returns the maintainers whose latest review approves the
// head commit, and an error if any maintainer's latest review requests
// changes. isMaintainer must be true only for write, maintain or admin.
func approvalStatus(reviews []review, head string, isMaintainer func(string) (bool, error)) ([]string, error) {
	latest := map[string]review{}
	var order []string
	for _, r := range reviews {
		if r.State == "COMMENTED" || r.State == "PENDING" {
			continue
		}
		// A deleted account has no login; there is nobody to look up.
		if r.User == "" {
			continue
		}
		if _, ok := latest[r.User]; !ok {
			order = append(order, r.User)
		}
		latest[r.User] = r
	}
	var approvers []string
	for _, u := range order {
		r := latest[u]
		ok, err := isMaintainer(u)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		switch r.State {
		case "CHANGES_REQUESTED":
			return nil, fmt.Errorf("%s requested changes", u)
		case "APPROVED":
			if r.CommitID == head {
				approvers = append(approvers, u)
			}
		}
	}
	return approvers, nil
}

// checkRun is a check run on the pull request head commit. A higher ID is a
// later check run; StartedAt breaks a tie.
type checkRun struct {
	ID         int64
	Name       string
	Status     string
	Conclusion string
	StartedAt  time.Time
}

// laterThan reports whether c was created after o.
func (c checkRun) laterThan(o checkRun) bool {
	if c.ID != o.ID {
		return c.ID > o.ID
	}
	return c.StartedAt.After(o.StartedAt)
}

// latestChecks keeps the latest check run of each name, in order of first
// appearance. The same check can run again on one commit (a re-run, or the
// report created again after an edit), and only the newest says where it
// stands now.
func latestChecks(runs []checkRun) []checkRun {
	idx := map[string]int{}
	var out []checkRun
	for _, c := range runs {
		i, ok := idx[c.Name]
		if !ok {
			idx[c.Name] = len(out)
			out = append(out, c)
		} else if c.laterThan(out[i]) {
			out[i] = c
		}
	}
	return out
}

// checksGreen requires every required check to be present and successful and
// every other check on the head commit to be finished without failing. Only
// the latest run of each check name counts, so an older failure does not block
// a newer success and an older success does not cover a newer run that has not
// finished.
func checksGreen(runs []checkRun, required []string, self string) error {
	got := map[string]bool{}
	for _, c := range latestChecks(runs) {
		if c.Name == self {
			continue
		}
		if c.Status != "completed" {
			return fmt.Errorf("check %q is %s", c.Name, c.Status)
		}
		switch c.Conclusion {
		case "success":
			got[c.Name] = true
		case "skipped", "neutral":
		default:
			return fmt.Errorf("check %q concluded %s", c.Name, c.Conclusion)
		}
	}
	for _, r := range required {
		if !got[r] {
			return fmt.Errorf("required check %q has not passed", r)
		}
	}
	return nil
}

// Names of the workflows that produce the trusted evaluation, and of the check
// run that carries its result. They must match the workflow files.
const (
	qualityChecksWorkflow = "PR Quality Checks"
	qualityReportWorkflow = "PR Quality Report"
	reportCheck           = "Post quality report"
)

// workflowRun is a run of one of the quality workflows. For a report run the
// head SHA is the tip of main, so the pull request head is read from the run
// name (DisplayTitle) instead.
type workflowRun struct {
	Name         string
	DisplayTitle string
	HeadSHA      string
	Status       string
	// UpdatedAt stands in for the completion time of a finished run, because
	// the workflow runs API has no completed_at.
	UpdatedAt time.Time
}

// evaluationPending returns an error while the trusted evaluation of head is
// still outstanding, so a "Post quality report" check that is green right now
// may belong to an earlier evaluation. It is outstanding when:
//
//   - a "PR Quality Checks" run for head is not completed;
//   - a "PR Quality Report" run named for head is not completed;
//   - the latest completed "PR Quality Checks" run for head finished after the
//     latest "Post quality report" check started, or there is no such check
//     with a start time. The report has not caught up yet: this covers the gap
//     between the checks completing and the report workflow creating its
//     check.
//
// Without any "PR Quality Checks" run for head there is nothing to wait for,
// and checksGreen still requires the report check.
func evaluationPending(runs []workflowRun, checks []checkRun, head string) error {
	var lastDone time.Time
	for _, r := range runs {
		switch r.Name {
		case qualityChecksWorkflow:
			if r.HeadSHA != head {
				continue
			}
			if r.Status != "completed" {
				return fmt.Errorf("%q run for %s is %s", r.Name, head[:7], r.Status)
			}
			if r.UpdatedAt.After(lastDone) {
				lastDone = r.UpdatedAt
			}
		case qualityReportWorkflow:
			if sha, ok := reportHeadSHA(r.DisplayTitle); ok && sha == head && r.Status != "completed" {
				return fmt.Errorf("%q run for %s is %s", r.Name, head[:7], r.Status)
			}
		}
	}
	if lastDone.IsZero() {
		return nil
	}

	var latest *checkRun
	for i := range checks {
		if checks[i].Name == reportCheck && (latest == nil || checks[i].laterThan(*latest)) {
			latest = &checks[i]
		}
	}
	switch {
	case latest == nil:
		return fmt.Errorf("%q has not been created for %s yet", reportCheck, head[:7])
	case latest.StartedAt.IsZero():
		return fmt.Errorf("%q has no start time", reportCheck)
	case lastDone.After(latest.StartedAt):
		return fmt.Errorf("%q started before the latest %q run finished", reportCheck, qualityChecksWorkflow)
	}
	return nil
}
