package layout

import (
	"strings"

	"github.com/masumedb/masume/internal/format"
)

// AlignDecimal pads a plain decimal number with spaces on its right, so its point stands
// where a number with this many digits after the point has it. The digits do not change.
func AlignDecimal(text string, fraction int) string {
	_, held, ok := format.SplitDecimal(text)
	if !ok || fraction == 0 {
		return text
	}
	if held == 0 && !strings.Contains(text, ".") {
		return text + strings.Repeat(" ", fraction+1)
	}
	return text + strings.Repeat(" ", fraction-held)
}
