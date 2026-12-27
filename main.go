// Package main contains code for generate static site.
package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	cp "github.com/otiai10/copy"

	"github.com/PuerkitoBio/goquery"

	"github.com/avelino/awesome-go/pkg/catalog"
	"github.com/avelino/awesome-go/pkg/geo"
	"github.com/avelino/awesome-go/pkg/gitlog"
	"github.com/avelino/awesome-go/pkg/markdown"
	"github.com/avelino/awesome-go/pkg/seo"
)

// The catalog types live in pkg/catalog; the aliases keep the generator and
// its tests short.
type (
	Link     = catalog.Link
	Category = catalog.Category
	Project  = catalog.Project
	RepoMeta = catalog.RepoMeta
)

// Source files
const readmePath = "README.md"

// This files should be copied 'as is' to outDir directory
var staticFiles = []string{
	"tmpl/assets",
	"tmpl/robots.txt",
	"tmpl/assets/favicon/favicon.ico", // browsers ask for /favicon.ico
}

// Templates
//
//go:embed tmpl/*.tmpl.html
var tplFs embed.FS

// HTML pages are parsed with html/template so values taken from README.md are
// escaped for the context (text, attribute, URL, script) they are written to.
var tpl = template.Must(template.New("site").Funcs(templateFuncs).ParseFS(tplFs, "tmpl/*.tmpl.html"))

var templateFuncs = template.FuncMap{
	"lower":       strings.ToLower,
	"monogram":    monogram,
	"compact":     compact,
	"isoDate":     isoDate,
	"statusLabel": catalog.StatusLabel,

	"categoryTitle":       seo.CategoryTitle,
	"categoryDescription": seo.CategoryDescription,
	"categoryDefinition":  seo.CategoryDefinition,
	"isResource":          seo.IsResourceCategory,
	"countLabel":          seo.CountLabel,
}

// monogram is the upper-cased first letter of s, "?" when there is none.
func monogram(s string) string {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return string(unicode.ToUpper(r))
		}
	}
	return "?"
}

// compact formats counts like 1234 as "1.2k".
func compact(n int) string {
	switch {
	case n >= 1_000_000:
		return trimZero(float64(n)/1_000_000) + "m"
	case n >= 1000:
		return trimZero(float64(n)/1000) + "k"
	}
	return strconv.Itoa(n)
}

func trimZero(f float64) string {
	s := strconv.FormatFloat(f, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0")
}

func isoDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

// Page models handed to the templates.

// Stats are the numbers shown on the home page.
type Stats struct {
	Packages   int
	Categories int
	ListStars  string // compact star count of the list repository, empty when unknown
}

// IndexPage is the data of the home page.
type IndexPage struct {
	JSONLD        any
	Stats         Stats
	TopCategories []*Category
	Chips         []*Category
	Featured      []Link
	Recent        []*Project
	Sponsors      template.HTML
	Title         string
	Definition    string
	FAQ           []seo.QA
}

// CategoryPage is the data of a category page.
type CategoryPage struct {
	*Category
	ParentCat         *Category
	RelatedCategories []*Category
	JSONLD            any
}

// ProjectPage is the data of a project page.
type ProjectPage struct {
	*Project
	PageTitle       string
	MetaDescription string
	JSONLD          any
}

// NewPage is the data of the recently added page.
type NewPage struct {
	Items  []*Project
	JSONLD any
}

// NotFoundPage is the data of the 404 page.
type NotFoundPage struct {
	Popular []*Category
}

const (
	featuredCount = 48
	recentCount   = 30
	recentOnHome  = 8
)

// Titles of the pages that have a fixed one, which project pages must not reuse.
var staticTitles = []string{
	"New & trending Go packages - Awesome Go",
	"Agentic: connect coding assistants to Awesome Go - Awesome Go",
	"Compare Go packages - Awesome Go",
	"Page not found | Awesome Go",
}

// chipSlugs are the popular categories shown as chips on the home page.
var chipSlugs = []string{"orm", "logging", "command-line", "testing", "messaging", "artificial-intelligence"}

// Output files
const outDir = "out/" // NOTE: trailing slash is required

var outIndexFile = filepath.Join(outDir, "index.html")

func main() {
	if err := buildStaticSite(); err != nil {
		panic(err)
	}
}

func buildStaticSite() error {
	now := time.Now()

	if err := dropCreateDir(outDir); err != nil {
		return fmt.Errorf("drop-create out dir: %w", err)
	}

	doc, err := readmeDocument(readmePath)
	if err != nil {
		return fmt.Errorf("convert markdown to html: %w", err)
	}

	cat, err := catalog.Parse(doc)
	if err != nil {
		return fmt.Errorf("extract categories: %w", err)
	}
	fmt.Printf("Built %d categories, %d projects\n", len(cat.Categories), len(cat.Projects))

	listStars, err := fetchProjectMeta(cat.Projects)
	if err != nil {
		return fmt.Errorf("fetch project metadata: %w", err)
	}

	cat.Enrich(now)
	gitlog.Apply(cat, gitlog.Load(context.Background(), ".", readmePath))
	recent := gitlog.Recent(cat.Projects, recentCount)

	steps := []struct {
		name string
		run  func() error
	}{
		{"index", func() error { return renderIndexPage(doc, cat, recent, listStars) }},
		{"categories", func() error { return renderCategories(cat) }},
		{"projects", func() error { return renderProjects(cat) }},
		{"new page", func() error { return renderNewPage(recent) }},
		{"compare page", renderComparePage},
		{"ai page", renderAIPage},
		{"404 page", func() error { return renderNotFoundPage(cat) }},
		{"sitemap", func() error { return writeOut("sitemap.xml", sitemapWriter(cat, now)) }},
		{"redirects", func() error { return writeOut("_redirects", redirectsWriter(cat)) }},
		{"llms.txt", func() error {
			return writeOut("llms.txt", func(w io.Writer) error { return geo.WriteLLMs(w, cat, now) })
		}},
		{"llms-full.txt", func() error {
			return writeOut("llms-full.txt", func(w io.Writer) error { return geo.WriteLLMsFull(w, cat) })
		}},
		{"packages.json", func() error {
			return writeOut("api/packages.json", func(w io.Writer) error { return geo.WritePackagesJSON(w, cat) })
		}},
		{"categories.json", func() error {
			return writeOut("api/categories.json", func(w io.Writer) error { return geo.WriteCategoriesJSON(w, cat) })
		}},
		{"feed", func() error {
			return writeOut("new/feed.xml", func(w io.Writer) error { return geo.WriteFeed(w, recent, now) })
		}},
	}
	for _, step := range steps {
		if err := step.run(); err != nil {
			return fmt.Errorf("render %s: %w", step.name, err)
		}
	}

	for _, srcFilename := range staticFiles {
		dstFilename := filepath.Join(outDir, filepath.Base(srcFilename))
		fmt.Printf("Copy static file: %s -> %s\n", srcFilename, dstFilename)
		if err := cp.Copy(srcFilename, dstFilename); err != nil {
			return fmt.Errorf("copy static file `%s` to `%s`: %w", srcFilename, dstFilename, err)
		}
	}

	return nil
}

// readmeDocument renders the README to sanitized HTML and parses it.
func readmeDocument(path string) (*goquery.Document, error) {
	input, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	// body is already sanitized and typed as template.HTML by pkg/markdown.
	body, err := markdown.ToHTML(input)
	if err != nil {
		return nil, err
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if err != nil {
		return nil, fmt.Errorf("create goquery instance: %w", err)
	}

	return doc, nil
}

// dropCreateDir drop and create output directory
func dropCreateDir(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove dir: %w", err)
	}

	if err := mkdirAll(dir); err != nil {
		return fmt.Errorf("create dir: %w", err)
	}

	return nil
}

func mkdirAll(path string) error {
	_, err := os.Stat(path)
	// directory is exists
	if err == nil {
		return nil
	}

	// unexpected error
	if !os.IsNotExist(err) {
		return fmt.Errorf("unexpected result of dir stat: %w", err)
	}

	// directory is not exists
	if err := os.MkdirAll(path, 0755); err != nil {
		return fmt.Errorf("midirAll: %w", err)
	}

	return nil
}

// writeFile creates path (and its directory), runs write and closes the file.
func writeFile(path string, write func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create dir for `%s`: %w", path, err)
	}

	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create file `%s`: %w", path, err)
	}

	writeErr := write(f)
	closeErr := f.Close()
	if writeErr != nil {
		return fmt.Errorf("write `%s`: %w", path, writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close `%s`: %w", path, closeErr)
	}

	return nil
}

// writeOut writes a file below outDir.
func writeOut(rel string, write func(io.Writer) error) error {
	path := filepath.Join(outDir, filepath.FromSlash(rel))
	fmt.Printf("Write file: %s\n", path)
	return writeFile(path, write)
}

func execTemplate(w io.Writer, name string, data any) error {
	return tpl.ExecuteTemplate(w, name, data)
}

// renderIndexPage writes the home page.
func renderIndexPage(doc *goquery.Document, cat *catalog.Catalog, recent []*Project, listStars int) error {
	return writeFile(outIndexFile, func(w io.Writer) error {
		return renderIndex(w, buildIndexPage(doc, cat, recent, listStars))
	})
}

func renderIndex(w io.Writer, page IndexPage) error {
	return execTemplate(w, "index.tmpl.html", page)
}

func buildIndexPage(doc *goquery.Document, cat *catalog.Catalog, recent []*Project, listStars int) IndexPage {
	top := cat.TopLevel()

	faq := seo.FAQ(len(cat.Projects), len(cat.Categories))

	page := IndexPage{
		JSONLD:     seo.HomeJSONLD(top, faq),
		Title:      homeTitle(len(cat.Projects)),
		Definition: cat.Definition(),
		FAQ:        faq,
		Stats: Stats{
			Packages:   len(cat.Projects),
			Categories: len(cat.Categories),
		},
		TopCategories: top,
		Featured:      featured(cat.Projects, featuredCount),
		Sponsors:      sponsorsHTML(doc),
	}
	if listStars > 0 {
		page.Stats.ListStars = compact(listStars)
	}
	page.Chips = popularCategories(cat)
	page.Recent = recent[:min(recentOnHome, len(recent))]

	return page
}

// popularCategories returns the categories of chipSlugs that exist.
func popularCategories(cat *catalog.Catalog) []*Category {
	var popular []*Category
	for _, slug := range chipSlugs {
		if c := cat.BySlug[slug]; c != nil {
			popular = append(popular, c)
		}
	}
	return popular
}

// featured returns the n most starred projects as list entries. Projects
// without metadata keep their README order.
func featured(projects []*Project, n int) []Link {
	sorted := append([]*Project(nil), projects...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Stars() > sorted[j].Stars() })

	links := make([]Link, 0, n)
	for _, p := range sorted[:min(n, len(sorted))] {
		links = append(links, p.Link())
	}

	return links
}

// sponsorsHTML returns the README preamble (badges, sponsors, contributing
// notes) that sits before the table of contents. The HTML is already
// sanitized by pkg/markdown.
func sponsorsHTML(doc *goquery.Document) template.HTML {
	var buf bytes.Buffer

	doc.Find("body").Children().EachWithBreak(func(_ int, s *goquery.Selection) bool {
		if s.Is("#contents") {
			return false
		}
		// The title and the right-aligned logo are replaced by the site header.
		if s.Is("h1") || s.Find(`img[alt="awesome-go"]`).Length() > 0 {
			return true
		}
		if html, err := goquery.OuterHtml(s); err == nil {
			buf.WriteString(html)
			buf.WriteByte('\n')
		}
		return true
	})

	return template.HTML(buf.String())
}

func renderCategories(cat *catalog.Catalog) error {
	for _, category := range cat.Categories {
		page := CategoryPage{
			Category:          category,
			ParentCat:         cat.BySlug[category.Parent],
			RelatedCategories: cat.RelatedCategories(category),
		}
		page.JSONLD = seo.CategoryJSONLD(category, page.ParentCat)

		path := filepath.Join(outDir, category.Slug, "index.html")
		fmt.Printf("Write category Index file: %s\n", path)
		err := writeFile(path, func(w io.Writer) error {
			return execTemplate(w, "category-index.tmpl.html", page)
		})
		if err != nil {
			return fmt.Errorf("category `%s`: %w", category.Slug, err)
		}
	}

	return nil
}

// renderCategory renders a standalone category page without a parent.
func renderCategory(category Category) (string, error) {
	page := CategoryPage{Category: &category, JSONLD: seo.CategoryJSONLD(&category, nil)}

	var buf bytes.Buffer
	if err := execTemplate(&buf, "category-index.tmpl.html", page); err != nil {
		return "", err
	}

	return buf.String(), nil
}

// extractCategory reads one heading of the README, see catalog.ExtractCategory.
func extractCategory(doc *goquery.Document, selector string) (*Category, error) {
	return catalog.ExtractCategory(doc, selector)
}

// parseRepoURL extracts host, owner and repo from a GitHub or GitLab URL.
func parseRepoURL(rawURL string) (host, owner, repo string, ok bool) {
	return catalog.ParseRepoURL(rawURL)
}

// renderProject renders the project page to w.
func renderProject(w io.Writer, p *Project) error {
	return renderProjectTitled(w, p, seo.PackageTitles([]*Project{p}, nil)[p.Slug])
}

func renderProjectTitled(w io.Writer, p *Project, title string) error {
	return execTemplate(w, "project.tmpl.html", ProjectPage{
		Project:         p,
		PageTitle:       title,
		MetaDescription: seo.PackageDescription(p),
		JSONLD:          seo.ProjectJSONLD(p),
	})
}

// reservedTitles are the titles of every page that is not a project page.
func reservedTitles(cat *catalog.Catalog) []string {
	titles := append([]string{homeTitle(len(cat.Projects))}, staticTitles...)
	for _, c := range cat.Categories {
		titles = append(titles, seo.CategoryTitle(c))
	}
	return titles
}

func homeTitle(packages int) string {
	return fmt.Sprintf("Awesome Go: %d Curated Go Libraries and Frameworks", packages)
}

func renderProjects(cat *catalog.Catalog) error {
	titles := seo.PackageTitles(cat.Projects, reservedTitles(cat))
	for _, p := range cat.Projects {
		path := filepath.Join(outDir, p.CategorySlug, p.Slug, "index.html")
		err := writeFile(path, func(w io.Writer) error { return renderProjectTitled(w, p, titles[p.Slug]) })
		if err != nil {
			return fmt.Errorf("project %s: %w", p.Slug, err)
		}
	}

	fmt.Printf("Rendered %d project pages\n", len(cat.Projects))
	return nil
}

func renderNewPage(recent []*Project) error {
	return writeOut("new/index.html", func(w io.Writer) error {
		return execTemplate(w, "new.tmpl.html", NewPage{Items: recent, JSONLD: seo.NewPageJSONLD(recent)})
	})
}

func renderAIPage() error {
	return writeOut("ai/index.html", func(w io.Writer) error {
		return execTemplate(w, "ai.tmpl.html", struct{ JSONLD any }{seo.AIPageJSONLD()})
	})
}

func renderNotFoundPage(cat *catalog.Catalog) error {
	return writeOut("404.html", func(w io.Writer) error {
		return execTemplate(w, "404.tmpl.html", NotFoundPage{Popular: popularCategories(cat)})
	})
}

func renderComparePage() error {
	return writeOut("compare/index.html", func(w io.Writer) error {
		return execTemplate(w, "compare.tmpl.html", nil)
	})
}

// writeSitemap writes the sitemap with one entry per canonical URL.
func writeSitemap(w io.Writer, cat *catalog.Catalog, now time.Time) error {
	return seo.WriteSitemap(w, seo.SitemapURLs(cat, now))
}

func sitemapWriter(cat *catalog.Catalog, now time.Time) func(io.Writer) error {
	return func(w io.Writer) error { return writeSitemap(w, cat, now) }
}

// redirectsWriter writes the Netlify rules. Rejected entries are logged, the
// valid ones are still written.
func redirectsWriter(cat *catalog.Catalog) func(io.Writer) error {
	return func(w io.Writer) error {
		err := seo.WriteRedirects(w, cat.Redirects)
		if err != nil {
			log.Printf("warning: redirects: %v", err)
		}
		return nil
	}
}

// Tuning for the metadata fetch. metaWorkers is a var so the benchmark can compare
// sequential and parallel runs; keep it low to stay clear of secondary rate limits.
var (
	metaWorkers      = 8
	metaMaxRetries   = 2
	maxRateLimitWait = 60 * time.Second

	githubAPIBase = "https://api.github.com"
	gitlabAPIBase = "https://gitlab.com/api/v4"

	// githubExhausted is set when the GitHub quota is used up and the reset is too
	// far away to wait for, so the remaining GitHub fetches are skipped.
	githubExhausted atomic.Bool
)

// fetchProjectMeta fetches metadata from GitHub/GitLab APIs with file-per-repo
// caching, using a small pool of workers. It also returns the star count of the
// list repository (0 when unknown or when fetching is disabled).
func fetchProjectMeta(projects []*Project) (listStars int, err error) {
	if os.Getenv("AWESOME_SKIP_FETCH") != "" {
		log.Println("AWESOME_SKIP_FETCH set, skipping metadata fetch")
		return 0, nil
	}

	token := os.Getenv("GITHUB_TOKEN")
	client := &http.Client{Timeout: 10 * time.Second}
	githubExhausted.Store(false)

	var fetched, failed atomic.Int64

	self := &Project{Host: "github", Owner: "avelino", Repo: "awesome-go"}
	if ok, fromNetwork := loadMeta(client, token, self); ok {
		if fromNetwork {
			fetched.Add(1)
		}
		if self.Meta != nil {
			listStars = self.Meta.Stars
		}
	}

	// Projects that share a cache file are fetched once.
	var keys []string
	groups := make(map[string][]*Project)
	for _, p := range projects {
		k := cacheFilePath(p)
		if _, seen := groups[k]; !seen {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], p)
	}

	jobs := make(chan []*Project)
	var wg sync.WaitGroup
	for i := 0; i < max(metaWorkers, 1); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for group := range jobs {
				ok, fromNetwork := loadMeta(client, token, group[0])
				if fromNetwork {
					fetched.Add(1)
				}
				if !ok {
					failed.Add(int64(len(group)))
					continue
				}
				for _, p := range group[1:] {
					p.Meta = group[0].Meta
				}
			}
		}()
	}
	for _, k := range keys {
		jobs <- groups[k]
	}
	close(jobs)
	wg.Wait()

	n := int(fetched.Load())
	fmt.Printf("Fetched metadata for %d projects (%d from cache)\n", n, len(projects)-n)
	if f := failed.Load(); f > 0 {
		fmt.Printf("Metadata unavailable for %d projects\n", f)
	}
	return listStars, nil
}

// loadMeta fills p.Meta from the cache or the API. It reports whether p.Meta is
// set and whether it came from the network.
func loadMeta(client *http.Client, token string, p *Project) (ok, fromNetwork bool) {
	cached, err := readCachedMeta(p)
	if err == nil && cached != nil {
		p.Meta = cached
		return true, false
	}

	var meta *RepoMeta
	switch p.Host {
	case "github":
		meta = fetchGitHubMeta(client, p.Owner, p.Repo, token)
	case "gitlab":
		meta = fetchGitLabMeta(client, p.URL)
	}
	if meta == nil {
		return false, false
	}

	meta.FetchedAt = time.Now().Format("2006-01-02")
	p.Meta = meta
	if err := writeCachedMeta(p, meta); err != nil {
		log.Printf("warning: cache write failed for %s/%s: %v", p.Owner, p.Repo, err)
	}
	return true, true
}

// rateLimitWait reports whether resp is a rate limit answer and how long to wait.
func rateLimitWait(resp *http.Response, attempt int) (wait time.Duration, limited bool) {
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
	case http.StatusForbidden:
		if resp.Header.Get("Retry-After") == "" && resp.Header.Get("X-RateLimit-Remaining") != "0" {
			return 0, false
		}
	default:
		return 0, false
	}

	if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s >= 0 {
		return time.Duration(s) * time.Second, true
	}
	if s, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		return max(time.Until(time.Unix(s, 0)), 0), true
	}
	return time.Second << attempt, true
}

// doMetaRequest sends a GET and retries a few times when the API asks to slow down.
// When the wait is longer than maxRateLimitWait it gives up and flags the quota
// as exhausted for GitHub, so the build never hangs on an hourly limit.
func doMetaRequest(client *http.Client, req *http.Request) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		wait, limited := rateLimitWait(resp, attempt)
		if !limited {
			return resp, nil
		}
		resp.Body.Close()

		if wait > maxRateLimitWait {
			if strings.HasPrefix(req.URL.String(), githubAPIBase) {
				githubExhausted.Store(true)
			}
			log.Printf("rate limited by %s, reset in %s, skipping", req.URL.Host, wait.Round(time.Second))
			return nil, fmt.Errorf("rate limited by %s", req.URL.Host)
		}
		if attempt >= metaMaxRetries {
			return nil, fmt.Errorf("rate limited by %s after %d retries", req.URL.Host, attempt)
		}
		log.Printf("rate limited by %s, waiting %s", req.URL.Host, wait.Round(time.Millisecond))
		time.Sleep(wait)
	}
}

func cacheFilePath(p *Project) string {
	return filepath.Join(".cache", "repos", p.Host, filepath.FromSlash(p.Owner), p.Repo+".json")
}

func readCachedMeta(p *Project) (*RepoMeta, error) {
	data, err := os.ReadFile(cacheFilePath(p))
	if err != nil {
		return nil, err
	}

	var meta RepoMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}

	fetchedAt, err := time.Parse("2006-01-02", meta.FetchedAt)
	if err != nil {
		return nil, err
	}
	if time.Since(fetchedAt) > 7*24*time.Hour {
		return nil, fmt.Errorf("cache stale")
	}

	return &meta, nil
}

func writeCachedMeta(p *Project, meta *RepoMeta) error {
	path := cacheFilePath(p)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0644)
}

func fetchGitHubMeta(client *http.Client, owner, repo, token string) *RepoMeta {
	if githubExhausted.Load() {
		return nil
	}

	apiURL := fmt.Sprintf("%s/repos/%s/%s", githubAPIBase, owner, repo)
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return nil
	}

	req.Header.Set("Accept", "application/vnd.github.v3+json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := doMetaRequest(client, req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	var ghRepo struct {
		StargazersCount int `json:"stargazers_count"`
		ForksCount      int `json:"forks_count"`
		License         *struct {
			SpdxID string `json:"spdx_id"`
		} `json:"license"`
		Language        string   `json:"language"`
		Topics          []string `json:"topics"`
		PushedAt        string   `json:"pushed_at"`
		OpenIssuesCount int      `json:"open_issues_count"`
		Archived        bool     `json:"archived"`
	}

	if err := json.Unmarshal(body, &ghRepo); err != nil {
		return nil
	}

	license := ""
	if ghRepo.License != nil {
		license = ghRepo.License.SpdxID
	}

	lastPush := ""
	if ghRepo.PushedAt != "" {
		if t, err := time.Parse(time.RFC3339, ghRepo.PushedAt); err == nil {
			lastPush = t.Format("2006-01-02")
		}
	}

	return &RepoMeta{
		Stars:      ghRepo.StargazersCount,
		Forks:      ghRepo.ForksCount,
		License:    license,
		Language:   ghRepo.Language,
		Topics:     ghRepo.Topics,
		LastPush:   lastPush,
		OpenIssues: ghRepo.OpenIssuesCount,
		Archived:   ghRepo.Archived,
	}
}

func fetchGitLabMeta(client *http.Client, projectURL string) *RepoMeta {
	u, err := url.Parse(projectURL)
	if err != nil {
		return nil
	}

	path := strings.Trim(u.Path, "/")
	// Remove tree/branch paths (e.g., /-/tree/main/...)
	if idx := strings.Index(path, "/-/"); idx != -1 {
		path = path[:idx]
	}

	apiURL := fmt.Sprintf("%s/projects/%s", gitlabAPIBase, url.PathEscape(path))
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return nil
	}
	resp, err := doMetaRequest(client, req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	var glProject struct {
		StarCount  int `json:"star_count"`
		ForksCount int `json:"forks_count"`
		License    *struct {
			Key string `json:"key"`
		} `json:"license"`
		Topics          []string `json:"topics"`
		LastActivityAt  string   `json:"last_activity_at"`
		OpenIssuesCount int      `json:"open_issues_count"`
		Archived        bool     `json:"archived"`
	}

	if err := json.Unmarshal(body, &glProject); err != nil {
		return nil
	}

	license := ""
	if glProject.License != nil {
		license = glProject.License.Key
	}

	lastPush := ""
	if glProject.LastActivityAt != "" {
		if t, err := time.Parse(time.RFC3339, glProject.LastActivityAt); err == nil {
			lastPush = t.Format("2006-01-02")
		}
	}

	return &RepoMeta{
		Stars:      glProject.StarCount,
		Forks:      glProject.ForksCount,
		License:    license,
		Language:   "Go",
		Topics:     glProject.Topics,
		LastPush:   lastPush,
		OpenIssues: glProject.OpenIssuesCount,
		Archived:   glProject.Archived,
	}
}
