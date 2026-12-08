package editor_test

import (
	"testing"

	"github.com/masumedb/masume/internal/query/editor"
)

func TestResolveLineSpanPointsAtTheLineAndColumnOfAFault(t *testing.T) {
	const text = "select a\nfrom t\nwhere b"
	for _, held := range []struct {
		name  string
		start int
		end   int
		line  int
	}{
		{"the first line", 0, 6, 0},
		{"the second line", 9, 13, 1},
		{"the third line", 16, 21, 2},
		{"a span over two lines is marked on the first", 7, 12, 0},
		{"the very end", 22, 23, 2},
	} {
		t.Run(held.name, func(t *testing.T) {
			span := editor.ResolveLineSpan(text,
				editor.Diagnostic{Start: held.start, End: held.end})
			if span.Line != held.line {
				t.Errorf("Line = %d, want %d", span.Line, held.line)
			}
		})
	}
}

func TestResolveLineSpanAlwaysCoversAtLeastOneCell(t *testing.T) {
	// The span is a column range on its line. An error of zero width must still be
	// visible, so it covers the cell at its position.
	const text = "select a"
	for _, held := range []struct {
		name  string
		start int
		end   int
	}{
		{"a fault of no width", 3, 3},
		{"an end before the start", 5, 2},
		{"before the start of the text", -5, -1},
		{"past the end of the text", 500, 505},
	} {
		t.Run(held.name, func(t *testing.T) {
			span := editor.ResolveLineSpan(text,
				editor.Diagnostic{Start: held.start, End: held.end})
			if span.End <= span.Start {
				t.Errorf("span %+v covers no cell", span)
			}
			if span.Line < 0 {
				t.Errorf("span %+v points at no line", span)
			}
		})
	}
}
