package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReportHeadSHA(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef01234567"
	cases := []struct {
		title string
		want  string
		ok    bool
	}{
		{"PR Quality Report for " + sha, sha, true},
		{"PR Quality Report for 0123456", "", false},
		{"PR Quality Report for " + strings.ToUpper(sha), "", false},
		{"PR Quality Report for " + sha + "0", "", false},
		{"PR Quality Report for " + sha + "\nx", "", false},
		{"Other Report for " + sha, "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := reportHeadSHA(c.title)
		if got != c.want || ok != c.ok {
			t.Errorf("reportHeadSHA(%q) = %q, %v; want %q, %v", c.title, got, ok, c.want, c.ok)
		}
	}
}

func TestOnlyReadme(t *testing.T) {
	cases := []struct {
		files []string
		want  bool
	}{
		{[]string{"README.md"}, true},
		{nil, false},
		{[]string{"readme.md"}, false},
		{[]string{"README.md", "go.mod"}, false},
		{[]string{"docs/README.md"}, false},
	}
	for _, c := range cases {
		if got := onlyReadme(c.files); got != c.want {
			t.Errorf("onlyReadme(%v) = %v, want %v", c.files, got, c.want)
		}
	}
}

func TestAddedRepos(t *testing.T) {
	ok := "@@ -10,6 +10,7 @@ Libraries\n - [a](https://github.com/x/a) - A.\n+- [gotermfx](https://github.com/foo/gotermfx) - Terminal effects.\n - [b](https://github.com/x/b) - B.\n"
	got, err := addedRepos(ok)
	if err != nil || len(got) != 1 || got[0].String() != "foo/gotermfx" {
		t.Fatalf("addedRepos(ok) = %v, %v", got, err)
	}
	two := "@@ -1 +1,3 @@\n+- [a](https://github.com/o/a) - A.\n+* [b](https://github.com/o/b.go/) - B.\n"
	if got, err := addedRepos(two); err != nil || len(got) != 2 || got[1].String() != "o/b.go" {
		t.Fatalf("addedRepos(two) = %v, %v", got, err)
	}
	bad := map[string]string{
		"removal":     "@@\n-- [a](https://github.com/o/a) - A.\n+- [a](https://github.com/o/b) - A.\n",
		"no entry":    "@@\n context\n",
		"gitlab":      "+- [a](https://gitlab.com/o/a) - A.\n",
		"subpath":     "+- [a](https://github.com/o/a/tree/main/x) - A.\n",
		"http":        "+- [a](http://github.com/o/a) - A.\n",
		"prose":       "+Some new paragraph.\n",
		"blank":       "+\n",
		"no desc":     "+- [a](https://github.com/o/a)\n",
		"duplicate":   "+- [a](https://github.com/o/a) - A.\n+- [A](https://github.com/O/A) - A.\n",
		"query":       "+- [a](https://github.com/o/a?x=1) - A.\n",
		"header line": "+++ b/README.md\n",
	}
	for name, p := range bad {
		if got, err := addedRepos(p); err == nil {
			t.Errorf("%s: want error, got %v", name, got)
		}
	}
}

func TestOldEnough(t *testing.T) {
	now := time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		created time.Time
		want    bool
	}{
		{time.Date(2026, 5, 12, 12, 0, 0, 0, time.UTC), true},
		{time.Date(2026, 5, 12, 12, 0, 1, 0, time.UTC), false},
		{time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), true},
		{time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), false},
		{time.Time{}, false},
		{now.Add(time.Hour), false},
	}
	for _, c := range cases {
		if got := oldEnough(c.created, now); got != c.want {
			t.Errorf("oldEnough(%v) = %v, want %v", c.created, got, c.want)
		}
	}
}

func TestOldEnoughMonthEnd(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	cases := []struct {
		created, now time.Time
		want         bool
	}{
		// Plain subtraction from Jul 31 lands on Mar 3 and would accept these.
		{d(2026, 3, 1), d(2026, 7, 31), false},
		{d(2026, 3, 2), d(2026, 7, 31), false},
		{d(2026, 3, 3), d(2026, 7, 31), false},
		{d(2026, 3, 1), d(2026, 8, 1), true},
		{d(2026, 3, 31), d(2026, 8, 30), false},
		{d(2026, 3, 31), d(2026, 8, 31), true},
		// Sep 30 + 5 months clamps to the end of February.
		{d(2025, 9, 30), d(2026, 2, 27), false},
		{d(2025, 9, 30), d(2026, 2, 28), true},
		{d(2027, 9, 30), d(2028, 2, 29), true},
		{d(2027, 9, 30), d(2028, 2, 28), false},
	}
	for _, c := range cases {
		if got := oldEnough(c.created, c.now); got != c.want {
			t.Errorf("oldEnough(%v, %v) = %v, want %v", c.created, c.now, got, c.want)
		}
	}
}

func TestApprovalStatus(t *testing.T) {
	maint := func(u string) (bool, error) { return u == "avelino" || u == "ceriath", nil }
	r := func(u, s, c string) review { return review{u, s, c} }

	if a, err := approvalStatus([]review{r("avelino", "APPROVED", "h")}, "h", maint); err != nil || len(a) != 1 {
		t.Errorf("maintainer approval: %v %v", a, err)
	}
	if a, _ := approvalStatus([]review{r("random", "APPROVED", "h")}, "h", maint); len(a) != 0 {
		t.Errorf("outsider approval counted: %v", a)
	}
	if a, _ := approvalStatus([]review{r("avelino", "APPROVED", "old")}, "h", maint); len(a) != 0 {
		t.Errorf("stale approval counted: %v", a)
	}
	if a, _ := approvalStatus([]review{r("avelino", "APPROVED", "h"), r("avelino", "DISMISSED", "h")}, "h", maint); len(a) != 0 {
		t.Errorf("dismissed approval counted: %v", a)
	}
	if a, _ := approvalStatus([]review{r("avelino", "APPROVED", "h"), r("avelino", "COMMENTED", "h")}, "h", maint); len(a) != 1 {
		t.Errorf("comment should not reset approval: %v", a)
	}
	if _, err := approvalStatus([]review{r("avelino", "APPROVED", "h"), r("ceriath", "CHANGES_REQUESTED", "h")}, "h", maint); err == nil {
		t.Error("changes requested should block")
	}
	for _, state := range []string{"APPROVED", "CHANGES_REQUESTED"} {
		called := false
		spy := func(u string) (bool, error) {
			if u == "" {
				called = true
			}
			return u == "avelino", nil
		}
		a, err := approvalStatus([]review{r("", state, "h"), r("avelino", "APPROVED", "h")}, "h", spy)
		if err != nil || len(a) != 1 || a[0] != "avelino" {
			t.Errorf("empty login %s: %v %v", state, a, err)
		}
		if called {
			t.Errorf("empty login %s: isMaintainer called with empty user", state)
		}
	}
	fail := func(string) (bool, error) { return false, errors.New("api down") }
	if _, err := approvalStatus([]review{r("avelino", "APPROVED", "h")}, "h", fail); err == nil {
		t.Error("permission lookup error should block")
	}
}

func TestChecksGreen(t *testing.T) {
	req := []string{"Running test"}
	reqReport := []string{"Running test", "Post quality report"}
	// A higher id is a later check run. started_at is only a fallback for
	// equal ids.
	c := func(id int64, n, s, cc string) checkRun { return checkRun{ID: id, Name: n, Status: s, Conclusion: cc} }
	if err := checksGreen([]checkRun{c(1, "Running test", "completed", "success"), c(2, "Skip", "completed", "skipped"), c(3, "Auto merge", "in_progress", "")}, req, "Auto merge"); err != nil {
		t.Errorf("green: %v", err)
	}
	green := map[string]struct {
		runs []checkRun
		req  []string
	}{
		"older failure, newer success": {
			[]checkRun{c(1, "Running test", "completed", "failure"), c(2, "Running test", "completed", "success")}, req,
		},
		"newer success listed first": {
			[]checkRun{c(2, "Running test", "completed", "success"), c(1, "Running test", "completed", "failure")}, req,
		},
		"older failure, newer success on the report": {
			[]checkRun{c(1, "Running test", "completed", "success"), c(2, "Post quality report", "completed", "failure"), c(3, "Post quality report", "completed", "success")}, reqReport,
		},
		"older in_progress, newer success": {
			[]checkRun{c(1, "Running test", "in_progress", ""), c(2, "Running test", "completed", "success")}, req,
		},
	}
	for name, tc := range green {
		if err := checksGreen(tc.runs, tc.req, "Auto merge"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, tc := range map[string]struct {
		runs []checkRun
		req  []string
	}{
		"missing":   {[]checkRun{c(1, "Other", "completed", "success")}, req},
		"failed":    {[]checkRun{c(1, "Running test", "completed", "success"), c(2, "Repository quality checks", "completed", "failure")}, req},
		"running":   {[]checkRun{c(1, "Running test", "in_progress", "")}, req},
		"cancelled": {[]checkRun{c(1, "Running test", "completed", "cancelled")}, req},
		"older success, newer failure": {
			[]checkRun{c(1, "Running test", "completed", "success"), c(2, "Running test", "completed", "failure")}, req,
		},
		"older success, newer in_progress": {
			[]checkRun{c(1, "Running test", "completed", "success"), c(2, "Running test", "in_progress", "")}, req,
		},
		"older success, newer queued": {
			[]checkRun{c(1, "Running test", "completed", "success"), c(2, "Running test", "queued", "")}, req,
		},
		"stale report success, newer report in_progress": {
			[]checkRun{c(1, "Running test", "completed", "success"), c(2, "Post quality report", "completed", "success"), c(3, "Post quality report", "in_progress", "")}, reqReport,
		},
		"latest by id is the failure, listed first": {
			[]checkRun{c(3, "Running test", "completed", "failure"), c(2, "Running test", "completed", "success")}, req,
		},
	} {
		if err := checksGreen(tc.runs, tc.req, "Auto merge"); err == nil {
			t.Errorf("%s: want error", name)
		}
	}

	// Equal ids fall back to started_at.
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	older := checkRun{ID: 5, Name: "Running test", Status: "completed", Conclusion: "failure", StartedAt: t0}
	newer := checkRun{ID: 5, Name: "Running test", Status: "completed", Conclusion: "success", StartedAt: t0.Add(time.Minute)}
	if err := checksGreen([]checkRun{newer, older}, req, "Auto merge"); err != nil {
		t.Errorf("same id, newer started_at success: %v", err)
	}
	if err := checksGreen([]checkRun{older, newer}, req, "Auto merge"); err != nil {
		t.Errorf("same id, newer started_at success (reordered): %v", err)
	}
}

func TestEvaluationPending(t *testing.T) {
	const head = "0123456789abcdef0123456789abcdef01234567"
	const other = "fedcba9876543210fedcba9876543210fedcba98"
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Minute)
	t2 := t0.Add(2 * time.Minute)
	title := func(sha string) string { return "PR Quality Report for " + sha }

	checksRun := func(sha, status string, updated time.Time) workflowRun {
		return workflowRun{Name: qualityChecksWorkflow, DisplayTitle: "Some PR", HeadSHA: sha, Status: status, UpdatedAt: updated}
	}
	reportRun := func(sha, status string) workflowRun {
		return workflowRun{Name: qualityReportWorkflow, DisplayTitle: title(sha), HeadSHA: "main-tip", Status: status, UpdatedAt: t1}
	}
	report := func(id int64, started time.Time) checkRun {
		return checkRun{ID: id, Name: reportCheck, Status: "completed", Conclusion: "success", StartedAt: started}
	}

	cases := []struct {
		name   string
		runs   []workflowRun
		checks []checkRun
		want   bool // true: pending
	}{
		{"report check started after the checks run", []workflowRun{checksRun(head, "completed", t0), reportRun(head, "completed")}, []checkRun{report(10, t1)}, false},
		{"checks run in_progress", []workflowRun{checksRun(head, "in_progress", t0)}, []checkRun{report(10, t1)}, true},
		{"checks run queued", []workflowRun{checksRun(head, "queued", t0)}, []checkRun{report(10, t1)}, true},
		{"report run queued", []workflowRun{checksRun(head, "completed", t0), reportRun(head, "queued")}, []checkRun{report(10, t1)}, true},
		{"report run in_progress", []workflowRun{checksRun(head, "completed", t0), reportRun(head, "in_progress")}, []checkRun{report(10, t1)}, true},
		{"report run in_progress for another sha", []workflowRun{checksRun(head, "completed", t0), reportRun(other, "in_progress")}, []checkRun{report(10, t1)}, false},
		{"checks run in_progress for another sha", []workflowRun{checksRun(head, "completed", t0), checksRun(other, "in_progress", t2)}, []checkRun{report(10, t1)}, false},
		{"report run with an unrelated title", []workflowRun{checksRun(head, "completed", t0), {Name: qualityReportWorkflow, DisplayTitle: "whatever", Status: "in_progress"}}, []checkRun{report(10, t1)}, false},
		{"latest checks run is newer than the latest report check", []workflowRun{checksRun(head, "completed", t2)}, []checkRun{report(10, t1)}, true},
		{"older checks run is ignored, latest is covered", []workflowRun{checksRun(head, "completed", t2), checksRun(head, "completed", t0)}, []checkRun{report(10, t2.Add(time.Second))}, false},
		{"older report check started late does not count", []workflowRun{checksRun(head, "completed", t2)}, []checkRun{report(11, t1), report(9, t2.Add(time.Minute))}, true},
		{"latest report check by id counts", []workflowRun{checksRun(head, "completed", t2)}, []checkRun{report(9, t0), report(11, t2.Add(time.Minute))}, false},
		{"no report check", []workflowRun{checksRun(head, "completed", t0)}, nil, true},
		{"report check without started_at", []workflowRun{checksRun(head, "completed", t0)}, []checkRun{report(10, time.Time{})}, true},
		{"other checks do not count as the report", []workflowRun{checksRun(head, "completed", t0)}, []checkRun{{ID: 10, Name: "Running test", Status: "completed", Conclusion: "success", StartedAt: t1}}, true},
		{"no trusted evaluation was ever started", nil, nil, false},
	}
	for _, tc := range cases {
		err := evaluationPending(tc.runs, tc.checks, head)
		if tc.want && err == nil {
			t.Errorf("%s: want pending, got nil", tc.name)
		}
		if !tc.want && err != nil {
			t.Errorf("%s: want nil, got %v", tc.name, err)
		}
	}
}

func TestMergeSkippable(t *testing.T) {
	for status, want := range map[int]bool{403: true, 404: false, 405: false, 409: false, 422: false, 500: false} {
		err := &apiError{"PUT", "/x", status, "body"}
		if got := mergeSkippable(err); got != want {
			t.Errorf("status %d: got %v, want %v", status, got, want)
		}
		if got := mergeSkippable(fmt.Errorf("wrapped: %w", err)); got != want {
			t.Errorf("wrapped status %d: got %v, want %v", status, got, want)
		}
	}
	if mergeSkippable(errors.New("network down")) || mergeSkippable(nil) {
		t.Error("plain errors must not be skippable")
	}
}

func TestDoReturnsAPIError(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Resource not accessible by integration", http.StatusForbidden)
	}))
	defer srv.Close()
	c := &client{http: srv.Client()}
	err := c.do("PUT", srv.URL+"/merge", nil, nil)
	var ae *apiError
	if !errors.As(err, &ae) || ae.Status != 403 {
		t.Fatalf("want apiError 403, got %v", err)
	}
	if !mergeSkippable(err) {
		t.Error("403 should be skippable")
	}
	if want := "PUT " + srv.URL + "/merge: 403 Resource not accessible by integration"; err.Error() != want {
		t.Errorf("message = %q, want %q", err.Error(), want)
	}
}
