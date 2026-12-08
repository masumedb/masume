package format_test

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/format"
)

// A server returns the content of a row unchanged, and the terminal acts on a part of it. A
// byte that moves the cursor or starts a colour would break the frame, so every value is
// converted to safe text before it is drawn.
func TestSafeTextTakesOutWhatATerminalWouldActOn(t *testing.T) {
	for _, held := range []struct {
		name  string
		text  string
		holds string
	}{
		{"an escape", "red\x1b[31mtext", "\x1b"},
		{"a control sequence introducer", "\x9bcsi", "\x9b"},
		{"a bell", "bell\ahere", "\a"},
		{"a carriage return", "back\rhere", "\r"},
		{"a null byte", "null\x00byte", "\x00"},
		{"a delete", "del\x7fhere", "\x7f"},
	} {
		t.Run(held.name, func(t *testing.T) {
			written := format.SafeText(held.text)
			if strings.Contains(written, held.holds) {
				t.Errorf("%q became %q, which still holds the character", held.text, written)
			}
		})
	}
}

// A line break inside a value would move the rest of the frame down one row, so a value in a
// grid cell contains no line break.
func TestSafeTextKeepsAValueOnOneRow(t *testing.T) {
	for _, text := range []string{"line\nbreak", "line\r\nbreak", "a\n\nb"} {
		written := format.SafeText(text)
		if strings.ContainsAny(written, "\n\r") {
			t.Errorf("%q became %q, which still breaks the row", text, written)
		}
	}
}

// A block of text keeps its line breaks, because the cell viewer draws it on several rows.
// Every other control character becomes a space.
func TestSafeLinesKeepsTheBreaksAndNothingElse(t *testing.T) {
	written := format.SafeLines("first\rline\nsecond\aline")
	if strings.Count(written, "\n") != 1 {
		t.Errorf("%q does not hold the one break it was given", written)
	}
	if strings.ContainsAny(written, "\r\a") {
		t.Errorf("%q still holds a control character", written)
	}
}

func TestPrettifyAndCompactJsonRoundTrip(t *testing.T) {
	const compact = `{"customer":"ada","total":12.5}`

	pretty, is := format.PrettifyJSON(compact)
	if !is {
		t.Fatal("valid JSON was not prettified")
	}
	if !strings.Contains(pretty, "\n") {
		t.Errorf("the pretty form holds no line break:\n%s", pretty)
	}

	again, is := format.CompactJSON(pretty)
	if !is {
		t.Fatal("the pretty form was not compacted")
	}
	if again != compact {
		t.Errorf("the round trip gave %q, wanted %q", again, compact)
	}
}

func TestPrettifyJsonRefusesWhatIsNotJson(t *testing.T) {
	for _, text := range []string{"", "ada", "{not json", "{}{}"} {
		if _, is := format.PrettifyJSON(text); is {
			t.Errorf("%q was read as JSON", text)
		}
	}
}

func TestIsJsonTypeReadsTheTypesAServerNames(t *testing.T) {
	for _, dataType := range []string{"json", "jsonb"} {
		if !format.IsJSONType(dataType) {
			t.Errorf("%q does not read as a JSON type", dataType)
		}
	}
	// The name comes from the catalog of the server in lower case, so the comparison is
	// exact.
	for _, dataType := range []string{"", "text", "integer", "jsonish", "JSON"} {
		if format.IsJSONType(dataType) {
			t.Errorf("%q reads as a JSON type", dataType)
		}
	}
}

// A column that holds a document is indented in the full-height viewer, for every server.
// MongoDB uses the type names `object` and `array`, and a SQL server uses `json`.
func TestIsJSONTypeNamesEveryColumnThatHoldsADocument(t *testing.T) {
	for _, held := range []struct {
		dataType string
		want     bool
	}{
		{"json", true}, {"jsonb", true},
		{"object", true}, {"array", true},
		{"text", false}, {"varchar", false}, {"objectId", false},
		// A column the sample found with several types is not a document column.
		{"mixed", false},
	} {
		if answered := format.IsJSONType(held.dataType); answered != held.want {
			t.Errorf("%q reads as a document column=%v, wanted %v",
				held.dataType, answered, held.want)
		}
	}
}

// The viewer indents the document of a MongoDB cell. The grid draws it on one line.
func TestFormatForViewerIndentsAMongodbDocument(t *testing.T) {
	written := format.FormatForViewer(`{"sku":"MN-003","qty":2}`, "object")
	if !strings.Contains(written, "\n") {
		t.Errorf("the document was not indented:\n%s", written)
	}
	if !strings.Contains(written, `"sku": "MN-003"`) {
		t.Errorf("the document reads:\n%s", written)
	}
}

func TestIsNumberText(t *testing.T) {
	for _, held := range []struct {
		text string
		want bool
	}{
		{"304,274.92", true}, {"-12", true}, {"12%", true}, {"1e3", true},
		{"NL", false}, {"", false}, {"12 kg", false}, {"2026-09-11", false},
	} {
		if got := format.IsNumberText(held.text); got != held.want {
			t.Errorf("%q is a number: %v, wanted %v", held.text, got, held.want)
		}
	}
}
