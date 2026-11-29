package clicky

import (
	"context"
	"testing"
)

func TestMergeOptionsExplicitSelectorReplacesRequestFormat(t *testing.T) {
	requestCtx := ContextWithFormatOptions(context.Background(), FormatOptions{Format: "json", NoColor: true})
	cases := []struct {
		name string
		opts FormatOptions
		want string
	}{
		{"shortcut replaces request format", FormatOptions{YAML: true}, "yaml"},
		{"format replaces request format", FormatOptions{Format: "csv"}, "csv"},
		{"no selector keeps request format", FormatOptions{Verbose: true}, "json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			merged := mergeOptions(nil, FormatOptions{Context: requestCtx}, tc.opts)
			if got := merged.ResolveFormat(); got != tc.want {
				t.Fatalf("ResolveFormat() = %q, want %q", got, tc.want)
			}
			if !merged.NoColor {
				t.Fatalf("request NoColor was dropped")
			}
		})
	}
}
