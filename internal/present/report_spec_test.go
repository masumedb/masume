package present_test

import (
	"testing"

	"github.com/masumedb/masume/internal/present"
)

func TestMatchesTextReadsTheTypedTextAnywhereInTheCandidate(t *testing.T) {
	for _, held := range []struct {
		name      string
		candidate string
		needle    string
		want      bool
	}{
		{"an empty term matches everything", "orders", "", true},
		{"the start", "orders", "ord", true},
		{"the middle", "orders", "rde", true},
		{"any case", "Orders", "ORD", true},
		{"a subsequence is not enough", "orders", "odr", false},
		{"text that is not there", "orders", "zzz", false},
		{"an empty candidate", "", "a", false},
	} {
		t.Run(held.name, func(t *testing.T) {
			got := present.MatchesText(held.candidate, held.needle)
			if got != held.want {
				t.Errorf("MatchesText(%q, %q) = %v, want %v",
					held.candidate, held.needle, got, held.want)
			}
		})
	}
}
