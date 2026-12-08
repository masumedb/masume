package format

import (
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
)

// NullDisplay is the grid form of a null, because the text "NULL" can be a stored value.
const NullDisplay = "∅"

// EmptyTextDisplay is the grid form of an empty string.
const EmptyTextDisplay = "''"

// SafeText returns the text a terminal can draw. A value from the server can contain an
// invalid byte or a control character: an escape would colour the rest of the frame, a
// carriage return would move the cursor over the border of a pane, and neither one takes the
// measured number of cells. Each one becomes a space.
func SafeText(text string) string {
	if !needsSafeText(text) {
		return text
	}
	built := &strings.Builder{}
	built.Grow(len(text))
	for _, character := range strings.ToValidUTF8(text, "\uFFFD") {
		if IsControlCharacter(character) {
			built.WriteByte(' ')
			continue
		}
		built.WriteRune(character)
	}
	return built.String()
}

// needsSafeText is true if the text contains a character the terminal acts on, so a normal
// value is returned unchanged.
func needsSafeText(text string) bool {
	high := false
	for at := 0; at < len(text); at++ {
		switch {
		case text[at] < 0x20 || text[at] == 0x7f:
			return true
		// The C1 controls, which UTF-8 writes as 0xc2 and the byte itself.
		case text[at] == 0xc2 && at+1 < len(text) && text[at+1] >= 0x80 && text[at+1] <= 0x9f:
			return true
		case text[at] >= 0x80:
			high = true
		}
	}
	return high && !utf8.ValidString(text)
}

// IsControlCharacter is true for a character the terminal acts on and does not draw.
func IsControlCharacter(character rune) bool {
	return character < 0x20 || character == 0x7f || (character >= 0x80 && character <= 0x9f)
}

// IsNumberText is true for a number written as text, such as `-1,204.5` or `12%`.
func IsNumberText(text string) bool {
	text = strings.TrimSuffix(strings.ReplaceAll(text, ",", ""), "%")
	_, err := strconv.ParseFloat(text, 64)
	return err == nil
}

// RowFormat is the column information the grid writes a row with.
type RowFormat struct {
	DataTypes []string
	Masked    map[int]bool
	// Zoned marks the columns of moments, which are written in Zone with the offset. A nil
	// Zone keeps the zone of each value.
	Zoned map[int]bool
	Zone  *time.Location
}

// zonedTimeLayout is the layout of a moment in a zoned column.
const zonedTimeLayout = "2006-01-02 15:04:05.999999999 -07:00"

// FormatRow returns one row as cell text, which the grid draws, searches and measures. A
// masked column is hidden on screen only. A copy or an export keeps the value.
func FormatRow(row []any, format RowFormat) []string {
	dataTypes, masked := format.DataTypes, format.Masked
	written := make([]string, 0, len(row))
	for index, cell := range row {
		if masked[index] {
			written = append(written, MaskedDisplay)
			continue
		}
		if cell == nil {
			written = append(written, NullDisplay)
			continue
		}
		dataType := ""
		if index < len(dataTypes) {
			dataType = dataTypes[index]
		}
		// A document is drawn as a summary. A cell is one line, and the first
		// characters of the text show only the name of the first field.
		if held, isDocument := cell.(core.DocumentValue); isDocument {
			written = append(written, held.DescribeShape())
			continue
		}
		if held, isTime := cell.(time.Time); isTime && format.Zoned[index] {
			written = append(written, formatZonedMoment(held, format.Zone))
			continue
		}
		if held, isBinary := cell.([]byte); isBinary && len(held) > binaryPreviewBytes {
			written = append(written, formatBinaryPreview(held))
			continue
		}
		written = append(written, SafeText(core.CollapseWhitespace(core.FormatCell(cell, dataType))))
	}
	return written
}

// binaryPreviewBytes is the most bytes of a binary value a grid cell shows.
const binaryPreviewBytes = 32

// formatBinaryPreview returns the first bytes of a binary value in hex, and the value size.
func formatBinaryPreview(value []byte) string {
	shown := value[:min(len(value), binaryPreviewBytes)]
	return `\x` + hex.EncodeToString(shown) + "… (" + core.FormatByteSize(len(value)) + ")"
}

// FormatRows returns every row as cell text.
func FormatRows(rows [][]any, format RowFormat) [][]string {
	written := make([][]string, 0, len(rows))
	for _, row := range rows {
		written = append(written, FormatRow(row, format))
	}
	return written
}

// IsJSONType is true for a column type that holds a document. The viewer indents it, the
// cell editor shows it on several lines, and a save writes it back on one line.
func IsJSONType(dataType string) bool {
	return core.IsDocumentType(dataType)
}

var jsonStart = regexp.MustCompile(`^[[{"]|^-?\d|^true$|^false$|^null$`)

// PrettifyJSON returns indented JSON, and false if the text is not JSON.
func PrettifyJSON(text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || !jsonStart.MatchString(trimmed) {
		return "", false
	}
	value, isJSON := core.ReadJSON(trimmed)
	if !isJSON {
		return "", false
	}
	return value.WriteIndented("  "), true
}

// CompactJSON returns the value on one line, and false if the text is not JSON.
func CompactJSON(text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", false
	}
	value, isJSON := core.ReadJSON(trimmed)
	if !isJSON {
		return "", false
	}
	return value.Write(), true
}

// formatZonedMoment returns a moment in the zone, with the offset. A nil zone keeps the zone
// of the moment.
func formatZonedMoment(moment time.Time, zone *time.Location) string {
	if zone != nil {
		moment = moment.In(zone)
	}
	return moment.Format(zonedTimeLayout)
}

// FormatColumnForViewer returns a value of the column for the full-height viewer. A moment of
// a zoned column is written as the grid writes it.
func FormatColumnForViewer(value any, column db.ResultColumn, zone *time.Location) string {
	if held, isTime := value.(time.Time); isTime && column.Zoned {
		return formatZonedMoment(held, zone)
	}
	return FormatForViewer(value, column.DataType)
}

// FormatForViewer returns a value for the full-height viewer: JSON is indented, and every
// other value keeps its line breaks.
func FormatForViewer(value any, dataType string) string {
	if value == nil {
		return core.NullText
	}
	text := core.FormatCell(value, dataType)
	if IsJSONType(dataType) || core.IsStructuredValue(value) {
		if written, isJSON := PrettifyJSON(text); isJSON {
			return written
		}
	}
	return text
}

// SafeLines returns a block of text the terminal can draw and keeps the line breaks. Every
// other control character becomes a space.
func SafeLines(text string) string {
	if !needsSafeText(text) {
		return text
	}
	lines := strings.Split(text, "\n")
	for at, line := range lines {
		lines[at] = SafeText(line)
	}
	return strings.Join(lines, "\n")
}

// SplitDecimal returns the digits before and after the point of a plain decimal number, such
// as "-12.50". It returns false for any other text, such as "1e10" or "∅".
func SplitDecimal(text string) (int, int, bool) {
	digits := strings.TrimPrefix(text, "-")
	whole, fraction, hasPoint := strings.Cut(digits, ".")
	if whole == "" || !isDigits(whole) || (hasPoint && !isDigits(fraction)) {
		return 0, 0, false
	}
	if !hasPoint {
		return len(text), 0, true
	}
	return len(text) - len(fraction) - 1, len(fraction), true
}

func isDigits(text string) bool {
	for _, character := range text {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

// MaskedDisplay is drawn in place of a hidden value.
const MaskedDisplay = "••••••"
