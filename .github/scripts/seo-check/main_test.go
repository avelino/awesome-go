package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var categoryDesc = strings.Repeat("d", 120)

func html(kind, rel, title, desc, head, body string) string {
	u, _ := pageURL(rel)
	return `<!DOCTYPE html><html lang="en"><head><title>` + title + `</title>` +
		`<meta name="description" content="` + desc + `">` +
		`<meta property="og:image" content="https://awesome-go.com/assets/og-default.png">` +
		`<meta name="twitter:image" content="https://awesome-go.com/assets/og-default.png">` +
		`<link rel="canonical" href="` + u + `">` + head + `</head>` +
		`<body data-page="` + kind + `"><main><h1>H</h1>` + body + `</main></body></html>`
}

func validSite() map[string]string {
	ld := `<script type="application/ld+json">{"@graph":[{"@type":"WebSite"},` +
		`{"@type":"FAQPage","mainEntity":[{"@type":"Question","name":"Why?",` +
		`"acceptedAnswer":{"@type":"Answer","text":"Because."}}]}]}</script>`
	faq := `<section id="faq"><h2>FAQ</h2><h3> Why? </h3><p> Because. </p></section>`
	notFound := strings.Replace(
		html("", "404.html", "Not found", "Missing page", `<meta name="robots" content="noindex">`, ""),
		`<link rel="canonical" href="">`, "", 1)
	return map[string]string{
		"index.html":     html("home", "index.html", "Home", "Home page", ld, faq),
		"a/index.html":   html("category", "a/index.html", "A", categoryDesc, "", `<a href="/b/">B</a>`),
		"b/index.html":   html("category", "b/index.html", "B", "e"+categoryDesc, "", `<a href="/a/">A</a>`),
		"a/p/index.html": html("project", "a/p/index.html", "P", "Project", "", ""),
		"compare/index.html": html("", "compare/index.html", "Compare", "Compare them",
			`<meta name="robots" content="noindex,follow">`, ""),
		"404.html": notFound,
		"sitemap.xml": `<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
			`<url><loc>https://awesome-go.com/</loc></url>` +
			`<url><loc>https://awesome-go.com/a/</loc></url>` +
			`<url><loc>https://awesome-go.com/b/</loc></url>` +
			`<url><loc>https://awesome-go.com/a/p/</loc></url></urlset>`,
		"llms.txt": "[home](https://awesome-go.com/) [a](https://awesome-go.com/a/) " +
			"[mcp](https://awesome-go.com/mcp) see https://awesome-go.com/llms.txt.",
		"favicon.ico":           "x",
		"assets/og-default.png": "x",
	}
}

func run(t *testing.T, files map[string]string) []violation {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	found, err := check(dir)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestValidSite(t *testing.T) {
	if found := run(t, validSite()); len(found) != 0 {
		t.Fatalf("unexpected violations: %v", found)
	}
}

func TestViolations(t *testing.T) {
	long := strings.Repeat("é", 61)
	tests := []struct {
		name, file, old, new, want string
	}{
		{"lang", "a/p/index.html", `lang="en"`, `lang="pt"`, "html lang"},
		{"two h1", "a/p/index.html", "<h1>H</h1>", "<h1>H</h1><h1>I</h1>", "2 h1 elements"},
		{"no h1", "a/p/index.html", "<h1>H</h1>", "", "0 h1 elements"},
		{"empty title", "a/p/index.html", "<title>P</title>", "<title> </title>", "empty title"},
		{"empty description", "a/p/index.html", `content="Project"`, `content=""`, "empty meta description"},
		{"newline", "a/p/index.html", `content="Project"`, "content=\"Pro\nject\"", "newline in meta"},
		{"duplicate title", "a/p/index.html", "<title>P</title>", "<title>A</title>", "duplicate title"},
		{"bad ld+json", "a/p/index.html", "</head>", `<script type="application/ld+json">{</script></head>`, "invalid ld+json"},
		{"no og image", "a/p/index.html", `property="og:image"`, `property="x"`, "missing og:image"},
		{"no twitter image", "a/p/index.html", `name="twitter:image"`, `name="x"`, "missing twitter:image"},
		{"relative image", "a/p/index.html", `content="https://awesome-go.com/assets`, `content="/assets`, "is not absolute"},
		{"image without file", "a/p/index.html", "og-default.png", "none.png", "has no file"},
		{"keywords", "a/p/index.html", "</head>", `<meta name="keywords" content="go"></head>`, "meta keywords"},
		{"no canonical", "a/p/index.html", `rel="canonical"`, `rel="x"`, "0 canonical"},
		{"two canonicals", "a/p/index.html", "</head>", `<link rel="canonical" href="x"></head>`, "2 canonical"},
		{"wrong canonical", "a/p/index.html", `/a/p/">`, `/a/p">`, `canonical "https`},
		{"noindex canonical", "compare/index.html", `/compare/">`, `/compare.html">`, `canonical "https`},
		{"long home title", "index.html", "<title>Home", "<title>" + long, "title has 61 runes"},
		{"long category title", "a/index.html", "<title>A", "<title>" + long, "title has 61 runes"},
		{"long project title", "a/p/index.html", "<title>P", "<title>" + long, "title has 61 runes"},
		{"short category description", "a/index.html", categoryDesc, strings.Repeat("d", 109), "has 109 runes"},
		{"long category description", "a/index.html", categoryDesc, strings.Repeat("d", 159), "has 159 runes"},
		{"duplicate category description", "b/index.html", "e" + categoryDesc, categoryDesc, "duplicate category description"},
		{"faq mismatch", "index.html", "<p> Because. </p>", "<p>Because!</p>", "differs from visible"},
		{"faq two answers", "index.html", "<p> Because. </p>", "<p>Because.</p><p>More</p>", "malformed #faq"},
		{"faq missing", "index.html", `"FAQPage"`, `"Other"`, "no FAQPage"},
		{"category link", "a/index.html", `href="/b/"`, `href="/a/"`, "no link to another category"},
		{"404 indexable", "404.html", "noindex", "index", "404 page is indexable"},
		{"not in sitemap", "sitemap.xml", "<url><loc>https://awesome-go.com/a/p/</loc></url>", "", "not in sitemap"},
		{"extra sitemap entry", "sitemap.xml", "</urlset>", "<url><loc>https://awesome-go.com/compare/</loc></url></urlset>", "not an indexable page"},
		{"bad sitemap", "sitemap.xml", "</urlset>", "", "invalid XML"},
		{"broken llms link", "llms.txt", "/a/)", "/zz/)", "broken link"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := validSite()
			if !strings.Contains(files[tt.file], tt.old) {
				t.Fatalf("%q not found in %s", tt.old, tt.file)
			}
			files[tt.file] = strings.Replace(files[tt.file], tt.old, tt.new, 1)
			assertViolation(t, run(t, files), tt.want)
		})
	}
}

func TestMissingFiles(t *testing.T) {
	for _, name := range []string{"index.html", "sitemap.xml", "404.html", "favicon.ico", "llms.txt"} {
		t.Run(name, func(t *testing.T) {
			files := validSite()
			delete(files, name)
			assertViolation(t, run(t, files), name+": missing")
		})
	}
}

func assertViolation(t *testing.T, found []violation, want string) {
	t.Helper()
	for _, v := range found {
		if strings.Contains(v.String(), want) {
			return
		}
	}
	t.Fatalf("no violation containing %q in %v", want, found)
}
