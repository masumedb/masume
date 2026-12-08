package format_test

import (
	"testing"

	"github.com/masumedb/masume/internal/format"
)

func TestCompactJSONPutsADocumentBackOnOneLine(t *testing.T) {
	for _, held := range []struct {
		name string
		text string
		want string
		is   bool
	}{
		{"an object", "{\n  \"a\": 1\n}", `{"a":1}`, true},
		{"a list", "[\n  1,\n  2\n]", "[1,2]", true},
		{"a number", "12", "12", true},
		{"text", `"ada"`, `"ada"`, true},
		{"a boolean", "true", "true", true},
		{"a null", "null", "null", true},
		{"what is not a document", "not json", "", false},
		{"nothing", "", "", false},
		{"blanks", "   ", "", false},
		{"a broken document", `{"a":`, "", false},
	} {
		t.Run(held.name, func(t *testing.T) {
			got, is := format.CompactJSON(held.text)
			if is != held.is {
				t.Fatalf("read as JSON = %v, want %v", is, held.is)
			}
			if is && got != held.want {
				t.Errorf("got %q, want %q", got, held.want)
			}
		})
	}
}

func TestFormatForViewerIndentsADocumentAndLeavesTheRestAlone(t *testing.T) {
	for _, held := range []struct {
		name     string
		value    any
		dataType string
		want     string
	}{
		{"a document column", `{"a":1}`, "json", "{\n  \"a\": 1\n}"},
		{"a text column holding a document", `{"a":1}`, "text", `{"a":1}`},
		{"plain text", "ada", "text", "ada"},
		{"a number", int64(7), "integer", "7"},
		{"nothing", nil, "text", "NULL"},
		{"a document column holding what is not a document", "not json", "json", "not json"},
	} {
		t.Run(held.name, func(t *testing.T) {
			got := format.FormatForViewer(held.value, held.dataType)
			if got != held.want {
				t.Errorf("got %q, want %q", got, held.want)
			}
		})
	}
}
