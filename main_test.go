package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/avelino/awesome-go/pkg/catalog"
	"github.com/avelino/awesome-go/pkg/geo"
	"github.com/avelino/awesome-go/pkg/markdown"
)

var (
	reContainsLink        = regexp.MustCompile(`\* \[.*\]\(.*\)`)
	reOnlyLink            = regexp.MustCompile(`\* \[.*\]\([^()]*\)$`)
	reLinkWithDescription = regexp.MustCompile(`\* \[.*\]\(.*\) - \S.*[\.\!]`)
)

func requireNoErr(t *testing.T, err error, msg string) {
	// FIXME: replace to github.com/stretchr/testify
	t.Helper()

	if msg == "" {
		msg = "unknown error"
	}

	if err != nil {
		t.Fatalf("Received unexpected error [%s]: %+v", msg, err)
	}
}

func goqueryFromReadme(t *testing.T) *goquery.Document {
	t.Helper()

	input, err := os.ReadFile(readmePath)
	requireNoErr(t, err, "readme file should be exists")

	html, err := markdown.ToHTML(input)
	requireNoErr(t, err, "markdown should be rendered to html")

	buf := strings.NewReader(string(html))
	doc, err := goquery.NewDocumentFromReader(buf)
	requireNoErr(t, err, "html must be valid for goquery")

	return doc
}

func TestAlpha(t *testing.T) {
	doc := goqueryFromReadme(t)
	doc.Find("body > ul").Each(func(i int, s *goquery.Selection) {
		if i != 0 {
			// skip content menu
			// TODO: the sub items (with 3 hash marks `###`) are staying in
			// the main list, not respecting the hierarchy and making it
			// impossible to test the alphabetical order
			testList(t, s)
		}
	})
}

func TestDuplicatedLinks(t *testing.T) {
	doc := goqueryFromReadme(t)
	links := make(map[string]bool, 0)
	doc.Find("body li > a:first-child").Each(func(_ int, s *goquery.Selection) {
		t.Run(s.Text(), func(t *testing.T) {
			href, ok := s.Attr("href")
			if !ok {
				t.Error("expected to have href")
			}
			if links[href] {
				t.Fatalf("duplicated link '%s'", href)
			}
			links[href] = true
		})
	})
}

// Test if an entry has description, it must be separated from link with ` - `
func TestSeparator(t *testing.T) {
	var matched, containsLink, noDescription bool
	input, err := os.ReadFile(readmePath)
	requireNoErr(t, err, "readme should be exists")

	lines := strings.Split(string(input), "\n")
	for _, line := range lines {
		line = strings.Trim(line, " ")
		containsLink = reContainsLink.MatchString(line)
		if containsLink {
			noDescription = reOnlyLink.MatchString(line)
			if noDescription {
				continue
			}
			matched = reLinkWithDescription.MatchString(line)
			if !matched {
				t.Errorf("expected entry to be in form of `* [link] - description.`, got '%s'", line)
			}
		}
	}
}

func TestRenderIndex(t *testing.T) {
	doc := goqueryFromReadme(t)
	cat, err := catalog.Parse(doc)
	requireNoErr(t, err, "catalog should be parsed")

	var buf bytes.Buffer
	requireNoErr(t, renderIndex(&buf, buildIndexPage(doc, cat, nil, 1500)), "html should be rendered")

	page := docFromString(t, buf.String())
	if n := page.Find("h1").Length(); n != 1 {
		t.Errorf("expected one h1, got %d", n)
	}
	if page.Find("#package-grid li.card").Length() == 0 {
		t.Error("home page has no package cards")
	}
	if page.Find(`script[src="/assets/app.js"][defer]`).Length() != 1 {
		t.Error("home page must load /assets/app.js once, deferred")
	}
	if strings.Contains(buf.String(), "fonts.googleapis.com") {
		t.Error("home page must not load Google Fonts")
	}
	if !strings.Contains(page.Find("body").Text(), "1.5k") {
		t.Error("list stars are missing from the stats")
	}
}

func testList(t *testing.T, list *goquery.Selection) {
	list.Find("ul").Each(func(_ int, items *goquery.Selection) {
		testList(t, items)
		items.RemoveFiltered("ul")
	})
	t.Run(list.Prev().Text(), func(t *testing.T) {
		checkAlphabeticOrder(t, list)
	})
}

func checkAlphabeticOrder(t *testing.T, s *goquery.Selection) {
	items := s.Find("li > a:first-child").Map(func(_ int, li *goquery.Selection) string {
		return strings.ToLower(li.Text())
	})
	sorted := make([]string, len(items))
	copy(sorted, items)
	sort.Strings(sorted)
	for k, item := range items {
		if item != sorted[k] {
			t.Errorf("expected '%s' but actual is '%s'", sorted[k], item)
		}
	}
	if t.Failed() {
		t.Logf("expected order is:\n%s", strings.Join(sorted, "\n"))
	}
}

const (
	hostileTitle       = `Evil <script>alert(1)</script> "quoted" & co`
	hostileDescription = `Evil <script>alert(2)</script> "quoted" & 'single' <b>bold</b> - does things.`
	hostileURL         = `javascript:alert(document.cookie)`
)

func hostileCategory() Category {
	return Category{
		Title:       hostileTitle,
		Slug:        "evil-category",
		Description: hostileDescription,
		Links: []Link{
			{Title: hostileTitle, URL: hostileURL, Description: hostileDescription},
			{Title: "ok", URL: "https://example.com/x", Description: "ok - fine.", ProjectSlug: "ok-x-github", ProjectCategorySlug: "evil-category"},
		},
	}
}

func hostileProject() *Project {
	return &Project{
		Title:         hostileTitle,
		URL:           hostileURL,
		Description:   hostileDescription,
		Slug:          "evil-project",
		Host:          "github",
		Owner:         "evil",
		Repo:          "project",
		CategoryTitle: hostileTitle,
		CategorySlug:  "evil-category",
		Related: []Link{
			{Title: hostileTitle, URL: hostileURL, Description: hostileDescription},
		},
	}
}

func renderedProject(t *testing.T, p *Project) string {
	t.Helper()

	var buf bytes.Buffer
	requireNoErr(t, renderProject(&buf, p), "project should be rendered")

	return buf.String()
}

func renderedCategory(t *testing.T, c Category) string {
	t.Helper()

	html, err := renderCategory(c)
	requireNoErr(t, err, "category should be rendered")

	return html
}

func docFromString(t *testing.T, html string) *goquery.Document {
	t.Helper()

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	requireNoErr(t, err, "html must be valid for goquery")

	return doc
}

// assertNoLiveMarkup fails if hostile README values became executable markup.
func assertNoLiveMarkup(t *testing.T, html string) {
	t.Helper()

	doc := docFromString(t, html)

	if strings.Contains(html, "<script>alert") {
		t.Errorf("rendered page contains a raw injected <script> tag")
	}

	// Only the JSON-LD block, the gtag loader, the gtag inline snippet and the
	// deferred site script are expected.
	if n := doc.Find("script").Length(); n != 4 {
		t.Errorf("expected exactly 4 script elements, got %d", n)
	}
	if doc.Find(`script[src="/assets/app.js"][defer]`).Length() != 1 {
		t.Errorf("expected one deferred /assets/app.js script")
	}
	doc.Find("script").Each(func(_ int, s *goquery.Selection) {
		if typ, _ := s.Attr("type"); typ == "application/ld+json" {
			// Inert data, but it must not be able to close the script element.
			if strings.Contains(s.Text(), "<") {
				t.Errorf("raw < inside JSON-LD block: %q", s.Text())
			}
			return
		}
		if src, _ := s.Attr("src"); src != "" && src != "/assets/app.js" && !strings.HasPrefix(src, "https://www.googletagmanager.com/") {
			t.Errorf("unexpected script source %q", src)
		}
		if strings.Contains(s.Text(), "alert(") {
			t.Errorf("injected code reached a script element: %q", s.Text())
		}
	})

	doc.Find("[href]").Each(func(_ int, s *goquery.Selection) {
		href, _ := s.Attr("href")
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(href)), "javascript:") {
			t.Errorf("live javascript: URL in href %q", href)
		}
	})

	if doc.Find("b").Length() != 0 {
		t.Errorf("injected <b> element was not escaped")
	}
}

func TestProjectPageEscapesReadmeValues(t *testing.T) {
	assertNoLiveMarkup(t, renderedProject(t, hostileProject()))
}

func TestCategoryPageEscapesReadmeValues(t *testing.T) {
	assertNoLiveMarkup(t, renderedCategory(t, hostileCategory()))
}

func TestCategoryReferralLinkPreservesDestination(t *testing.T) {
	const referral = "utm_campaign=awesomego&utm_medium=referral&utm_source=awesomego"
	for _, tc := range []struct{ url, want string }{
		{"https://example.com/", "https://example.com/?" + referral},
		{"https://example.com/playlist?list=abc", "https://example.com/playlist?list=abc&" + referral},
		{"https://example.com/guide#modules", "https://example.com/guide?" + referral + "#modules"},
		{"https://example.com/items?id=1&id=2#details", "https://example.com/items?id=1&id=2&" + referral + "#details"},
	} {
		t.Run(tc.url, func(t *testing.T) {
			category := Category{Links: []Link{{Description: "Example", URL: tc.url}}}
			doc := docFromString(t, renderedCategory(t, category))
			got, _ := doc.Find(".category-list a").Attr("href")
			if got != tc.want {
				t.Errorf("category link = %q, want %q", got, tc.want)
			}
		})
	}
}

func ldJSON(t *testing.T, html string) map[string]any {
	t.Helper()

	sel := docFromString(t, html).Find(`script[type="application/ld+json"]`)
	if sel.Length() != 1 {
		t.Fatalf("expected one JSON-LD block, got %d", sel.Length())
	}

	var data map[string]any
	if err := json.Unmarshal([]byte(sel.Text()), &data); err != nil {
		t.Fatalf("JSON-LD is not valid JSON: %v\n%s", err, sel.Text())
	}

	return data
}

// ldNode returns the JSON-LD node of the given @type, looking at the root and
// at its @graph.
func ldNode(t *testing.T, data map[string]any, typ string) map[string]any {
	t.Helper()

	if data["@type"] == typ {
		return data
	}
	graph, _ := data["@graph"].([]any)
	for _, n := range graph {
		if m, _ := n.(map[string]any); m["@type"] == typ {
			return m
		}
	}

	t.Fatalf("no JSON-LD node of type %s in %v", typ, data)
	return nil
}

func breadcrumbNames(t *testing.T, items []any) []string {
	t.Helper()

	var names []string
	for _, it := range items {
		m, _ := it.(map[string]any)
		name, _ := m["name"].(string)
		names = append(names, name)
	}

	return names
}

func assertEqual(t *testing.T, what, got, want string) {
	t.Helper()

	if got != want {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestProjectJSONLDRoundTrips(t *testing.T) {
	p := hostileProject()
	p.URL = `https://example.com/a?x=1&y="2"`
	data := ldJSON(t, renderedProject(t, p))
	code := ldNode(t, data, "SoftwareSourceCode")

	assertEqual(t, "name", code["name"].(string), hostileTitle)
	assertEqual(t, "description", code["description"].(string), hostileDescription)
	assertEqual(t, "codeRepository", code["codeRepository"].(string), p.URL)
	assertEqual(t, "programmingLanguage", code["programmingLanguage"].(string), "Go")

	crumb := ldNode(t, data, "BreadcrumbList")
	items, _ := crumb["itemListElement"].([]any)
	names := breadcrumbNames(t, items)
	if len(names) != 3 {
		t.Fatalf("expected 3 breadcrumb items, got %v", names)
	}
	assertEqual(t, "breadcrumb category", names[1], hostileTitle)
	assertEqual(t, "breadcrumb project", names[2], hostileTitle)
}

func TestProjectJSONLDWithMetaIsValid(t *testing.T) {
	p := hostileProject()
	p.Meta = &RepoMeta{Stars: 42, License: "MIT", LastPush: "2026-01-02"}
	html := renderedProject(t, p)
	data := ldJSON(t, html)
	code := ldNode(t, data, "SoftwareSourceCode")

	counter, _ := code["interactionStatistic"].(map[string]any)
	if counter["@type"] != "InteractionCounter" || counter["userInteractionCount"] != float64(42) {
		t.Errorf("interactionStatistic: got %v, want an InteractionCounter with 42", counter)
	}
	assertEqual(t, "license", code["license"].(string), "MIT")
	assertEqual(t, "dateModified", code["dateModified"].(string), "2026-01-02")

	if strings.Contains(html, "aggregateRating") {
		t.Error("project page must not carry an AggregateRating")
	}
}

func TestCategoryJSONLDRoundTrips(t *testing.T) {
	data := ldJSON(t, renderedCategory(t, hostileCategory()))
	if data["@type"] != "CollectionPage" {
		t.Fatalf("@type = %v, want CollectionPage", data["@type"])
	}

	assertEqual(t, "name", data["name"].(string), hostileTitle+" - Awesome Go")
	assertEqual(t, "description", data["description"].(string), hostileDescription)

	crumb, _ := data["breadcrumb"].(map[string]any)
	names := breadcrumbNames(t, crumb["itemListElement"].([]any))
	if len(names) != 2 {
		t.Fatalf("expected 2 breadcrumb items, got %v", names)
	}
	assertEqual(t, "breadcrumb category", names[1], hostileTitle)

	list, _ := data["mainEntity"].(map[string]any)
	if list["@type"] != "ItemList" {
		t.Errorf("mainEntity = %v, want an ItemList", list)
	}
}

func TestHomeJSONLD(t *testing.T) {
	doc := goqueryFromReadme(t)
	cat, err := catalog.Parse(doc)
	requireNoErr(t, err, "catalog should be parsed")

	var buf bytes.Buffer
	requireNoErr(t, renderIndex(&buf, buildIndexPage(doc, cat, nil, 0)), "home should be rendered")
	data := ldJSON(t, buf.String())

	site := ldNode(t, data, "WebSite")
	action, _ := site["potentialAction"].(map[string]any)
	assertEqual(t, "search target", action["target"].(string), "https://awesome-go.com/?q={search_term_string}")

	list := ldNode(t, data, "ItemList")
	if items, _ := list["itemListElement"].([]any); len(items) != len(cat.TopLevel()) {
		t.Errorf("ItemList has %d items, want %d", len(items), len(cat.TopLevel()))
	}
}

// fixtureCatalog parses a small README with an h2 parent, its own links, an
// h3 and an h4 child, and a project listed under two old pages.
func fixtureCatalog(t *testing.T) *catalog.Catalog {
	t.Helper()

	doc := docFromString(t, `<h2 id="contents">Contents</h2>
<details><summary>Expand contents</summary><ul>
<li><a href="#awesome-go">Awesome Go</a><ul>
<li><a href="#contents">Contents</a></li>
<li><a href="#database">Database</a><ul>
<li><a href="#caches">Caches</a></li>
<li><a href="#drivers">Drivers</a><ul><li><a href="#sql">SQL</a></li></ul></li>
</ul></li>
</ul></li></ul></details>
<h2 id="database">Database</h2>
<ul>
<li><a href="https://github.com/own/parent-lib">parent-lib</a> - Lives directly under the parent.</li>
</ul>
<h3 id="caches">Caches</h3>
<p>Expiring stores.</p>
<ul>
<li><a href="https://github.com/a/cache">cache</a> - A cache.</li>
<li><a href="https://example.com/doc">doc</a> - Not a forge project.</li>
</ul>
<h3 id="drivers">Drivers</h3>
<ul>
<li><a href="https://github.com/a/driver">driver</a> - A driver.</li>
</ul>
<h4 id="sql">SQL</h4>
<ul>
<li><a href="https://github.com/a/sqlx">sqlx</a> - A SQL helper.</li>
</ul>`)

	cat, err := catalog.Parse(doc)
	requireNoErr(t, err, "catalog should be parsed")

	return cat
}

func TestExtractCategoryDoesNotAbsorbSubcategories(t *testing.T) {
	cat := fixtureCatalog(t)

	want := map[string][]string{
		"database": {"parent-lib"},
		"caches":   {"cache", "doc"},
		"drivers":  {"driver"},
		"sql":      {"sqlx"},
	}
	for slug, titles := range want {
		c := cat.BySlug[slug]
		if c == nil {
			t.Fatalf("category %q is missing", slug)
		}
		var got []string
		for _, l := range c.Links {
			got = append(got, l.Title)
		}
		assertEqual(t, slug+" links", strings.Join(got, ","), strings.Join(titles, ","))
	}

	assertEqual(t, "caches parent", cat.BySlug["caches"].Parent, "database")
	assertEqual(t, "sql parent", cat.BySlug["sql"].Parent, "drivers")
	if n := len(cat.BySlug["database"].Children); n != 2 {
		t.Errorf("database has %d children, want 2", n)
	}
	if got := cat.BySlug["database"].Total(); got != 5 {
		t.Errorf("database total = %d, want 5", got)
	}
}

func TestParentWithoutOwnLinksHasPage(t *testing.T) {
	doc := docFromString(t, `<h2 id="contents">Contents</h2>
<details><ul><li><a href="#database">Database</a><ul><li><a href="#caches">Caches</a></li></ul></li></ul></details>
<h2 id="database">Database</h2>
<h3 id="caches">Caches</h3>
<ul><li><a href="https://github.com/a/cache">cache</a> - A cache.</li></ul>`)

	cat, err := catalog.Parse(doc)
	requireNoErr(t, err, "catalog should be parsed")

	parent := cat.BySlug["database"]
	if parent == nil || len(parent.Links) != 0 || len(parent.Children) != 1 {
		t.Fatalf("database should be a parent without links, got %+v", parent)
	}

	html := renderedCategory(t, *parent)
	if !strings.Contains(html, `href="/caches/"`) {
		t.Error("parent page does not link to its subcategory")
	}
}

func TestBuildSiteFromReadme(t *testing.T) {
	cat, err := catalog.Parse(goqueryFromReadme(t))
	requireNoErr(t, err, "catalog should be parsed")

	database := cat.BySlug["database"]
	if database == nil || len(database.Children) == 0 {
		t.Fatal("database should be a parent category")
	}
	if len(database.Links) != 0 {
		t.Errorf("database lists %d own links, want 0", len(database.Links))
	}

	caches := cat.BySlug["caches"]
	if caches == nil || caches.Parent != "database" || len(caches.Links) == 0 {
		t.Fatalf("caches should be a standalone subcategory with links, got %+v", caches)
	}

	seen := make(map[string]bool)
	for _, p := range cat.Projects {
		if seen[p.Path()] {
			t.Fatalf("duplicated canonical path %s", p.Path())
		}
		seen[p.Path()] = true
	}
}

func TestSitemapCanonicalURLsUnique(t *testing.T) {
	cat := fixtureCatalog(t)

	var buf bytes.Buffer
	requireNoErr(t, writeSitemap(&buf, cat, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), "sitemap should be rendered")

	var urlset struct {
		URLs []struct {
			Loc     string `xml:"loc"`
			LastMod string `xml:"lastmod"`
		} `xml:"url"`
	}
	requireNoErr(t, xml.Unmarshal(buf.Bytes(), &urlset), "sitemap should be well-formed XML")

	seen := make(map[string]bool)
	for _, u := range urlset.URLs {
		if seen[u.Loc] {
			t.Errorf("duplicated sitemap URL %s", u.Loc)
		}
		seen[u.Loc] = true
		if u.LastMod == "" {
			t.Errorf("sitemap URL %s has no lastmod", u.Loc)
		}
	}
	for _, want := range []string{
		"https://awesome-go.com/",
		"https://awesome-go.com/database/",
		"https://awesome-go.com/caches/",
		"https://awesome-go.com/caches/cache-a-github/",
		"https://awesome-go.com/database/parent-lib-own-github/",
		"https://awesome-go.com/ai/",
	} {
		if !seen[want] {
			t.Errorf("sitemap lacks %s", want)
		}
	}
}

func TestSitemapIsWellFormedXML(t *testing.T) {
	cat := &catalog.Catalog{
		Categories: []*Category{{Title: "C", Slug: `cat&<evil>"'`}},
		Projects:   []*Project{{Slug: `proj&<evil>"'`, CategorySlug: `cat&<evil>"'`}},
	}

	var buf bytes.Buffer
	requireNoErr(t, writeSitemap(&buf, cat, time.Now()), "sitemap should be rendered")
	out := buf.String()

	const decl = `<?xml version="1.0" encoding="UTF-8"?>`
	if !strings.HasPrefix(out, decl) {
		t.Fatalf("sitemap must start with %s, got %.80q", decl, out)
	}

	if strings.Contains(out, "<evil>") {
		t.Errorf("unescaped markup in sitemap:\n%s", out)
	}

	var locs []string
	dec := xml.NewDecoder(strings.NewReader(out))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		requireNoErr(t, err, "sitemap should be well-formed XML")

		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "loc" {
			var loc string
			requireNoErr(t, dec.DecodeElement(&loc, &se), "loc should decode")
			locs = append(locs, loc)
		}
	}

	for _, want := range []string{
		"https://awesome-go.com/",
		`https://awesome-go.com/cat&<evil>"'/`,
		`https://awesome-go.com/cat&<evil>"'/proj&<evil>"'/`,
	} {
		found := false
		for _, loc := range locs {
			found = found || loc == want
		}
		if !found {
			t.Errorf("loc %q missing after decoding: %q", want, locs)
		}
	}
}

func TestRedirectsCoverLegacyDuplicates(t *testing.T) {
	cat := fixtureCatalog(t)

	var buf bytes.Buffer
	requireNoErr(t, redirectsWriter(cat)(&buf), "redirects should be rendered")
	out := buf.String()

	// The old parent page listed every project below it, the old h3 page the
	// lists that followed it.
	for _, want := range []string{
		"/database/cache-a-github/ /caches/cache-a-github/ 301",
		"/database/sqlx-a-github/ /sql/sqlx-a-github/ 301",
		"/caches/driver-a-github/ /drivers/driver-a-github/ 301",
		"/awesome-cloud-native / 302!",
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("_redirects lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\n/caches/cache-a-github/ ") {
		t.Errorf("canonical URL must not redirect:\n%s", out)
	}
}

func TestGeoAndNewOutputs(t *testing.T) {
	cat := fixtureCatalog(t)
	cat.Projects[1].Meta = &RepoMeta{Stars: 7, License: "MIT", LastPush: "2026-01-01", Topics: []string{"cache"}}
	cat.Enrich(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
	cat.Projects[1].AddedAt = time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	recent := []*Project{cat.Projects[1]}

	checks := map[string]func(io.Writer) error{
		"llms.txt":            func(w io.Writer) error { return geo.WriteLLMs(w, cat, time.Now()) },
		"llms-full.txt":       func(w io.Writer) error { return geo.WriteLLMsFull(w, cat) },
		"api/packages.json":   func(w io.Writer) error { return geo.WritePackagesJSON(w, cat) },
		"api/categories.json": func(w io.Writer) error { return geo.WriteCategoriesJSON(w, cat) },
		"new/feed.xml":        func(w io.Writer) error { return geo.WriteFeed(w, recent, time.Now()) },
		"new/index.html": func(w io.Writer) error {
			return execTemplate(w, "new.tmpl.html", NewPage{Items: recent})
		},
		"compare/index.html": func(w io.Writer) error { return execTemplate(w, "compare.tmpl.html", nil) },
		"ai/index.html":      func(w io.Writer) error { return execTemplate(w, "ai.tmpl.html", nil) },
	}

	dir := t.TempDir()
	for name, write := range checks {
		path := filepath.Join(dir, filepath.FromSlash(name))
		requireNoErr(t, writeFile(path, write), name)

		data, err := os.ReadFile(path)
		requireNoErr(t, err, name)
		if len(data) == 0 {
			t.Errorf("%s is empty", name)
		}

		switch {
		case strings.HasSuffix(name, ".json"):
			var v any
			requireNoErr(t, json.Unmarshal(data, &v), name+" should be valid JSON")
		case strings.HasSuffix(name, ".xml"):
			requireNoErr(t, xml.Unmarshal(data, new(struct{})), name+" should be valid XML")
		}
	}

	var pkgs []map[string]any
	data, _ := os.ReadFile(filepath.Join(dir, "api", "packages.json"))
	requireNoErr(t, json.Unmarshal(data, &pkgs), "packages.json should be an array of objects")
	if len(pkgs) != len(cat.Projects) {
		t.Errorf("packages.json has %d entries, want %d", len(pkgs), len(cat.Projects))
	}

	newPage, _ := os.ReadFile(filepath.Join(dir, "new", "index.html"))
	for _, want := range []string{"/new/feed.xml", "2026-05-01", "/caches/cache-a-github/"} {
		if !strings.Contains(string(newPage), want) {
			t.Errorf("new page lacks %q", want)
		}
	}
	compare, _ := os.ReadFile(filepath.Join(dir, "compare", "index.html"))
	if !strings.Contains(string(compare), `content="noindex`) {
		t.Error("compare page must be noindex")
	}

	// The AI page renders no catalog data, so it needs no markup injection check.
	ai, _ := os.ReadFile(filepath.Join(dir, "ai", "index.html"))
	for _, want := range []string{
		`rel="canonical" href="https://awesome-go.com/ai/"`,
		"https://awesome-go.com/mcp",
		"claude mcp add --transport http awesome-go https://awesome-go.com/mcp",
		"~/.cursor/mcp.json",
		`"mcpServers"`,
		"claude_desktop_config.json",
		"Grok",
		"search_packages", "list_categories", "get_category", "get_package", "compare_packages", "get_recent_packages",
		"awesome-go://llms.txt", "awesome-go://categories",
		`href="/llms.txt"`, `href="/llms-full.txt"`, `href="/api/packages.json"`, `href="/api/categories.json"`,
		`data-copy-target="mcp-endpoint"`,
	} {
		if !strings.Contains(string(ai), want) {
			t.Errorf("ai page lacks %q", want)
		}
	}
	if strings.Contains(string(ai), "noindex") {
		t.Error("ai page must be indexable")
	}
}

func TestAIPageNavLinks(t *testing.T) {
	var buf bytes.Buffer
	requireNoErr(t, execTemplate(&buf, "compare.tmpl.html", nil), "page should render")
	html := buf.String()

	for _, want := range []string{`href="/ai/">For AI agents<`, `href="/ai/">MCP / AI<`} {
		if !strings.Contains(html, want) {
			t.Errorf("shared layout lacks %q", want)
		}
	}
}

func TestMaintenanceBannerAndAlternatives(t *testing.T) {
	cat := fixtureCatalog(t)
	for i, p := range cat.Projects {
		p.Meta = &RepoMeta{Stars: 10 * (i + 1), LastPush: "2026-05-01"}
	}
	old := cat.Projects[0]
	old.Meta = &RepoMeta{Stars: 1, LastPush: "2020-01-01"}
	cat.Enrich(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))

	assertEqual(t, "status", old.Status, catalog.StatusStale)

	var buf bytes.Buffer
	requireNoErr(t, renderProject(&buf, old), "project should be rendered")
	if docFromString(t, buf.String()).Find(".alert").Length() == 0 {
		t.Error("stale project page must show a maintenance alert")
	}

	fresh := cat.Projects[len(cat.Projects)-1]
	buf.Reset()
	requireNoErr(t, renderProject(&buf, fresh), "project should be rendered")
	if docFromString(t, buf.String()).Find(".alert").Length() != 0 {
		t.Error("active project page must not show a maintenance alert")
	}
}

func TestParseRepoURLKeepsGitLabNamespace(t *testing.T) {
	tests := []struct {
		url                           string
		wantHost, wantOwner, wantRepo string
	}{
		{"https://github.com/foo/bar", "github", "foo", "bar"},
		{"https://gitlab.com/foo/bar", "gitlab", "foo", "bar"},
		{"https://gitlab.com/group/sub/bar", "gitlab", "group/sub", "bar"},
		{"https://gitlab.com/group/sub/bar/-/tree/main", "gitlab", "group/sub", "bar"},
	}
	for _, tt := range tests {
		host, owner, repo, ok := parseRepoURL(tt.url)
		if !ok {
			t.Errorf("parseRepoURL(%q) not ok", tt.url)
			continue
		}
		if host != tt.wantHost || owner != tt.wantOwner || repo != tt.wantRepo {
			t.Errorf("parseRepoURL(%q) = (%q, %q, %q), want (%q, %q, %q)",
				tt.url, host, owner, repo, tt.wantHost, tt.wantOwner, tt.wantRepo)
		}
	}
}

func TestCacheFilePathDoesNotCollide(t *testing.T) {
	pairs := [][2]string{
		{"https://github.com/foo/bar", "https://gitlab.com/foo/bar"},
		{"https://gitlab.com/group/a/bar", "https://gitlab.com/group/b/bar"},
	}
	for _, pair := range pairs {
		var paths [2]string
		for i, u := range pair {
			host, owner, repo, ok := parseRepoURL(u)
			if !ok {
				t.Fatalf("parseRepoURL(%q) not ok", u)
			}
			paths[i] = cacheFilePath(&Project{Host: host, Owner: owner, Repo: repo})
		}
		if paths[0] == paths[1] {
			t.Errorf("cache paths collide for %q and %q: %s", pair[0], pair[1], paths[0])
		}
	}
}

func TestCategoryLinkTitleUsesFirstLink(t *testing.T) {
	doc := docFromString(t, `<h2 id="build-automation">Build Automation</h2>
<ul>
<li><a href="https://github.com/kcmvp/gob">gob</a> - <a href="https://docs.gradle.org/">Gradle</a>/<a href="https://maven.apache.org/">Maven</a> like build tool for Go projects.</li>
<li><a href="https://github.com/example/plain">plain</a> - No links in the description.</li>
</ul>`)

	category, err := extractCategory(doc, "#build-automation")
	if err != nil {
		t.Fatal(err)
	}

	for i, want := range []Link{
		{Title: "gob", URL: "https://github.com/kcmvp/gob"},
		{Title: "plain", URL: "https://github.com/example/plain"},
	} {
		assertEqual(t, "title", category.Links[i].Title, want.Title)
		assertEqual(t, "url", category.Links[i].URL, want.URL)
	}
}

// metaTestServer serves GitHub-like repo metadata and counts requests.
// Repos named "missing" answer 404 and "broken" answer 500.
func metaTestServer(t *testing.T, delay time.Duration) (*atomic.Int64, *httptest.Server) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(delay)
		switch {
		case strings.HasSuffix(r.URL.Path, "/missing"):
			http.NotFound(w, r)
		case strings.HasSuffix(r.URL.Path, "/broken"):
			http.Error(w, "boom", http.StatusInternalServerError)
		case strings.HasPrefix(r.URL.Path, "/projects/"):
			fmt.Fprint(w, `{"star_count": 7, "forks_count": 1}`)
		case r.URL.Path == "/repos/avelino/awesome-go":
			fmt.Fprint(w, `{"stargazers_count": 1234}`)
		default:
			fmt.Fprint(w, `{"stargazers_count": 5, "forks_count": 2, "language": "Go", "pushed_at": "2024-01-02T03:04:05Z"}`)
		}
	}))
	t.Cleanup(srv.Close)

	oldGH, oldGL := githubAPIBase, gitlabAPIBase
	githubAPIBase, gitlabAPIBase = srv.URL, srv.URL
	t.Cleanup(func() {
		githubAPIBase, gitlabAPIBase = oldGH, oldGL
		githubExhausted.Store(false)
	})
	t.Chdir(t.TempDir())
	t.Setenv("AWESOME_SKIP_FETCH", "")
	t.Setenv("GITHUB_TOKEN", "")
	return &hits, srv
}

func metaProjects(n int) []*Project {
	ps := make([]*Project, 0, n)
	for i := 0; i < n; i++ {
		ps = append(ps, &Project{Slug: fmt.Sprintf("p%d", i), Host: "github", Owner: "o", Repo: fmt.Sprintf("r%d", i)})
	}
	return ps
}

func TestFetchProjectMetaParallelAndCache(t *testing.T) {
	hits, _ := metaTestServer(t, 0)
	ps := metaProjects(40)
	ps = append(ps, &Project{Slug: "gl", Host: "gitlab", Owner: "g", Repo: "r", URL: "https://gitlab.com/g/r"})

	stars, err := fetchProjectMeta(ps)
	requireNoErr(t, err, "fetchProjectMeta")
	if stars != 1234 {
		t.Fatalf("listStars = %d, want 1234", stars)
	}
	for _, p := range ps {
		if p.Meta == nil {
			t.Fatalf("%s has no Meta", p.Slug)
		}
		if _, err := os.Stat(cacheFilePath(p)); err != nil {
			t.Fatalf("cache not written for %s: %v", p.Slug, err)
		}
	}
	if got := hits.Load(); got != 42 { // projects + the list repo
		t.Fatalf("requests = %d, want 42", got)
	}
	if ps[0].Meta.LastPush != "2024-01-02" || ps[40].Meta.Stars != 7 {
		t.Fatalf("unexpected Meta: %+v / %+v", ps[0].Meta, ps[40].Meta)
	}

	for _, p := range ps {
		p.Meta = nil
	}
	stars, err = fetchProjectMeta(ps)
	requireNoErr(t, err, "second fetchProjectMeta")
	if stars != 1234 || hits.Load() != 42 {
		t.Fatalf("second call hit the network: stars=%d requests=%d", stars, hits.Load())
	}
	for _, p := range ps {
		if p.Meta == nil {
			t.Fatalf("%s has no Meta from cache", p.Slug)
		}
	}
}

func TestFetchProjectMetaNon200(t *testing.T) {
	metaTestServer(t, 0)
	ps := metaProjects(3)
	ps = append(ps,
		&Project{Slug: "m", Host: "github", Owner: "o", Repo: "missing"},
		&Project{Slug: "b", Host: "github", Owner: "o", Repo: "broken"},
	)
	_, err := fetchProjectMeta(ps)
	requireNoErr(t, err, "fetchProjectMeta")
	for _, p := range ps[:3] {
		if p.Meta == nil {
			t.Fatalf("%s should have Meta", p.Slug)
		}
	}
	for _, p := range ps[3:] {
		if p.Meta != nil {
			t.Fatalf("%s should have nil Meta", p.Slug)
		}
	}
}

func TestFetchProjectMetaSkipEnv(t *testing.T) {
	hits, _ := metaTestServer(t, 0)
	t.Setenv("AWESOME_SKIP_FETCH", "1")
	ps := metaProjects(3)
	stars, err := fetchProjectMeta(ps)
	requireNoErr(t, err, "fetchProjectMeta")
	if stars != 0 || hits.Load() != 0 || ps[0].Meta != nil {
		t.Fatalf("skip not honored: stars=%d requests=%d", stars, hits.Load())
	}
}

func TestFetchProjectMetaDedup(t *testing.T) {
	hits, _ := metaTestServer(t, 0)
	ps := []*Project{
		{Slug: "a", Host: "github", Owner: "o", Repo: "same"},
		{Slug: "b", Host: "github", Owner: "o", Repo: "same"},
	}
	_, err := fetchProjectMeta(ps)
	requireNoErr(t, err, "fetchProjectMeta")
	if hits.Load() != 2 { // list repo + one shared project
		t.Fatalf("requests = %d, want 2", hits.Load())
	}
	if ps[0].Meta == nil || ps[1].Meta == nil {
		t.Fatal("both projects should have Meta")
	}
}

func TestFetchProjectMetaRateLimitRetry(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, `{"stargazers_count": 9}`)
	}))
	defer srv.Close()
	old := githubAPIBase
	githubAPIBase = srv.URL
	defer func() { githubAPIBase = old }()

	req, err := http.NewRequest("GET", srv.URL+"/x", nil)
	requireNoErr(t, err, "request")
	resp, err := doMetaRequest(srv.Client(), req)
	requireNoErr(t, err, "doMetaRequest")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || calls.Load() != 2 {
		t.Fatalf("status=%d calls=%d, want 200 after one retry", resp.StatusCode, calls.Load())
	}
}

func TestFetchProjectMetaRateLimitExhausted(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", fmt.Sprint(time.Now().Add(time.Hour).Unix()))
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	oldBase := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = oldBase; githubExhausted.Store(false) })
	t.Chdir(t.TempDir())
	t.Setenv("AWESOME_SKIP_FETCH", "")

	ps := metaProjects(5)
	start := time.Now()
	_, err := fetchProjectMeta(ps)
	requireNoErr(t, err, "fetchProjectMeta")
	if time.Since(start) > 5*time.Second {
		t.Fatal("exhausted quota should not wait")
	}
	for _, p := range ps {
		if p.Meta != nil {
			t.Fatalf("%s should have nil Meta", p.Slug)
		}
	}
	if calls.Load() > int64(metaWorkers)+1 {
		t.Fatalf("requests = %d, later projects should be skipped", calls.Load())
	}
}

func BenchmarkFetchProjectMeta(b *testing.B) {
	for _, workers := range []int{1, 8} {
		b.Run(fmt.Sprintf("workers=%d", workers), func(b *testing.B) {
			old := metaWorkers
			metaWorkers = workers
			defer func() { metaWorkers = old }()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					time.Sleep(150 * time.Millisecond)
					fmt.Fprint(w, `{"stargazers_count": 5}`)
				}))
				oldBase := githubAPIBase
				githubAPIBase = srv.URL
				b.Chdir(b.TempDir())
				b.Setenv("AWESOME_SKIP_FETCH", "")
				b.StartTimer()
				_, _ = fetchProjectMeta(metaProjects(300))
				b.StopTimer()
				githubAPIBase = oldBase
				srv.Close()
			}
		})
	}
}

func TestRenderNotFoundAndRelated(t *testing.T) {
	cat := fixtureCatalog(t)

	var buf bytes.Buffer
	requireNoErr(t, execTemplate(&buf, "404.tmpl.html", NotFoundPage{}), "404 should be rendered")
	page := docFromString(t, buf.String())
	if page.Find(`meta[name="robots"][content="noindex"]`).Length() != 1 || page.Find("h1").Length() != 1 {
		t.Error("404 must be noindex and have one h1")
	}

	buf.Reset()
	c := cat.BySlug["caches"]
	requireNoErr(t, execTemplate(&buf, "category-index.tmpl.html",
		CategoryPage{Category: c, RelatedCategories: cat.RelatedCategories(c)}), "category should be rendered")
	if docFromString(t, buf.String()).Find(`.related-cats a[href="/database/"]`).Length() != 1 {
		t.Error("category page must link to its parent")
	}
}
