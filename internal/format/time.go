package format

import (
	"fmt"
	"math"
	"time"

	"github.com/masumedb/masume/internal/core"
)

// FormatWhen returns a time for a list column. A time from another day also shows the
// date.
func FormatWhen(at, now time.Time) string {
	clock := at.Format("15:04")
	if at.Year() == now.Year() && at.YearDay() == now.YearDay() {
		return clock + at.Format(":05")
	}
	return at.Format("01-02 15:04")
}

// FormatDuration returns a run time in milliseconds or in seconds, whichever is easier to
// read.
func FormatDuration(elapsed time.Duration) string {
	return core.FormatDuration(elapsed)
}

// FormatAge returns the time since a schema was opened, short enough for the detail
// column.
func FormatAge(elapsed time.Duration) string {
	seconds := max(int64(math.Round(elapsed.Seconds())), 0)
	if seconds < 60 {
		return "just now"
	}
	minutes := int64(math.Round(float64(seconds) / 60))
	if minutes < 60 {
		return fmt.Sprintf("%dm ago", minutes)
	}
	hours := int64(math.Round(float64(minutes) / 60))
	if hours < 24 {
		return fmt.Sprintf("%dh ago", hours)
	}
	return fmt.Sprintf("%dd ago", int64(math.Round(float64(hours)/24)))
}
