package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPackageDiff(t *testing.T) {
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const base = "## Tools\n\n- [alpha](https://github.com/example/alpha) - First tool.\n- [beta](https://github.com/example/beta) - Second tool.\n"
	const addition = "- [gamma](https://github.com/example/gamma) - Third tool.\n"
	for _, tc := range []struct {
		name, before, after, wantFail string
		extraFile                     bool
	}{
		{"one entry", "", addition, "false", false},
		{"remove entry", addition, "", "false", false},
		{"replace entry", "- [old](https://github.com/example/old) - Old tool.\n", addition, "false", false},
		{"remove heading", "## Other\n", addition, "true", false},
		{"multiple entries", "", addition + addition, "true", false},
		{"heading", "", addition + "## Other\n", "true", false},
		{"table of contents", "", addition + "  - [Other](#other)\n", "true", false},
		{"bare link", "", addition + "- [Other](https://example.org)\n", "true", false},
		{"html", "", addition + "<p>Other</p>\n", "true", false},
		{"header-like content", "", addition + "+++ text\n", "true", false},
		{"extra file", "", addition, "true", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("GITHUB_BASE_REF", "main")
			t.Setenv("PR_HEAD_SHA", "HEAD")
			t.Setenv("GITHUB_EVENT_PATH", "")
			output := filepath.Join(t.TempDir(), "output")
			write(output, "")
			t.Setenv("GITHUB_OUTPUT", output)
			git("init", "-q")
			git("config", "commit.gpgSign", "false")
			git("config", "user.name", "Test")
			git("config", "user.email", "test@example.org")
			write("README.md", base+tc.before)
			git("add", "README.md")
			git("commit", "-qm", "base")
			git("update-ref", "refs/remotes/origin/main", "HEAD")
			write("README.md", base+tc.after)
			if tc.extraFile {
				write("other.txt", "other")
			}
			git("add", ".")
			git("commit", "-qm", "change")
			main()
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			outputs, err := parseGitHubOutput(string(data))
			if err != nil {
				t.Fatal(err)
			}
			if outputs["diff_fail"] != tc.wantFail {
				t.Errorf("want diff_fail=%s, got %s", tc.wantFail, data)
			}
		})
	}
}
