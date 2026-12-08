package format

import (
	"strconv"
)

// FormatChartShare returns a share as a percentage with one decimal.
func FormatChartShare(share float64) string {
	return strconv.FormatFloat(share*100, 'f', 1, 64) + "%"
}

// FormatChartValue returns one number as a reader sees it.
func FormatChartValue(value float64) string {
	return GroupDigits(strconv.FormatFloat(value, 'f', -1, 64))
}
