package seo

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/avelino/awesome-go/pkg/catalog"
)

// Length limits of the metadata, in characters.
const (
	maxTitle       = 60
	maxDescription = 158

	minDefinitionWords = 40
	maxDefinitionWords = 60
)

// resourceSlugs are the categories that list resources rather than packages.
var resourceSlugs = map[string]bool{
	"benchmarks": true, "conferences": true, "e-books": true, "e-books-for-purchase": true,
	"free-e-books": true, "gophers": true, "meetups": true, "style-guides": true,
	"social-media": true, "twitter": true, "reddit": true, "websites": true,
	"tutorials": true, "guided-learning": true,
}

// IsResourceCategory reports whether the category lists resources.
func IsResourceCategory(slug string) bool { return resourceSlugs[slug] }

// CountLabel formats n with noun, adding an "s" unless n is 1.
func CountLabel(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func length(s string) int { return utf8.RuneCountInString(s) }

// trimWords cuts s at a word boundary so it has at most n characters.
func trimWords(s string, n int) string {
	if length(s) <= n {
		return s
	}
	cut := string([]rune(s)[:max(n, 0)+1])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	} else {
		cut = string([]rune(s)[:max(n, 0)])
	}
	return strings.TrimRight(cut, " ,;:-(.")
}

// sentence normalizes s and makes sure it ends with punctuation.
func sentence(s string) string {
	s = oneLine(s)
	if s == "" || strings.ContainsAny(s[len(s)-1:], ".!?") {
		return s
	}
	return s + "."
}

// CategoryTitle is the <title> of a category page.
func CategoryTitle(c *catalog.Category) string {
	noun := "Go package"
	if IsResourceCategory(c.Slug) {
		noun = "Go resource"
	}
	title := oneLine(c.Title)
	counted := title + ": " + CountLabel(c.Total(), noun)

	for _, t := range []string{counted + " | " + siteName, counted, title + " | " + siteName} {
		if length(t) <= maxTitle {
			return t
		}
	}
	return trimWords(title, maxTitle)
}

// CategoryDescription is the meta description of a category page: the README
// description, or a neutral sentence, followed by the longest suffix that fits.
func CategoryDescription(c *catalog.Category) string {
	base := sentence(c.Description)
	if base == "" {
		base = fallbackDescription(c)
	}

	suffixes := descriptionSuffixes(c)
	for _, s := range suffixes {
		if length(base+s) <= maxDescription {
			return base + s
		}
	}

	shortest := suffixes[len(suffixes)-1]
	return sentence(trimWords(base, maxDescription-length(shortest)-1)) + shortest
}

func fallbackDescription(c *catalog.Category) string {
	title := oneLine(c.Title)
	switch {
	case IsResourceCategory(c.Slug):
		return title + " for Go developers."
	case strings.HasPrefix(title, "Go "):
		return title + " libraries and tools."
	}
	return "Go " + title + " libraries and tools."
}

func descriptionSuffixes(c *catalog.Category) []string {
	n := c.Total()
	if IsResourceCategory(c.Slug) {
		count := " " + CountLabel(n, "curated resource") + " on Awesome Go"
		return []string{
			count + ", with stars, license and maintenance status for each entry.",
			count + ", with stars, license and status.",
			count + ".",
		}
	}

	count := CountLabel(n, "curated Go package")
	compare := " Compare " + count + " on Awesome Go by stars, license"
	return []string{
		compare + " and maintenance status.",
		compare + " and status.",
		" " + count + " on Awesome Go.",
	}
}

// activity counts the distinct projects of the category and its descendants
// that are active, and reports whether any of them has repository metadata.
func activity(c *catalog.Category) (active int, known bool) {
	seen := map[*catalog.Project]bool{}
	var walk func(*catalog.Category)
	walk = func(cat *catalog.Category) {
		for _, l := range cat.Links {
			p := l.Project
			if p == nil || p.Meta == nil || seen[p] {
				continue
			}
			seen[p] = true
			known = true
			if p.Status == catalog.StatusActive {
				active++
			}
		}
		for _, ch := range cat.Children {
			walk(ch)
		}
	}
	walk(c)
	return active, known
}

// CategoryDefinition is the factual paragraph shown under the category title,
// built only from catalog data and between 40 and 60 words long when the
// README description allows it.
func CategoryDefinition(c *catalog.Category) string {
	noun := "curated Go package"
	if IsResourceCategory(c.Slug) {
		noun = "curated Go resource"
	}
	intro := "The " + oneLine(c.Title) + " category of Awesome Go lists " + CountLabel(c.Total(), noun)
	if n := len(c.Children); n > 0 {
		intro += ", including those in its " + fmt.Sprint(n) + " subcategories"
		if n == 1 {
			intro = strings.TrimSuffix(intro, "ies") + "y"
		}
	}
	intro += "."

	facts := ""
	if active, known := activity(c); known {
		facts = fmt.Sprintf("Active entries, with a push in the last 12 months: %d.", active)
	}

	return fitDefinition(intro, sentence(c.Description), facts)
}

// definitionClosings explain the signals, from the longest to the shortest.
var definitionClosings = func() []string {
	const (
		long = "Entries hosted on GitHub or GitLab show stars, license, last push date and a " +
			"maintenance status (Active, Quiet, Stale or Archived), so you can compare them before choosing one."
		medium = "Entries hosted on GitHub or GitLab show stars, license, last push and maintenance status."
		short  = "Signals shown: stars, license, last push and maintenance status."
		review = " Every entry was added to the list through a pull request."
	)
	return []string{long, long + review, medium + review, medium, short + review, short}
}()

func words(s string) int { return len(strings.Fields(s)) }

func fitDefinition(intro, description, facts string) string {
	join := func(parts ...string) string { return oneLine(strings.Join(parts, " ")) }

	for _, closing := range definitionClosings {
		text := join(intro, description, facts, closing)
		if n := words(text); n >= minDefinitionWords && n <= maxDefinitionWords {
			return text
		}
	}

	closing := definitionClosings[len(definitionClosings)-1]
	room := maxDefinitionWords - words(join(intro, facts, closing))
	if fields := strings.Fields(description); len(fields) > room {
		return join(intro, sentence(strings.Join(fields[:max(room, 0)], " ")), facts, closing)
	}
	return join(intro, description, facts, definitionClosings[0])
}

// PackageDescription is the meta description of a project page.
func PackageDescription(p *catalog.Project) string {
	if desc := oneLine(p.Description); desc != "" {
		return desc + " - Curated Go library in " + p.CategoryTitle + "."
	}
	name := p.Title
	if repo := p.OwnerRepo(); repo != "" {
		name += " (" + repo + ")"
	}
	return oneLine(name + " in " + p.CategoryTitle + " on " + siteName + ".")
}

// PackageTitles returns a unique <title> of at most 60 characters per project,
// keyed by project slug. reserved are the titles of the other pages.
func PackageTitles(projects []*catalog.Project, reserved []string) map[string]string {
	used := make(map[string]bool, len(projects)+len(reserved))
	for _, t := range reserved {
		used[t] = true
	}

	type key struct{ category, title string }
	count := make(map[key]int, len(projects))
	for _, p := range projects {
		count[key{p.CategorySlug, p.Title}]++
	}

	titles := make(map[string]string, len(projects))
	for _, p := range projects {
		collides := count[key{p.CategorySlug, p.Title}] > 1
		title := firstFree(packageCandidates(p, collides), used)
		used[title] = true
		titles[p.Slug] = title
	}

	return titles
}

func packageCandidates(p *catalog.Project, collides bool) []string {
	name, category, repo := oneLine(p.Title), oneLine(p.CategoryTitle), p.OwnerRepo()
	full := name + " (" + repo + ")"
	if collides {
		return []string{
			full + " - " + category + " | " + siteName,
			full + " - " + category,
			full + " | " + siteName,
			full,
			repo,
		}
	}
	return []string{
		name + " - " + category + " - " + siteName,
		name + " - " + category,
		full + " | " + siteName,
		full,
		name + " | " + siteName,
		repo,
	}
}

// firstFree picks the first candidate that fits and is not used. When none
// does, the last one is trimmed and numbered.
func firstFree(candidates []string, used map[string]bool) string {
	for _, t := range candidates {
		if t != "" && length(t) <= maxTitle && !used[t] {
			return t
		}
	}

	last := candidates[len(candidates)-1]
	for i := 1; ; i++ {
		suffix := ""
		if i > 1 {
			suffix = fmt.Sprintf(" (%d)", i)
		}
		if t := trimWords(last, maxTitle-length(suffix)) + suffix; !used[t] {
			return t
		}
	}
}
