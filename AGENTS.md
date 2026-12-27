# awesome-go · LLM Contribution Guide

This document summarizes the project context and the conventions that language models must follow when helping on this repository.

## Project Snapshot

- Purpose: maintain the curated `README.md` list of Go resources and generate the static site via `go run .`.
- Primary language: Go 1.26 (`go 1.26.0` in `go.mod`, toolchain `go1.27.4`). Supporting JavaScript exists only for the GitHub Action in `.github/scripts`.
- Key entry points:
  - `main.go`: reads `README.md`, builds category pages, and writes artifacts to `out/` using templates in `tmpl/`.
  - `pkg/markdown` and `pkg/slug`: helper packages used by the generator.
  - `pkg/catalog`: parses the README into categories (h2/h3/h4, each with only its own links), canonical project URLs, legacy redirects, maintenance status and alternatives.
  - `pkg/gitlog`: reads `README.md` history to date new entries; returns nothing on shallow clones or without git.
  - `pkg/seo`: JSON-LD, `sitemap.xml`, `_redirects`, page titles and meta descriptions (`meta.go`) and the home FAQ (`faq.go`, shared by the page and its `FAQPage` JSON-LD). `pkg/geo`: `llms.txt`, `llms-full.txt`, `api/packages.json`, `api/categories.json` and `new/feed.xml`.
  - `netlify/functions/mcp.mts`: read-only MCP server at `/mcp` (Node built-ins only), deployed by `site-deploy.yaml` as a Netlify Function. Its tests live in `netlify/tests` (outside the deployed folder).
  - `tmpl/ai.tmpl.html`: the `/ai/` page with the endpoint and client setup snippets, written to `out/ai/index.html`.
  - `tmpl/404.tmpl.html`: the `noindex` page written to `out/404.html`.
  - `.github/scripts/seo-check`: validates titles, descriptions, canonicals, social images, JSON-LD, sitemap and `llms.txt` of the generated `out/`.
  - `tmpl/assets/app.js`: vanilla JS for search, filters, sorting and the compare view (reads `/api/packages.json`).
  - `.github/workflows/`: CI pipelines for PR quality validation, stale checks, site deployment, and Go tests.

## When Modifying the Awesome List

- Read and respect `CONTRIBUTING.md` (alphabetical order, one item per PR, descriptions end with a period, etc.).
- Keep categories with at least three entries and verify surrounding entries still meet quality standards.
- Avoid promotional copy; descriptions must stay concise and neutral.
- Do not drop existing content unless removal is requested and justified.

## Coding Guidelines

- Go:
  - Use standard formatting (`gofmt`) and idiomatic Go style.
  - Favor small, testable functions; keep exported APIs documented with Go-style comments.
  - Maintain ≥80% coverage for non-data packages and ≥90% for data packages when adding new testable code.
- JavaScript (GitHub Action script):
  - Keep Node 20 compatibility.
  - Uphold strict mode and existing patterns (async helpers, early returns, descriptive errors).
- Generated site output is not committed; do not add files under `out/`.

## Testing & Validation

- Preferred commands before submitting Go changes:
  - `go test ./...`
  - `go test -run ^TestStaleRepository$` (mirrors the scheduled workflow focus).
  - `node --test netlify/tests/mcp.test.mts` for the MCP function (not run by CI).
- For list-only modifications, run linting/formatting on touched files if tools are configured locally.
- The `PR Quality Checks` workflow will run `.github/scripts/check-quality` (Go); ensure referenced links in PR bodies are reachable.

## CI Overview

- `tests.yaml`: runs `go test main_test.go main.go` on pushes/PRs. It then builds the site offline (`AWESOME_SKIP_FETCH=1 go run .`) and validates it with `go run ./.github/scripts/seo-check out`. The job uses the `golang:1.27.4` container.
- `pr-quality-check.yaml`: runs on `pull_request` (not `pull_request_target`, which GitHub blocks by default on public repos). It is informational: read-only token, no secrets, and it uploads a small `pr-quality` artifact with the PR number and head SHA. `.github/scripts/detect-pr-type` reads the README.md diff and only runs the checks when the PR adds a new link; removal-only and formatting-only changes skip them. The detect and quality jobs use the `golang:1.27.4` container.
- `pr-quality-report.yaml`: the trusted half, started by `workflow_run` when `PR Quality Checks` completes and always run from `main`. It finds the PR by the trusted head SHA (the artifact is only a hint), re-runs detect, quality and diff checks with the scripts on `main` (`.github/scripts/pr-quality-report` prepares the inputs), posts the sticky comment, syncs labels and creates the check run named `Post quality report` that auto-merge requires. Its run name `PR Quality Report for <sha>` is read by `auto-merge-readme`; keep both in sync. The `Post quality report` check is created as `in_progress` on the trusted head SHA before anything is evaluated, then the same check is completed with a PATCH, so an older result on the same SHA is never the latest. `auto-merge-readme` only counts the latest check run of each name and skips a PR while a `PR Quality Checks` or `PR Quality Report` run for its head is still outstanding. It only works once the file is on the default branch.
- `run-check.yaml`: scheduled stale repository audit via `go test -run ^TestStaleRepository$`. The job uses the `golang:1.27.4` container.
- `site-deploy.yaml`: builds the static site and deploys it, with the functions in `netlify/functions`, to Netlify using the Netlify CLI on `main` pushes and daily (`17 6 * * *`) to refresh repository metadata. Checkout uses `fetch-depth: 0` so `pkg/gitlog` sees the full `README.md` history. `main.go` fetches repository metadata with `metaWorkers` parallel workers and waits/retries on GitHub rate limits. The job runs directly on `ubuntu-latest` with Go and Node installed by setup actions, and after deploying it verifies that `/mcp` answers `initialize` and `tools/list`.
- Third-party actions are pinned to a full commit SHA. `.github/dependabot.yml` opens grouped weekly pull requests for `github-actions` and `gomod`.

## Documentation & Housekeeping

- Update this `AGENTS.md` whenever repository conventions change.
- Keep documentation in English; follow American English spelling for code and comments.
- Remove unused files/modules when confirmed obsolete.
- Align rendered documentation (`README.md`, `COVERAGE.md`, etc.) with any behavior changes made to `main.go` or helper packages.
