package tui

import (
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

func (model *Model) pinResult(connection *app.Connection, tab *app.Tab) (tea.Model, tea.Cmd) {
	if notice := model.workspace.PinResult(tab); notice != "" {
		connection.Show(notice)
	}
	return model, nil
}

func (model *Model) compareWithPinned(connection *app.Connection, tab *app.Tab) (tea.Model, tea.Cmd) {
	notice, shown := model.workspace.CompareWithPinned(tab)
	if notice != "" {
		connection.Show(notice)
	}
	if shown {
		paneState := model.readPaneView(tab)
		paneState.detailOffset = 0
		paneState.detailColumnOffset = 0
	}
	return model, nil
}

// resolveRowDiff compares the active result with the pinned one.
func (model *Model) resolveRowDiff(tab *app.Tab) app.PaneContent {
	diff := model.workspace.BuildRowDiff(tab)
	if diff.Reason != "" {
		return app.PaneContent{Kind: app.DataIdle, Reason: diff.Reason}
	}
	return app.PaneContent{Kind: app.DataRowDiff, RowDiff: diff}
}

// findToneInk returns the colour of a tone of the text of a view.
func (model *Model) findToneInk(tone string) color.Color {
	if tone == app.ToneWarning {
		return model.styles.Theme.Warning
	}
	return model.styles.Theme.Text
}

// renderRowDiff draws the summary, then one line per row that differs. A changed cell shows
// the pinned value and the new value.
func (model *Model) renderRowDiff(
	tab *app.Tab, diff app.RowDiffView, width, height int,
) []string {
	theme := model.styles.Theme
	lines := []string{}
	for _, line := range diff.Summary {
		lines = append(lines, paintText(model.findToneInk(line.Tone), theme.Panel, present.FitText(" "+line.Text, width)))
	}
	if len(diff.Rows) == 0 {
		return append(lines, model.renderEmptyState(width, max(0, height-len(lines)), diff.Empty, nil)...)
	}

	paneState := model.readPaneView(tab)
	allHeaders := append([]string{" "}, diff.Columns...)
	allCells := make([][]string, len(diff.Rows))
	for at, row := range diff.Rows {
		allCells[at] = append([]string{describeChangeMark(row.Change)}, buildRowCells(row)...)
	}

	startCol, endCol, widths := planRowDiffWindow(
		allHeaders, allCells, width-2, detailGap, paneState.detailColumnOffset)
	paneState.detailColumnOffset = startCol
	hasLeft := startCol > 0
	hasRight := endCol < len(diff.Columns)
	gap := strings.Repeat(" ", detailGap)

	var header strings.Builder
	header.WriteString(paintOn(theme.Header, " "))
	header.WriteString(paintText(theme.Accent, theme.Header, present.FitText(allHeaders[0], widths[0])+gap))
	if hasLeft {
		header.WriteString(paintText(theme.Muted, theme.Header, "… "))
	}
	for at := startCol; at < endCol; at++ {
		header.WriteString(paintText(theme.Accent, theme.Header,
			present.FitText(allHeaders[at+1], widths[at-startCol+1])+gap))
	}
	if hasRight {
		header.WriteString(paintText(theme.Muted, theme.Header, "…"))
	}
	lines = append(lines, padStyledOn(header.String(), width, theme.Header))

	headerRows := len(lines)
	rows := max(height-headerRows, 1)
	paneState.detailOffset = clampOffset(paneState.detailOffset, rows, len(allCells))
	bodyLines := make([]string, 0, rows)
	for at := paneState.detailOffset; at < len(allCells) && len(bodyLines) < rows; at++ {
		row := diff.Rows[at]
		ink := theme.Text
		switch row.Change {
		case app.RowAdded:
			ink = theme.Success
		case app.RowRemoved:
			ink = theme.Error
		}
		var written strings.Builder
		written.WriteString(paintOn(theme.Panel, " "))
		markInk := ink
		if row.Change == app.RowChanged {
			markInk = theme.Warning
		}
		written.WriteString(paintText(markInk, theme.Panel, present.FitText(allCells[at][0], widths[0])+gap))
		if hasLeft {
			written.WriteString(paintText(theme.Muted, theme.Panel, "… "))
		}
		for col := startCol; col < endCol; col++ {
			cellInk := ink
			if row.Change == app.RowChanged && row.Changed[col] {
				cellInk = theme.Warning
			}
			written.WriteString(paintText(cellInk, theme.Panel,
				present.FitText(allCells[at][col+1], widths[col-startCol+1])+gap))
		}
		if hasRight {
			written.WriteString(paintText(theme.Muted, theme.Panel, "…"))
		}
		bodyLines = append(bodyLines, padStyledOn(written.String(), width, theme.Panel))
	}
	for len(bodyLines) < rows {
		bodyLines = append(bodyLines, "")
	}
	bodyLines = model.drawScrollTrack(bodyLines, scrollView{
		offset: paneState.detailOffset, rows: rows, total: len(allCells),
		moveTo: func(offset int) tea.Cmd { model.readPaneView(tab).detailOffset = offset; return nil },
	}, model.layout.detailTop+headerRows, model.editorLeft+1, width, theme.Panel)
	return append(lines, bodyLines...)
}

// minDiffColumnWidth keeps data columns readable in wide result diffs before windowing horizontally.
const minDiffColumnWidth = 10

// planRowDiffWindow chooses the visible data column range [start, end) and column widths
// (with index 0 reserved for the change mark).
func planRowDiffWindow(
	headers []string, cells [][]string, totalWidth, gap, offset int,
) (int, int, []int) {
	dataCols := len(headers) - 1
	if dataCols <= 0 {
		return 0, 0, []int{1}
	}
	allWidths := layout.PlanDetailColumns(headers, cells, totalWidth, gap)
	narrow := false
	for at := 1; at < len(allWidths); at++ {
		if allWidths[at] < minDiffColumnWidth {
			narrow = true
			break
		}
	}
	if !narrow {
		return 0, dataCols, allWidths
	}
	start := clamp(offset, dataCols)
	markWidth := 1
	budget := max(totalWidth-markWidth-gap-4, minDiffColumnWidth)
	natural := make([]int, dataCols)
	for col := range dataCols {
		w := max(present.MeasureText(headers[col+1]), minDiffColumnWidth)
		for _, row := range cells {
			if col+1 < len(row) {
				w = max(w, present.MeasureText(row[col+1]))
			}
		}
		natural[col] = min(w, 32)
	}
	end := start
	used := 0
	for end < dataCols {
		need := natural[end] + gap
		if end > start && used+need > budget {
			break
		}
		used += need
		end++
	}
	if end == start {
		end = start + 1
	}
	subHeaders := make([]string, 0, 1+end-start)
	subHeaders = append(subHeaders, headers[0])
	subHeaders = append(subHeaders, headers[start+1:end+1]...)
	subCells := make([][]string, len(cells))
	for r, row := range cells {
		sub := make([]string, 0, 1+end-start)
		sub = append(sub, row[0])
		sub = append(sub, row[start+1:end+1]...)
		subCells[r] = sub
	}
	subBudget := totalWidth
	if start > 0 {
		subBudget -= 2
	}
	if end < dataCols {
		subBudget -= 1
	}
	return start, end, layout.PlanDetailColumns(subHeaders, subCells, max(subBudget, 4), gap)
}

func describeChangeMark(change app.RowChange) string {
	switch change {
	case app.RowAdded:
		return "+"
	case app.RowRemoved:
		return "-"
	}
	return "~"
}

// buildRowCells returns the cells of a row: the one side it is on, or `old → new` where a
// changed cell differs.
func buildRowCells(row app.RowDiffRow) []string {
	switch row.Change {
	case app.RowAdded:
		return row.After
	case app.RowRemoved:
		return row.Before
	}
	cells := make([]string, len(row.After))
	for at, value := range row.After {
		cells[at] = value
		if row.Changed[at] {
			cells[at] = row.Before[at] + " → " + value
		}
	}
	return cells
}
