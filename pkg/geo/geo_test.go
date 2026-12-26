package geo

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/avelino/awesome-go/pkg/catalog"
)

func testCatalog() *catalog.Catalog {
	gin := &catalog.Project{
		Title: "Gin", URL: "https://github.com/gin-gonic/gin", Description: "A web framework.",
		Slug: "gin-gonic-gin-github", Owner: "gin-gonic", Repo: "gin", Host: "github",
		CategoryTitle: "Web Frameworks", CategorySlug: "web-frameworks",
		Meta: &catalog.RepoMeta{
			Stars: 80000, Forks: 8000, OpenIssues: 12, License: "MIT", LastPush: "2025-06-01",
			Topics: []string{"web", "http"},
		},
		Status:  catalog.StatusActive,
		AddedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	chi := &catalog.Project{
		Title: "chi", URL: "https://github.com/go-chi/chi", Description: "A router.",
		Slug: "chi-go-chi-github", Owner: "go-chi", Repo: "chi", Host: "github",
		CategoryTitle: "Routers", CategorySlug: "routers",
		ParentSlug: "web-frameworks", ParentTitle: "Web Frameworks",
	}

	web := &catalog.Category{
		Title: "Web Frameworks", Slug: "web-frameworks", Description: "Frameworks for the web.", Level: 2,
		Links: []catalog.Link{{
			Title: "Gin", URL: gin.URL, Description: "Gin - A web framework.",
			ProjectSlug: gin.Slug, ProjectCategorySlug: "web-frameworks", Project: gin,
		}},
	}
	routers := &catalog.Category{
		Title: "Routers", Slug: "routers", Description: "HTTP routers.", Level: 3, Parent: "web-frameworks",
		Links: []catalog.Link{
			{
				Title: "chi", URL: chi.URL, Description: "chi - A router.",
				ProjectSlug: chi.Slug, ProjectCategorySlug: "routers", Project: chi,
			},
			{Title: "External", URL: "https://example.com/x", Description: "External - Not on a forge."},
			{Title: "Title only", URL: "https://example.org/"},
		},
	}
	web.Children = []*catalog.Category{routers}
	single := &catalog.Category{
		Title: "Solo", Slug: "solo", Level: 2,
		Links: []catalog.Link{{Title: "Solo link", URL: "https://example.net/"}},
	}

	return &catalog.Catalog{
		Categories: []*catalog.Category{web, routers, single},
		BySlug:     map[string]*catalog.Category{"web-frameworks": web, "routers": routers, "solo": single},
		Projects:   []*catalog.Project{gin, chi},
	}
}

func render(t *testing.T, fn func(*bytes.Buffer) error) string {
	t.Helper()
	var buf bytes.Buffer
	if err := fn(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestPackages(t *testing.T) {
	pkgs := Packages(testCatalog())
	if len(pkgs) != 2 {
		t.Fatalf("got %d packages", len(pkgs))
	}

	gin := pkgs[0]
	want := Package{
		Title: "Gin", Slug: "gin-gonic-gin-github",
		URL:  "https://awesome-go.com/web-frameworks/gin-gonic-gin-github/",
		Path: "/web-frameworks/gin-gonic-gin-github/", RepoURL: "https://github.com/gin-gonic/gin",
		OwnerRepo: "gin-gonic/gin", Category: "Web Frameworks", CategorySlug: "web-frameworks",
		Description: "A web framework.", Stars: 80000, Forks: 8000, OpenIssues: 12, License: "MIT",
		LastPush: "2025-06-01", Status: "active", Topics: []string{"web", "http"}, AddedAt: "2020-01-01",
	}
	if gin.Title != want.Title || gin.URL != want.URL || gin.Path != want.Path || gin.RepoURL != want.RepoURL ||
		gin.OwnerRepo != want.OwnerRepo || gin.Category != want.Category || gin.CategorySlug != want.CategorySlug ||
		gin.Subcategory != "" || gin.Description != want.Description || gin.Stars != want.Stars ||
		gin.Forks != want.Forks || gin.OpenIssues != want.OpenIssues || gin.License != want.License ||
		gin.LastPush != want.LastPush || gin.Archived || gin.Status != want.Status ||
		strings.Join(gin.Topics, ",") != "web,http" || gin.AddedAt != want.AddedAt || gin.Slug != want.Slug {
		t.Errorf("gin = %+v", gin)
	}

	chi := pkgs[1]
	if chi.Category != "Web Frameworks" || chi.Subcategory != "Routers" || chi.CategorySlug != "routers" {
		t.Errorf("sub-category project: %+v", chi)
	}
	if chi.Status != "unknown" || chi.Topics == nil || len(chi.Topics) != 0 || chi.AddedAt != "" || chi.LastPush != "" {
		t.Errorf("project without metadata: %+v", chi)
	}
}

func TestWritePackagesJSON(t *testing.T) {
	out := render(t, func(b *bytes.Buffer) error { return WritePackagesJSON(b, testCatalog()) })
	if strings.Contains(out, "\n") {
		t.Error("output must be compact")
	}
	if strings.Contains(out, `"topics":null`) || !strings.Contains(out, `"topics":[]`) {
		t.Errorf("topics must never be null: %s", out)
	}

	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatal(err)
	}
	keys := []string{"title", "slug", "url", "path", "repo_url", "owner_repo", "category", "category_slug",
		"subcategory", "description", "stars", "forks", "open_issues", "license", "last_push", "archived",
		"status", "topics", "added_at"}
	if len(rows) != 2 || len(rows[0]) != len(keys) {
		t.Fatalf("rows = %d, keys = %d", len(rows), len(rows[0]))
	}
	for _, k := range keys {
		if _, ok := rows[0][k]; !ok {
			t.Errorf("missing key %s", k)
		}
	}
}

func TestWritePackagesJSONEmpty(t *testing.T) {
	out := render(t, func(b *bytes.Buffer) error { return WritePackagesJSON(b, &catalog.Catalog{}) })
	if out != "[]" {
		t.Errorf("got %q, want []", out)
	}
}

func TestWriteCategoriesJSON(t *testing.T) {
	out := render(t, func(b *bytes.Buffer) error { return WriteCategoriesJSON(b, testCatalog()) })

	var rows []CategoryRecord
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows", len(rows))
	}
	if rows[0].Slug != "web-frameworks" || rows[0].Parent != "" || rows[0].Count != 4 || rows[0].Description != "Frameworks for the web." {
		t.Errorf("row 0 = %+v", rows[0])
	}
	if rows[1].Slug != "routers" || rows[1].Parent != "web-frameworks" || rows[1].Count != 3 {
		t.Errorf("row 1 = %+v", rows[1])
	}
	for _, k := range []string{`"slug"`, `"title"`, `"description"`, `"parent"`, `"count"`} {
		if !strings.Contains(out, k) {
			t.Errorf("missing key %s", k)
		}
	}
	if out2 := render(t, func(b *bytes.Buffer) error { return WriteCategoriesJSON(b, &catalog.Catalog{}) }); out2 != "[]" {
		t.Errorf("empty = %q", out2)
	}
}

func TestWriteLLMsSections(t *testing.T) {
	build := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	out := render(t, func(b *bytes.Buffer) error { return WriteLLMs(b, testCatalog(), build) })
	for _, want := range []string{
		"## About", "Built on 2026-01-31.", "## Curation criteria", "## Status labels", "- Quiet: ",
		"## Pages", "(https://awesome-go.com/ai/)", "## Machine-readable data", "## Categories",
		"## Source", "blob/main/CONTRIBUTING.md",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("llms.txt misses %q", want)
		}
	}
}

func TestWriteLLMs(t *testing.T) {
	out := render(t, func(b *bytes.Buffer) error { return WriteLLMs(b, testCatalog(), time.Time{}) })

	for _, want := range []string{
		"# Awesome Go\n\n> ",
		"https://github.com/avelino/awesome-go",
		"## Machine-readable data",
		"https://awesome-go.com/llms-full.txt",
		"https://awesome-go.com/api/packages.json",
		"https://awesome-go.com/api/categories.json",
		"https://awesome-go.com/new/feed.xml",
		"https://awesome-go.com/sitemap.xml",
		"https://awesome-go.com/mcp",
		"https://awesome-go.com/ai/",
		"## Categories\n\n",
		"- [Web Frameworks](https://awesome-go.com/web-frameworks/): 4 packages\n",
		"  - [Routers](https://awesome-go.com/routers/): 3 packages\n",
		"- [Solo](https://awesome-go.com/solo/): 1 package\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Index(out, "Web Frameworks](") > strings.Index(out, "Routers](") ||
		strings.Index(out, "Routers](") > strings.Index(out, "Solo](") {
		t.Error("categories are not in README order")
	}

	again := render(t, func(b *bytes.Buffer) error { return WriteLLMs(b, testCatalog(), time.Time{}) })
	if again != out {
		t.Error("output is not deterministic")
	}
}

func TestWriteLLMsFull(t *testing.T) {
	out := render(t, func(b *bytes.Buffer) error { return WriteLLMsFull(b, testCatalog()) })

	for _, want := range []string{
		"# Awesome Go\n",
		"\n## Web Frameworks\n\nFrameworks for the web.\n\n",
		"- [Gin](https://awesome-go.com/web-frameworks/gin-gonic-gin-github/): A web framework.\n" +
			"  - Repo: https://github.com/gin-gonic/gin | Stars: 80000 | License: MIT | Last push: 2025-06-01 | Status: active\n",
		"\n### Routers\n\nHTTP routers.\n\n",
		"- [chi](https://awesome-go.com/routers/chi-go-chi-github/): A router.\n",
		"- [External](https://example.com/x): Not on a forge.\n",
		"- [Title only](https://example.org/)\n",
		"\n## Solo\n\n- [Solo link](https://example.net/)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// chi has no metadata: no sub-line must follow it.
	if strings.Contains(out, "chi-go-chi-github/): A router.\n  -") {
		t.Errorf("unexpected metadata line for a project without metadata:\n%s", out)
	}
	if strings.Contains(out, "Stars: 0") || strings.Contains(out, "License: |") {
		t.Errorf("unknown fields must be omitted:\n%s", out)
	}
}

func TestWriteLLMsFullPartialMeta(t *testing.T) {
	c := testCatalog()
	c.Projects[0].Meta = &catalog.RepoMeta{LastPush: "2019-01-01"}
	c.Projects[0].Status = catalog.StatusStale
	out := render(t, func(b *bytes.Buffer) error { return WriteLLMsFull(b, c) })
	if !strings.Contains(out, "  - Repo: https://github.com/gin-gonic/gin | Last push: 2019-01-01 | Status: stale\n") {
		t.Errorf("unexpected sub-line:\n%s", out)
	}

	c.Projects[0].Status = ""
	c.Projects[0].Meta = &catalog.RepoMeta{}
	out = render(t, func(b *bytes.Buffer) error { return WriteLLMsFull(b, c) })
	if !strings.Contains(out, "  - Repo: https://github.com/gin-gonic/gin\n") {
		t.Errorf("unexpected sub-line:\n%s", out)
	}
}

func TestWriteLLMsFullHeadingLevels(t *testing.T) {
	c := &catalog.Catalog{Categories: []*catalog.Category{
		{Title: "A", Slug: "a", Level: 2}, {Title: "B", Slug: "b", Level: 3},
		{Title: "C", Slug: "c", Level: 4}, {Title: "D", Slug: "d", Level: 9}, {Title: "E", Slug: "e"},
	}}
	out := render(t, func(b *bytes.Buffer) error { return WriteLLMsFull(b, c) })
	for _, want := range []string{"\n## A\n", "\n### B\n", "\n#### C\n", "\n#### D\n", "\n## E\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestHostileTitles(t *testing.T) {
	evil := "Evil ]\n[x](javascript:alert(1)) <b>&\"'\x00"
	c := testCatalog()
	c.Projects[0].Title = evil
	c.Projects[0].Description = evil
	c.Projects[0].Meta.License = evil
	c.Projects[0].Meta.Topics = []string{evil}
	c.Categories[0].Title = evil
	c.Categories[0].Description = evil
	c.Categories[0].Links[0].Title = evil

	llms := render(t, func(b *bytes.Buffer) error { return WriteLLMs(b, c, time.Time{}) })
	full := render(t, func(b *bytes.Buffer) error { return WriteLLMsFull(b, c) })
	for name, out := range map[string]string{"llms": llms, "full": full} {
		if strings.Contains(out, "\n[x]") || strings.Contains(out, "\x00") {
			t.Errorf("%s: hostile text broke out of its line:\n%q", name, out)
		}
		if !strings.Contains(out, `Evil \] \[x\]`) {
			t.Errorf("%s: title not escaped:\n%s", name, out)
		}
	}

	pkgs := render(t, func(b *bytes.Buffer) error { return WritePackagesJSON(b, c) })
	var rows []Package
	if err := json.Unmarshal([]byte(pkgs), &rows); err != nil || rows[0].Title != evil {
		t.Errorf("packages JSON round trip: %v", err)
	}
	if strings.ContainsAny(pkgs, "<>") {
		t.Errorf("default HTML escaping must be kept: %s", pkgs)
	}
	cats := render(t, func(b *bytes.Buffer) error { return WriteCategoriesJSON(b, c) })
	var crows []CategoryRecord
	if err := json.Unmarshal([]byte(cats), &crows); err != nil || crows[0].Title != evil {
		t.Errorf("categories JSON round trip: %v", err)
	}

	feed := render(t, func(b *bytes.Buffer) error { return WriteFeed(b, c.Projects, time.Now()) })
	if err := xml.Unmarshal([]byte(feed), new(any)); err != nil {
		t.Errorf("feed is not valid XML: %v\n%s", err, feed)
	}
}

func TestWriteFeed(t *testing.T) {
	c := testCatalog()
	build := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	out := render(t, func(b *bytes.Buffer) error {
		return WriteFeed(b, []*catalog.Project{c.Projects[0], nil, c.Projects[1]}, build)
	})

	if !strings.HasPrefix(out, xml.Header+`<rss version="2.0">`) {
		t.Errorf("unexpected prologue: %.80s", out)
	}

	var feed struct {
		Channel struct {
			Title         string `xml:"title"`
			Link          string `xml:"link"`
			Description   string `xml:"description"`
			LastBuildDate string `xml:"lastBuildDate"`
			Items         []struct {
				Title string `xml:"title"`
				Link  string `xml:"link"`
				GUID  struct {
					IsPermaLink string `xml:"isPermaLink,attr"`
					Value       string `xml:",chardata"`
				} `xml:"guid"`
				PubDate     string `xml:"pubDate"`
				Description string `xml:"description"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal([]byte(out), &feed); err != nil {
		t.Fatal(err)
	}
	ch := feed.Channel
	if ch.Title != "Awesome Go - New packages" || ch.Link != "https://awesome-go.com/new/" || ch.Description == "" {
		t.Errorf("channel = %+v", ch)
	}
	if ch.LastBuildDate != "Fri, 18 Dec 2026 10:00:00 +0000" {
		t.Errorf("lastBuildDate = %q", ch.LastBuildDate)
	}
	if len(ch.Items) != 2 {
		t.Fatalf("got %d items", len(ch.Items))
	}
	it := ch.Items[0]
	if it.Title != "Gin" || it.Link != "https://awesome-go.com/web-frameworks/gin-gonic-gin-github/" ||
		it.GUID.Value != it.Link || it.GUID.IsPermaLink != "true" ||
		it.PubDate != "Wed, 01 Jan 2020 00:00:00 +0000" ||
		it.Description != "A web framework. Category: Web Frameworks" {
		t.Errorf("item = %+v", it)
	}
	if ch.Items[1].PubDate != "" {
		t.Errorf("project without date must have no pubDate: %+v", ch.Items[1])
	}
}

func TestWriteFeedEmptyAndDescriptions(t *testing.T) {
	out := render(t, func(b *bytes.Buffer) error { return WriteFeed(b, nil, time.Now()) })
	if err := xml.Unmarshal([]byte(out), new(any)); err != nil || strings.Contains(out, "<item>") {
		t.Errorf("empty feed: %v\n%s", err, out)
	}

	if got := itemDescription(&catalog.Project{CategoryTitle: "Cat"}); got != "Category: Cat" {
		t.Errorf("got %q", got)
	}
	if got := itemDescription(&catalog.Project{Description: "Only desc"}); got != "Only desc" {
		t.Errorf("got %q", got)
	}
}

type failWriter struct{ after int }

func (f *failWriter) Write(p []byte) (int, error) {
	if f.after <= 0 {
		return 0, errors.New("disk full")
	}
	f.after--
	return len(p), nil
}

func TestWriteErrors(t *testing.T) {
	c := testCatalog()
	recent := c.Projects
	writers := map[string]func(*failWriter) error{
		"llms":       func(w *failWriter) error { return WriteLLMs(w, c, time.Time{}) },
		"llms-full":  func(w *failWriter) error { return WriteLLMsFull(w, c) },
		"packages":   func(w *failWriter) error { return WritePackagesJSON(w, c) },
		"categories": func(w *failWriter) error { return WriteCategoriesJSON(w, c) },
		"feed":       func(w *failWriter) error { return WriteFeed(w, recent, time.Now()) },
	}
	for name, fn := range writers {
		if err := fn(&failWriter{}); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	// The feed writes in three steps; fail on each.
	for after := 1; after < 3; after++ {
		if err := WriteFeed(&failWriter{after: after}, recent, time.Now()); err == nil {
			t.Errorf("feed after=%d: expected an error", after)
		}
	}
}

func TestPluralAndClamp(t *testing.T) {
	if plural(0, "package") != "0 packages" || plural(1, "package") != "1 package" || plural(2, "package") != "2 packages" {
		t.Error("unexpected plural forms")
	}
	if clamp(1, 2, 4) != 2 || clamp(3, 2, 4) != 3 || clamp(7, 2, 4) != 4 {
		t.Error("unexpected clamp")
	}
}
