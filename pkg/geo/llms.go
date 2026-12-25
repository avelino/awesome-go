package geo

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/avelino/awesome-go/pkg/catalog"
)

const summaryLine = "A curated list of awesome Go frameworks, libraries and software."

const repoURL = "https://github.com/avelino/awesome-go"

// curationCriteria summarizes the quality standards of CONTRIBUTING.md.
const curationCriteria = `## Curation criteria

- At least 5 months of history since the first commit.
- An open source license.
- A go.mod file and at least one SemVer release (vX.Y.Z).
- Documentation in English: README and pkg.go.dev doc comments.
- Test coverage of at least 80%, or 90% for data related packages, when testable.
- Actively maintained, or issues and pull requests answered within about 2 weeks.
`

// WriteLLMs writes llms.txt: a short Markdown guide to the site with links
// to the machine-readable data and to every category.
func WriteLLMs(w io.Writer, c *catalog.Catalog, build time.Time) error {
	var b strings.Builder

	b.WriteString("# Awesome Go\n\n")
	b.WriteString("> " + summaryLine + "\n\n")
	b.WriteString("## About\n\n")
	fmt.Fprintf(&b, "%s The site is generated from the README.md of %s and is community curated: "+
		"every entry is added by pull request. Built on %s.\n\n",
		c.Definition(), repoURL, build.UTC().Format("2006-01-02"))

	b.WriteString(curationCriteria)

	b.WriteString("\n## Status labels\n\n")
	for _, s := range catalog.Statuses {
		fmt.Fprintf(&b, "- %s: %s.\n", s.Label, s.Meaning)
	}

	b.WriteString("\n## Pages\n\n")
	for _, p := range []struct{ title, path, desc string }{
		{"Home", "/", "search and browse the catalog"},
		{"New packages", "/new/", "recently added packages"},
		{"For AI agents", "/ai/", "MCP server setup and data endpoints"},
	} {
		fmt.Fprintf(&b, "- [%s](%s%s): %s\n", p.title, catalog.BaseURL, p.path, p.desc)
	}

	b.WriteString("\n## Machine-readable data\n\n")
	for _, d := range []struct{ title, path, desc string }{
		{"Full catalog", "/llms-full.txt", "every category and package in Markdown"},
		{"Packages JSON", "/api/packages.json", "all packages with repository metadata"},
		{"Categories JSON", "/api/categories.json", "all categories with package counts"},
		{"New packages feed", "/new/feed.xml", "RSS feed of recently added packages"},
		{"Sitemap", "/sitemap.xml", "every page of the site"},
		{"MCP endpoint", "/mcp", "read-only Model Context Protocol server (Streamable HTTP, no auth), setup guide at " + catalog.BaseURL + "/ai/"},
	} {
		fmt.Fprintf(&b, "- [%s](%s%s): %s\n", d.title, catalog.BaseURL, d.path, d.desc)
	}

	b.WriteString("\n## Categories\n\n")
	for _, cat := range c.Categories {
		fmt.Fprintf(&b, "%s- [%s](%s/%s/): %s\n",
			indent(cat), mdText(cat.Title), catalog.BaseURL, cat.Slug, plural(cat.Total(), "package"))
	}

	b.WriteString("\n## Source\n\n")
	fmt.Fprintf(&b, "- [GitHub repository](%s): README.md and site generator\n", repoURL)
	fmt.Fprintf(&b, "- [Contribution guidelines](%s/blob/main/CONTRIBUTING.md): how entries are accepted\n", repoURL)

	return write(w, b.String())
}

// WriteLLMsFull writes llms-full.txt: the whole catalog in Markdown, grouped
// by category. Unknown metadata is omitted.
func WriteLLMsFull(w io.Writer, c *catalog.Catalog) error {
	var b strings.Builder

	b.WriteString("# Awesome Go\n\n")
	b.WriteString("> " + summaryLine + "\n\n")
	b.WriteString("Generated from https://github.com/avelino/awesome-go. Package pages: https://awesome-go.com/.\n")

	for _, cat := range c.Categories {
		fmt.Fprintf(&b, "\n%s %s\n\n", strings.Repeat("#", clamp(cat.Level, 2, 4)), oneLine(cat.Title))
		if desc := oneLine(cat.Description); desc != "" {
			b.WriteString(desc + "\n\n")
		}
		for _, l := range cat.Links {
			writeLink(&b, l)
		}
	}

	return write(w, b.String())
}

func writeLink(b *strings.Builder, l catalog.Link) {
	target := l.URL
	if p := l.Path(); p != "" {
		target = catalog.BaseURL + p
	}
	fmt.Fprintf(b, "- [%s](%s)", mdText(l.Title), mdURL(target))
	if s := oneLine(l.Summary()); s != "" {
		b.WriteString(": " + s)
	}
	b.WriteByte('\n')

	p := l.Project
	if p == nil || p.Meta == nil {
		return
	}
	fields := []string{"Repo: " + p.URL}
	if p.Meta.Stars > 0 {
		fields = append(fields, fmt.Sprintf("Stars: %d", p.Meta.Stars))
	}
	if p.Meta.License != "" {
		fields = append(fields, "License: "+oneLine(p.Meta.License))
	}
	if p.Meta.LastPush != "" {
		fields = append(fields, "Last push: "+oneLine(p.Meta.LastPush))
	}
	if s := p.StatusOrUnknown(); s != catalog.StatusUnknown {
		fields = append(fields, "Status: "+s)
	}
	b.WriteString("  - " + strings.Join(fields, " | ") + "\n")
}

// indent is two spaces per level below the top-level headings.
func indent(cat *catalog.Category) string {
	return strings.Repeat("  ", clamp(cat.Level, 2, 4)-2)
}

func clamp(n, lo, hi int) int { return min(max(n, lo), hi) }

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// oneLine collapses all whitespace, newlines included, into single spaces
// and drops the remaining control characters.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// mdURL makes s safe as the destination of a Markdown link.
func mdURL(s string) string {
	return strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29").Replace(oneLine(s))
}

// mdText makes s safe as the text of a Markdown link.
func mdText(s string) string {
	return strings.NewReplacer("[", `\[`, "]", `\]`).Replace(oneLine(s))
}

func write(w io.Writer, s string) error {
	if _, err := io.WriteString(w, s); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}
