package tui

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/present"
)

// progressBarWidth is how many cells the bar of a card takes.
const progressBarWidth = 24

// renderProgress draws one line: the bar where the size of the run is known, then the counts
// and the part that runs now.
func (model *Model) renderProgress(held app.Progress, width int) string {
	if !held.IsStarted() {
		return ""
	}
	written := held.Describe()
	if !held.HoldsBar() {
		return model.styles.Muted().Render(present.TruncateText(written, width))
	}

	bar := present.BuildMeter(float64(held.Done), float64(held.Total), progressBarWidth)
	return model.styles.Accent().Render(bar) + " " +
		model.styles.Muted().Render(present.TruncateText(
			written, max(width-progressBarWidth-1, 8)))
}
