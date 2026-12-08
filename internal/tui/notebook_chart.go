package tui

import (
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/present"
)

// A chart cell reads the result of another cell of the same notebook. It holds no rows of
// its own, so it draws nothing until that cell has run.

// The widths of one row of a chart.
const (
	chartLabelWidth = 16
	chartValueWidth = 12
)

// buildChartLines returns the rows a chart cell draws, already styled.
func (model *Model) buildChartLines(
	tab *app.Tab, cell *app.NotebookCell, width int,
) []string {
	theme := model.styles.Theme
	spec := notebook.ReadChart(notebook.Cell{Attrs: cell.Attrs})
	lines := []string{paintText(theme.Muted, theme.Panel,
		present.FitText(notebook.DescribeChart(spec), width))}

	points, problem := tab.ReadCellChartRows(spec)
	if problem != "" {
		return append(lines, paintText(theme.Warning, theme.Panel,
			present.FitText(problem, width)))
	}
	points = app.CapChartRows(points, spec.Top)
	switch spec.Shape {
	case notebook.ChartLine:
		return append(lines, model.renderChartLine(points, width)...)
	case notebook.ChartPie:
		return append(lines, model.renderChartPie(points, width)...)
	}
	return append(lines, model.renderChartBars(points, width)...)
}

// renderChartBars draws one bar per row. A chart of values below zero draws them from the
// zero line, so a loss reads as a bar on the other side of it.
func (model *Model) renderChartBars(points []present.ChartRow, width int) []string {
	theme := model.styles.Theme
	bounds := present.ReadChartBounds(points)
	barWidth := max(width-chartLabelWidth-chartValueWidth-2, 4)

	lines := make([]string, 0, len(points)+1)
	for at, point := range points {
		if at >= app.ChartRowLimit {
			lines = append(lines, paintText(theme.Faint, theme.Panel,
				present.FitText(format.FormatCount(int64(len(points)-app.ChartRowLimit))+
					" more rows", width)))
			break
		}
		from, filled := present.BuildChartCells(point.Value, bounds, barWidth)
		ink := theme.Accent
		if point.Value < 0 {
			ink = theme.Error
		}
		lines = append(lines,
			paintText(theme.Text, theme.Panel,
				present.FitText(present.TruncateText(point.Label, chartLabelWidth-1),
					chartLabelWidth))+
				paintText(theme.Faint, theme.Panel, strings.Repeat("·", from))+
				paintText(ink, theme.Panel, strings.Repeat("▇", filled))+
				paintText(theme.Faint, theme.Panel,
					strings.Repeat("░", max(barWidth-from-filled, 0)))+
				paintText(theme.AccentAlt, theme.Panel,
					present.FitText("  "+point.Written, chartValueWidth+2)))
	}
	return lines
}

// renderChartLine draws every value in one row of blocks.
func (model *Model) renderChartLine(points []present.ChartRow, width int) []string {
	theme := model.styles.Theme
	values := make([]float64, 0, len(points))
	for _, point := range points {
		values = append(values, point.Value)
	}
	return []string{
		paintText(theme.Accent, theme.Panel,
			present.FitText(present.BuildSparkline(values), width)),
		paintText(theme.Muted, theme.Panel, present.FitText(app.DescribeChartRange(points), width)),
	}
}

// renderChartPie draws one share bar per slice, each in its own colour, with its percentage.
func (model *Model) renderChartPie(points []present.ChartRow, width int) []string {
	theme := model.styles.Theme
	pieces, problem := present.BuildChartSlices(points, present.ChartSliceLimit)
	if problem != "" {
		return []string{paintText(theme.Warning, theme.Panel, present.FitText(problem, width))}
	}
	barWidth := max(width-chartLabelWidth-chartValueWidth-2, 4)
	lines := make([]string, 0, len(pieces))
	for at, slice := range pieces {
		ink := theme.Faint
		if !slice.Rest {
			ink = theme.FindColor(present.ChartSeries[at%len(present.ChartSeries)])
		}
		filled := min(int(slice.Share*float64(barWidth)+0.5), barWidth)
		lines = append(lines,
			paintText(theme.Text, theme.Panel,
				present.FitText(present.TruncateText(slice.Label, chartLabelWidth-1),
					chartLabelWidth))+
				paintText(ink, theme.Panel, strings.Repeat("▇", filled))+
				paintText(theme.Faint, theme.Panel, strings.Repeat("░", barWidth-filled))+
				paintText(theme.AccentAlt, theme.Panel,
					present.FitText("  "+format.FormatChartShare(slice.Share), chartValueWidth+2)))
	}
	return lines
}
