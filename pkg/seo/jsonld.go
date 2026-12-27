// Package seo builds the search engine facing artifacts of the site:
// schema.org JSON-LD documents, the XML sitemap and the redirect rules.
package seo

import (
	"github.com/avelino/awesome-go/pkg/catalog"
)

const (
	schemaContext = "https://schema.org"
	siteName      = "Awesome Go"
	siteTagline   = "A curated list of awesome Go frameworks, libraries and software."
)

// homeURL is the canonical URL of the home page.
const homeURL = catalog.BaseURL + "/"

type graph struct {
	Context string `json:"@context"`
	Graph   []any  `json:"@graph"`
}

type searchAction struct {
	Type       string `json:"@type"`
	Target     string `json:"target"`
	QueryInput string `json:"query-input"`
}

type reference struct {
	ID string `json:"@id"`
}

type organization struct {
	Type        string   `json:"@type"`
	ID          string   `json:"@id"`
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Logo        string   `json:"logo"`
	Description string   `json:"description"`
	SameAs      []string `json:"sameAs"`
}

type answer struct {
	Type string `json:"@type"`
	Text string `json:"text"`
}

type question struct {
	Type           string `json:"@type"`
	Name           string `json:"name"`
	AcceptedAnswer answer `json:"acceptedAnswer"`
}

type faqPage struct {
	Type       string     `json:"@type"`
	MainEntity []question `json:"mainEntity"`
}

type webPage struct {
	Type        string    `json:"@type"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	URL         string    `json:"url"`
	IsPartOf    webSite   `json:"isPartOf"`
	MainEntity  *itemList `json:"mainEntity,omitempty"`
}

type webSite struct {
	Type            string        `json:"@type"`
	Name            string        `json:"name"`
	URL             string        `json:"url"`
	Description     string        `json:"description,omitempty"`
	PotentialAction *searchAction `json:"potentialAction,omitempty"`
	Publisher       *reference    `json:"publisher,omitempty"`
	InLanguage      string        `json:"inLanguage,omitempty"`
}

type listItem struct {
	Type     string `json:"@type"`
	Position int    `json:"position"`
	Name     string `json:"name"`
	URL      string `json:"url,omitempty"`
	Item     string `json:"item,omitempty"`
}

type itemList struct {
	Type            string     `json:"@type"`
	ItemListElement []listItem `json:"itemListElement"`
}

type breadcrumbList struct {
	Type            string     `json:"@type"`
	ItemListElement []listItem `json:"itemListElement"`
}

type collectionPage struct {
	Context     string         `json:"@context"`
	Type        string         `json:"@type"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	URL         string         `json:"url"`
	IsPartOf    webSite        `json:"isPartOf"`
	Breadcrumb  breadcrumbList `json:"breadcrumb"`
	MainEntity  itemList       `json:"mainEntity"`
}

type interactionCounter struct {
	Type                 string `json:"@type"`
	InteractionType      string `json:"interactionType"`
	UserInteractionCount int    `json:"userInteractionCount"`
}

type softwareSourceCode struct {
	Type                 string              `json:"@type"`
	Name                 string              `json:"name"`
	Description          string              `json:"description,omitempty"`
	URL                  string              `json:"url"`
	CodeRepository       string              `json:"codeRepository"`
	ProgrammingLanguage  string              `json:"programmingLanguage"`
	License              string              `json:"license,omitempty"`
	DateModified         string              `json:"dateModified,omitempty"`
	InteractionStatistic *interactionCounter `json:"interactionStatistic,omitempty"`
}

func newListItem(position int, name, url string) listItem {
	return listItem{Type: "ListItem", Position: position, Name: name, URL: url}
}

func newCrumb(position int, name, item string) listItem {
	return listItem{Type: "ListItem", Position: position, Name: name, Item: item}
}

func site() webSite {
	return webSite{Type: "WebSite", Name: siteName, URL: homeURL}
}

func categoryURL(slug string) string { return catalog.BaseURL + "/" + slug + "/" }

const organizationID = homeURL + "#organization"

// HomeJSONLD returns the JSON-LD document of the home page: the WebSite with
// its search action, the publisher, the list of top-level categories and the
// FAQ. The value is meant for html/template, which encodes it safely.
func HomeJSONLD(top []*catalog.Category, faq []QA) any {
	ws := site()
	ws.Description = siteTagline
	ws.PotentialAction = &searchAction{
		Type:       "SearchAction",
		Target:     homeURL + "?q={search_term_string}",
		QueryInput: "required name=search_term_string",
	}

	list := itemList{Type: "ItemList", ItemListElement: make([]listItem, 0, len(top))}
	for _, c := range top {
		if c == nil {
			continue
		}
		list.ItemListElement = append(list.ItemListElement,
			newListItem(len(list.ItemListElement)+1, c.Title, categoryURL(c.Slug)))
	}

	ws.Publisher = &reference{ID: organizationID}
	ws.InLanguage = "en"
	org := organization{
		Type:        "Organization",
		ID:          organizationID,
		Name:        siteName,
		URL:         homeURL,
		Logo:        catalog.BaseURL + "/assets/logo.png",
		Description: siteTagline,
		SameAs:      []string{"https://github.com/avelino/awesome-go"},
	}

	nodes := []any{ws, org, list}
	if len(faq) > 0 {
		page := faqPage{Type: "FAQPage", MainEntity: make([]question, 0, len(faq))}
		for _, q := range faq {
			page.MainEntity = append(page.MainEntity, question{
				Type: "Question", Name: q.Question,
				AcceptedAnswer: answer{Type: "Answer", Text: q.Answer},
			})
		}
		nodes = append(nodes, page)
	}

	return graph{Context: schemaContext, Graph: nodes}
}

// CategoryJSONLD returns the JSON-LD document of a category page. parent is
// the parent category, nil for top-level ones.
func CategoryJSONLD(c, parent *catalog.Category) any {
	crumbs := []listItem{newCrumb(1, "Home", homeURL)}
	if parent != nil {
		crumbs = append(crumbs, newCrumb(len(crumbs)+1, parent.Title, categoryURL(parent.Slug)))
	}
	crumbs = append(crumbs, newCrumb(len(crumbs)+1, c.Title, categoryURL(c.Slug)))

	items := make([]listItem, 0, len(c.Links))
	for i, l := range c.Links {
		target := l.URL
		if p := l.Path(); p != "" {
			target = catalog.BaseURL + p
		}
		items = append(items, newListItem(i+1, l.Title, target))
	}

	return collectionPage{
		Context:     schemaContext,
		Type:        "CollectionPage",
		Name:        c.Title + " - " + siteName,
		Description: c.Description,
		URL:         categoryURL(c.Slug),
		IsPartOf:    site(),
		Breadcrumb:  breadcrumbList{Type: "BreadcrumbList", ItemListElement: crumbs},
		MainEntity:  itemList{Type: "ItemList", ItemListElement: items},
	}
}

// ProjectJSONLD returns the JSON-LD document of a project page: the source
// code description and its breadcrumb. It never emits ratings.
func ProjectJSONLD(p *catalog.Project) any {
	code := softwareSourceCode{
		Type:                "SoftwareSourceCode",
		Name:                p.Title,
		Description:         p.Description,
		URL:                 p.CanonicalURL(),
		CodeRepository:      p.URL,
		ProgrammingLanguage: "Go",
		License:             p.License(),
	}
	if m := p.Meta; m != nil {
		code.DateModified = m.LastPush
		code.InteractionStatistic = &interactionCounter{
			Type:                 "InteractionCounter",
			InteractionType:      schemaContext + "/LikeAction",
			UserInteractionCount: m.Stars,
		}
	}

	trail := []listItem{newCrumb(1, "Home", homeURL)}
	if p.ParentSlug != "" {
		trail = append(trail, newCrumb(len(trail)+1, p.ParentTitle, categoryURL(p.ParentSlug)))
	}
	trail = append(trail, newCrumb(len(trail)+1, p.CategoryTitle, categoryURL(p.CategorySlug)))
	trail = append(trail, newCrumb(len(trail)+1, p.Title, ""))
	crumbs := breadcrumbList{Type: "BreadcrumbList", ItemListElement: trail}

	return graph{Context: schemaContext, Graph: []any{code, crumbs}}
}

// pageCrumbs is the breadcrumb of a page directly below the home page.
func pageCrumbs(name, url string) breadcrumbList {
	return breadcrumbList{Type: "BreadcrumbList", ItemListElement: []listItem{
		newCrumb(1, "Home", homeURL),
		newCrumb(2, name, url),
	}}
}

// NewPageJSONLD returns the JSON-LD document of the recently added page.
func NewPageJSONLD(recent []*catalog.Project) any {
	url := catalog.BaseURL + "/new/"
	list := &itemList{Type: "ItemList", ItemListElement: make([]listItem, 0, len(recent))}
	for i, p := range recent {
		list.ItemListElement = append(list.ItemListElement, newListItem(i+1, p.Title, p.CanonicalURL()))
	}
	page := webPage{
		Type:        "CollectionPage",
		Name:        "New and trending Go packages",
		Description: "Go packages recently added to Awesome Go.",
		URL:         url,
		IsPartOf:    site(),
		MainEntity:  list,
	}

	return graph{Context: schemaContext, Graph: []any{page, pageCrumbs("New & trending", url)}}
}

// AIPageJSONLD returns the JSON-LD document of the page about the MCP server.
func AIPageJSONLD() any {
	url := catalog.BaseURL + "/ai/"
	page := webPage{
		Type:        "WebPage",
		Name:        "Connect coding assistants to Awesome Go",
		Description: "How to use the Awesome Go MCP endpoint and machine-readable data.",
		URL:         url,
		IsPartOf:    site(),
	}

	return graph{Context: schemaContext, Graph: []any{page, pageCrumbs("For AI agents", url)}}
}
