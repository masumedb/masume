package present

import (
	"testing"

	"github.com/clipperhouse/displaywidth"
)

func TestCutTextKeepsItsWidthWhereTheEllipsisTakesTwoCells(t *testing.T) {
	before := widthOptions
	widthOptions = displaywidth.Options{EastAsianWidth: true}
	t.Cleanup(func() { widthOptions = before })

	for _, cut := range []string{TruncateText("abcdefgh", 5), TruncateTextStart("abcdefgh", 5)} {
		if width := MeasureText(cut); width != 5 {
			t.Errorf("%q takes %d cells, wanted 5", cut, width)
		}
	}
	if cut := TruncateText("abcdefgh", 1); cut != "." {
		t.Errorf("a width of one cell holds %q, wanted %q", cut, ".")
	}
	if cut := TruncateText("abcdefgh", 2); cut != "…" {
		t.Errorf("a width of two cells holds %q, wanted %q", cut, "…")
	}
}
