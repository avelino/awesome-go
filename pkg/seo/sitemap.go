package seo

import (
	"encoding/xml"
	"fmt"
	"io"
	"time"

	"github.com/avelino/awesome-go/pkg/catalog"
)

const (
	sitemapNS  = "http://www.sitemaps.org/schemas/sitemap/0.9"
	dateLayout = "2006-01-02"
)

// URL is one sitemap entry. Loc is absolute.
type URL struct {
	Loc     string
	LastMod time.Time
}

// SitemapURLs lists every indexable page of the site: the home page, each
// category, each canonical project page, /new/ and /ai/. build is the fallback
// last modification date.
func SitemapURLs(c *catalog.Catalog, build time.Time) []URL {
	urls := []URL{{Loc: homeURL, LastMod: build}}
	seen := map[string]bool{homeURL: true}
	add := func(path string, lastMod time.Time) {
		loc := catalog.BaseURL + path
		if seen[loc] {
			return
		}
		seen[loc] = true
		urls = append(urls, URL{Loc: loc, LastMod: lastMod})
	}

	for _, cat := range c.Categories {
		mod, ok := categoryLastMod(cat)
		if !ok {
			mod = build
		}
		add("/"+cat.Slug+"/", mod)
	}

	var newest time.Time
	for _, p := range c.Projects {
		if p.Path() == "" {
			continue
		}
		mod, ok := projectLastMod(p)
		if !ok {
			mod = build
		}
		add(p.Path(), mod)

		if p.AddedAt.After(newest) {
			newest = p.AddedAt
		}
	}

	if newest.IsZero() {
		newest = build
	}
	add("/new/", newest)
	add("/ai/", build)

	return urls
}

// projectLastMod is the later of the repository push and the catalog listing.
func projectLastMod(p *catalog.Project) (time.Time, bool) {
	if p == nil {
		return time.Time{}, false
	}
	if t, err := time.Parse(dateLayout, p.LastPush()); err == nil && !p.AddedAt.After(t) {
		return t, true
	}
	return p.AddedAt, !p.AddedAt.IsZero()
}

// categoryLastMod is the newest date among the projects linked from the
// category and from its descendants.
func categoryLastMod(cat *catalog.Category) (time.Time, bool) {
	var newest time.Time
	for _, l := range cat.Links {
		if t, ok := projectLastMod(l.Project); ok && t.After(newest) {
			newest = t
		}
	}
	for _, ch := range cat.Children {
		if t, ok := categoryLastMod(ch); ok && t.After(newest) {
			newest = t
		}
	}
	return newest, !newest.IsZero()
}

type xmlURLSet struct {
	XMLName xml.Name `xml:"urlset"`
	NS      string   `xml:"xmlns,attr"`
	URLs    []xmlURL `xml:"url"`
}

type xmlURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// WriteSitemap writes urls as a sitemaps.org urlset. Values are XML-escaped.
func WriteSitemap(w io.Writer, urls []URL) error {
	set := xmlURLSet{NS: sitemapNS, URLs: make([]xmlURL, 0, len(urls))}
	for _, u := range urls {
		entry := xmlURL{Loc: u.Loc}
		if !u.LastMod.IsZero() {
			entry.LastMod = u.LastMod.Format(dateLayout)
		}
		set.URLs = append(set.URLs, entry)
	}

	if _, err := io.WriteString(w, xml.Header); err != nil {
		return fmt.Errorf("write sitemap: %w", err)
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(set); err != nil {
		return fmt.Errorf("write sitemap: %w", err)
	}
	if _, err := io.WriteString(w, "\n"); err != nil {
		return fmt.Errorf("write sitemap: %w", err)
	}
	return nil
}
