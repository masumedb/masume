package present

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query"
)

// A chart draws one column of a result against another. The rows are read once, and the
// screen and the report both draw the same rows.

// ChartRow is one row of a chart.
type ChartRow struct {
	Label string
	Value float64
	// The value as the result held it, with its digits grouped.
	Written string
}

// BuildChartRows returns the rows of a chart, and the reason a result cannot be drawn.
func BuildChartRows(
	columns []query.ResultColumn, rows [][]any, label, value string, sortsByValue bool,
) ([]ChartRow, string) {
	labelAt := FindColumnIndex(columns, label)
	valueAt := FindColumnIndex(columns, value)
	if valueAt < 0 {
		if value == "" {
			return nil, "this chart names no value column"
		}
		return nil, "the result has no column named " + value
	}

	built := make([]ChartRow, 0, len(rows))
	for index, row := range rows {
		held := ChartRow{Label: strconv.Itoa(index + 1)}
		if labelAt >= 0 && labelAt < len(row) {
			held.Label = format.SafeText(
				core.CollapseWhitespace(core.FormatCell(row[labelAt], "")))
		}
		if valueAt >= len(row) {
			continue
		}
		number, isNumber := ReadChartValue(row[valueAt])
		if !isNumber {
			continue
		}
		held.Value = number
		held.Written = format.GroupDigits(format.SafeText(core.FormatCell(row[valueAt], "")))
		built = append(built, held)
	}
	if len(built) == 0 {
		return nil, "the result holds no number to draw"
	}
	if sortsByValue {
		slices.SortStableFunc(built, func(left, right ChartRow) int {
			switch {
			case left.Value > right.Value:
				return -1
			case left.Value < right.Value:
				return 1
			}
			return 0
		})
	}
	return built, ""
}

// FindColumnIndex returns the column of that name, and -1 where the result has none.
func FindColumnIndex(columns []query.ResultColumn, name string) int {
	if name == "" {
		return -1
	}
	for at, column := range columns {
		if strings.EqualFold(column.Name, name) {
			return at
		}
	}
	return -1
}

// ChartBounds is the range a chart draws over: the lowest value, the highest, and the
// share of the bar the zero line stands at.
type ChartBounds struct {
	Lowest  float64
	Highest float64
	// HoldsNegative is true where a value is below zero, and the bars draw from a line
	// inside the bar rather than from its left edge.
	HoldsNegative bool
}

// ReadChartBounds returns the range of the rows.
func ReadChartBounds(rows []ChartRow) ChartBounds {
	held := ChartBounds{}
	for at, row := range rows {
		if at == 0 {
			held.Lowest, held.Highest = row.Value, row.Value
			continue
		}
		held.Lowest = min(held.Lowest, row.Value)
		held.Highest = max(held.Highest, row.Value)
	}
	held.HoldsNegative = held.Lowest < 0
	return held
}

// BuildChartCells returns how many cells of a bar are filled and where they start. A chart
// of values below zero draws from the zero line, so a bar to the left of it is a loss.
func BuildChartCells(value float64, bounds ChartBounds, width int) (int, int) {
	width = max(width, 0)
	if !bounds.HoldsNegative {
		return 0, resolveBarCells(value, bounds.Highest, width)
	}
	span := bounds.Highest - bounds.Lowest
	if span <= 0 {
		return 0, 0
	}
	zero := resolveBarCells(-bounds.Lowest, span, width)
	if value < 0 {
		from := zero - resolveBarCells(-value, span, width)
		return max(from, 0), zero - max(from, 0)
	}
	return zero, min(resolveBarCells(value, span, width), width-zero)
}

// resolveBarCells returns the cells a value fills of a whole, rounded to the nearest.
func resolveBarCells(value, of float64, width int) int {
	if of <= 0 {
		return 0
	}
	return max(min(int(value/of*float64(width)+0.5), width), 0)
}

// BuildChartBars returns one bar per row as plain text.
func BuildChartBars(rows []ChartRow, labelWidth, barWidth int) []string {
	bounds := ReadChartBounds(rows)
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		from, filled := BuildChartCells(row.Value, bounds, barWidth)
		bar := strings.Repeat(" ", from) + strings.Repeat(meterFilled, filled) +
			strings.Repeat(meterEmpty, max(barWidth-from-filled, 0))
		lines = append(lines,
			FitText(TruncateText(row.Label, labelWidth-1), labelWidth)+bar+"  "+row.Written)
	}
	return lines
}

// ChartSlice is one slice of a pie chart.
type ChartSlice struct {
	Label   string
	Written string
	// Share is the part of the total the slice covers, from 0 to 1.
	Share float64
	// Rest is true for the one slice that covers the rows past the limit.
	Rest bool
}

// BuildChartSlices returns the slices of a pie chart: one per row, and past the limit one
// slice for the rest of the rows. It returns the reason the rows cannot be drawn as a pie.
func BuildChartSlices(rows []ChartRow, limit int) ([]ChartSlice, string) {
	total := 0.0
	for _, row := range rows {
		if row.Value < 0 {
			return nil, "a pie chart cannot draw a value below zero"
		}
		total += row.Value
	}
	if total <= 0 {
		return nil, "the values add up to zero"
	}
	kept := rows
	if limit > 1 && len(rows) > limit {
		kept = rows[:limit-1]
	}
	built := make([]ChartSlice, 0, len(kept)+1)
	for _, row := range kept {
		built = append(built, ChartSlice{Label: row.Label, Written: row.Written, Share: row.Value / total})
	}
	if len(kept) < len(rows) {
		rest := 0.0
		for _, row := range rows[len(kept):] {
			rest += row.Value
		}
		built = append(built, ChartSlice{
			Label:   format.FormatCount(int64(len(rows)-len(kept))) + " more rows",
			Written: format.FormatChartValue(rest), Share: rest / total, Rest: true,
		})
	}
	return built, ""
}

// BuildChartShareBars returns one share bar per slice as plain text.
func BuildChartShareBars(pieces []ChartSlice, labelWidth, barWidth int) []string {
	lines := make([]string, 0, len(pieces))
	for _, slice := range pieces {
		filled := resolveBarCells(slice.Share, 1, barWidth)
		bar := strings.Repeat(meterFilled, filled) + strings.Repeat(meterEmpty, max(barWidth-filled, 0))
		lines = append(lines,
			FitText(TruncateText(slice.Label, labelWidth-1), labelWidth)+bar+"  "+
				format.FormatChartShare(slice.Share))
	}
	return lines
}

// ReadChartValue reads one cell of a result as a number.
func ReadChartValue(value any) (float64, bool) {
	switch held := value.(type) {
	case nil:
		return 0, false
	case float64:
		if math.IsNaN(held) || math.IsInf(held, 0) {
			return 0, false
		}
		return held, true
	case float32:
		v := float64(held)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v, true
	case int:
		return float64(held), true
	case int32:
		return float64(held), true
	case int64:
		return float64(held), true
	case uint64:
		return float64(held), true
	case bool:
		if held {
			return 1, true
		}
		return 0, true
	case string:
		return readChartNumber(held)
	case []byte:
		return readChartNumber(string(held))
	}
	return readChartNumber(core.FormatCell(value, ""))
}

// readChartNumber reads text as a number.
func readChartNumber(written string) (float64, bool) {
	value, err := strconv.ParseFloat(strings.TrimSpace(written), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}
