package geo

import (
	"encoding/xml"
	"fmt"
	"io"
	"time"

	"github.com/avelino/awesome-go/pkg/catalog"
)

type rss struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	LastBuildDate string    `xml:"lastBuildDate"`
	Items         []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string  `xml:"title"`
	Link        string  `xml:"link"`
	GUID        rssGUID `xml:"guid"`
	PubDate     string  `xml:"pubDate,omitempty"`
	Description string  `xml:"description"`
}

type rssGUID struct {
	IsPermaLink bool   `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

// WriteFeed writes the RSS 2.0 feed of recently added packages. recent is
// expected newest first; build is the feed's lastBuildDate.
func WriteFeed(w io.Writer, recent []*catalog.Project, build time.Time) error {
	feed := rss{Version: "2.0", Channel: rssChannel{
		Title:         "Awesome Go - New packages",
		Link:          catalog.BaseURL + "/new/",
		Description:   "Recently added Go packages from the Awesome Go list.",
		LastBuildDate: build.Format(time.RFC1123Z),
		Items:         make([]rssItem, 0, len(recent)),
	}}

	for _, p := range recent {
		if p == nil {
			continue
		}
		item := rssItem{
			Title:       p.Title,
			Link:        p.CanonicalURL(),
			GUID:        rssGUID{IsPermaLink: true, Value: p.CanonicalURL()},
			Description: itemDescription(p),
		}
		if !p.AddedAt.IsZero() {
			item.PubDate = p.AddedAt.Format(time.RFC1123Z)
		}
		feed.Channel.Items = append(feed.Channel.Items, item)
	}

	if _, err := io.WriteString(w, xml.Header); err != nil {
		return fmt.Errorf("write feed: %w", err)
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(feed); err != nil {
		return fmt.Errorf("write feed: %w", err)
	}
	if _, err := io.WriteString(w, "\n"); err != nil {
		return fmt.Errorf("write feed: %w", err)
	}
	return nil
}

func itemDescription(p *catalog.Project) string {
	desc := oneLine(p.Description)
	if p.CategoryTitle == "" {
		return desc
	}
	if desc == "" {
		return "Category: " + p.CategoryTitle
	}
	return desc + " Category: " + p.CategoryTitle
}
