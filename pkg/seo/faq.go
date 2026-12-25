package seo

import (
	"strings"

	"github.com/avelino/awesome-go/pkg/catalog"
)

// QA is one question of the FAQ, in plain text.
type QA struct {
	Question string
	Answer   string
}

// FAQ returns the questions shown on the home page. The page and its FAQPage
// JSON-LD both read this list, so they always match. The answers follow
// CONTRIBUTING.md and catalog.Status.
func FAQ(packages, categories int) []QA {
	statuses := make([]string, 0, len(catalog.Statuses))
	for _, s := range catalog.Statuses {
		statuses = append(statuses, s.Label+" means "+s.Meaning+".")
	}

	return []QA{
		{"What is Awesome Go?", catalog.DefinitionSentence(packages, categories) +
			" It is maintained by the community and every entry is added by pull request."},
		{"What are the quality standards for a package to be listed?",
			"A repository needs at least 5 months of history, an open source license, a go.mod file " +
				"and at least one SemVer release. It must be documented in English, be actively maintained " +
				"and, when testable, have test coverage of at least 80% (90% for data related packages)."},
		{"What do Active, Quiet, Stale and Archived mean?", strings.Join(statuses, " ")},
		{"How do I add a package to Awesome Go?",
			"Open a pull request that adds one item to README.md, in the right category and in " +
				"alphabetical order, with a concise description ending with a period. Include the " +
				"repository, pkg.go.dev and coverage report links in the pull request body."},
		{"How often is the site updated?",
			"The site is rebuilt every day and on every change to the main branch of the repository. " +
				"Repository metadata such as stars and last push date may be cached for up to 7 days."},
	}
}
