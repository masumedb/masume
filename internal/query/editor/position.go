package editor

import (
	"strings"

	"github.com/masumedb/masume/internal/core"
)

// TextPosition is a line and a column, counted from one.
type TextPosition struct {
	Line   int
	Column int
}

// ResolvePosition returns the line and the column of an offset in the text.
func ResolvePosition(text string, offset int) TextPosition {
	capped := core.ClampWithin(offset, len(text))
	before := text[:capped]
	lastBreak := strings.LastIndexByte(before, '\n')
	return TextPosition{
		Line:   strings.Count(before, "\n") + 1,
		Column: capped - lastBreak,
	}
}

// LineSpan is a span cut to its first line, in columns from zero.
type LineSpan struct {
	Line  int
	Start int
	End   int
}

// ResolveLineSpan returns the span of an error on its first line. A span over several lines
// is marked on the first line only.
func ResolveLineSpan(text string, diagnostic Diagnostic) LineSpan {
	at := ResolvePosition(text, diagnostic.Start)
	lineStart := diagnostic.Start - (at.Column - 1)
	lineEnd := len(text)
	if broke := strings.IndexByte(text[core.ClampWithin(diagnostic.Start, len(text)):], '\n'); broke != -1 {
		lineEnd = core.ClampWithin(diagnostic.Start, len(text)) + broke
	}

	start := at.Column - 1
	end := min(diagnostic.End, lineEnd)
	end -= lineStart
	if end < start+1 {
		end = start + 1
	}
	return LineSpan{Line: at.Line - 1, Start: start, End: end}
}
