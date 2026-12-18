// Package gitlog recovers the date each README entry was first added by
// reading the git history of the README.
package gitlog

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/avelino/awesome-go/pkg/catalog"
)

const gitTimeout = 60 * time.Second

// addedLine matches a diff line that adds a list entry and captures the URL
// of its first markdown link.
var addedLine = regexp.MustCompile(`^\+\s*[-*]\s+\[.*?\]\(([^)\s]+)`)

// Parse reads the output of
//
//	git log -p --unified=0 --no-color --format='commit %H %cI' -- README.md
//
// (newest commit first) and maps each added link URL to the date of the
// commit that added it. Since the log is newest first, later (older) commits
// overwrite earlier ones, so the oldest date of a URL wins.
func Parse(r io.Reader) map[string]time.Time {
	added := make(map[string]time.Time)

	var current time.Time
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")

		switch {
		case strings.HasPrefix(line, "commit "):
			current = parseCommitDate(line)
		case strings.HasPrefix(line, "+++"):
			// File header of the diff, not an added line.
		case !current.IsZero():
			if m := addedLine.FindStringSubmatch(line); m != nil {
				added[m[1]] = current
			}
		}

		if err != nil {
			return added
		}
	}
}

// parseCommitDate returns the date of a "commit <sha> <date>" line, or the
// zero time when the line is malformed.
func parseCommitDate(line string) time.Time {
	fields := strings.Fields(line)
	if len(fields) != 3 {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, fields[2])
	if err != nil {
		return time.Time{}
	}
	return t
}

// Load returns the date each URL was first added to file in the repository at
// repoDir. It never fails: shallow clones (where the history is incomplete),
// missing git and any other error yield an empty, non-nil map.
func Load(ctx context.Context, repoDir, file string) map[string]time.Time {
	added, err := load(ctx, repoDir, file)
	if err != nil || added == nil {
		return map[string]time.Time{}
	}
	return added
}

func load(ctx context.Context, repoDir, file string) (map[string]time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, "git", "-c", "safe.directory=*", "-C", repoDir, "rev-parse", "--is-shallow-repository").Output()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(out)) != "false" {
		return nil, errors.New("shallow repository: history is incomplete")
	}

	cmd := exec.CommandContext(ctx, "git", "-c", "safe.directory=*", "-C", repoDir, "log", "-p", "--unified=0", "--no-color",
		"--format=commit %H %cI", "--", file)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	added := Parse(stdout)
	if err := cmd.Wait(); err != nil {
		return nil, err
	}
	return added, nil
}

// Apply sets AddedAt on every project whose URL is in added.
func Apply(c *catalog.Catalog, added map[string]time.Time) {
	if c == nil {
		return
	}
	for _, p := range c.Projects {
		if t, ok := added[p.URL]; ok {
			p.AddedAt = t
		}
	}
}

// Recent returns at most n projects with a known AddedAt, newest first.
// Projects added at the same time keep their input order.
func Recent(projects []*catalog.Project, n int) []*catalog.Project {
	var dated []*catalog.Project
	for _, p := range projects {
		if p != nil && !p.AddedAt.IsZero() {
			dated = append(dated, p)
		}
	}

	sort.SliceStable(dated, func(i, j int) bool { return dated[i].AddedAt.After(dated[j].AddedAt) })

	if n < 0 {
		n = 0
	}
	if len(dated) > n {
		dated = dated[:n]
	}
	return dated
}
