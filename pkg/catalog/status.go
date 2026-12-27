package catalog

import (
	"sort"
	"strings"
	"time"
)

// Maintenance statuses.
const (
	StatusActive   = "active"
	StatusQuiet    = "quiet"
	StatusStale    = "stale"
	StatusArchived = "archived"
	StatusUnknown  = "unknown"
)

// StatusInfo describes one maintenance status shown on the site.
type StatusInfo struct {
	Status  string
	Label   string
	Meaning string
}

// Statuses lists the maintenance statuses in the order they are explained. The
// meanings follow the rules of Status.
var Statuses = []StatusInfo{
	{StatusActive, "Active", "the last push was within the past 12 months"},
	{StatusQuiet, "Quiet", "the last push was between 12 and 24 months ago"},
	{StatusStale, "Stale", "the last push was more than 24 months ago"},
	{StatusArchived, "Archived", "the repository is archived, whatever its last push date"},
}

// StatusLabel is the display name of status, "Unknown" when it has none.
func StatusLabel(status string) string {
	for _, s := range Statuses {
		if s.Status == status {
			return s.Label
		}
	}
	return "Unknown"
}

// MaxAlternatives is the number of active alternatives suggested for a project.
const MaxAlternatives = 5

// Status classifies how maintained a repository is at now.
//
// active: pushed within 12 months. quiet: 12 to 24 months. stale: older.
// archived wins over the push date. Missing metadata is unknown.
func Status(meta *RepoMeta, now time.Time) string {
	if meta == nil {
		return StatusUnknown
	}
	if meta.Archived {
		return StatusArchived
	}

	pushed, err := time.Parse("2006-01-02", meta.LastPush)
	if err != nil {
		return StatusUnknown
	}

	switch {
	case !pushed.Before(now.AddDate(-1, 0, 0)):
		return StatusActive
	case !pushed.Before(now.AddDate(-2, 0, 0)):
		return StatusQuiet
	default:
		return StatusStale
	}
}

// Enrich computes the status of every project and, for archived and stale
// ones, up to MaxAlternatives active projects of the same category by stars.
// Call it after the metadata was loaded.
func (c *Catalog) Enrich(now time.Time) {
	byCat := make(map[string][]*Project)
	for _, p := range c.Projects {
		p.Status = Status(p.Meta, now)
		if p.Status == StatusActive {
			byCat[p.CategorySlug] = append(byCat[p.CategorySlug], p)
		}
	}

	for _, p := range c.Projects {
		p.Alternatives = nil
		if p.Status != StatusArchived && p.Status != StatusStale {
			continue
		}
		p.Alternatives = alternatives(p, byCat[p.CategorySlug], MaxAlternatives)
	}
}

// alternatives picks at most max candidates other than p, most starred first.
func alternatives(p *Project, candidates []*Project, max int) []*Project {
	var alts []*Project
	for _, o := range candidates {
		if o != p {
			alts = append(alts, o)
		}
	}

	sort.SliceStable(alts, func(i, j int) bool {
		if alts[i].Stars() != alts[j].Stars() {
			return alts[i].Stars() > alts[j].Stars()
		}
		return alts[i].Title < alts[j].Title
	})

	if len(alts) > max {
		alts = alts[:max]
	}

	return alts
}

// CleanSummary removes the "Title - " prefix that README entries repeat in
// their description. An entry that only has a title yields an empty summary.
func CleanSummary(title, text string) string {
	text = strings.TrimSpace(text)
	title = strings.TrimSpace(title)

	if title != "" && strings.HasPrefix(text, title) {
		rest := strings.TrimSpace(strings.TrimPrefix(text, title))
		switch {
		case rest == "":
			return ""
		case strings.HasPrefix(rest, "-"):
			return strings.TrimSpace(strings.TrimPrefix(rest, "-"))
		}
	}

	return text
}
