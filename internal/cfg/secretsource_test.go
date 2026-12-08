package cfg

import "testing"

func TestQuoteForPlatformWindowsQuotesAndRejectsUnsafeCharacters(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"op://eng/shop/password", `"op://eng/shop/password"`},
		{"a b & calc | more", `"a b & calc | more"`},
		{`path\to\secret\`, `"path\to\secret\\"`},
		{`trailing\\`, `"trailing\\\\"`},
	} {
		got, err := quoteForPlatform("windows", tc.input)
		if err != nil {
			t.Errorf("quoteForPlatform(windows, %q) failed: %v", tc.input, err)
			continue
		}
		if got != tc.want {
			t.Errorf("quoteForPlatform(windows, %q) = %q, want %q", tc.input, got, tc.want)
		}
	}

	for _, unsafe := range []string{
		`foo" & calc`,
		`%USERPROFILE%`,
		`!DELAYED!`,
		"line1\nline2",
		"line1\rline2",
		"null\x00byte",
	} {
		if got, err := quoteForPlatform("windows", unsafe); err == nil {
			t.Errorf("quoteForPlatform(windows, %q) = %q, want error", unsafe, got)
		}
	}
}
