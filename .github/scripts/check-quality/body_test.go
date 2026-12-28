package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPRBodyLinks(t *testing.T) {
	const (
		visible = "Forge link: https://github.com/org/visible\n"
		hidden  = "Forge link: https://github.com/org/hidden\n"
		others  = "pkg.go.dev: https://pkg.go.dev/github.com/org/visible\nCoverage: https://app.codecov.io/gh/org/visible\n"
	)
	for _, tc := range []struct {
		name, body, wantFail string
		wantRepoChecked      bool
	}{
		{"commented link before visible link", "<!-- " + hidden + "-->\n" + visible + others, "false", true},
		{"template placeholder and real url", "Forge link: <!-- https://github.com/org/project --> https://github.com/org/visible\n" + others, "false", true},
		{"unclosed comment before link", "<!--\n" + visible + others, "true", false},
		{"unclosed comment after links", visible + others + "<!--\n" + hidden, "false", true},
		{"two distinct forge links", visible + hidden + others, "true", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			original := httpClient
			t.Cleanup(func() { httpClient = original })
			httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				requests = append(requests, r.URL.String())
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(fakeAPIResponse(r.URL.Path)))}, nil
			})}

			var event prEvent
			event.PullRequest.Body = tc.body
			data, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			eventPath, output := filepath.Join(dir, "event.json"), filepath.Join(dir, "output")
			if err := os.WriteFile(eventPath, data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(output, nil, 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GITHUB_EVENT_PATH", eventPath)
			t.Setenv("GITHUB_OUTPUT", output)

			main()

			data, err = os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			outputs, err := parseGitHubOutput(string(data))
			if err != nil {
				t.Fatal(err)
			}
			if outputs["fail"] != tc.wantFail {
				t.Errorf("want fail=%s, got %s", tc.wantFail, data)
			}
			checked := slices.Contains(requests, "https://api.github.com/repos/org/visible")
			if checked != tc.wantRepoChecked {
				t.Errorf("visible repo checked = %v, want %v: %v", checked, tc.wantRepoChecked, requests)
			}
			for _, url := range requests {
				if strings.Contains(url, "org/hidden") {
					t.Errorf("unexpected request to %s", url)
				}
			}
		})
	}
}

// fakeAPIResponse describes a repository that passes every check.
func fakeAPIResponse(path string) string {
	switch {
	case strings.HasSuffix(path, "/contents/go.mod"):
		return `{"name":"go.mod"}`
	case strings.HasSuffix(path, "/tags"):
		return `[{"name":"v1.0.0"}]`
	case strings.HasSuffix(path, "/commits"):
		return `[{}]`
	case strings.HasSuffix(path, "/workflows"):
		return `{"total_count":1}`
	case strings.HasSuffix(path, "/readme"):
		return `{"name":"README.md"}`
	default:
		return `{"license":{"spdx_id":"MIT"}}`
	}
}
