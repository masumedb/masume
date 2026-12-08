// Package present holds the neutral display models: tree rows, document trees, picker rows,
// screen filters, matching, masking, charts in SVG and text, and the width of text in a
// grid of cells.
package present

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
)

// MeasureText returns the number of terminal cells the text takes. A CJK glyph takes two
// cells and a combining mark takes none, so the number of runes is not the width. The text is
// measured by grapheme cluster, with the width rules of the renderer.
func MeasureText(text string) int {
	return widthOptions.String(format.SafeText(text))
}

// widthOptions are the width rules of the renderer. With RUNEWIDTH_EASTASIAN true, a
// character of ambiguous width takes two cells.
var widthOptions = displaywidth.Options{EastAsianWidth: readEastAsianWidth()}

// readEastAsianWidth returns the RUNEWIDTH_EASTASIAN switch of the environment.
func readEastAsianWidth() bool {
	eastAsian, err := strconv.ParseBool(os.Getenv("RUNEWIDTH_EASTASIAN"))
	return err == nil && eastAsian
}

// measureFirstCluster returns the bytes and the cells of the grapheme cluster at the start of
// the text. A control character or a byte that is not valid text is one cell.
func measureFirstCluster(text string) (size, cells int) {
	if text[0] < utf8.RuneSelf && (len(text) == 1 || text[1] < utf8.RuneSelf) {
		return 1, 1
	}
	character, size := utf8.DecodeRuneInString(text)
	if character == utf8.RuneError || format.IsControlCharacter(character) {
		return size, 1
	}
	cluster := graphemes.FromString(text).First()
	return len(cluster), widthOptions.String(cluster)
}

// MeasureTextUpTo returns the number of cells the text takes and stops at the limit. The
// result is exact below the limit, and is the limit or a little above it for a longer text. A
// cell of a column with a maximum width uses this, because a value that is already wider than
// the maximum is drawn at the maximum width.
func MeasureTextUpTo(text string, limit int) int {
	if limit <= 0 {
		return 0
	}
	used := 0
	for at := 0; at < len(text); {
		size, cells := measureFirstCluster(text[at:])
		// A byte that is not valid text. The exact measurement reads a group of them as one
		// character, so the whole text goes through it.
		if size == 1 && text[at] >= utf8.RuneSelf {
			return MeasureText(text)
		}
		at += size
		used += cells
		if used >= limit {
			return used
		}
	}
	return used
}

// FindCellOfByte returns the cells the text takes before that byte offset. The editor reads
// the column of the caret with it, because a byte of the buffer is not a cell of the screen.
func FindCellOfByte(text string, offset int) int {
	if offset > len(text) {
		offset = len(text)
	}
	if offset <= 0 {
		return 0
	}
	return MeasureText(text[:offset])
}

// FindByteOfCell returns the byte of the text where that cell starts, or the length of the
// text where the cell is past its end. The second cell of a wide glyph answers the byte
// after that glyph, as a press on the right half of one puts the caret after it.
func FindByteOfCell(text string, cell int) int {
	if cell <= 0 {
		return 0
	}
	used := 0
	for at := 0; at < len(text); {
		if used >= cell {
			return at
		}
		size, cells := measureFirstCluster(text[at:])
		at += size
		used += cells
	}
	return len(text)
}

// TruncateText cuts the text to the width and adds an ellipsis at the cut.
func TruncateText(text string, width int) string {
	text = format.SafeText(text)
	if width <= 0 {
		return ""
	}
	if MeasureText(text) <= width {
		return text
	}
	mark := MeasureText("…")
	if width <= mark {
		return shortenEllipsis(width, mark)
	}

	end, used := 0, 0
	for end < len(text) {
		size, cells := measureFirstCluster(text[end:])
		if used+cells > width-mark {
			break
		}
		end += size
		used += cells
	}
	return text[:end] + strings.Repeat(" ", width-mark-used) + "…"
}

// shortenEllipsis returns the mark of cut text for a width no wider than the ellipsis: the
// ellipsis where it fits, otherwise dots.
func shortenEllipsis(width, mark int) string {
	if width == mark {
		return "…"
	}
	return strings.Repeat(".", width)
}

// TruncateTextStart cuts the text to the width from the start and adds an ellipsis at the
// cut.
func TruncateTextStart(text string, width int) string {
	text = format.SafeText(text)
	if width <= 0 {
		return ""
	}
	if MeasureText(text) <= width {
		return text
	}
	mark := MeasureText("…")
	if width <= mark {
		return shortenEllipsis(width, mark)
	}

	start, used := 0, MeasureText(text)
	for start < len(text) && used > width-mark {
		size, cells := measureFirstCluster(text[start:])
		start += size
		used -= cells
	}
	return "…" + strings.Repeat(" ", width-mark-used) + text[start:]
}

// TruncatePath cuts a file path to the width from the start, at a separator where the rest
// fits. The home directory is shown as `~`.
func TruncatePath(path string, width int) string {
	path = format.SafeText(core.ShortenHomePath(path))
	cut := TruncateTextStart(path, width)
	if cut == path {
		return cut
	}
	rest := strings.TrimPrefix(cut, "…")
	at := strings.IndexAny(rest, "/"+string(filepath.Separator))
	if at < 0 || at == len(rest)-1 {
		return cut
	}
	return "…" + rest[at:]
}

// PadText fills the text to the width with spaces.
func PadText(text string, width int) string {
	text = format.SafeText(text)
	used := MeasureText(text)
	if used >= width {
		return text
	}
	return text + strings.Repeat(" ", width-used)
}

// FitText returns the text in exactly this number of cells: cut with an ellipsis, or padded
// with spaces.
func FitText(text string, width int) string {
	return PadText(TruncateText(text, width), width)
}
