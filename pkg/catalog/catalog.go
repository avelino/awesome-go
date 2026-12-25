// Package catalog turns the rendered README into a typed model of categories,
// projects and legacy URL redirects.
package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/avelino/awesome-go/pkg/slug"
)

// RepoMeta holds metadata fetched from the GitHub/GitLab API.
type RepoMeta struct {
	Stars      int      `json:"stars"`
	Forks      int      `json:"forks"`
	License    string   `json:"license"`
	Language   string   `json:"language"`
	Topics     []string `json:"topics"`
	LastPush   string   `json:"last_push"`
	OpenIssues int      `json:"open_issues"`
	Archived   bool     `json:"archived"`
	FetchedAt  string   `json:"fetched_at"`
}

// Link is one entry of a category list.
type Link struct {
	Title       string
	URL         string
	Description string // the whole <li> text, "Title - summary."
	ProjectSlug string // non-empty if a project page exists, then the link is internal
	// ProjectCategorySlug is the category of the canonical project page.
	ProjectCategorySlug string
	Project             *Project
}

// ReferralURL adds the category page's referral parameters to an external link.
func (l Link) ReferralURL() string {
	u, err := url.Parse(l.URL)
	if err != nil {
		return l.URL
	}
	if u.RawQuery != "" {
		u.RawQuery += "&"
	}
	u.RawQuery += "utm_campaign=awesomego&utm_medium=referral&utm_source=awesomego"
	return u.String()
}

// Summary is the description without the duplicated leading "Title - ".
func (l Link) Summary() string { return CleanSummary(l.Title, l.Description) }

// Path is the canonical internal path of the project, empty for external links.
func (l Link) Path() string {
	if l.ProjectSlug == "" || l.ProjectCategorySlug == "" {
		return ""
	}
	return "/" + l.ProjectCategorySlug + "/" + l.ProjectSlug + "/"
}

// Stars returns the star count, 0 when unknown.
func (l Link) Stars() int { return l.Project.Stars() }

// License returns the SPDX license id, empty when unknown.
func (l Link) License() string { return l.Project.License() }

// Status returns the maintenance status, "unknown" without a project.
func (l Link) Status() string { return l.Project.StatusOrUnknown() }

// LastPush returns the last push date (YYYY-MM-DD), empty when unknown.
func (l Link) LastPush() string { return l.Project.LastPush() }

// Archived reports whether the repository is archived.
func (l Link) Archived() bool { return l.Project.Archived() }

// OwnerRepo returns "owner/repo", empty without a project.
func (l Link) OwnerRepo() string { return l.Project.OwnerRepo() }

// Added returns the date the project was added to the README (YYYY-MM-DD), empty when unknown.
func (l Link) Added() string { return l.Project.Added() }

// Category is one README heading (h2, h3 or h4) and its own links.
type Category struct {
	Title       string
	Slug        string
	Description string
	Level       int    // 2, 3 or 4
	Parent      string // slug of the parent category, empty for top-level ones
	Children    []*Category
	Links       []Link // only links listed directly under the heading

	heading *goquery.Selection // source heading, used to compute legacy URLs
}

// Total counts the links of the category and of all its descendants.
func (c Category) Total() int {
	n := len(c.Links)
	for _, ch := range c.Children {
		n += ch.Total()
	}
	return n
}

// Project represents an individual project page.
type Project struct {
	Title         string
	URL           string
	Description   string // summary without the leading "Title - "
	Slug          string
	Host          string // "github" or "gitlab"
	Owner         string
	Repo          string
	Meta          *RepoMeta
	CategoryTitle string
	CategorySlug  string
	ParentSlug    string
	ParentTitle   string
	AddedAt       time.Time
	Status        string
	Alternatives  []*Project
	Related       []Link
}

// Path is the canonical path of the project page.
func (p *Project) Path() string {
	if p == nil || p.Slug == "" {
		return ""
	}
	return "/" + p.CategorySlug + "/" + p.Slug + "/"
}

// CanonicalURL is the absolute canonical URL of the project page.
func (p *Project) CanonicalURL() string { return BaseURL + p.Path() }

// Stars returns the star count, 0 when unknown. It is nil-safe.
func (p *Project) Stars() int {
	if p == nil || p.Meta == nil {
		return 0
	}
	return p.Meta.Stars
}

// License returns the license, empty when unknown. It is nil-safe.
func (p *Project) License() string {
	if p == nil || p.Meta == nil {
		return ""
	}
	return p.Meta.License
}

// LastPush returns the last push date, empty when unknown. It is nil-safe.
func (p *Project) LastPush() string {
	if p == nil || p.Meta == nil {
		return ""
	}
	return p.Meta.LastPush
}

// Archived reports whether the repository is archived. It is nil-safe.
func (p *Project) Archived() bool { return p != nil && p.Meta != nil && p.Meta.Archived }

// StatusOrUnknown returns Status, or "unknown" when it was not computed. It is nil-safe.
func (p *Project) StatusOrUnknown() string {
	if p == nil || p.Status == "" {
		return StatusUnknown
	}
	return p.Status
}

// OwnerRepo returns "owner/repo". It is nil-safe.
func (p *Project) OwnerRepo() string {
	if p == nil || p.Owner == "" {
		return ""
	}
	return p.Owner + "/" + p.Repo
}

// Added returns AddedAt as YYYY-MM-DD, empty when unknown. It is nil-safe.
func (p *Project) Added() string {
	if p == nil || p.AddedAt.IsZero() {
		return ""
	}
	return p.AddedAt.Format("2006-01-02")
}

// Redirect is a legacy URL that now lives somewhere else.
type Redirect struct {
	From  string
	To    string
	Code  int
	Force bool
}

// BaseURL is the public origin of the site.
const BaseURL = "https://awesome-go.com"

// Catalog is the parsed README.
type Catalog struct {
	Categories []*Category // README order, parents before their children
	BySlug     map[string]*Category
	Projects   []*Project // unique, README order
	Redirects  []Redirect // legacy duplicate project URLs, sorted
}

// TopLevel returns the h2 categories in README order.
func (c *Catalog) TopLevel() []*Category {
	var top []*Category
	for _, cat := range c.Categories {
		if cat.Parent == "" {
			top = append(top, cat)
		}
	}
	return top
}

// Parse builds the catalog from the HTML produced by pkg/markdown.
func Parse(doc *goquery.Document) (*Catalog, error) {
	cats, err := parseCategories(doc)
	if err != nil {
		return nil, err
	}

	cat := &Catalog{Categories: cats, BySlug: make(map[string]*Category, len(cats))}
	for _, c := range cats {
		cat.BySlug[c.Slug] = c
	}

	cat.buildProjects()
	cat.Redirects = legacyRedirects(cat)

	return cat, nil
}

// parseCategories reads every heading listed in the table of contents.
func parseCategories(doc *goquery.Document) ([]*Category, error) {
	contentsHeading := doc.Find("body #contents")
	// Support both direct <ul> sibling and <ul> wrapped in <details>
	contentsList := contentsHeading.NextFiltered("ul")
	if contentsList.Length() == 0 {
		contentsList = contentsHeading.NextFiltered("details").Find("ul").First()
	}

	seen := make(map[string]bool)
	var cats []*Category
	var stack []*Category // open ancestors of the next heading

	contentsList.Find("li a").Each(func(_ int, a *goquery.Selection) {
		href, ok := a.Attr("href")
		if !ok || seen[href] || !strings.HasPrefix(href, "#") || href == "#contents" {
			return
		}
		seen[href] = true

		cat, err := ExtractCategory(doc, href)
		if err != nil {
			// Skip entries without links (e.g. #awesome-go)
			return
		}

		for len(stack) > 0 && stack[len(stack)-1].Level >= cat.Level {
			stack = stack[:len(stack)-1]
		}
		if len(stack) > 0 {
			parent := stack[len(stack)-1]
			cat.Parent = parent.Slug
			parent.Children = append(parent.Children, cat)
		}
		stack = append(stack, cat)
		cats = append(cats, cat)
	})

	// Parents are kept even without links of their own, but only when they
	// have something below them; ExtractCategory already rejects empty headings
	// except for those that can still gain children here.
	kept := cats[:0]
	for _, c := range cats {
		if len(c.Links) > 0 || len(c.Children) > 0 {
			kept = append(kept, c)
		}
	}

	if len(kept) == 0 {
		return nil, errors.New("no categories found in README")
	}

	return kept, nil
}

var errNoLinks = errors.New("category does not contain links")

// ExtractCategory reads the heading matched by selector and the links of the
// lists that follow it up to the next heading. Links of sub-categories belong
// to the sub-category, not to the heading above.
func ExtractCategory(doc *goquery.Document, selector string) (*Category, error) {
	heading := doc.Find(selector).First()
	level := headingLevel(heading)
	if level < 2 || level > 4 {
		return nil, fmt.Errorf("build a category: %q is not an h2-h4 heading", selector)
	}

	title := strings.TrimSpace(heading.Text())
	cat := &Category{
		Title:       title,
		Slug:        slug.Generate(title),
		Description: oneLine(heading.NextFiltered("p").Text()),
		Level:       level,
		heading:     heading,
	}

	for s := heading.Next(); s.Length() > 0 && headingLevel(s) == 0; s = s.Next() {
		if !s.Is("ul") {
			continue
		}
		s.ChildrenFiltered("li").Each(func(_ int, li *goquery.Selection) {
			cat.Links = append(cat.Links, linkFromLi(li))
		})
	}

	// A heading without links may still be a parent. Its siblings decide.
	if len(cat.Links) == 0 && !hasSubheading(heading, level) {
		return nil, fmt.Errorf("build a category: %w", errNoLinks)
	}

	return cat, nil
}

// hasSubheading reports whether a deeper heading follows before the next
// heading of the same or a higher level.
func hasSubheading(heading *goquery.Selection, level int) bool {
	for s := heading.Next(); s.Length() > 0; s = s.Next() {
		l := headingLevel(s)
		if l == 0 {
			continue
		}
		return l > level
	}
	return false
}

func headingLevel(s *goquery.Selection) int {
	if s.Length() == 0 {
		return 0
	}
	switch goquery.NodeName(s) {
	case "h1":
		return 1
	case "h2":
		return 2
	case "h3":
		return 3
	case "h4":
		return 4
	case "h5":
		return 5
	case "h6":
		return 6
	}
	return 0
}

func linkFromLi(li *goquery.Selection) Link {
	a := li.Find("a").First()
	href, _ := a.Attr("href")
	return Link{Title: oneLine(a.Text()), URL: href, Description: oneLine(li.Text())}
}

// LegacyLinks returns the links the old generator listed for a heading: every
// <li> of every <ul> up to the next h2, sub-category lists included.
func LegacyLinks(heading *goquery.Selection) []Link {
	var links []Link
	heading.NextFilteredUntil("ul", "h2").Find("li").Each(func(_ int, li *goquery.Selection) {
		links = append(links, linkFromLi(li))
	})
	return links
}

// ParseRepoURL extracts host, owner, and repo from a GitHub or GitLab URL.
// For GitLab, owner is the full namespace (e.g. "group/subgroup") so that
// projects in different subgroups do not collide.
func ParseRepoURL(rawURL string) (host, owner, repo string, ok bool) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", "", "", false
	}

	path := strings.Trim(u.Path, "/")

	switch u.Hostname() {
	case "github.com":
		parts := strings.Split(path, "/")
		if len(parts) < 2 {
			return "", "", "", false
		}
		return "github", parts[0], parts[1], true
	case "gitlab.com":
		// Remove tree/branch paths (e.g., /-/tree/main/...)
		if idx := strings.Index(path, "/-/"); idx != -1 {
			path = path[:idx]
		}
		parts := strings.Split(path, "/")
		if len(parts) < 2 {
			return "", "", "", false
		}
		return "gitlab", strings.Join(parts[:len(parts)-1], "/"), parts[len(parts)-1], true
	}

	return "", "", "", false
}

// ProjectSlug is the slug of a forge project, unique per host/owner/repo.
func ProjectSlug(host, owner, repo string) string {
	return slug.Generate(repo + "-" + owner + "-" + host)
}

// buildProjects creates one Project per unique slug. The first occurrence in
// README order is canonical; later links to the same project point to it.
func (c *Catalog) buildProjects() {
	bySlug := make(map[string]*Project)
	byCat := make(map[string][]*Project)

	for _, cat := range c.Categories {
		for i, link := range cat.Links {
			host, owner, repo, ok := ParseRepoURL(link.URL)
			if !ok {
				continue
			}

			ps := ProjectSlug(host, owner, repo)
			p, exists := bySlug[ps]
			if !exists {
				p = &Project{
					Title:         link.Title,
					URL:           link.URL,
					Description:   link.Summary(),
					Slug:          ps,
					Host:          host,
					Owner:         owner,
					Repo:          repo,
					CategoryTitle: cat.Title,
					CategorySlug:  cat.Slug,
					ParentSlug:    cat.Parent,
				}
				if parent := c.BySlug[cat.Parent]; parent != nil {
					p.ParentTitle = parent.Title
				}
				bySlug[ps] = p
				c.Projects = append(c.Projects, p)
				byCat[cat.Slug] = append(byCat[cat.Slug], p)
			}

			cat.Links[i].ProjectSlug = ps
			cat.Links[i].ProjectCategorySlug = p.CategorySlug
			cat.Links[i].Project = p
		}
	}

	for _, p := range c.Projects {
		for _, s := range byCat[p.CategorySlug] {
			if s == p {
				continue
			}
			p.Related = append(p.Related, s.Link())
			if len(p.Related) >= 10 {
				break
			}
		}
	}
}

// legacyRedirects lists every project URL the old generator emitted under a
// category that is not the canonical one now.
func legacyRedirects(c *Catalog) []Redirect {
	canonical := make(map[string]string, len(c.Projects))
	for _, p := range c.Projects {
		canonical[p.Slug] = p.Path()
	}

	froms := make(map[string]string)
	for _, cat := range c.Categories {
		if cat.heading == nil {
			continue
		}
		for _, link := range LegacyLinks(cat.heading) {
			host, owner, repo, ok := ParseRepoURL(link.URL)
			if !ok {
				continue
			}
			ps := ProjectSlug(host, owner, repo)
			to, ok := canonical[ps]
			if !ok {
				continue
			}
			from := "/" + cat.Slug + "/" + ps + "/"
			if from != to {
				froms[from] = to
			}
		}
	}

	out := make([]Redirect, 0, len(froms))
	for from, to := range froms {
		out = append(out, Redirect{From: from, To: to, Code: 301})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].From < out[j].From })

	return out
}

// Link returns the project as a list entry pointing at its canonical page.
func (p *Project) Link() Link {
	return Link{
		Title:               p.Title,
		URL:                 p.URL,
		Description:         p.Title + " - " + p.Description,
		ProjectSlug:         p.Slug,
		ProjectCategorySlug: p.CategorySlug,
		Project:             p,
	}
}

// oneLine collapses all whitespace, newlines included, into single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// DefinitionSentence is the one-sentence description of the list.
func DefinitionSentence(packages, categories int) string {
	return fmt.Sprintf("Awesome Go is a curated list of %d Go frameworks, libraries and software, organized in %d categories.",
		packages, categories)
}

// Definition is DefinitionSentence with the counts of the catalog.
func (c *Catalog) Definition() string {
	return DefinitionSentence(len(c.Projects), len(c.Categories))
}

// neighbors is how many top-level categories are suggested on each side of a
// category that has no parent and no children.
const neighbors = 2

// RelatedCategories lists the categories next to cat in the hierarchy: its
// parent, its children and its siblings. A top-level category without children
// gets its neighbors in README order instead.
func (c *Catalog) RelatedCategories(cat *Category) []*Category {
	var related []*Category
	seen := map[string]bool{cat.Slug: true}
	add := func(list ...*Category) {
		for _, o := range list {
			if o != nil && !seen[o.Slug] {
				seen[o.Slug] = true
				related = append(related, o)
			}
		}
	}

	parent := c.BySlug[cat.Parent]
	add(parent)
	add(cat.Children...)
	if parent != nil {
		add(parent.Children...)
	} else if len(cat.Children) == 0 {
		add(neighborsOf(c.TopLevel(), cat.Slug)...)
	}

	return related
}

func neighborsOf(list []*Category, slug string) []*Category {
	for i, o := range list {
		if o.Slug == slug {
			return list[max(i-neighbors, 0):min(i+neighbors+1, len(list))]
		}
	}
	return nil
}
