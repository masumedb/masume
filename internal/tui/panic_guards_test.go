package tui

import "testing"

func TestCenterRowsHandlesNonPositiveHeight(t *testing.T) {
	for _, h := range []int{-5, -1, 0} {
		if rows := centerRows([]string{"empty"}, h); len(rows) != 0 {
			t.Errorf("centerRows(..., %d) returned %d rows, want 0", h, len(rows))
		}
	}
}
