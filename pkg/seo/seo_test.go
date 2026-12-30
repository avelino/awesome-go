package seo

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"html/template"
	"strings"
	"testing"
	"time"

	"github.com/avelino/awesome-go/pkg/catalog"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// testCatalog builds: web (parent) > router (child), plus a plain "tools" category.
func testCatalog() *catalog.Catalog {
	gin := &catalog.Project{
		Title: "Gin", URL: "https://github.com/gin-gonic/gin", Description: "A web framework.",
		Slug: "gin-gonic-gin-github", Owner: "gin-gonic", Repo: "gin", Host: "github",
		CategoryTitle: "Web Frameworks", CategorySlug: "web-frameworks",
		Meta:    &catalog.RepoMeta{Stars: 80000, License: "MIT", LastPush: "2025-06-01"},
		AddedAt: day(2020, 1, 1),
	}
	chi := &catalog.Project{
		Title: "chi", URL: "https://github.com/go-chi/chi", Description: "A router.",
		Slug: "chi-go-chi-github", CategoryTitle: "Routers", CategorySlug: "routers",
		ParentSlug: "web-frameworks", ParentTitle: "Web Frameworks",
		AddedAt: day(2024, 3, 3),
	}
	cobra := &catalog.Project{
		Title: "cobra", URL: "https://github.com/spf13/cobra", Slug: "cobra-spf13-github",
		CategoryTitle: "Tools", CategorySlug: "tools",
		Meta: &catalog.RepoMeta{Stars: 5, LastPush: "not-a-date"},
	}

	web := &catalog.Category{
		Title: "Web Frameworks", Slug: "web-frameworks", Description: "Frameworks for the web.", Level: 2,
		Links: []catalog.Link{{Title: "Gin", URL: gin.URL, ProjectSlug: gin.Slug, ProjectCategorySlug: "web-frameworks", Project: gin}},
	}
	routers := &catalog.Category{
		Title: "Routers", Slug: "routers", Description: "HTTP routers.", Level: 3, Parent: "web-frameworks",
		Links: []catalog.Link{
			{Title: "chi", URL: chi.URL, ProjectSlug: chi.Slug, ProjectCategorySlug: "routers", Project: chi},
			{Title: "Gin again", URL: gin.URL, ProjectSlug: gin.Slug, ProjectCategorySlug: "web-frameworks", Project: gin},
			{Title: "External", URL: "https://example.com/x?a=1&b=2"},
		},
	}
	web.Children = []*catalog.Category{routers}
	tools := &catalog.Category{
		Title: "Tools", Slug: "tools", Level: 2,
		Links: []catalog.Link{{Title: "cobra", URL: cobra.URL, ProjectSlug: cobra.Slug, ProjectCategorySlug: "tools", Project: cobra}},
	}

	return &catalog.Catalog{
		Categories: []*catalog.Category{web, routers, tools},
		BySlug:     map[string]*catalog.Category{"web-frameworks": web, "routers": routers, "tools": tools},
		Projects:   []*catalog.Project{gin, chi, cobra},
	}
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("invalid JSON %s: %v", b, err)
	}
	return m
}

func graphNode(t *testing.T, m map[string]any, typ string) map[string]any {
	t.Helper()
	nodes, ok := m["@graph"].([]any)
	if !ok {
		t.Fatalf("no @graph in %v", m)
	}
	for _, n := range nodes {
		if node := n.(map[string]any); node["@type"] == typ {
			return node
		}
	}
	t.Fatalf("no %s node in graph", typ)
	return nil
}

func names(t *testing.T, list map[string]any) []string {
	t.Helper()
	var out []string
	for _, e := range list["itemListElement"].([]any) {
		out = append(out, e.(map[string]any)["name"].(string))
	}
	return out
}

func TestHomeJSONLD(t *testing.T) {
	c := testCatalog()
	m := asMap(t, HomeJSONLD(append(c.TopLevel(), nil)))

	if m["@context"] != "https://schema.org" {
		t.Errorf("@context = %v", m["@context"])
	}
	site := graphNode(t, m, "WebSite")
	if site["name"] != "Awesome Go" || site["url"] != "https://awesome-go.com/" {
		t.Errorf("unexpected site: %v", site)
	}
	action := site["potentialAction"].(map[string]any)
	if action["@type"] != "SearchAction" ||
		action["target"] != "https://awesome-go.com/?q={search_term_string}" ||
		action["query-input"] != "required name=search_term_string" {
		t.Errorf("unexpected search action: %v", action)
	}

	list := graphNode(t, m, "ItemList")
	if got := strings.Join(names(t, list), ","); got != "Web Frameworks,Tools" {
		t.Errorf("top categories = %s", got)
	}
	first := list["itemListElement"].([]any)[0].(map[string]any)
	if first["@type"] != "ListItem" || first["position"].(float64) != 1 || first["url"] != "https://awesome-go.com/web-frameworks/" {
		t.Errorf("unexpected first item: %v", first)
	}
}

func TestHomeJSONLDNoCategories(t *testing.T) {
	list := graphNode(t, asMap(t, HomeJSONLD(nil)), "ItemList")
	if _, ok := list["itemListElement"].([]any); !ok {
		t.Errorf("itemListElement must be an array, got %v", list["itemListElement"])
	}
}

func TestCategoryJSONLD(t *testing.T) {
	c := testCatalog()
	web, routers := c.BySlug["web-frameworks"], c.BySlug["routers"]

	m := asMap(t, CategoryJSONLD(web, nil))
	if m["@type"] != "CollectionPage" || m["@context"] != "https://schema.org" {
		t.Errorf("unexpected head: %v", m)
	}
	if m["name"] != "Web Frameworks - Awesome Go" || m["description"] != web.Description ||
		m["url"] != "https://awesome-go.com/web-frameworks/" {
		t.Errorf("unexpected fields: %v", m)
	}
	if part := m["isPartOf"].(map[string]any); part["@type"] != "WebSite" {
		t.Errorf("isPartOf = %v", part)
	}
	bc := m["breadcrumb"].(map[string]any)
	if bc["@type"] != "BreadcrumbList" || strings.Join(names(t, bc), "|") != "Home|Web Frameworks" {
		t.Errorf("breadcrumb = %v", bc)
	}
	if m["mainEntity"].(map[string]any)["@type"] != "ItemList" {
		t.Errorf("mainEntity = %v", m["mainEntity"])
	}

	m = asMap(t, CategoryJSONLD(routers, web))
	bc = m["breadcrumb"].(map[string]any)
	if strings.Join(names(t, bc), "|") != "Home|Web Frameworks|Routers" {
		t.Errorf("breadcrumb = %v", bc)
	}
	crumbs := bc["itemListElement"].([]any)
	if crumbs[1].(map[string]any)["item"] != "https://awesome-go.com/web-frameworks/" {
		t.Errorf("parent crumb = %v", crumbs[1])
	}
	if _, has := crumbs[2].(map[string]any)["item"]; has {
		t.Errorf("last crumb must not have an item: %v", crumbs[2])
	}

	var urls []string
	for _, e := range m["mainEntity"].(map[string]any)["itemListElement"].([]any) {
		urls = append(urls, e.(map[string]any)["url"].(string))
	}
	want := "https://awesome-go.com/routers/chi-go-chi-github/|https://awesome-go.com/web-frameworks/gin-gonic-gin-github/|https://example.com/x?a=1&b=2"
	if strings.Join(urls, "|") != want {
		t.Errorf("urls = %v", urls)
	}
}

func TestProjectJSONLD(t *testing.T) {
	c := testCatalog()
	gin := c.Projects[0]

	m := asMap(t, ProjectJSONLD(gin))
	code := graphNode(t, m, "SoftwareSourceCode")
	checks := map[string]string{
		"name": "Gin", "description": "A web framework.",
		"url":            "https://awesome-go.com/web-frameworks/gin-gonic-gin-github/",
		"codeRepository": gin.URL, "programmingLanguage": "Go", "license": "MIT", "dateModified": "2025-06-01",
	}
	for k, want := range checks {
		if code[k] != want {
			t.Errorf("%s = %v, want %s", k, code[k], want)
		}
	}
	stat := code["interactionStatistic"].(map[string]any)
	if stat["@type"] != "InteractionCounter" || stat["interactionType"] != "https://schema.org/LikeAction" ||
		stat["userInteractionCount"].(float64) != 80000 {
		t.Errorf("interactionStatistic = %v", stat)
	}

	crumbs := graphNode(t, m, "BreadcrumbList")
	if got := strings.Join(names(t, crumbs), "|"); got != "Home|Web Frameworks|Gin" {
		t.Errorf("breadcrumb = %s", got)
	}
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), "aggregateRating") {
		t.Error("aggregateRating must never be emitted")
	}
}

func TestProjectJSONLDWithoutMeta(t *testing.T) {
	chi := testCatalog().Projects[1]
	code := graphNode(t, asMap(t, ProjectJSONLD(chi)), "SoftwareSourceCode")
	for _, k := range []string{"license", "dateModified", "interactionStatistic"} {
		if _, has := code[k]; has {
			t.Errorf("%s must be omitted without metadata", k)
		}
	}
}

func TestJSONLDInHTMLTemplate(t *testing.T) {
	hostile := &catalog.Project{
		Title:       `</script><script>alert(1)</script> <b>&`,
		Description: `<img src=x onerror=alert(1)>`,
		URL:         "https://github.com/a/b", Slug: "b-a-github",
		CategoryTitle: "<Cat>", CategorySlug: "cat",
		Meta: &catalog.RepoMeta{License: "<MIT>"},
	}
	cat := &catalog.Category{Title: "</script>", Slug: "x", Description: "<!--", Level: 2}

	tmpl := template.Must(template.New("t").Parse(`<script type="application/ld+json">{{.}}</script>`))
	for name, doc := range map[string]any{
		"project":  ProjectJSONLD(hostile),
		"category": CategoryJSONLD(cat, nil),
		"home":     HomeJSONLD([]*catalog.Category{cat}),
	} {
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, doc); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out := buf.String()
		body := strings.TrimSuffix(strings.TrimPrefix(out, `<script type="application/ld+json">`), "</script>")
		if strings.ContainsAny(body, "<>") {
			t.Errorf("%s: raw angle bracket in JSON-LD body: %s", name, body)
		}
		var v any
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Errorf("%s: body is not valid JSON: %v\n%s", name, err, body)
		}
	}
}

func TestSitemapURLs(t *testing.T) {
	c := testCatalog()
	build := day(2026, 12, 18)
	urls := SitemapURLs(c, build)

	got := map[string]time.Time{}
	var order []string
	for _, u := range urls {
		if _, dup := got[u.Loc]; dup {
			t.Errorf("duplicate loc %s", u.Loc)
		}
		got[u.Loc] = u.LastMod
		order = append(order, u.Loc)
	}

	wantOrder := []string{
		"https://awesome-go.com/",
		"https://awesome-go.com/web-frameworks/",
		"https://awesome-go.com/routers/",
		"https://awesome-go.com/tools/",
		"https://awesome-go.com/web-frameworks/gin-gonic-gin-github/",
		"https://awesome-go.com/routers/chi-go-chi-github/",
		"https://awesome-go.com/tools/cobra-spf13-github/",
		"https://awesome-go.com/new/",
		"https://awesome-go.com/ai/",
	}
	if strings.Join(order, "\n") != strings.Join(wantOrder, "\n") {
		t.Errorf("order:\n%s", strings.Join(order, "\n"))
	}

	wantMod := map[string]time.Time{
		"https://awesome-go.com/":                                     build,
		"https://awesome-go.com/web-frameworks/gin-gonic-gin-github/": day(2025, 6, 1), // last push
		"https://awesome-go.com/routers/chi-go-chi-github/":           day(2024, 3, 3), // added
		"https://awesome-go.com/tools/cobra-spf13-github/":            build,           // bad push, no added
		"https://awesome-go.com/web-frameworks/":                      day(2025, 6, 1), // own link
		"https://awesome-go.com/routers/":                             day(2025, 6, 1), // link to gin
		"https://awesome-go.com/tools/":                               build,           // fallback
		"https://awesome-go.com/new/":                                 day(2024, 3, 3), // newest added
		"https://awesome-go.com/ai/":                                  build,
	}
	for loc, want := range wantMod {
		if !got[loc].Equal(want) {
			t.Errorf("%s lastmod = %v, want %v", loc, got[loc], want)
		}
	}
	if _, has := got["https://awesome-go.com/compare/"]; has {
		t.Error("/compare/ must not be listed")
	}
}

func TestSitemapCategoryUsesDescendants(t *testing.T) {
	c := testCatalog()
	c.BySlug["web-frameworks"].Links = nil // only the child routers remains
	build := day(2026, 12, 18)
	for _, u := range SitemapURLs(c, build) {
		if u.Loc == "https://awesome-go.com/web-frameworks/" && !u.LastMod.Equal(day(2025, 6, 1)) {
			t.Errorf("parent lastmod = %v, want the child's newest date", u.LastMod)
		}
	}
}

func TestSitemapNewFallbackAndDuplicates(t *testing.T) {
	build := day(2026, 12, 18)
	p := &catalog.Project{Title: "a", Slug: "a", CategorySlug: "c"}
	noPath := &catalog.Project{Title: "no slug"}
	c := &catalog.Catalog{
		Categories: []*catalog.Category{{Title: "C", Slug: "c"}, {Title: "C again", Slug: "c"}},
		Projects:   []*catalog.Project{p, p, noPath},
	}
	urls := SitemapURLs(c, build)
	if len(urls) != 5 { // home, c, c/a, new, ai
		t.Fatalf("got %d urls: %v", len(urls), urls)
	}
	news := urls[len(urls)-2]
	if news.Loc != "https://awesome-go.com/new/" || !news.LastMod.Equal(build) {
		t.Errorf("new = %v", news)
	}
	last := urls[len(urls)-1]
	if last.Loc != "https://awesome-go.com/ai/" || !last.LastMod.Equal(build) {
		t.Errorf("ai = %v", last)
	}
}

func TestWriteSitemap(t *testing.T) {
	urls := []URL{
		{Loc: "https://awesome-go.com/", LastMod: day(2026, 12, 18)},
		{Loc: "https://awesome-go.com/a&b/<x>/"},
	}
	var buf bytes.Buffer
	if err := WriteSitemap(&buf, urls); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.HasPrefix(out, xml.Header) {
		t.Errorf("missing XML header: %q", out)
	}
	if !strings.Contains(out, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`) {
		t.Errorf("missing urlset namespace: %s", out)
	}
	if !strings.Contains(out, "<lastmod>2026-12-18</lastmod>") {
		t.Errorf("missing lastmod: %s", out)
	}
	if strings.Contains(out, "<x>") {
		t.Errorf("hostile loc not escaped: %s", out)
	}

	var set struct {
		URLs []struct {
			Loc     string `xml:"loc"`
			LastMod string `xml:"lastmod"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(buf.Bytes(), &set); err != nil {
		t.Fatalf("invalid XML: %v", err)
	}
	if len(set.URLs) != 2 || set.URLs[1].Loc != urls[1].Loc || set.URLs[1].LastMod != "" {
		t.Errorf("round trip = %+v", set.URLs)
	}
}

type failWriter struct{ after int }

func (f *failWriter) Write(p []byte) (int, error) {
	if f.after <= 0 {
		return 0, bytes.ErrTooLarge
	}
	f.after--
	return len(p), nil
}

func TestWriteSitemapWriteError(t *testing.T) {
	for after := 0; after < 3; after++ {
		if err := WriteSitemap(&failWriter{after: after}, []URL{{Loc: "https://awesome-go.com/"}}); err == nil {
			t.Errorf("after=%d: expected error", after)
		}
	}
}

func TestWriteRedirects(t *testing.T) {
	var buf bytes.Buffer
	err := WriteRedirects(&buf, []catalog.Redirect{
		{From: "/a/x/", To: "/b/x/"},
		{From: "/c/", To: "/d/", Code: 302, Force: true},
		{From: "/e/", To: "https://example.com/", Code: 308},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "/awesome-cloud-native / 302!\n" +
		"/awesome-go-fork / 302!\n" +
		"/middlewares/ /middleware/ 301\n" +
		"/middlewares/* /middleware/:splat 301\n" +
		"/actual-middlewares/ /actual-middleware/ 301\n" +
		"/actual-middlewares/* /actual-middleware/:splat 301\n" +
		"/libraries-for-creating-http-middlewares/ /libraries-for-creating-http-middleware/ 301\n" +
		"/libraries-for-creating-http-middlewares/* /libraries-for-creating-http-middleware/:splat 301\n" +
		"/a/x/ /b/x/ 301\n" +
		"/c/ /d/ 302!\n" +
		"/e/ https://example.com/ 308\n"
	if buf.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestWriteRedirectsRejectsHostileInput(t *testing.T) {
	var buf bytes.Buffer
	err := WriteRedirects(&buf, []catalog.Redirect{
		{From: "/ok/", To: "/fine/"},
		{From: "/a/\n/evil/ /pwn/ 301", To: "/x/"},
		{From: "/b/", To: "/x/\n/inject/ / 200"},
		{From: "/sp ace/", To: "/x/"},
		{From: "/tab/", To: "/x\t/"},
		{From: "", To: "/x/"},
		{From: "/empty-to/", To: ""},
		{From: "relative", To: "/x/"},
		{From: "/bad-code/", To: "/x/", Code: 200},
	})
	if err == nil {
		t.Fatal("expected an error for hostile entries")
	}
	for _, want := range []string{"/pwn/", "/inject/", "sp ace", "empty-to", "relative", "bad-code"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q: %v", want, err)
		}
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != len(StaticRedirects)+1 || lines[len(StaticRedirects)] != "/ok/ /fine/ 301" {
		t.Errorf("unexpected output:\n%s", buf.String())
	}
	for _, l := range lines {
		if len(strings.Fields(l)) != 3 {
			t.Errorf("malformed rule %q", l)
		}
	}
}

func TestWriteRedirectsWriteError(t *testing.T) {
	if err := WriteRedirects(&failWriter{}, nil); err == nil {
		t.Error("expected write error")
	}
}

func TestSitemapLastModDoesNotPredateListing(t *testing.T) {
	c := testCatalog()
	chi := c.Projects[1]
	chi.AddedAt = day(2026, 2, 10)
	chi.Meta = &catalog.RepoMeta{LastPush: "2025-01-01"}

	got := make(map[string]time.Time)
	for _, u := range SitemapURLs(c, day(2026, 3, 1)) {
		got[u.Loc] = u.LastMod
	}
	for _, path := range []string{chi.Path(), "/routers/", "/web-frameworks/"} {
		if mod := got[catalog.BaseURL+path]; !mod.Equal(chi.AddedAt) {
			t.Errorf("%s lastmod = %v, want listing date %v", path, mod, chi.AddedAt)
		}
	}
}
