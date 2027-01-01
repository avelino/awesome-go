package gitlog

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avelino/awesome-go/pkg/catalog"
)

const fixture = `commit aaaa 2024-05-02T10:00:00+02:00
diff --git a/README.md b/README.md
index 111..222 100644
--- a/README.md
+++ b/README.md
@@ -10,0 +11,3 @@
+- [New Lib](https://github.com/x/new) - Shiny.
+* [Star Bullet](https://github.com/x/star) - Uses a star.
+  - [Nested](https://github.com/x/nested) - Indented.
+Just some prose with [a link](https://example.com).
commit bbbb 2023-01-15T08:30:00Z
diff --git a/README.md b/README.md
--- a/README.md
+++ b/README.md
@@ -1,0 +2,2 @@
+- [Old Lib](https://github.com/x/old) - Old.
+- [New Lib](https://github.com/x/new) - Re-added earlier.
-- [Removed](https://github.com/x/removed) - gone.
commit cccc not-a-date
@@ -1,0 +2,1 @@
+- [Orphan](https://github.com/x/orphan) - Malformed commit date.
commit dddd 2022-03-04T00:00:00Z
+++ b/README.md
+- [Bad Syntax](
+- [Titled](https://github.com/x/titled)
`

func TestParse(t *testing.T) {
	got := Parse(strings.NewReader(fixture))

	want := map[string]time.Time{
		"https://github.com/x/new":    mustTime(t, "2023-01-15T08:30:00Z"),
		"https://github.com/x/star":   mustTime(t, "2024-05-02T10:00:00+02:00"),
		"https://github.com/x/nested": mustTime(t, "2024-05-02T10:00:00+02:00"),
		"https://github.com/x/old":    mustTime(t, "2023-01-15T08:30:00Z"),
		"https://github.com/x/titled": mustTime(t, "2022-03-04T00:00:00Z"),
	}
	if len(got) != len(want) {
		t.Errorf("got %d URLs, want %d: %v", len(got), len(want), got)
	}
	for url, w := range want {
		if g, ok := got[url]; !ok || !g.Equal(w) {
			t.Errorf("%s: got %v (present=%v), want %v", url, g, ok, w)
		}
	}
	for _, url := range []string{"https://github.com/x/orphan", "https://github.com/x/removed", "https://example.com"} {
		if _, ok := got[url]; ok {
			t.Errorf("%s must be ignored", url)
		}
	}
}

func TestParseEmptyAndNoTrailingNewline(t *testing.T) {
	if got := Parse(strings.NewReader("")); got == nil || len(got) != 0 {
		t.Errorf("empty input: got %v, want empty non-nil map", got)
	}

	got := Parse(strings.NewReader("commit a 2020-01-01T00:00:00Z\n+- [A](https://a.dev)"))
	if _, ok := got["https://a.dev"]; !ok {
		t.Errorf("last line without newline was dropped: %v", got)
	}
}

func TestLoadNotARepo(t *testing.T) {
	got := Load(context.Background(), t.TempDir(), "README.md")
	if got == nil || len(got) != 0 {
		t.Errorf("got %v, want empty non-nil map", got)
	}
}

func TestLoadMissingDir(t *testing.T) {
	got := Load(context.Background(), filepath.Join(t.TempDir(), "missing"), "README.md")
	if got == nil || len(got) != 0 {
		t.Errorf("got %v, want empty non-nil map", got)
	}
}

func TestLoadCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := Load(ctx, t.TempDir(), "README.md"); got == nil || len(got) != 0 {
		t.Errorf("got %v, want empty non-nil map", got)
	}
}

// git runs a git command in dir with a hermetic configuration.
func git(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir,
		"-c", "user.name=Test", "-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commitAt(t *testing.T, dir, date, msg string) {
	t.Helper()
	git(t, dir, []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}, "add", "README.md")
	git(t, dir, []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}, "commit", "-q", "-m", msg)
}

func TestLoadRealRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}

	dir := t.TempDir()
	git(t, dir, nil, "init", "-q")

	readme := filepath.Join(dir, "README.md")
	first := "# List\n\n- [Alpha](https://github.com/o/alpha) - First.\n"
	if err := os.WriteFile(readme, []byte(first), 0o600); err != nil {
		t.Fatal(err)
	}
	commitAt(t, dir, "2021-02-03T04:05:06Z", "first")

	second := first + "- [Beta](https://github.com/o/beta) - Second.\n"
	if err := os.WriteFile(readme, []byte(second), 0o600); err != nil {
		t.Fatal(err)
	}
	commitAt(t, dir, "2022-07-08T09:10:11Z", "second")

	got := Load(context.Background(), dir, "README.md")

	if g := got["https://github.com/o/alpha"]; !g.Equal(mustTime(t, "2021-02-03T04:05:06Z")) {
		t.Errorf("alpha: got %v", g)
	}
	if g := got["https://github.com/o/beta"]; !g.Equal(mustTime(t, "2022-07-08T09:10:11Z")) {
		t.Errorf("beta: got %v", g)
	}
	if len(got) != 2 {
		t.Errorf("got %d URLs, want 2: %v", len(got), got)
	}
}

func TestLoadShallowRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}

	src := t.TempDir()
	git(t, src, nil, "init", "-q")
	readme := filepath.Join(src, "README.md")
	for i, body := range []string{"- [A](https://a.dev)\n", "- [A](https://a.dev)\n- [B](https://b.dev)\n"} {
		if err := os.WriteFile(readme, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		commitAt(t, src, "2020-01-0"+string(rune('1'+i))+"T00:00:00Z", "c")
	}

	clone := filepath.Join(t.TempDir(), "clone")
	cmd := exec.Command("git", "clone", "-q", "--depth", "1", "file://"+src, clone)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot create a shallow clone: %v\n%s", err, out)
	}

	if got := Load(context.Background(), clone, "README.md"); got == nil || len(got) != 0 {
		t.Errorf("shallow clone: got %v, want empty non-nil map", got)
	}
}

func TestApply(t *testing.T) {
	d1 := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	c := &catalog.Catalog{Projects: []*catalog.Project{
		{URL: "https://github.com/a/a"},
		{URL: "https://github.com/b/b"},
	}}

	Apply(c, map[string]time.Time{"https://github.com/a/a": d1, "https://unrelated": d1})

	if !c.Projects[0].AddedAt.Equal(d1) {
		t.Errorf("project a: AddedAt = %v, want %v", c.Projects[0].AddedAt, d1)
	}
	if !c.Projects[1].AddedAt.IsZero() {
		t.Errorf("project b: AddedAt = %v, want zero", c.Projects[1].AddedAt)
	}

	Apply(nil, nil) // must not panic
}

func TestRecent(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2024, 1, d, 0, 0, 0, 0, time.UTC) }
	a := &catalog.Project{Title: "a", AddedAt: day(2)}
	b := &catalog.Project{Title: "b"}
	c := &catalog.Project{Title: "c", AddedAt: day(5)}
	d := &catalog.Project{Title: "d", AddedAt: day(2)}
	e := &catalog.Project{Title: "e", AddedAt: day(1)}
	in := []*catalog.Project{a, b, c, nil, d, e}

	titles := func(ps []*catalog.Project) string {
		var s []string
		for _, p := range ps {
			s = append(s, p.Title)
		}
		return strings.Join(s, ",")
	}

	if got := titles(Recent(in, 10)); got != "c,a,d,e" {
		t.Errorf("Recent(10) = %s, want c,a,d,e", got)
	}
	if got := titles(Recent(in, 2)); got != "c,a" {
		t.Errorf("Recent(2) = %s, want c,a", got)
	}
	if got := Recent(in, 0); len(got) != 0 {
		t.Errorf("Recent(0) = %v, want empty", got)
	}
	if got := Recent(in, -3); len(got) != 0 {
		t.Errorf("Recent(-3) = %v, want empty", got)
	}
	if titles(in[:3]) != "a,b,c" {
		t.Error("input slice was modified")
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
