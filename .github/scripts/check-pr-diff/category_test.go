package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGetCategoryItemCountMatchesExactURL(t *testing.T) {
	t.Setenv("PR_HEAD_SHA", "")
	readme := `# Awesome Go

## Big

- [gogpu](https://github.com/gogpu/gogpu) - GPU framework, see also [ui](https://github.com/gogpu/ui).
- [winrm-cli](https://github.com/masterzen/winrm-cli) - Cli for executing remote commands.
- [other](https://github.com/example/other) - Another package.

## Small

- [winrm](https://github.com/masterzen/winrm) - Go library for WinRM.

## GUI

- [a](https://github.com/example/a) - A.
- [ui](https://github.com/gogpu/ui) - GUI toolkit.
`
	path := filepath.Join(t.TempDir(), "README.md")
	if err := os.WriteFile(path, []byte(readme), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		url       string
		wantCat   string
		wantCount int
	}{
		{"https://github.com/masterzen/winrm", "Small", 1},
		{"https://github.com/masterzen/winrm-cli", "Big", 3},
		{"https://github.com/gogpu/ui", "GUI", 2},
		{"https://github.com/example/missing", "unknown", -1},
	}
	for _, tt := range tests {
		cat, count := getCategoryItemCount(path, tt.url)
		if cat != tt.wantCat || count != tt.wantCount {
			t.Errorf("getCategoryItemCount(%q) = (%q, %d), want (%q, %d)", tt.url, cat, count, tt.wantCat, tt.wantCount)
		}
	}
}
