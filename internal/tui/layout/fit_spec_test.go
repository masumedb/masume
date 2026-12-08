package layout_test

import (
	"testing"

	"github.com/masumedb/masume/internal/tui/layout"
)

func TestFitTextRightPadsOnTheLeft(t *testing.T) {
	for _, held := range []struct {
		text  string
		width int
		want  string
	}{
		{"80.04", 7, "  80.04"}, {"261.60", 6, "261.60"}, {"", 2, "  "}, {"123456", 4, "123…"},
	} {
		if written := layout.FitTextRight(held.text, held.width); written != held.want {
			t.Errorf("%q fitted to %d is %q, wanted %q", held.text, held.width, written, held.want)
		}
	}
}
