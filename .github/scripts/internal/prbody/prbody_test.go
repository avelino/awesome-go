package prbody

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	const (
		repo = "https://github.com/org/project"
		pkg  = "https://pkg.go.dev/github.com/org/project"
		cov  = "https://app.codecov.io/gh/org/project"
	)
	all := Links{Forge: []string{repo}, PkgGoDev: pkg, Coverage: cov}
	forge := func(links ...string) Links { return Links{Forge: links} }

	for _, tc := range []struct {
		name, body string
		want       Links
	}{
		{"plain body", "Forge link: " + repo + "\npkg.go.dev: " + pkg + "\nCoverage: " + cov, all},
		{"url on the next line", "Forge link:\n" + repo, forge(repo)},
		{"commented link before visible link", "<!-- Forge link: https://github.com/org/hidden -->\nForge link: " + repo, forge(repo)},
		{
			"url before the template placeholder",
			"- [x] Forge link (github.com, gitlab.com, etc): " + repo + " <!-- https://github.com/org/placeholder -->\n" +
				"- [x] pkg.go.dev: " + pkg + " <!-- https://pkg.go.dev/github.com/org/placeholder -->\n" +
				"- [x] Coverage service link: " + cov + " <!-- https://app.codecov.io/gh/org/placeholder -->",
			all,
		},
		{
			"url after the template placeholder",
			"- [x] Forge link (github.com, gitlab.com, etc): <!-- https://github.com/org/placeholder --> " + repo + "\n" +
				"- [x] pkg.go.dev: <!-- https://pkg.go.dev/github.com/org/placeholder --> " + pkg + "\n" +
				"- [x] Coverage service link: <!-- https://app.codecov.io/gh/org/placeholder --> " + cov,
			all,
		},
		{
			"untouched template",
			"- [ ] Forge link (github.com, gitlab.com, etc): <!-- https://github.com/org/project -->\n" +
				"- [ ] pkg.go.dev: <!-- https://pkg.go.dev/github.com/org/project -->\n" +
				"- [ ] Coverage service link: <!-- https://app.codecov.io/gh/org/project -->\n" +
				"- [ ] The link in README.md matches the forge link above.",
			Links{},
		},
		{"multiline comment", "<!--\nForge link: https://github.com/org/hidden\n-->\nForge link: " + repo, forge(repo)},
		{"unclosed comment before link", "<!--\nForge link: " + repo + "\npkg.go.dev: " + pkg + "\nCoverage: " + cov, Links{}},
		{"unclosed comment after link", "Forge link: " + repo + "\n<!-- Forge link: https://github.com/org/hidden", forge(repo)},
		{
			"two distinct forge links",
			"Forge link: " + repo + "\nForge link: https://gitlab.com/org/other",
			forge(repo, "https://gitlab.com/org/other"),
		},
		{
			"same forge link spelled differently",
			"Forge link: " + repo + "\nForge link: " + repo + "/\nForge link: " + repo + ".git\nForge link: https://github.com/Org/Project",
			forge(repo),
		},
		{
			"forge link mentioned in a sentence",
			"Forge link: " + repo + "\n- [x] The link in README.md matches the forge link above.\nRelated: https://github.com/org/other",
			forge(repo),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Parse(tc.body); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tc.body, got, tc.want)
			}
		})
	}
}
