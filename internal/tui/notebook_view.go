package tui

import (
	"image/color"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// The cell list stands where a query tab draws its editor. Each cell has a header row, and
// an open cell adds the rows of its body under it.

// The widths of one row of the cell list.
const (
	// cellKindWidth is wide enough for the longest kind name.
	cellKindWidth = 6
	// cellBodyIndent is the columns before the mark of a body row.
	cellBodyIndent = 5
	// cellOutcomeWidth is the room the report at the right of a header keeps.
	cellOutcomeWidth = 18
	// cellBodyLimit is how many rows of one cell the list draws.
	cellBodyLimit = 14
)

// The marks of the cell list.
const (
	cellFocusMark  = "▌"
	cellOpenMark   = "▾"
	cellFoldedMark = "▸"
	cellBodyMark   = "┆ "
)

// notebookRow is one drawn row of the list and the cell it belongs to.
type notebookRow struct {
	cell int
	text string
	// True for the header of a cell, which the cursor stands on.
	header bool
}

// renderNotebook draws the cells of a notebook tab.
func (model *Model) renderNotebook(
	connection *app.Connection, tab *app.Tab, width, height int,
) []string {
	theme := model.styles.Theme
	book := tab.Notebook
	prompt, asking := model.findPanePrompt(connection, app.PromptCellName)
	focused := model.holdsFocus(tab, app.PaneEditor) && (asking || !connection.Overlay.IsOpen())
	inner := width - 2
	body := max(height-2, 1)

	promptRows := []string{}
	if asking {
		promptRows = model.renderPromptBar(prompt, inner)
		body = max(body-len(promptRows), 1)
	}

	const outlineWidth = 24
	showsOutline := model.readTabView(tab).notebookOutline && inner >= outlineWidth+36
	listWidth := inner
	listLeft := model.editorLeft + 1
	if showsOutline {
		listWidth = inner - outlineWidth - 1
		listLeft += outlineWidth + 1
	}

	rows := model.buildNotebookRows(connection, tab, listWidth, focused)
	// The list follows the focused cell, unless the wheel moved it away.
	listState := model.followListCursor(tab)
	offset := listState.listOffset
	if !listState.listRolled {
		offset = resolveNotebookOffset(rows, book.Focused, listState.listOffset, body)
	}
	offset = clampOffset(offset, body, len(rows))
	listState.listOffset = offset

	written := make([]string, 0, body)
	for at := offset; at < len(rows) && len(written) < body; at++ {
		written = append(written, rows[at].text)
	}
	model.recordCellRows(rows, offset, len(written), listLeft, listWidth)
	for len(written) < body {
		written = append(written, "")
	}
	written = model.drawScrollTrack(written, scrollView{
		offset: offset, rows: body, total: len(rows),
		moveTo: func(held int) tea.Cmd {
			listState.listOffset, listState.listRolled = held, true
			return nil
		},
	}, model.paneTop+1, listLeft, listWidth, theme.Panel)
	if showsOutline {
		outline := model.renderNotebookOutline(tab, outlineWidth, body)
		divider := paintText(theme.Faint, theme.Panel, "│")
		for at := range written {
			written[at] = outline[at] + divider + padStyledOn(written[at], listWidth, theme.Panel)
		}
	}
	written = append(written, promptRows...)

	return model.styles.RenderBoxRows(BoxOptions{
		Width: width, Height: height, Focused: focused, Faded: model.drawingAside,
		Title:       model.labelSideTitle(model.describeNotebookTitle(connection, tab)),
		Note:        model.describeNotebookNote(connection, tab, inner),
		BottomTitle: model.describeNotebookBorder(book),
		BottomNote: model.styles.Muted().Background(theme.Panel).
			Render(" " + app.DescribeNotebookPlace(book) + " "),
		Lines: written, Ground: theme.Panel,
	})
}

func (model *Model) renderNotebookOutline(tab *app.Tab, width, body int) []string {
	theme := model.styles.Theme
	book := tab.Notebook
	lines := make([]string, 0, body)
	lines = append(lines, paintBoldText(theme.Muted, theme.Header, present.FitText(" outline", width)))
	avail := max(body-1, 0)
	start := scrollTo(book.Focused, 0, max(avail, 1), len(book.Cells))
	for at := start; at < len(book.Cells) && len(lines) < body; at++ {
		cell := book.Cells[at]
		outcome := tab.ReadCellOutcome(cell)
		selected := at == book.Focused
		ground := theme.Panel
		markInk := model.readOutcomeInk(outcome.Kind)
		textInk := theme.Text
		if selected {
			ground = theme.Accent
			markInk, textInk = theme.OnAccent, theme.OnAccent
		}
		prefix := " " + app.DescribeOutcomeMark(outcome.Kind) + " " + strconv.Itoa(at+1) + " "
		titleRoom := max(width-present.MeasureText(prefix)-1, 1)
		line := paintText(markInk, ground, " "+app.DescribeOutcomeMark(outcome.Kind)+" ") +
			paintText(textInk, ground, strconv.Itoa(at+1)+" "+present.TruncateText(cell.BuildTitle(), titleRoom))
		lines = append(lines, padStyledOn(line, width, ground))
	}
	for len(lines) < body {
		lines = append(lines, paintBlanks(theme.Panel, width))
	}
	return lines
}

// recordCellRows keeps which cell every row of the list belongs to, so a press reaches
// that cell.
func (model *Model) recordCellRows(rows []notebookRow, offset, drawn, left, listWidth int) {
	cells := make([]int, 0, len(rows))
	for _, row := range rows {
		cells = append(cells, row.cell)
	}
	model.cellsOfRows = cells
	model.layout.cellRows = rowsHit{
		top: model.paneTop + 1, count: drawn, offset: offset,
		from: left, to: left + listWidth - 1,
	}
}

// resolveNotebookOffset returns the first row drawn. The whole focused cell stays in view
// where it fits, and its header always does.
func resolveNotebookOffset(rows []notebookRow, focused, offset, body int) int {
	at, end := -1, -1
	for index, row := range rows {
		if row.cell != focused {
			continue
		}
		if row.header {
			at = index
		}
		end = index
	}
	if at < 0 {
		return offset
	}
	held := scrollTo(end, scrollTo(at, offset, body, len(rows)), body, len(rows))
	if at < held {
		return at
	}
	return held
}

// buildNotebookRows returns every row of the list, header and body.
func (model *Model) buildNotebookRows(
	connection *app.Connection, tab *app.Tab, inner int, focused bool,
) []notebookRow {
	book := tab.Notebook
	rows := make([]notebookRow, 0, len(book.Cells)*4)
	for at, cell := range book.Cells {
		// A blank row stands between one cell and the next, so the head of a cell reads
		// apart from the body of the cell above it.
		if at > 0 {
			rows = append(rows, notebookRow{cell: at - 1})
		}
		rows = append(rows, notebookRow{
			cell: at, header: true,
			text: model.renderCellHeader(tab, cell, at, inner, at == book.Focused, focused),
		})
		if cell.Folded {
			continue
		}
		for _, line := range model.buildCellBody(connection, tab, cell, inner) {
			rows = append(rows, notebookRow{cell: at, text: line})
		}
	}
	return rows
}

// renderCellHeader draws the row of one cell: its state, its number, its kind, its name
// and what its last run answered.
func (model *Model) renderCellHeader(
	tab *app.Tab, cell *app.NotebookCell, at, inner int, selected, focused bool,
) string {
	theme := model.styles.Theme
	onCell := selected && focused
	ground := theme.Panel
	switch {
	case onCell:
		ground = theme.Zebra
	case selected:
		ground = theme.Header
	}

	lead := paintOn(ground, " ")
	switch {
	case onCell:
		lead = paintText(theme.Accent, ground, cellFocusMark)
	case selected:
		lead = paintText(theme.Muted, ground, cellFocusMark)
	}
	outcome := tab.ReadCellOutcome(cell)
	mark := paintText(model.readOutcomeInk(outcome.Kind), ground,
		app.DescribeOutcomeMark(outcome.Kind))
	number := paintText(theme.Muted, ground,
		present.FitText(strconv.Itoa(at+1), 3))
	if cell.Marked {
		number = paintText(theme.Accent, ground,
			present.FitText("*"+strconv.Itoa(at+1), 3))
	}
	kind := paintText(theme.Info, ground,
		present.FitText(string(cell.Kind), cellKindWidth))
	fold := paintText(theme.Faint, ground, cellFoldedMark)
	if !cell.Folded {
		fold = paintText(theme.Faint, ground, cellOpenMark)
	}

	report, reportWidth := model.describeCellOutcome(cell, outcome, ground)
	// Fixed header chrome: lead(1) + mark(1) + space(1) + number(3) + space(1) + kind(6) +
	// gap(2) + space(1) + fold(1) = 17, plus 2 columns at the right for the scroll track.
	const cellHeaderChrome = 11 + cellKindWidth + 2
	titleWidth := max(inner-cellHeaderChrome-reportWidth, 4)
	titleInk := theme.Text
	if onCell {
		titleInk = theme.Accent
	}
	title := paintText(titleInk, ground,
		present.FitText(present.TruncateText(cell.BuildTitle(), titleWidth), titleWidth))

	return lead + mark + paintOn(ground, " ") + number + paintOn(ground, " ") + kind +
		title + paintOn(ground, "  ") + report + paintOn(ground, " ") + fold
}

// readOutcomeInk returns the colour of one state of a cell.
func (model *Model) readOutcomeInk(kind app.CellOutcomeKind) color.Color {
	theme := model.styles.Theme
	switch kind {
	case app.CellDone:
		return theme.Success
	case app.CellFailed:
		return theme.Error
	case app.CellRunning:
		return theme.Accent
	case app.CellStale:
		return theme.Warning
	}
	return theme.Faint
}

// describeCellOutcome returns the right-aligned report at the end of a header row and its width.
func (model *Model) describeCellOutcome(
	cell *app.NotebookCell, outcome app.CellOutcome, ground color.Color,
) (string, int) {
	theme := model.styles.Theme
	report := app.DescribeCellReport(cell, outcome)
	if report.Text == "" {
		return "", 0
	}
	ink := theme.Muted
	switch report.Tone {
	case app.ToneError:
		ink = theme.Error
	case app.ToneAccent:
		ink = theme.Accent
	case app.ToneWarning:
		ink = theme.Warning
	case app.ToneSuccess:
		ink = theme.Success
	}
	fitted := layout.FitTextRight(
		present.TruncateText(report.Text, cellOutcomeWidth), cellOutcomeWidth)
	return paintText(ink, ground, fitted), cellOutcomeWidth
}

// buildCellBody returns the rows under a header: the source, the prose, or the chart.
func (model *Model) buildCellBody(
	connection *app.Connection, tab *app.Tab, cell *app.NotebookCell, inner int,
) []string {
	theme := model.styles.Theme
	width := max(inner-cellBodyIndent-present.MeasureText(cellBodyMark), 4)
	prefix := paintOn(theme.Panel, strings.Repeat(" ", cellBodyIndent)) +
		paintText(theme.Faint, theme.Panel, cellBodyMark)

	lines := model.buildCellLines(connection, tab, cell, width)
	rows := make([]string, 0, len(lines)+1)
	for at, line := range lines {
		if at >= cellBodyLimit {
			rows = append(rows, prefix+paintText(theme.Faint, theme.Panel,
				format.FormatCount(int64(len(lines)-cellBodyLimit))+" more lines"))
			break
		}
		rows = append(rows, prefix+line)
	}
	return rows
}

// buildCellLines returns the body of one cell, already styled.
func (model *Model) buildCellLines(
	connection *app.Connection, tab *app.Tab, cell *app.NotebookCell, width int,
) []string {
	theme := model.styles.Theme
	switch cell.Kind {
	case notebook.CellChart:
		return model.buildChartLines(tab, cell, width)
	case notebook.CellText, notebook.CellOther:
		lines := []string{}
		for _, line := range strings.Split(cell.Editor.Text, "\n") {
			lines = append(lines, paintText(theme.Muted, theme.Panel,
				present.FitText(format.SafeText(present.TruncateText(line, width)), width)))
		}
		return lines
	}

	text := cell.Editor.Text
	if strings.TrimSpace(text) == "" {
		empty := "empty"
		if chord := model.registry.FormatFirstActionChord(
			cfg.ScopeNotebook, keymap.ActionEditCellSource); chord != "" {
			empty += "; press " + chord + " to edit"
		}
		return []string{paintText(theme.Faint, theme.Panel, present.FitText(empty, width))}
	}
	source := strings.Split(text, "\n")
	spans := collectLineHighlights(
		text, connection.Session.Language().Tokenize(text), 0, len(text)+1)
	lines := make([]string, 0, len(source))
	for at, line := range source {
		lines = append(lines, model.renderCodeLine(codeLine{
			text: line, spans: spans[at], width: width,
		}))
	}
	return lines
}

// describeNotebookTitle returns the title on the top border of the cell list, with the
// connection the cells run on.
func (model *Model) describeNotebookTitle(connection *app.Connection, tab *app.Tab) string {
	return " " + connection.DescribeNotebookTitle(tab) + " "
}

// describeNotebookNote returns the note at the right of the top border: the production
// badge, where the cursor stands, and whether the file holds what is on screen.
func (model *Model) describeNotebookNote(
	connection *app.Connection, tab *app.Tab, inner int,
) string {
	theme := model.styles.Theme
	book := tab.Notebook
	written := " cell " + strconv.Itoa(book.Focused+1) + "/" +
		strconv.Itoa(book.CountCells())
	note := model.styles.Muted().Background(theme.Panel).Render(written)
	if book.Dirty {
		note += paintText(theme.Warning, theme.Panel, " ● edited")
	}
	note += paintOn(theme.Panel, " ")
	if present.MeasureText(written)+1 > inner {
		return ""
	}
	if badge := model.renderEnvironmentBadge(connection.Profile().Environment); badge != "" {
		note = badge + note
	}
	return note
}

// describeNotebookBorder returns the title on the bottom border of the cell list.
func (model *Model) describeNotebookBorder(book *app.Notebook) string {
	return " " + app.DescribeRunPolicy(book.Run) + " "
}
