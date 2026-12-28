package catalog

import (
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
)

const fixture = `<h1 id="awesome-go">Awesome Go</h1>
<h2 id="contents">Contents</h2>
<details><summary>Expand contents</summary><ul>
<li><a href="#awesome-go">Awesome Go</a><ul>
<li><a href="#contents">Contents</a></li>
<li><a href="#database">Database</a><ul>
<li><a href="#caches">Caches</a></li>
<li><a href="#drivers">Drivers</a><ul><li><a href="#sql">SQL</a></li></ul></li>
</ul></li>
<li><a href="#empty">Empty</a></li>
<li><a href="#external">External</a></li>
</ul></li></ul></details>
<h2 id="database">Database</h2>
<ul><li><a href="https://github.com/own/parent-lib">parent-lib</a> - Parent level.</li></ul>
<p><strong><a href="#contents">back to top</a></strong></p>
<h3 id="caches">Caches</h3>
<p>Expiring stores.</p>
<ul>
<li><a href="https://github.com/a/cache">cache</a> - A cache.</li>
<li><a href="https://gitlab.com/g/s/lab">lab</a> - Hosted on GitLab.</li>
</ul>
<h3 id="drivers">Drivers</h3>
<ul><li><a href="https://github.com/a/driver">driver</a> - A driver.</li></ul>
<h4 id="sql">SQL</h4>
<ul><li><a href="https://github.com/a/sqlx">sqlx</a> - A SQL helper.</li></ul>
<h2 id="empty">Empty</h2>
<p>Nothing here.</p>
<h2 id="external">External</h2>
<ul><li><a href="https://example.com/doc">doc</a> - Not a forge project.</li></ul>`

func parse(t *testing.T, html string) *Catalog {
	t.Helper()

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(doc)
	if err != nil {
		t.Fatal(err)
	}

	return c
}

func TestParseHierarchyAndOwnLinks(t *testing.T) {
	c := parse(t, fixture)

	var slugs []string
	for _, cat := range c.Categories {
		slugs = append(slugs, cat.Slug)
	}
	if got, want := strings.Join(slugs, ","), "database,caches,drivers,sql,external"; got != want {
		t.Fatalf("categories = %s, want %s", got, want)
	}

	db := c.BySlug["database"]
	if len(db.Links) != 1 || len(db.Children) != 2 || db.Level != 2 || db.Parent != "" {
		t.Errorf("database = %+v", db)
	}
	if got := db.Total(); got != 5 {
		t.Errorf("database total = %d, want 5", got)
	}
	if c.BySlug["sql"].Parent != "drivers" || c.BySlug["sql"].Level != 4 {
		t.Errorf("sql = %+v", c.BySlug["sql"])
	}
	if c.BySlug["caches"].Description != "Expiring stores." {
		t.Errorf("caches description = %q", c.BySlug["caches"].Description)
	}
	if got := len(c.TopLevel()); got != 2 {
		t.Errorf("top level = %d, want 2", got)
	}
}

func TestParseProjectsAndRedirects(t *testing.T) {
	c := parse(t, fixture)

	if len(c.Projects) != 5 {
		t.Fatalf("projects = %d, want 5", len(c.Projects))
	}

	p := c.Projects[1]
	if p.Path() != "/caches/cache-a-github/" || p.Description != "A cache." || p.OwnerRepo() != "a/cache" {
		t.Errorf("project = %+v", p)
	}
	if got := p.CanonicalURL(); got != "https://awesome-go.com/caches/cache-a-github/" {
		t.Errorf("canonical = %s", got)
	}
	if lab := c.Projects[2]; lab.Host != "gitlab" || lab.Owner != "g/s" {
		t.Errorf("gitlab project = %+v", lab)
	}
	if len(p.Related) != 1 || p.Related[0].Path() == "" {
		t.Errorf("related = %+v", p.Related)
	}

	link := c.BySlug["caches"].Links[0]
	if link.Path() != p.Path() || link.Project != p || link.OwnerRepo() != "a/cache" {
		t.Errorf("link = %+v", link)
	}
	ext := c.BySlug["external"].Links[0]
	if ext.Path() != "" || ext.Status() != StatusUnknown || ext.Stars() != 0 || ext.OwnerRepo() != "" {
		t.Errorf("external link = %+v", ext)
	}

	want := map[string]string{
		"/database/cache-a-github/": "/caches/cache-a-github/",
		"/database/sqlx-a-github/":  "/sql/sqlx-a-github/",
		"/caches/sqlx-a-github/":    "/sql/sqlx-a-github/",
		"/drivers/sqlx-a-github/":   "/sql/sqlx-a-github/",
	}
	got := make(map[string]string)
	for i, r := range c.Redirects {
		got[r.From] = r.To
		if r.Code != 301 || r.From == r.To {
			t.Errorf("bad redirect %+v", r)
		}
		if i > 0 && c.Redirects[i-1].From >= r.From {
			t.Errorf("redirects not sorted at %d", i)
		}
	}
	for from, to := range want {
		if got[from] != to {
			t.Errorf("redirect %s = %q, want %q", from, got[from], to)
		}
	}
	if _, ok := got["/database/parent-lib-own-github/"]; ok {
		t.Error("canonical URL must not redirect")
	}
}

func TestParseDuplicateProjectKeepsFirst(t *testing.T) {
	c := parse(t, `<h2 id="contents">Contents</h2>
<ul><li><a href="#awesome-go">Awesome Go</a><ul><li><a href="#a">A</a></li><li><a href="#b">B</a></li></ul></li></ul>
<h2 id="a">A</h2><ul><li><a href="https://github.com/x/y">y</a> - One.</li></ul>
<h2 id="b">B</h2><ul><li><a href="https://github.com/x/y">y</a> - Two.</li></ul>`)

	if len(c.Projects) != 1 || c.Projects[0].CategorySlug != "a" {
		t.Fatalf("projects = %+v", c.Projects)
	}
	if got := c.BySlug["b"].Links[0].Path(); got != "/a/y-x-github/" {
		t.Errorf("second link path = %s", got)
	}
}

func TestParseWithoutCategories(t *testing.T) {
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<h1>x</h1>`))
	if _, err := Parse(doc); err == nil {
		t.Error("expected an error without categories")
	}
}

func TestParseSkipsCategoryWithoutSlug(t *testing.T) {
	c := parse(t, `<h2 id="contents">Contents</h2>
<ul><li><a href="#a">A</a></li><li><a href="#emoji">🚀</a></li></ul>
<h2 id="a">A</h2>
<ul><li><a href="https://github.com/x/y">y</a> - Y.</li></ul>
<h2 id="emoji">🚀</h2>
<ul><li><a href="https://github.com/acme/demo">demo</a> - Demo.</li></ul>`)

	if len(c.Categories) != 1 || c.Categories[0].Slug != "a" {
		t.Errorf("categories = %+v, want only a", c.Categories)
	}
	if len(c.Projects) != 1 || c.Projects[0].Path() != "/a/y-x-github/" {
		t.Errorf("projects = %+v, want only /a/y-x-github/", c.Projects)
	}
}

func TestExtractCategoryErrors(t *testing.T) {
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<h1 id="t">T</h1><ul><li><a href="https://a.b">a</a></li></ul><h2 id="e">E</h2><h2 id="n">N</h2><h2 id="emoji">🚀</h2><ul><li><a href="https://a.b">a</a></li></ul>`))
	for _, sel := range []string{"#t", "#e", "#missing", "#emoji"} {
		if _, err := ExtractCategory(doc, sel); err == nil {
			t.Errorf("ExtractCategory(%s) should fail", sel)
		}
	}
}

func TestLinkReferralURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://example.com/":       "https://example.com/?utm_campaign=awesomego&utm_medium=referral&utm_source=awesomego",
		"https://example.com/?a=1":   "https://example.com/?a=1&utm_campaign=awesomego&utm_medium=referral&utm_source=awesomego",
		"https://example.com/x#frag": "https://example.com/x?utm_campaign=awesomego&utm_medium=referral&utm_source=awesomego#frag",
		"://bad":                     "://bad",
	} {
		if got := (Link{URL: in}).ReferralURL(); got != want {
			t.Errorf("ReferralURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseRepoURL(t *testing.T) {
	for _, tc := range []struct {
		url, host, owner, repo string
		ok                     bool
	}{
		{"https://github.com/foo/bar", "github", "foo", "bar", true},
		{"https://gitlab.com/group/sub/bar/-/tree/main", "gitlab", "group/sub", "bar", true},
		{"https://github.com/foo", "", "", "", false},
		{"https://gitlab.com/foo", "", "", "", false},
		{"https://example.com/foo/bar", "", "", "", false},
		{"://bad", "", "", "", false},
	} {
		host, owner, repo, ok := ParseRepoURL(tc.url)
		if host != tc.host || owner != tc.owner || repo != tc.repo || ok != tc.ok {
			t.Errorf("ParseRepoURL(%q) = %q %q %q %v", tc.url, host, owner, repo, ok)
		}
	}
}

func TestStatusBoundaries(t *testing.T) {
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		meta *RepoMeta
		want string
	}{
		{nil, StatusUnknown},
		{&RepoMeta{}, StatusUnknown},
		{&RepoMeta{LastPush: "garbage"}, StatusUnknown},
		{&RepoMeta{Archived: true}, StatusArchived},
		{&RepoMeta{Archived: true, LastPush: "2026-06-01"}, StatusArchived},
		{&RepoMeta{LastPush: "2026-06-15"}, StatusActive},
		{&RepoMeta{LastPush: "2025-06-15"}, StatusActive},
		{&RepoMeta{LastPush: "2025-06-14"}, StatusQuiet},
		{&RepoMeta{LastPush: "2024-06-15"}, StatusQuiet},
		{&RepoMeta{LastPush: "2024-06-14"}, StatusStale},
	} {
		if got := Status(tc.meta, now); got != tc.want {
			t.Errorf("Status(%+v) = %s, want %s", tc.meta, got, tc.want)
		}
	}
}

func TestEnrichAlternatives(t *testing.T) {
	c := &Catalog{}
	add := func(title, cat string, meta *RepoMeta) *Project {
		p := &Project{Title: title, Slug: title, CategorySlug: cat, Meta: meta}
		c.Projects = append(c.Projects, p)
		return p
	}
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)

	old := add("old", "x", &RepoMeta{LastPush: "2020-01-01", Stars: 99999})
	gone := add("gone", "x", &RepoMeta{Archived: true})
	for i, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		add(name, "x", &RepoMeta{LastPush: "2026-06-01", Stars: 10 + i%2})
	}
	add("other", "y", &RepoMeta{LastPush: "2026-06-01", Stars: 1000})
	quiet := add("quiet", "x", &RepoMeta{LastPush: "2025-01-01"})
	unknown := add("unknown", "x", nil)

	c.Enrich(now)

	if len(old.Alternatives) != MaxAlternatives {
		t.Fatalf("alternatives = %d, want %d", len(old.Alternatives), MaxAlternatives)
	}
	var names []string
	for _, a := range old.Alternatives {
		names = append(names, a.Title)
	}
	// Eleven stars first (b, d, f), then ten by title.
	if got := strings.Join(names, ","); got != "b,d,f,a,c" {
		t.Errorf("alternatives order = %s", got)
	}
	if len(gone.Alternatives) != MaxAlternatives || gone.Status != StatusArchived {
		t.Errorf("archived project: %+v", gone)
	}
	if quiet.Alternatives != nil || unknown.Alternatives != nil || unknown.Status != StatusUnknown {
		t.Error("only archived and stale projects get alternatives")
	}
}

func TestCleanSummary(t *testing.T) {
	for _, tc := range []struct{ title, text, want string }{
		{"gob", "gob - Build tool.", "Build tool."},
		{"gob", "gob", ""},
		{"gob", " gob - ", ""},
		{"gob", "gobbler - Not a prefix match.", "gobbler - Not a prefix match."},
		{"gob", "Something else", "Something else"},
		{"", "text", "text"},
	} {
		if got := CleanSummary(tc.title, tc.text); got != tc.want {
			t.Errorf("CleanSummary(%q, %q) = %q, want %q", tc.title, tc.text, got, tc.want)
		}
	}
}

func TestNilSafeProjectHelpers(t *testing.T) {
	var p *Project
	if p.Stars() != 0 || p.License() != "" || p.LastPush() != "" || p.Archived() || p.OwnerRepo() != "" ||
		p.Added() != "" || p.Path() != "" || p.StatusOrUnknown() != StatusUnknown {
		t.Error("nil project helpers must return zero values")
	}

	p = &Project{Slug: "s", CategorySlug: "c", Owner: "o", Repo: "r", Status: StatusActive,
		AddedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		Meta:    &RepoMeta{Stars: 3, License: "MIT", LastPush: "2026-01-01", Archived: true}}
	l := p.Link()
	if l.Stars() != 3 || l.License() != "MIT" || l.LastPush() != "2026-01-01" || !l.Archived() ||
		l.Added() != "2026-01-02" || l.Status() != StatusActive || l.Path() != "/c/s/" {
		t.Errorf("link = %+v", l)
	}
}

// twoCategories renders a README with the categories "a" and "b" and their list items.
func twoCategories(a, b string) string {
	return `<h2 id="contents">Contents</h2>
<ul><li><a href="#awesome-go">Awesome Go</a><ul><li><a href="#a">A</a></li><li><a href="#b">B</a></li></ul></li></ul>
<h2 id="a">A</h2><ul>` + a + `</ul>
<h2 id="b">B</h2><ul>` + b + `</ul>`
}

func item(url string) string { return `<li><a href="` + url + `">lib</a> - Lib.</li>` }

func TestParseRejectsSlugCollision(t *testing.T) {
	for _, tc := range []struct{ name, first, second string }{
		{"github", "https://github.com/gin-gonic/gin", "https://github.com/gonic/gin-gin"},
		{"gitlab nested group", "https://gitlab.com/group/sub/tool", "https://gitlab.com/groupsub/tool"},
		{"unicode", "https://github.com/foo/café", "https://github.com/foo/cafe"},
	} {
		for placement, html := range map[string]string{
			"same category":    twoCategories(item(tc.first)+item(tc.second), ""),
			"other categories": twoCategories(item(tc.first), item(tc.second)),
		} {
			t.Run(tc.name+" "+placement, func(t *testing.T) {
				doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
				if err != nil {
					t.Fatal(err)
				}

				c, err := Parse(doc)
				if err == nil {
					t.Fatalf("expected a collision error, got projects %+v and redirects %+v", c.Projects, c.Redirects)
				}
				if c != nil {
					t.Errorf("catalog = %+v, want nil", c)
				}
				for _, want := range []string{tc.first, tc.second} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error %q does not name %s", err, want)
					}
				}
			})
		}
	}
}

func TestParseRedirectsOnlyToTheSameRepository(t *testing.T) {
	// Nested items are legacy links without a project page of their own.
	nested := func(url string) string {
		return `<li><a href="https://example.com/">doc</a><ul>` + item(url) + `</ul></li>`
	}
	c := parse(t, twoCategories(
		item("https://github.com/gin-gonic/gin"),
		nested("https://github.com/gonic/gin-gin")+nested("https://github.com/Gin-Gonic/Gin"),
	))
	want := Redirect{From: "/b/gin-gin-gonic-github/", To: "/a/gin-gin-gonic-github/", Code: 301}
	if len(c.Redirects) != 1 || c.Redirects[0] != want {
		t.Errorf("redirects = %+v, want only %+v", c.Redirects, want)
	}

	c = parse(t, twoCategories(
		item("https://github.com/gin-gonic/gin"),
		nested("https://github.com/gonic/gin-gin"),
	))
	if len(c.Redirects) != 0 {
		t.Errorf("redirects = %+v, want none", c.Redirects)
	}
}

func TestParseSameRepositorySharesProject(t *testing.T) {
	c := parse(t, twoCategories(item("https://github.com/x/y"), item("https://github.com/X/Y")))

	if len(c.Projects) != 1 {
		t.Fatalf("projects = %+v, want one", c.Projects)
	}
	for _, cat := range []string{"a", "b"} {
		link := c.BySlug[cat].Links[0]
		if link.Project != c.Projects[0] || link.Path() != "/a/y-x-github/" {
			t.Errorf("link in %s = %+v", cat, link)
		}
	}
}
