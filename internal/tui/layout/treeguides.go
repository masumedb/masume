package layout

import (
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/present"
)

// The guide line on the left of a tree. Without it the indent is the only indication of the
// depth, and the user has to count it.
const (
	// guideContinues marks a branch with more rows below this row at this depth.
	guideContinues = "│ "
	// guideLast marks the last row of a branch, which ends the line of its siblings.
	guideLast = "╰ "
	// guideClear marks a branch that ended above this row, so this depth draws nothing.
	guideClear = "  "
)

// buildGuide returns the prefix of one row, one cell per depth above it.
func buildGuide(depth int, open []bool) string {
	var guide strings.Builder
	for level := 1; level <= depth; level++ {
		if level < len(open) && open[level] {
			guide.WriteString(guideContinues)
			continue
		}
		if level < depth {
			guide.WriteString(guideClear)
			continue
		}
		guide.WriteString(guideLast)
	}
	return guide.String()
}

// markDepthOpen keeps this depth open and closes every deeper depth.
func markDepthOpen(open []bool, depth int) []bool {
	for len(open) <= depth {
		open = append(open, false)
	}
	open[depth] = true
	for deeper := depth + 1; deeper < len(open); deeper++ {
		open[deeper] = false
	}
	return open
}

// BuildGuidesForDepths returns the prefix of each row of a small tree given as the depth of
// each row, in the order the rows are drawn. It is for a tree that is built whole and drawn
// whole, such as the sessions waiting for a lock. A tree of thousands of rows uses
// BuildTreeGuidesWithin, which builds only the prefixes of the rows on screen.
func BuildGuidesForDepths(depths []int) []string {
	guides := make([]string, len(depths))
	open := []bool{}
	for index := len(depths) - 1; index >= 0; index-- {
		depth := max(depths[index], 0)
		guides[index] = buildGuide(depth, open)
		open = markDepthOpen(open, depth)
	}
	return guides
}

// BuildTreeGuidesWithin returns the prefix of each row between two positions, in that order.
// The rows are read from the bottom to the top: a depth stays open while a row is at that
// depth, and every deeper depth closes at the next row above it. So the walk starts at the
// last row for every window, and only the prefixes inside the window are built. Before this,
// a pane of forty rows over an open catalog of thousands built every prefix.
func BuildTreeGuidesWithin(rows []present.TreeRow, from, to int) []string {
	from = max(from, 0)
	to = min(to, len(rows))
	if from >= to {
		return nil
	}

	guides := make([]string, to-from)
	open := []bool{}
	for index, row := range slices.Backward(rows) {
		depth := row.Depth
		if index >= from && index < to {
			guides[index-from] = buildGuide(depth, open)
		}
		open = markDepthOpen(open, depth)
	}
	return guides
}
