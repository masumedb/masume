package resultdiff_test

import (
	"testing"

	"github.com/masumedb/masume/internal/resultdiff"
)

func TestCompareDistinguishesSQLNullFromStringNullAndKeepsDuplicateColumns(t *testing.T) {
	diff := resultdiff.Compare(
		resultdiff.Side{Columns: []string{"id", "val"}, Key: []string{"id"}, Rows: [][]any{{1, nil}}},
		resultdiff.Side{Columns: []string{"id", "val"}, Key: []string{"id"}, Rows: [][]any{{1, "NULL"}}},
	)
	if diff.Same != 0 || len(diff.Rows) != 1 || diff.Rows[0].Change != resultdiff.ChangeAltered {
		t.Errorf("NULL vs \"NULL\" diff = %+v, want 1 altered row", diff)
	}

	dup := resultdiff.Compare(
		resultdiff.Side{Columns: []string{"id", "id"}, Rows: [][]any{{1, 10}}},
		resultdiff.Side{Columns: []string{"id", "id"}, Rows: [][]any{{1, 20}}},
	)
	if dup.Same != 0 || len(dup.Rows) != 2 {
		t.Errorf("duplicate column diff = %+v, want 2 differing rows (added+removed)", dup)
	}
}
