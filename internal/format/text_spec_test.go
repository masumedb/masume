package format_test

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/format"
)

func TestFormatCountGroupsTheFigures(t *testing.T) {
	for _, held := range []struct {
		count int64
		want  string
	}{
		{0, "0"}, {1, "1"}, {999, "999"},
		{1000, "1,000"}, {1234567, "1,234,567"}, {-1234, "-1,234"},
	} {
		if answered := format.FormatCount(held.count); answered != held.want {
			t.Errorf("%d reads as %q, wanted %q", held.count, answered, held.want)
		}
	}
}

func TestFormatFileSizeWritesDecimalUnits(t *testing.T) {
	for _, held := range []struct {
		size int64
		want string
	}{{60, "60B"}, {1100, "1.1kB"}, {12_000_000, "12MB"}} {
		if written := format.FormatFileSize(held.size); written != held.want {
			t.Errorf("%d reads as %q, wanted %q", held.size, written, held.want)
		}
	}
}

// The status bar shows the number of rows read and whether more rows exist, so a truncated
// read is never reported as the whole table.
func TestFormatResultSizeSaysWhenThereAreMoreRows(t *testing.T) {
	whole := format.FormatResultSize(3, false, 3, true)
	if strings.Contains(whole, "+") {
		t.Errorf("a whole result reads %q, which suggests there are more", whole)
	}
	truncated := format.FormatResultSize(100, true, 0, false)
	if truncated == whole {
		t.Error("a truncated read reads the same as a whole one")
	}
	if truncated == "" {
		t.Error("a truncated read is described as an empty text")
	}
}

func TestGroupDigitsGroupsOnlyAPlainDecimal(t *testing.T) {
	for _, held := range []struct{ text, want string }{
		{"144602.15", "144,602.15"}, {"-1234567", "-1,234,567"}, {"999.5", "999.5"},
		{"1,234", "1,234"}, {"1e9", "1e9"}, {"NaN", "NaN"}, {"", ""},
	} {
		if grouped := format.GroupDigits(held.text); grouped != held.want {
			t.Errorf("%q reads as %q, wanted %q", held.text, grouped, held.want)
		}
	}
}
