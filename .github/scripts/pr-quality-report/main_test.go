package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	trustedSHA = "0123456789abcdef0123456789abcdef01234567"
	otherSHA   = "fedcba9876543210fedcba9876543210fedcba98"
)

func pullJSON(n int, state, sha, base, body string) map[string]any {
	return map[string]any{
		"number": n, "state": state, "body": body,
		"base": map[string]any{"ref": base},
		"head": map[string]any{"sha": sha},
	}
}

// fakeAPI serves the given pull requests on the two endpoints this command uses.
func fakeAPI(t *testing.T, pulls ...map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/pulls", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(pulls)
	})
	mux.HandleFunc("/repos/o/r/pulls/", func(w http.ResponseWriter, r *http.Request) {
		var n int
		fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/repos/o/r/pulls/"), "%d", &n)
		for _, p := range pulls {
			if p["number"] == n {
				json.NewEncoder(w).Encode(p)
				return
			}
		}
		http.NotFound(w, r)
	})
	srv := httptest.NewServer(mux)
	old := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { srv.Close(); apiBase = old })
}

func testConfig(t *testing.T) config {
	t.Helper()
	tmp := t.TempDir()
	art := filepath.Join(tmp, "artifact")
	if err := os.Mkdir(art, 0o755); err != nil {
		t.Fatal(err)
	}
	return config{
		event: "pull_request", headSHA: trustedSHA, artifactDir: art,
		token: "t", repo: "o/r", tempDir: tmp, outputPath: filepath.Join(tmp, "output"),
	}
}

func writeArtifact(t *testing.T, cfg config, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(cfg.artifactDir, artifactFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readOutput(t *testing.T, cfg config) string {
	t.Helper()
	b, err := os.ReadFile(cfg.outputPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRunHintMatches(t *testing.T) {
	cfg := testConfig(t)
	body := "line1\n\"quoted\" ${{ secrets.X }} `tick`\r\nend"
	// The list would not find #7: only the direct lookup can.
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/pulls/7", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(pullJSON(7, "open", trustedSHA, "main", body))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()

	writeArtifact(t, cfg, `{"number":7,"head_sha":"x","extra":{"a":1}}`)
	if err := run(cfg); err != nil {
		t.Fatal(err)
	}
	evPath := filepath.Join(cfg.tempDir, eventFile)
	want := "found=true\nnumber=7\nhead_sha=" + trustedSHA + "\nbase_ref=main\nevent_path=" + evPath + "\n"
	if got := readOutput(t, cfg); got != want {
		t.Errorf("outputs:\n%q\nwant\n%q", got, want)
	}

	// Same shape that detect-pr-type, check-quality and check-pr-diff read.
	data, err := os.ReadFile(evPath)
	if err != nil {
		t.Fatal(err)
	}
	var ev struct {
		PullRequest struct {
			Number int    `json:"number"`
			Body   string `json:"body"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(data, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.PullRequest.Number != 7 || ev.PullRequest.Body != body {
		t.Errorf("event = %+v, want number 7 and the exact body", ev.PullRequest)
	}
	if fi, _ := os.Stat(evPath); fi.Mode().Perm() != 0o600 {
		t.Errorf("event file mode = %v, want 0600", fi.Mode().Perm())
	}
}

func TestRunHintMismatchFallsBackToList(t *testing.T) {
	cases := map[string]map[string]any{
		"different head": pullJSON(7, "open", otherSHA, "main", "stale"),
		"closed":         pullJSON(7, "closed", trustedSHA, "main", "stale"),
	}
	for name, hinted := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig(t)
			writeArtifact(t, cfg, `{"number":7}`)
			real := pullJSON(9, "open", trustedSHA, "main", "real")
			fakeAPI(t, hinted, real)
			if err := run(cfg); err != nil {
				t.Fatal(err)
			}
			out := readOutput(t, cfg)
			if !strings.Contains(out, "found=true\nnumber=9\n") {
				t.Errorf("want #9 from the list, got %q", out)
			}
		})
	}
}

// A hint that names a pull request that does not exist (HTTP 404) is as
// unusable as a mismatched one: the search by trusted head SHA must still run.
func TestRunHintNotFoundFallsBackToList(t *testing.T) {
	cfg := testConfig(t)
	writeArtifact(t, cfg, `{"number":7}`)
	// fakeAPI answers /pulls/7 with 404 because #7 is not in its list.
	fakeAPI(t, pullJSON(9, "open", trustedSHA, "main", "real"))
	if err := run(cfg); err != nil {
		t.Fatal(err)
	}
	out := readOutput(t, cfg)
	if !strings.Contains(out, "found=true\nnumber=9\n") {
		t.Errorf("want #9 from the list, got %q", out)
	}
}

func TestRunNoMatchAndTwoMatches(t *testing.T) {
	cases := map[string][]map[string]any{
		"none": {pullJSON(1, "open", otherSHA, "main", "")},
		"two": {
			pullJSON(1, "open", trustedSHA, "main", ""),
			pullJSON(2, "open", trustedSHA, "main", ""),
		},
	}
	for name, ps := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig(t)
			fakeAPI(t, ps...)
			if err := run(cfg); err != nil {
				t.Fatal(err)
			}
			if got := readOutput(t, cfg); got != "found=false\n" {
				t.Errorf("outputs = %q, want found=false", got)
			}
			if _, err := os.Stat(filepath.Join(cfg.tempDir, eventFile)); err == nil {
				t.Error("event file must not be written when nothing is reported")
			}
		})
	}
}

func TestRunNotPullRequestEvent(t *testing.T) {
	cfg := testConfig(t)
	cfg.event = "push"
	cfg.headSHA = "not even a sha"
	if err := run(cfg); err != nil {
		t.Fatal(err)
	}
	if got := readOutput(t, cfg); got != "found=false\n" {
		t.Errorf("outputs = %q", got)
	}
}

func TestRunInvalidSHA(t *testing.T) {
	for _, sha := range []string{"", "abc123", strings.ToUpper(trustedSHA), trustedSHA + "0", "main"} {
		cfg := testConfig(t)
		cfg.headSHA = sha
		if err := run(cfg); err == nil {
			t.Errorf("sha %q: want an error", sha)
		}
	}
}

func TestRunMissingConfig(t *testing.T) {
	cfg := testConfig(t)
	cfg.repo = ""
	if err := run(cfg); err == nil {
		t.Error("want an error without GITHUB_REPOSITORY")
	}
}

func TestRunRejectsBadBaseRef(t *testing.T) {
	for _, base := range []string{"ma in", "main\nx", "a;b", ""} {
		cfg := testConfig(t)
		fakeAPI(t, pullJSON(1, "open", trustedSHA, base, ""))
		if err := run(cfg); err == nil {
			t.Errorf("base %q: want an error", base)
		}
		if b, _ := os.ReadFile(cfg.outputPath); strings.Contains(string(b), "found=true") {
			t.Errorf("base %q: must not report found=true", base)
		}
	}
}

func TestRunAPIError(t *testing.T) {
	cfg := testConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()

	err := run(cfg)
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "/repos/o/r/pulls") {
		t.Errorf("err = %v, want HTTP 500 with the path", err)
	}

	writeArtifact(t, cfg, `{"number":3}`)
	if err := run(cfg); err == nil || !strings.Contains(err.Error(), "/repos/o/r/pulls/3") {
		t.Errorf("hint lookup err = %v", err)
	}
}

func TestRunBadJSONFromAPI(t *testing.T) {
	cfg := testConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "not json")
	}))
	defer srv.Close()
	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()
	if err := run(cfg); err == nil {
		t.Error("want an error for an invalid API answer")
	}
}

func TestRunTooManyPulls(t *testing.T) {
	cfg := testConfig(t)
	page := make([]map[string]any, 100)
	for i := range page {
		page[i] = pullJSON(i+1, "open", otherSHA, "main", "")
	}
	fakeAPI(t, page...)
	if err := run(cfg); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Errorf("err = %v, want too many open pull requests", err)
	}
}

func TestRunNullBody(t *testing.T) {
	cfg := testConfig(t)
	p := pullJSON(4, "open", trustedSHA, "main", "")
	p["body"] = nil
	fakeAPI(t, p)
	if err := run(cfg); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(cfg.tempDir, eventFile))
	if string(data) != `{"pull_request":{"number":4,"body":""}}` {
		t.Errorf("event = %s", data)
	}
}

func TestReadHint(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		cfg := testConfig(t)
		writeArtifact(t, cfg, `{"number":12,"head_sha":"a","is_package_pr":"true"}`)
		h, err := readHint(cfg.artifactDir)
		if err != nil || h.Number != 12 {
			t.Errorf("hint = %+v, err = %v", h, err)
		}
	})
	t.Run("missing", func(t *testing.T) {
		if _, err := readHint(testConfig(t).artifactDir); err == nil {
			t.Error("want an error")
		}
	})
	t.Run("no dir", func(t *testing.T) {
		if _, err := readHint(""); err == nil {
			t.Error("want an error")
		}
	})
	t.Run("invalid json", func(t *testing.T) {
		cfg := testConfig(t)
		writeArtifact(t, cfg, `{"number":`)
		if h, err := readHint(cfg.artifactDir); err == nil || h.Number != 0 {
			t.Errorf("hint = %+v, err = %v", h, err)
		}
	})
	t.Run("wrong type", func(t *testing.T) {
		cfg := testConfig(t)
		writeArtifact(t, cfg, `{"number":"7"}`)
		if h, err := readHint(cfg.artifactDir); err == nil || h.Number != 0 {
			t.Errorf("hint = %+v, err = %v", h, err)
		}
	})
	t.Run("too large", func(t *testing.T) {
		cfg := testConfig(t)
		writeArtifact(t, cfg, `{"number":1,"pad":"`+strings.Repeat("a", maxArtifactSize)+`"}`)
		if h, err := readHint(cfg.artifactDir); err == nil || h.Number != 0 {
			t.Errorf("hint = %+v, err = %v", h, err)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		cfg := testConfig(t)
		target := filepath.Join(cfg.tempDir, "target.json")
		if err := os.WriteFile(target, []byte(`{"number":5}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(cfg.artifactDir, artifactFile)); err != nil {
			t.Skip("symlinks not supported")
		}
		if h, err := readHint(cfg.artifactDir); err == nil || h.Number != 0 {
			t.Errorf("hint = %+v, err = %v", h, err)
		}
	})
	t.Run("directory", func(t *testing.T) {
		cfg := testConfig(t)
		if err := os.Mkdir(filepath.Join(cfg.artifactDir, artifactFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := readHint(cfg.artifactDir); err == nil {
			t.Error("want an error")
		}
	})
}

func TestWriteOutputsRejectsMultiline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	if err := writeOutputs(path, [][2]string{{"a", "x\nb=evil"}}); err == nil {
		t.Error("want an error for a multi-line value")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("nothing must be written when a value is rejected")
	}
}

func TestWriteOutputsAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(path, []byte("old=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeOutputs(path, [][2]string{{"a", "1"}, {"b", "2"}}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "old=1\na=1\nb=2\n" {
		t.Errorf("got %q", b)
	}
}

func TestWriteOutputsBadPath(t *testing.T) {
	if err := writeOutputs(filepath.Join(t.TempDir(), "no", "dir", "out"), [][2]string{{"a", "1"}}); err == nil {
		t.Error("want an error")
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("RUN_EVENT", "pull_request")
	t.Setenv("RUN_HEAD_SHA", trustedSHA)
	t.Setenv("ARTIFACT_DIR", "/a")
	t.Setenv("GITHUB_TOKEN", "tok")
	t.Setenv("GITHUB_REPOSITORY", "o/r")
	t.Setenv("RUNNER_TEMP", "/t")
	t.Setenv("GITHUB_OUTPUT", "/o")
	want := config{"pull_request", trustedSHA, "/a", "tok", "o/r", "/t", "/o"}
	if got := configFromEnv(); got != want {
		t.Errorf("config = %+v, want %+v", got, want)
	}
}
