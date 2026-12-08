// Package format holds the text forms of values and the sentences that both front ends show.
package format

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// FormatCount returns a number with a comma every three digits.
func FormatCount(count int64) string {
	return GroupDigits(strconv.FormatInt(count, 10))
}

// plainDecimal matches a decimal number with no sign other than a minus, no exponent and
// no separators.
var plainDecimal = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// GroupDigits returns a plain decimal with a comma every three digits of its integer part.
// Other text is returned unchanged.
func GroupDigits(text string) string {
	if !plainDecimal.MatchString(text) {
		return text
	}
	sign, digits := "", text
	if strings.HasPrefix(digits, "-") {
		sign, digits = "-", digits[1:]
	}
	whole, fraction, _ := strings.Cut(digits, ".")
	var grouped strings.Builder
	for at, digit := range whole {
		if at > 0 && (len(whole)-at)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(digit)
	}
	if fraction != "" {
		return sign + grouped.String() + "." + fraction
	}
	return sign + grouped.String()
}

// FormatFileSize returns a size in bytes in decimal units, such as `60B`, `1.1kB` or `12MB`.
func FormatFileSize(size int64) string {
	if size < 1000 {
		return strconv.FormatInt(size, 10) + "B"
	}
	value := float64(size)
	for _, unit := range []string{"kB", "MB", "GB", "TB"} {
		value /= 1000
		if value < 1000 || unit == "TB" {
			if value < 10 {
				return strconv.FormatFloat(value, 'f', 1, 64) + unit
			}
			return strconv.FormatFloat(value, 'f', 0, 64) + unit
		}
	}
	return ""
}

// FormatCountOf returns a count and the name of the counted object, in the correct
// grammatical number.
func FormatCountOf(count int64, one, many string) string {
	if count == 1 {
		return FormatCount(count) + " " + one
	}
	return FormatCount(count) + " " + many
}

// FormatRowCount returns a row count.
func FormatRowCount(count int64) string {
	return FormatCountOf(count, "row", "rows")
}

// FormatResultSize returns the size of a result. It never reports more than the client
// knows, so a partial read is marked until the user requests the total.
func FormatResultSize(shown int, truncated bool, totalRows int64, hasTotal bool) string {
	if hasTotal {
		if int64(shown) >= totalRows {
			return FormatRowCount(int64(shown))
		}
		return fmt.Sprintf("%s of %s rows", FormatCount(int64(shown)), FormatCount(totalRows))
	}
	if truncated {
		return FormatCount(int64(shown)) + "+ rows"
	}
	return FormatRowCount(int64(shown))
}

// FormatEstimatedRows returns a row estimate short enough for the detail column.
func FormatEstimatedRows(count int64) string {
	if count <= 0 {
		return ""
	}
	if count >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(count)/1_000_000)
	}
	if count >= 1_000 {
		return fmt.Sprintf("%.1fk", float64(count)/1_000)
	}
	return strconv.FormatInt(count, 10)
}
