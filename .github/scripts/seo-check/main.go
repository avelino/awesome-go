// Command seo-check validates the SEO rules of the generated site.
//
// Usage: go run ./.github/scripts/seo-check out
package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
)

const (
	baseHost       = "awesome-go.com"
	baseURL        = "https://" + baseHost
	maxTitleRunes  = 60
	minDescRunes   = 110
	maxDescRunes   = 158
	homePage       = "index.html"
	notFoundPage   = "404.html"
	categoryKind   = "category"
	nonFileRoute   = "/mcp"
	ldJSONSelector = `script[type="application/ld+json"]`
)

var siteLink = regexp.MustCompile(`https://awesome-go\.com[^\s)\]<>"'` + "`" + `]*`)

type violation struct {
	page, rule, limit string
}

func (v violation) String() string {
	return fmt.Sprintf("%s: %s (limit: %s)", v.page, v.rule, v.limit)
}

type page struct {
	rel     string // slash separated path relative to the output directory
	doc     *goquery.Document
	kind    string // body data-page
	title   string
	desc    string
	noindex bool
}

type checker struct {
	dir   string
	pages []*page
	found []violation
}

func (c *checker) report(pageName, rule, limit string) {
	c.found = append(c.found, violation{pageName, rule, limit})
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: seo-check <output-dir>")
		os.Exit(2)
	}
	found, err := check(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "seo-check:", err)
		os.Exit(1)
	}
	for _, v := range found {
		fmt.Println(v)
	}
	if len(found) > 0 {
		fmt.Printf("seo-check: %d violation(s)\n", len(found))
		os.Exit(1)
	}
}

// check returns every SEO rule violation of the site generated in dir.
func check(dir string) ([]violation, error) {
	c := &checker{dir: dir}
	if err := c.load(); err != nil {
		return nil, fmt.Errorf("loading pages from %s: %w", dir, err)
	}
	for _, p := range c.pages {
		c.checkBasics(p)
		c.checkImages(p)
		c.checkCanonical(p)
		c.checkLengths(p)
	}
	c.checkUnique()
	c.checkHome()
	c.checkCategoryLinks()
	c.checkRequiredFiles()
	c.checkSitemap()
	c.checkLLMs()
	return c.found, nil
}

func (c *checker) load() error {
	return filepath.WalkDir(c.dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(file) != ".html" {
			return err
		}
		p, err := c.parse(file)
		if err != nil {
			return err
		}
		c.pages = append(c.pages, p)
		return nil
	})
}

func (c *checker) parse(file string) (*page, error) {
	rel, err := filepath.Rel(c.dir, file)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	doc, err := goquery.NewDocumentFromReader(f)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", file, err)
	}
	robots := doc.Find(`meta[name="robots"]`).AttrOr("content", "")
	return &page{
		rel:     filepath.ToSlash(rel),
		doc:     doc,
		kind:    doc.Find("body").AttrOr("data-page", ""),
		title:   strings.TrimSpace(doc.Find("head title").First().Text()),
		desc:    doc.Find(`meta[name="description"]`).AttrOr("content", ""),
		noindex: strings.Contains(strings.ToLower(robots), "noindex"),
	}, nil
}

func (c *checker) checkBasics(p *page) {
	if p.doc.Find("html").AttrOr("lang", "") != "en" {
		c.report(p.rel, "html lang", `lang="en"`)
	}
	if n := p.doc.Find("h1").Length(); n != 1 {
		c.report(p.rel, fmt.Sprintf("%d h1 elements", n), "exactly 1")
	}
	if p.title == "" {
		c.report(p.rel, "empty title", "non-empty")
	}
	if strings.TrimSpace(p.desc) == "" {
		c.report(p.rel, "empty meta description", "non-empty")
	}
	if strings.ContainsAny(p.desc, "\r\n") {
		c.report(p.rel, "newline in meta description", "single line")
	}
	p.doc.Find(ldJSONSelector).Each(func(_ int, s *goquery.Selection) {
		if !json.Valid([]byte(s.Text())) {
			c.report(p.rel, "invalid ld+json", "must parse as JSON")
		}
	})
	p.doc.Find("meta[name]").Each(func(_ int, s *goquery.Selection) {
		if strings.EqualFold(s.AttrOr("name", ""), "keywords") {
			c.report(p.rel, "meta keywords present", "none")
		}
	})
}

func (c *checker) checkImages(p *page) {
	for name, selector := range map[string]string{
		"og:image":      `meta[property="og:image"]`,
		"twitter:image": `meta[name="twitter:image"]`,
	} {
		tags := p.doc.Find(selector)
		if tags.Length() == 0 {
			c.report(p.rel, "missing "+name, "required")
		}
		tags.Each(func(_ int, s *goquery.Selection) {
			c.checkImageURL(p, name, s.AttrOr("content", ""))
		})
	}
}

func (c *checker) checkImageURL(p *page, name, raw string) {
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(raw, baseURL+"/") {
		c.report(p.rel, fmt.Sprintf("%s %q is not absolute", name, raw), baseURL+"/...")
		return
	}
	if !isFile(c.local(u.Path)) {
		c.report(p.rel, fmt.Sprintf("%s %q has no file", name, raw), "file must exist in output")
	}
}

// local maps a URL path to a file system path that stays inside dir.
func (c *checker) local(urlPath string) string {
	return filepath.Join(c.dir, filepath.FromSlash(path.Clean("/"+urlPath)))
}

func isFile(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

// pageURL is the public URL of a page; only index.html files have a clean one.
func pageURL(rel string) (string, bool) {
	if rel == homePage {
		return baseURL + "/", true
	}
	dir, ok := strings.CutSuffix(rel, "/"+homePage)
	if !ok {
		return "", false
	}
	return baseURL + "/" + dir + "/", true
}

func (c *checker) checkCanonical(p *page) {
	if p.rel == notFoundPage {
		return
	}
	links := p.doc.Find(`link[rel="canonical"]`)
	if n := links.Length(); n != 1 {
		c.report(p.rel, fmt.Sprintf("%d canonical links", n), "exactly 1")
		return
	}
	want, ok := pageURL(p.rel)
	if !ok {
		c.report(p.rel, "page has no directory URL", "<dir>/index.html")
		return
	}
	if got := links.AttrOr("href", ""); got != want {
		c.report(p.rel, fmt.Sprintf("canonical %q", got), want)
	}
}

func (c *checker) checkLengths(p *page) {
	titled := p.rel == homePage || p.kind == categoryKind || p.kind == "project"
	if n := utf8.RuneCountInString(p.title); titled && n > maxTitleRunes {
		c.report(p.rel, fmt.Sprintf("title has %d runes", n), fmt.Sprintf("<= %d", maxTitleRunes))
	}
	n := utf8.RuneCountInString(p.desc)
	if p.kind == categoryKind && (n < minDescRunes || n > maxDescRunes) {
		c.report(p.rel, fmt.Sprintf("category description has %d runes", n),
			fmt.Sprintf("%d..%d", minDescRunes, maxDescRunes))
	}
}

func (c *checker) checkUnique() {
	titles := map[string]string{}
	descs := map[string]string{}
	for _, p := range c.pages {
		c.unique(titles, p.title, p.rel, "duplicate title")
		if p.kind == categoryKind {
			c.unique(descs, p.desc, p.rel, "duplicate category description")
		}
	}
}

func (c *checker) unique(seen map[string]string, value, rel, rule string) {
	if value == "" {
		return
	}
	if first, ok := seen[value]; ok {
		c.report(rel, rule+" of "+first, "unique")
		return
	}
	seen[value] = rel
}

func (c *checker) find(rel string) *page {
	for _, p := range c.pages {
		if p.rel == rel {
			return p
		}
	}
	return nil
}

type faqEntry struct {
	question, answer string
}

func (c *checker) checkHome() {
	home := c.find(homePage)
	if home == nil {
		c.report(homePage, "missing home page", "required")
		return
	}
	structured := structuredFAQ(home.doc)
	visible, ok := visibleFAQ(home.doc)
	switch {
	case len(structured) == 0:
		c.report(home.rel, "no FAQPage questions in JSON-LD @graph", "required")
	case !ok:
		c.report(home.rel, "malformed #faq section", "each h3 followed by one p")
	case !slices.Equal(structured, visible):
		c.report(home.rel, "FAQPage differs from visible #faq", "verbatim match")
	}
}

func structuredFAQ(doc *goquery.Document) []faqEntry {
	var entries []faqEntry
	doc.Find(ldJSONSelector).Each(func(_ int, s *goquery.Selection) {
		var data struct {
			Graph []json.RawMessage `json:"@graph"`
		}
		// Invalid JSON is already reported by checkBasics.
		if json.Unmarshal([]byte(s.Text()), &data) != nil {
			return
		}
		for _, node := range data.Graph {
			entries = append(entries, faqNode(node)...)
		}
	})
	return entries
}

func faqNode(raw json.RawMessage) []faqEntry {
	var node struct {
		Type       any `json:"@type"`
		MainEntity []struct {
			Type           string `json:"@type"`
			Name           string `json:"name"`
			AcceptedAnswer struct {
				Text string `json:"text"`
			} `json:"acceptedAnswer"`
		} `json:"mainEntity"`
	}
	// Other node types may have a mainEntity of another shape.
	if json.Unmarshal(raw, &node) != nil || node.Type != "FAQPage" {
		return nil
	}
	var entries []faqEntry
	for _, q := range node.MainEntity {
		if q.Type == "Question" {
			entries = append(entries, faqEntry{
				strings.TrimSpace(q.Name), strings.TrimSpace(q.AcceptedAnswer.Text),
			})
		}
	}
	return entries
}

// visibleFAQ reads the question and answer pairs of the #faq section. It
// returns false when a question is not followed by exactly one paragraph.
func visibleFAQ(doc *goquery.Document) ([]faqEntry, bool) {
	var entries []faqEntry
	ok := true
	doc.Find("section#faq h3").Each(func(_ int, q *goquery.Selection) {
		a := q.Next()
		if !a.Is("p") || a.Next().Is("p") {
			ok = false
			return
		}
		entries = append(entries, faqEntry{
			strings.TrimSpace(q.Text()), strings.TrimSpace(a.Text()),
		})
	})
	return entries, ok
}

func (c *checker) checkCategoryLinks() {
	categories := map[string]bool{}
	for _, p := range c.pages {
		if p.kind == categoryKind {
			categories["/"+strings.TrimSuffix(p.rel, homePage)] = true
		}
	}
	for _, p := range c.pages {
		if p.kind != categoryKind {
			continue
		}
		own := "/" + strings.TrimSuffix(p.rel, homePage)
		links := p.doc.Find("main a[href]").FilterFunction(func(_ int, s *goquery.Selection) bool {
			href := s.AttrOr("href", "")
			return href != own && categories[href]
		})
		if links.Length() == 0 {
			c.report(p.rel, "no link to another category in main", `at least 1 href "/<slug>/"`)
		}
	}
}

func (c *checker) checkRequiredFiles() {
	for _, name := range []string{"sitemap.xml", notFoundPage, "favicon.ico", "llms.txt"} {
		if !isFile(c.local(name)) {
			c.report(name, "missing file", "required")
		}
	}
	if p := c.find(notFoundPage); p != nil && !p.noindex {
		c.report(p.rel, "404 page is indexable", "noindex")
	}
}

func (c *checker) checkSitemap() {
	data, err := os.ReadFile(c.local("sitemap.xml"))
	if err != nil {
		c.report("sitemap.xml", "unreadable: "+err.Error(), "required")
		return
	}
	var set struct {
		XMLName xml.Name `xml:"urlset"`
		URLs    []string `xml:"url>loc"`
	}
	if err := xml.Unmarshal(data, &set); err != nil {
		c.report("sitemap.xml", "invalid XML: "+err.Error(), "urlset document")
		return
	}
	indexable := map[string]string{}
	for _, p := range c.pages {
		if u, ok := pageURL(p.rel); ok && !p.noindex && p.rel != notFoundPage {
			indexable[u] = p.rel
		}
	}
	c.matchSitemap(set.URLs, indexable)
}

func (c *checker) matchSitemap(locs []string, indexable map[string]string) {
	listed := map[string]bool{}
	for _, loc := range locs {
		loc = strings.TrimSpace(loc)
		listed[loc] = true
		if _, ok := indexable[loc]; !ok {
			c.report("sitemap.xml", "entry "+loc+" is not an indexable page", "indexable pages only")
		}
	}
	for _, p := range c.pages {
		u, ok := pageURL(p.rel)
		if ok && indexable[u] != "" && !listed[u] {
			c.report(p.rel, "indexable page not in sitemap", "entry "+u)
		}
	}
}

func (c *checker) checkLLMs() {
	data, err := os.ReadFile(c.local("llms.txt"))
	if err != nil {
		c.report("llms.txt", "unreadable: "+err.Error(), "required")
		return
	}
	for _, link := range siteLink.FindAllString(string(data), -1) {
		link = strings.TrimRight(link, ".,;:!?")
		u, err := url.Parse(link)
		if err != nil {
			c.report("llms.txt", "invalid link "+link, "valid URL")
			continue
		}
		if u.Host != baseHost || u.Path == nonFileRoute {
			continue
		}
		target := c.local(u.Path)
		if info, err := os.Stat(target); err == nil && info.IsDir() {
			target = filepath.Join(target, homePage)
		}
		if !isFile(target) {
			c.report("llms.txt", "broken link "+link, "file in output or "+nonFileRoute)
		}
	}
}
