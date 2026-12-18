// Package geo writes the machine-readable artifacts of the site for AI
// agents and other programs: llms.txt, llms-full.txt, JSON data files and
// the RSS feed of new packages. Output is deterministic and follows the
// README order.
package geo

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/avelino/awesome-go/pkg/catalog"
)

// Package is one record of api/packages.json.
type Package struct {
	Title        string   `json:"title"`
	Slug         string   `json:"slug"`
	URL          string   `json:"url"`
	Path         string   `json:"path"`
	RepoURL      string   `json:"repo_url"`
	OwnerRepo    string   `json:"owner_repo"`
	Category     string   `json:"category"`
	CategorySlug string   `json:"category_slug"`
	Subcategory  string   `json:"subcategory"`
	Description  string   `json:"description"`
	Stars        int      `json:"stars"`
	Forks        int      `json:"forks"`
	OpenIssues   int      `json:"open_issues"`
	License      string   `json:"license"`
	LastPush     string   `json:"last_push"`
	Archived     bool     `json:"archived"`
	Status       string   `json:"status"`
	Topics       []string `json:"topics"`
	AddedAt      string   `json:"added_at"`
}

// CategoryRecord is one record of api/categories.json.
type CategoryRecord struct {
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Parent      string `json:"parent"`
	Count       int    `json:"count"`
}

// Packages builds one record per forge project, in README order.
// For a project in a sub-category, Category is the parent's title and
// Subcategory the sub-category's; CategorySlug is always the canonical
// category of the project page.
func Packages(c *catalog.Catalog) []Package {
	out := make([]Package, 0, len(c.Projects))
	for _, p := range c.Projects {
		rec := Package{
			Title:        p.Title,
			Slug:         p.Slug,
			URL:          p.CanonicalURL(),
			Path:         p.Path(),
			RepoURL:      p.URL,
			OwnerRepo:    p.OwnerRepo(),
			Category:     p.CategoryTitle,
			CategorySlug: p.CategorySlug,
			Description:  p.Description,
			Stars:        p.Stars(),
			License:      p.License(),
			LastPush:     p.LastPush(),
			Archived:     p.Archived(),
			Status:       p.StatusOrUnknown(),
			Topics:       []string{},
			AddedAt:      p.Added(),
		}
		if p.ParentSlug != "" {
			rec.Category = p.ParentTitle
			rec.Subcategory = p.CategoryTitle
		}
		if m := p.Meta; m != nil {
			rec.Forks = m.Forks
			rec.OpenIssues = m.OpenIssues
			rec.Topics = append(rec.Topics, m.Topics...)
		}
		out = append(out, rec)
	}
	return out
}

// Categories builds one record per category, in README order.
func Categories(c *catalog.Catalog) []CategoryRecord {
	out := make([]CategoryRecord, 0, len(c.Categories))
	for _, cat := range c.Categories {
		out = append(out, CategoryRecord{
			Slug:        cat.Slug,
			Title:       cat.Title,
			Description: cat.Description,
			Parent:      cat.Parent,
			Count:       cat.Total(),
		})
	}
	return out
}

// WritePackagesJSON writes the packages as a compact JSON array.
func WritePackagesJSON(w io.Writer, c *catalog.Catalog) error {
	return writeJSON(w, Packages(c))
}

// WriteCategoriesJSON writes the categories as a compact JSON array.
func WriteCategoriesJSON(w io.Writer, c *catalog.Catalog) error {
	return writeJSON(w, Categories(c))
}

func writeJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}
	if _, err := w.Write(b); err != nil {
		return fmt.Errorf("write JSON: %w", err)
	}
	return nil
}
