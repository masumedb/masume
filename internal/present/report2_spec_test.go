package present_test

import (
	"testing"

	"github.com/masumedb/masume/internal/present"
)

func TestMatchesSubsequenceFindsTheTypedLettersInOrder(t *testing.T) {
	for _, held := range []struct {
		name      string
		candidate string
		needle    string
		want      bool
	}{
		{"an empty term matches everything", "tenant_88231", "", true},
		{"letters spread through the name", "tenant_88231", "t88", true},
		{"the whole name", "orders", "orders", true},
		{"any case", "Orders", "ORD", true},
		{"the letters out of order", "orders", "sred", false},
		{"a letter that is not there", "orders", "ordz", false},
		{"a term longer than the name", "id", "identity", false},
		{"an empty candidate", "", "a", false},
	} {
		t.Run(held.name, func(t *testing.T) {
			got := present.MatchesSubsequence(held.candidate, held.needle)
			if got != held.want {
				t.Errorf("MatchesSubsequence(%q, %q) = %v, want %v",
					held.candidate, held.needle, got, held.want)
			}
		})
	}
}

func TestDescribeScreenFilterExplainsEveryHiddenRow(t *testing.T) {
	columns := []string{"id", "status"}
	for _, held := range []struct {
		name   string
		build  func() present.ScreenFilter
		want   string
		anyOf  []string
		exact  bool
		search string
	}{
		{"nothing hidden", func() present.ScreenFilter {
			return present.NoScreenFilter()
		}, "", nil, true, ""},
		{"one value of one column", func() present.ScreenFilter {
			return present.ApplyValueFilter(present.NoScreenFilter(), 1,
				map[string]bool{"new": true}, 3)
		}, "showing status = new", nil, true, ""},
		{"a search alone", func() present.ScreenFilter {
			return present.ApplySearchTerm(present.NoScreenFilter(), "ada")
		}, "rows matching ada", nil, true, ""},
		{"a value and a search", func() present.ScreenFilter {
			held := present.ApplyValueFilter(present.NoScreenFilter(), 1,
				map[string]bool{"new": true}, 3)
			return present.ApplySearchTerm(held, "ada")
		}, "showing status = new · rows matching ada", nil, true, ""},
		{"a column the names do not reach", func() present.ScreenFilter {
			return present.ApplyValueFilter(present.NoScreenFilter(), 7,
				map[string]bool{"x": true}, 3)
		}, "showing column 8 = x", nil, true, ""},
	} {
		t.Run(held.name, func(t *testing.T) {
			got := present.DescribeScreenFilter(held.build(), columns)
			if got != held.want {
				t.Errorf("got %q, want %q", got, held.want)
			}
		})
	}
}

func TestDescribeScreenFilterCountsTheValuesWhereThereIsMoreThanOne(t *testing.T) {
	filter := present.ApplyValueFilter(present.NoScreenFilter(), 1,
		map[string]bool{"new": true, "paid": true}, 5)
	got := present.DescribeScreenFilter(filter, []string{"id", "status"})
	if got != "showing status of 2" {
		t.Errorf("got %q, want %q", got, "showing status of 2")
	}
}

func TestDescribeScreenFilterNamesTheColumnsInOrder(t *testing.T) {
	filter := present.ApplyValueFilter(present.NoScreenFilter(), 1,
		map[string]bool{"new": true}, 3)
	filter = present.ApplyValueFilter(filter, 0, map[string]bool{"7": true}, 3)
	got := present.DescribeScreenFilter(filter, []string{"id", "status"})
	if got != "showing id = 7 · status = new" {
		t.Errorf("got %q, want the columns in order", got)
	}
}
