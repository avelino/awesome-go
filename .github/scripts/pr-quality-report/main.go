// Command pr-quality-report is the first step of the trusted "PR Quality
// Report" workflow, which runs from the default branch after "PR Quality
// Checks" finishes. It decides which pull request to report on and prepares
// the inputs for the checks that already live in this repository.
//
// Nothing that comes from the pull request is trusted:
//
//   - The pull request is found through the head SHA of the triggering run,
//     which GitHub sets. The artifact only offers a pull request number as a
//     hint, and the hint is used only if that pull request is open and its
//     head SHA equals the trusted one.
//   - The artifact is read as a single regular file, capped in size, parsed
//     into a fixed struct. Anything unexpected is ignored.
//   - The pull request body comes from the API, goes to a JSON event file
//     under RUNNER_TEMP and never to GITHUB_OUTPUT, so check-quality and
//     check-pr-diff read it through GITHUB_EVENT_PATH as they always did.
//   - Only single-line values that were validated reach GITHUB_OUTPUT.
//
// Environment:
//
//	RUN_EVENT          event that started the triggering run (workflow_run.event)
//	RUN_HEAD_SHA       head SHA of the triggering run (workflow_run.head_sha)
//	ARTIFACT_DIR       directory the pr-quality artifact was downloaded to
//	GITHUB_TOKEN       token with pull-requests read
//	GITHUB_REPOSITORY  owner/repo
//	RUNNER_TEMP        directory for the synthetic event file
//	GITHUB_OUTPUT      file that receives found, number, head_sha, base_ref, event_path
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	artifactFile    = "pr-quality.json"
	maxArtifactSize = 64 << 10
	eventFile       = "pr-quality-event.json"
	maxPages        = 10
)

// errNotFound marks an HTTP 404 from the API, so callers can tell a missing
// object from a failure.
var errNotFound = errors.New("not found")

// apiBase is a variable so tests can point it at a local server.
var apiBase = "https://api.github.com"

var (
	reSHA     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	reBaseRef = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	httpc     = &http.Client{Timeout: 30 * time.Second}
)

type config struct {
	event, headSHA, artifactDir string
	token, repo, tempDir        string
	outputPath                  string
}

func configFromEnv() config {
	return config{
		event:       os.Getenv("RUN_EVENT"),
		headSHA:     os.Getenv("RUN_HEAD_SHA"),
		artifactDir: os.Getenv("ARTIFACT_DIR"),
		token:       os.Getenv("GITHUB_TOKEN"),
		repo:        os.Getenv("GITHUB_REPOSITORY"),
		tempDir:     os.Getenv("RUNNER_TEMP"),
		outputPath:  os.Getenv("GITHUB_OUTPUT"),
	}
}

// pull holds the only pull request fields this command reads.
type pull struct {
	Number int     `json:"number"`
	State  string  `json:"state"`
	Body   *string `json:"body"`
	Base   struct {
		Ref string `json:"ref"`
	} `json:"base"`
	Head struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

// hint is the fixed schema of the artifact. Extra fields are ignored.
type hint struct {
	Number int `json:"number"`
}

func main() {
	if err := run(configFromEnv()); err != nil {
		fmt.Fprintln(os.Stderr, "pr-quality-report:", err)
		os.Exit(1)
	}
}

// run resolves the pull request and writes the outputs. Not finding a pull
// request is not an error: found=false tells the workflow to post nothing.
func run(cfg config) error {
	if cfg.repo == "" || cfg.tempDir == "" || cfg.outputPath == "" {
		return errors.New("GITHUB_REPOSITORY, RUNNER_TEMP or GITHUB_OUTPUT is not set")
	}
	if cfg.event != "pull_request" {
		fmt.Printf("triggering event is %q, not pull_request: nothing to report\n", cfg.event)
		return writeOutputs(cfg.outputPath, [][2]string{{"found", "false"}})
	}
	if !reSHA.MatchString(cfg.headSHA) {
		return fmt.Errorf("RUN_HEAD_SHA is not a 40 character lowercase hex SHA")
	}

	h, err := readHint(cfg.artifactDir)
	if err != nil {
		fmt.Printf("ignoring artifact: %v\n", err)
	}
	p, err := resolve(cfg, h.Number)
	if err != nil {
		return err
	}
	if p == nil {
		return writeOutputs(cfg.outputPath, [][2]string{{"found", "false"}})
	}
	if !reBaseRef.MatchString(p.Base.Ref) {
		return fmt.Errorf("pull request #%d has an unexpected base ref %q", p.Number, p.Base.Ref)
	}

	evPath := filepath.Join(cfg.tempDir, eventFile)
	if err := writeEvent(evPath, p); err != nil {
		return err
	}
	fmt.Printf("reporting on #%d (%s) against %s\n", p.Number, p.Head.SHA[:7], p.Base.Ref)
	return writeOutputs(cfg.outputPath, [][2]string{
		{"found", "true"},
		{"number", fmt.Sprint(p.Number)},
		{"head_sha", p.Head.SHA},
		{"base_ref", p.Base.Ref},
		{"event_path", evPath},
	})
}

// readHint reads ARTIFACT_DIR/pr-quality.json. A zero hint comes back with an
// error when the file is missing, not a regular file, too large or invalid.
func readHint(dir string) (hint, error) {
	var h hint
	if dir == "" {
		return h, errors.New("ARTIFACT_DIR is not set")
	}
	path := filepath.Join(dir, artifactFile)
	fi, err := os.Lstat(path)
	if err != nil {
		return h, err
	}
	if !fi.Mode().IsRegular() {
		return h, fmt.Errorf("%s is not a regular file", artifactFile)
	}
	if fi.Size() > maxArtifactSize {
		return h, fmt.Errorf("%s is larger than %d bytes", artifactFile, maxArtifactSize)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return h, err
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return hint{}, fmt.Errorf("%s is not valid: %w", artifactFile, err)
	}
	return h, nil
}

// resolve returns the open pull request whose head is cfg.headSHA, or nil
// when there is none or more than one. A hint that does not match, or does
// not exist (HTTP 404), only means the open pull requests are searched; any
// other error from the hint lookup is returned.
func resolve(cfg config, hintNumber int) (*pull, error) {
	if hintNumber > 0 {
		p, err := getPull(cfg, hintNumber)
		switch {
		case errors.Is(err, errNotFound):
			fmt.Printf("artifact hint #%d was not found, searching open pull requests\n", hintNumber)
		case err != nil:
			return nil, err
		case p.State == "open" && p.Head.SHA == cfg.headSHA:
			return p, nil
		default:
			fmt.Printf("artifact hint #%d does not match the trusted head, searching open pull requests\n", hintNumber)
		}
	}

	var match []pull
	for page := 1; page <= maxPages; page++ {
		var ps []pull
		path := fmt.Sprintf("/repos/%s/pulls?state=open&per_page=100&page=%d", cfg.repo, page)
		if err := apiGet(cfg, path, &ps); err != nil {
			return nil, err
		}
		for _, p := range ps {
			if p.State == "open" && p.Head.SHA == cfg.headSHA {
				match = append(match, p)
			}
		}
		if len(ps) < 100 {
			return pickOne(match, cfg.headSHA)
		}
	}
	return nil, errors.New("too many open pull requests")
}

func pickOne(match []pull, sha string) (*pull, error) {
	switch len(match) {
	case 1:
		return &match[0], nil
	case 0:
		fmt.Printf("no open pull request has head %s, a newer run will report\n", sha[:7])
	default:
		fmt.Printf("%d open pull requests share head %s, not reporting\n", len(match), sha[:7])
	}
	return nil, nil
}

func getPull(cfg config, n int) (*pull, error) {
	var p pull
	if err := apiGet(cfg, fmt.Sprintf("/repos/%s/pulls/%d", cfg.repo, n), &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func apiGet(cfg config, path string, out any) error {
	req, err := http.NewRequest(http.MethodGet, apiBase+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "awesome-go-pr-quality-report")
	if cfg.token != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.token)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("GET %s: HTTP %d", path, resp.StatusCode)
		if resp.StatusCode == http.StatusNotFound {
			return fmt.Errorf("%w: %w", err, errNotFound)
		}
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	return nil
}

// writeEvent writes the minimal event payload that detect-pr-type,
// check-quality and check-pr-diff read through GITHUB_EVENT_PATH.
func writeEvent(path string, p *pull) error {
	var ev struct {
		PullRequest struct {
			Number int    `json:"number"`
			Body   string `json:"body"`
		} `json:"pull_request"`
	}
	ev.PullRequest.Number = p.Number
	if p.Body != nil {
		ev.PullRequest.Body = *p.Body
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// writeOutputs appends name=value lines to GITHUB_OUTPUT. Values must be
// single-line; a newline would let the value inject another output.
func writeOutputs(path string, kv [][2]string) error {
	var b strings.Builder
	for _, e := range kv {
		if strings.ContainsAny(e[1], "\r\n") {
			return fmt.Errorf("output %s is not a single line", e[0])
		}
		fmt.Fprintf(&b, "%s=%s\n", e[0], e[1])
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(b.String()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
