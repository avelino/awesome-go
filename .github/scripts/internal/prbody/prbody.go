// Package prbody extracts the links declared in a pull request body. Every PR
// check reads the body through it, so they all validate the same repository.
package prbody

import (
	"regexp"
	"strings"
)

const forgeURL = `(https?://(?:github\.com|gitlab\.com|bitbucket\.org)/\S+)`

var (
	// An unclosed comment runs to the end of the body.
	reHTMLComment = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)|-->`)
	reForgeLink   = regexp.MustCompile(`(?i)forge\s+link[^:]*:\s*` + forgeURL)
	// reForgeLinkLabel keeps the label on one line. It finds repeated links:
	// with [^:]*, the template sentence "matches the forge link above." would
	// claim the URL of any later "Something: https://..." line.
	reForgeLinkLabel = regexp.MustCompile(`(?i)forge\s+link[^:\n]*:\s*` + forgeURL)
	rePkgGoDev       = regexp.MustCompile(`(?i)pkg\.go\.dev:\s*(https?://pkg\.go\.dev/\S+)`)
	reCoverage       = regexp.MustCompile(`(?im)coverage.*:\s*(https?://(?:coveralls\.io|(?:app\.)?codecov\.io)/[^\s)<>]+)`)
)

// Links holds the links found in the visible part of a PR body.
type Links struct {
	// Forge lists the distinct forge links, in order of appearance.
	Forge    []string
	PkgGoDev string
	Coverage string
}

// Parse returns the links in body, ignoring anything inside HTML comments.
func Parse(body string) Links {
	body = reHTMLComment.ReplaceAllString(body, "")
	return Links{
		Forge:    forgeLinks(body),
		PkgGoDev: firstMatch(body, rePkgGoDev),
		Coverage: firstMatch(body, reCoverage),
	}
}

func forgeLinks(body string) []string {
	matches := reForgeLinkLabel.FindAllStringSubmatch(body, -1)
	candidates := []string{firstMatch(body, reForgeLink)}
	for _, m := range matches {
		candidates = append(candidates, m[1])
	}

	var links []string
	seen := make(map[string]bool)
	for _, link := range candidates {
		key := repoKey(link)
		if link == "" || seen[key] {
			continue
		}
		seen[key] = true
		links = append(links, link)
	}
	return links
}

// repoKey makes spellings of the same repository URL compare equal.
func repoKey(link string) string {
	key := strings.TrimRight(strings.ToLower(link), "/")
	return strings.TrimSuffix(key, ".git")
}

func firstMatch(s string, re *regexp.Regexp) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}
