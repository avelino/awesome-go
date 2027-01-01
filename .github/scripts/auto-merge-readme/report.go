package main

import (
	"fmt"
	"strings"
)

// manualMerge is an approved pull request whose merge the token refused
// with 403, so a maintainer has to merge it by hand.
type manualMerge struct {
	Number int
	Reason string
}

var (
	dataEscaper     = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	propertyEscaper = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
	lineFolder      = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")
)

// escapeData escapes a workflow command message.
func escapeData(s string) string { return dataEscaper.Replace(s) }

// escapeProperty escapes a workflow command property value.
func escapeProperty(s string) string { return propertyEscaper.Replace(s) }

// manualMergeReport builds one GitHub Actions warning annotation line per
// skip and a markdown block for the job summary. Both are empty when there
// are no skips.
func manualMergeReport(skips []manualMerge) (annotations, summary string) {
	if len(skips) == 0 {
		return "", ""
	}
	var ann, sum strings.Builder
	title := escapeProperty("needs manual merge")
	sum.WriteString("### Needs manual merge\n\n")
	sum.WriteString("The workflow token got HTTP 403 when merging these approved pull requests. A maintainer has to merge them.\n\n")
	for _, s := range skips {
		fmt.Fprintf(&ann, "::warning title=%s::%s\n", title, escapeData(fmt.Sprintf("#%d %s", s.Number, s.Reason)))
		fmt.Fprintf(&sum, "- #%d: %s\n", s.Number, lineFolder.Replace(s.Reason))
	}
	return ann.String(), sum.String()
}
