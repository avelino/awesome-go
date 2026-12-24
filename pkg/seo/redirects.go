package seo

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/avelino/awesome-go/pkg/catalog"
)

// StaticRedirects are the fixed rules that always precede the generated ones.
var StaticRedirects = []catalog.Redirect{
	{From: "/awesome-cloud-native", To: "/", Code: 302, Force: true},
	{From: "/awesome-go-fork", To: "/", Code: 302, Force: true},
	// Preserve category and project URLs after the middleware headings were renamed.
	{From: "/middlewares/", To: "/middleware/"},
	{From: "/middlewares/*", To: "/middleware/:splat"},
	{From: "/actual-middlewares/", To: "/actual-middleware/"},
	{From: "/actual-middlewares/*", To: "/actual-middleware/:splat"},
	{From: "/libraries-for-creating-http-middlewares/", To: "/libraries-for-creating-http-middleware/"},
	{From: "/libraries-for-creating-http-middlewares/*", To: "/libraries-for-creating-http-middleware/:splat"},
}

// WriteRedirects writes the static rules followed by redirects, one
// "FROM TO CODE" rule per line (a "!" after the code marks a forced rule).
// A zero Code means 301. Invalid entries (empty, containing whitespace or
// control characters, or with a bad status code) are skipped so they cannot
// inject extra rules; the valid ones are still written and the returned
// error describes every skipped entry.
func WriteRedirects(w io.Writer, redirects []catalog.Redirect) error {
	var b strings.Builder
	var errs []error

	rules := make([]catalog.Redirect, 0, len(StaticRedirects)+len(redirects))
	rules = append(rules, StaticRedirects...)
	rules = append(rules, redirects...)

	for _, r := range rules {
		line, err := redirectLine(r)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}

	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("write redirects: %w", err)
	}
	return errors.Join(errs...)
}

func redirectLine(r catalog.Redirect) (string, error) {
	if !validRuleField(r.From) || !strings.HasPrefix(r.From, "/") {
		return "", fmt.Errorf("skip redirect: invalid source %q", r.From)
	}
	if !validRuleField(r.To) {
		return "", fmt.Errorf("skip redirect %q: invalid target %q", r.From, r.To)
	}

	code := r.Code
	if code == 0 {
		code = 301
	}
	if code < 300 || code > 399 {
		return "", fmt.Errorf("skip redirect %q: invalid status code %d", r.From, code)
	}

	suffix := ""
	if r.Force {
		suffix = "!"
	}
	return fmt.Sprintf("%s %s %d%s", r.From, r.To, code, suffix), nil
}

// validRuleField reports whether s can be written as a single field of a
// rules line.
func validRuleField(s string) bool {
	if s == "" {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}
