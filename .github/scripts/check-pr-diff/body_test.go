package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPRBodyForgeLink(t *testing.T) {
	const (
		visible = "Forge link: https://github.com/example/gamma\n"
		hidden  = "Forge link: https://github.com/example/hidden\n"
		base    = "## Tools\n\n- [alpha](https://github.com/example/alpha) - First tool.\n- [beta](https://github.com/example/beta) - Second tool.\n"
		match   = "README link matches forge link"
	)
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
	for _, tc := range []struct {
		name, body, added, wantFail string
		wantComment                 string // empty: no link consistency line
	}{
		{"commented link, entry uses visible link", "<!-- " + hidden + "-->\n" + visible, "gamma", "false", match},
		{"commented link, entry uses hidden link", "<!-- " + hidden + "-->\n" + visible, "hidden", "true", "does not match forge link `https://github.com/example/gamma`"},
		{"template placeholder and real url", "Forge link: <!-- https://github.com/org/project --> https://github.com/example/gamma", "gamma", "false", match},
		{"unclosed comment before link", "<!--\n" + visible, "gamma", "false", ""},
		{"unclosed comment after link", visible + "<!--\n" + hidden, "gamma", "false", match},
		{"two distinct forge links", visible + hidden, "gamma", "true", "2 different forge links"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var event prEvent
			event.PullRequest.Body = tc.body
			data, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			eventPath, output := filepath.Join(dir, "event.json"), filepath.Join(dir, "output")
			write(eventPath, string(data))
			write(output, "")

			t.Chdir(t.TempDir())
			t.Setenv("GITHUB_BASE_REF", "main")
			t.Setenv("PR_HEAD_SHA", "HEAD")
			t.Setenv("GITHUB_EVENT_PATH", eventPath)
			t.Setenv("GITHUB_OUTPUT", output)
			git("init", "-q")
			git("config", "commit.gpgSign", "false")
			git("config", "user.name", "Test")
			git("config", "user.email", "test@example.org")
			write("README.md", base)
			git("add", "README.md")
			git("commit", "-qm", "base")
			git("update-ref", "refs/remotes/origin/main", "HEAD")
			write("README.md", base+"- ["+tc.added+"](https://github.com/example/"+tc.added+") - Third tool.\n")
			git("add", "README.md")
			git("commit", "-qm", "change")

			main()

			data, err = os.ReadFile(output)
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
			comment := outputs["diff_comment"]
			if tc.wantComment == "" {
				if strings.Contains(comment, "Link consistency") {
					t.Errorf("want no link consistency line, got %s", comment)
				}
			} else if !strings.Contains(comment, tc.wantComment) {
				t.Errorf("want comment containing %q, got %s", tc.wantComment, comment)
			}
		})
	}
}
