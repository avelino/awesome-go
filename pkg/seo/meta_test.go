package seo

import (
	"strings"
	"testing"

	"github.com/avelino/awesome-go/pkg/catalog"
)

func category(title, slug, desc string, links int) *catalog.Category {
	return &catalog.Category{Title: title, Slug: slug, Description: desc, Links: make([]catalog.Link, links)}
}

func TestCategoryTitle(t *testing.T) {
	long := strings.Repeat("x", 40)
	tests := []struct {
		c    *catalog.Category
		want string
	}{
		{category("ORM", "orm", "", 1), "ORM: 1 Go package | Awesome Go"},
		{category("Meetups", "meetups", "", 3), "Meetups: 3 Go resources | Awesome Go"},
		{category(long, "x", "", 3), long + ": 3 Go packages"},
		{category(long+long, "x", "", 3), long + long[:20]},
	}
	for _, tt := range tests {
		if got := CategoryTitle(tt.c); got != tt.want {
			t.Errorf("CategoryTitle(%q) = %q, want %q", tt.c.Title, got, tt.want)
		}
	}
}

func TestCategoryDescription(t *testing.T) {
	tests := []struct {
		c      *catalog.Category
		prefix string
	}{
		{category("ORM", "orm", "", 12), "Go ORM libraries and tools. Compare 12 curated Go packages"},
		{category("Go Tools", "go-tools", "", 12), "Go Tools libraries and tools. Compare"},
		{category("Meetups", "meetups", "", 1), "Meetups for Go developers. 1 curated resource on Awesome Go"},
		{category("ORM", "orm", "Libraries\nfor  mapping", 12), "Libraries for mapping. Compare"},
		{category("ORM", "orm", strings.Repeat("word ", 60), 12), "word word"},
	}
	for _, tt := range tests {
		got := CategoryDescription(tt.c)
		if !strings.HasPrefix(got, tt.prefix) || length(got) > maxDescription || strings.Contains(got, "\n") {
			t.Errorf("CategoryDescription(%q) = %q (%d)", tt.c.Title, got, length(got))
		}
	}
}

func TestCategoryDefinitionLength(t *testing.T) {
	withMeta := category("ORM", "orm", "Libraries for mapping.", 1)
	withMeta.Links[0].Project = &catalog.Project{Meta: &catalog.RepoMeta{}, Status: catalog.StatusActive}

	for _, c := range []*catalog.Category{
		category("ORM", "orm", "", 12),
		category("Maps", "maps", strings.Repeat("word ", 19), 1),
		category("Long", "long", strings.Repeat("word ", 90), 3),
		withMeta,
	} {
		got := CategoryDefinition(c)
		if n := words(got); n < minDefinitionWords || n > maxDefinitionWords {
			t.Errorf("%q has %d words: %s", c.Title, n, got)
		}
		if known := c == withMeta; strings.Contains(got, "Active entries") != known {
			t.Errorf("%q active sentence: %s", c.Title, got)
		}
	}
}

func TestPackageDescription(t *testing.T) {
	p := &catalog.Project{Title: "x", Owner: "o", Repo: "x", CategoryTitle: "ORM"}
	if got := PackageDescription(p); got != "x (o/x) in ORM on Awesome Go." {
		t.Errorf("empty description = %q", got)
	}
	p.Description = "A\nlibrary."
	if got := PackageDescription(p); got != "A library. - Curated Go library in ORM." {
		t.Errorf("description = %q", got)
	}
}

func TestPackageTitlesAreUniqueAndShort(t *testing.T) {
	project := func(slug, title, owner string) *catalog.Project {
		return &catalog.Project{Slug: slug, Title: title, Owner: owner, Repo: title, CategorySlug: "orm", CategoryTitle: "ORM"}
	}
	long := strings.Repeat("y", 70)
	projects := []*catalog.Project{
		project("a", "db", "one"), project("b", "db", "two"),
		project("c", "solo", "me"), project("d", long, "me"), project("e", long, "me"),
	}

	titles := PackageTitles(projects, []string{"solo - ORM - Awesome Go"})

	if titles["a"] != "db (one/db) - ORM | Awesome Go" || titles["c"] != "solo - ORM" {
		t.Errorf("titles = %v", titles)
	}
	seen := map[string]bool{}
	for slug, title := range titles {
		if seen[title] || length(title) > maxTitle {
			t.Errorf("%s: bad title %q", slug, title)
		}
		seen[title] = true
	}
}

func TestFAQ(t *testing.T) {
	faq := FAQ(10, 2)
	if len(faq) != 5 || !strings.HasPrefix(faq[0].Answer, catalog.DefinitionSentence(10, 2)) {
		t.Errorf("faq = %v", faq)
	}
	for _, s := range catalog.Statuses {
		if !strings.Contains(faq[2].Answer, s.Label) {
			t.Errorf("status %s is not explained", s.Label)
		}
	}
}

func TestPageJSONLD(t *testing.T) {
	for typ, doc := range map[string]any{
		"CollectionPage": NewPageJSONLD(testCatalog().Projects),
		"WebPage":        AIPageJSONLD(),
	} {
		m := asMap(t, doc)
		graphNode(t, m, typ)
		graphNode(t, m, "BreadcrumbList")
	}
	graphNode(t, asMap(t, NewPageJSONLD(nil)), "CollectionPage")

	home := asMap(t, HomeJSONLD(nil, FAQ(1, 1)))
	graphNode(t, home, "Organization")
	graphNode(t, home, "FAQPage")

	sub := &catalog.Project{Title: "x", ParentSlug: "database", ParentTitle: "Database", CategorySlug: "caches"}
	crumbs := graphNode(t, asMap(t, ProjectJSONLD(sub)), "BreadcrumbList")
	if n := len(crumbs["itemListElement"].([]any)); n != 4 {
		t.Errorf("subcategory package has %d crumbs, want 4", n)
	}
}
