package main

import (
	"strings"
	"testing"
)

func TestManualMergeReport(t *testing.T) {
	const reason = "PUT /repos/o/r/pulls/6824/merge: 403 Resource not accessible"
	tests := []struct {
		name     string
		skips    []manualMerge
		wantAnn  string
		wantSums []string
	}{
		{name: "nil"},
		{name: "empty", skips: []manualMerge{}},
		{
			name:    "one",
			skips:   []manualMerge{{6824, reason}},
			wantAnn: "::warning title=needs manual merge::#6824 " + reason + "\n",
			wantSums: []string{
				"### Needs manual merge\n",
				"- #6824: " + reason + "\n",
			},
		},
		{
			name:    "several keep input order",
			skips:   []manualMerge{{6824, "a"}, {6828, "b"}},
			wantAnn: "::warning title=needs manual merge::#6824 a\n::warning title=needs manual merge::#6828 b\n",
			wantSums: []string{
				"- #6824: a\n- #6828: b\n",
			},
		},
		{
			name:    "hostile reason stays on one line",
			skips:   []manualMerge{{1, "a\nb\r::error::x 100% , :"}},
			wantAnn: "::warning title=needs manual merge::#1 a%0Ab%0D::error::x 100%25 , :\n",
			wantSums: []string{
				"- #1: a b ::error::x 100% , :\n",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ann, sum := manualMergeReport(tt.skips)
			if ann != tt.wantAnn {
				t.Errorf("annotations = %q, want %q", ann, tt.wantAnn)
			}
			if got := strings.Count(ann, "\n"); got != len(tt.skips) {
				t.Errorf("annotation lines = %d, want %d", got, len(tt.skips))
			}
			if strings.Contains(ann, "\r") {
				t.Errorf("annotations contain a raw CR: %q", ann)
			}
			if len(tt.skips) == 0 {
				if sum != "" {
					t.Errorf("summary = %q, want empty", sum)
				}
				return
			}
			for _, want := range tt.wantSums {
				if !strings.Contains(sum, want) {
					t.Errorf("summary %q does not contain %q", sum, want)
				}
			}
			if got := strings.Count(sum, "\n- #"); got != len(tt.skips) {
				t.Errorf("summary items = %d, want %d", got, len(tt.skips))
			}
		})
	}
}

func TestEscapeData(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"plain", "plain"},
		{"100%", "100%25"},
		{"%0A", "%250A"},
		{"a\r\nb", "a%0D%0Ab"},
		{"a:b,c", "a:b,c"},
		{"::error::x", "::error::x"},
	}
	for _, tt := range tests {
		if got := escapeData(tt.in); got != tt.want {
			t.Errorf("escapeData(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestEscapeProperty(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"plain", "plain"},
		{"100%", "100%25"},
		{"a\r\nb", "a%0D%0Ab"},
		{"a:b,c", "a%3Ab%2Cc"},
		{"::x", "%3A%3Ax"},
	}
	for _, tt := range tests {
		if got := escapeProperty(tt.in); got != tt.want {
			t.Errorf("escapeProperty(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
