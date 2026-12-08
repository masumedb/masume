package layout

import (
	"strings"

	"github.com/masumedb/masume/internal/present"
)

// FitTextRight returns the text in exactly this number of cells: cut with an ellipsis, or
// padded with spaces on the left.
func FitTextRight(text string, width int) string {
	text = present.TruncateText(text, width)
	return strings.Repeat(" ", max(width-present.MeasureText(text), 0)) + text
}
