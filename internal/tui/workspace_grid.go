package tui

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/results"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/build"
	"github.com/masumedb/masume/internal/query/result"
	"github.com/masumedb/masume/internal/theme"
	"github.com/masumedb/masume/internal/tui/layout"
)

// GridShape is what the grid draws now: the rows on screen, their text, and the columns.
type GridShape struct {
	Columns []db.ResultColumn
	// Every row already read, as the server sent it.
	Rows [][]any
	// The rows the screen filter kept, as cell text.
	Text [][]string
	// The place of each kept row in the whole result, so an edit names the right row.
	RowIndexes []int
	Masked     map[int]bool
	// The columns of numbers, drawn against the right edge.
	Numeric map[int]bool
	// The name of each column with its sort mark, as the header draws it.
	Labels []string
	Widths []int
	// Fractions are the most digits after the point in each column of numbers.
	Fractions map[int]int
}

// buildGridShape returns what the grid draws for the result on screen: the rows the core
// hands out, and their widths.
func (model *Model) buildGridShape(connection *app.Connection, tab *app.Tab) GridShape {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != app.QuerySucceeded {
		return GridShape{}
	}
	rows := tab.ReadGridRows(model.settings.TimeZone.ResolveLocation())
	key := model.buildTabKey(connection, tab)
	head := model.resolveGridHead(key, connection, tab, active)
	widths, fractions := model.resolveGridWidths(key, rows, head.labels, head.numeric)
	return GridShape{
		Columns: rows.Columns, Rows: rows.Values, Text: rows.Text, RowIndexes: rows.Indexes,
		Masked: rows.Masked, Numeric: head.numeric, Labels: head.labels,
		Widths: applyColumnWidths(widths, model.readPaneView(tab).columnWidths), Fractions: fractions,
	}
}

// measureDecimalColumns raises wholes and fractions to the most digits before and after the
// point in each column of numbers of the rows.
func measureDecimalColumns(text [][]string, numeric map[int]bool, wholes, fractions map[int]int) {
	if len(numeric) == 0 {
		return
	}
	for _, row := range text {
		for index := range numeric {
			if index >= len(row) {
				continue
			}
			if whole, fraction, ok := format.SplitDecimal(row[index]); ok {
				wholes[index] = max(wholes[index], whole)
				fractions[index] = max(fractions[index], fraction)
			}
		}
	}
}

// widenDecimalColumns returns a copy of the widths with room for the numbers once their points
// line up.
func widenDecimalColumns(widths []int, wholes, fractions map[int]int) []int {
	widened := append([]int{}, widths...)
	for index, fraction := range fractions {
		if fraction > 0 && index < len(widened) {
			widened[index] = max(widened[index], wholes[index]+1+fraction)
		}
	}
	return widened
}

// The widths a column is held between while its border is dragged: wide enough for a mark of
// its own, and no wider than the pane it is drawn in.
const (
	narrowestColumn = 3
	widestColumn    = 200
)

// applyColumnWidths lays the widths the reader set by hand over the widths the values asked
// for. A column the reader never dragged keeps the width of its widest value, and the widths
// the frame keeps for the result are left as they were.
func applyColumnWidths(widths []int, held map[int]int) []int {
	if len(held) == 0 {
		return widths
	}
	written := make([]int, len(widths))
	copy(written, widths)
	for index, width := range held {
		if index < 0 || index >= len(written) {
			continue
		}
		written[index] = clampColumnWidth(width)
	}
	return written
}

// clampColumnWidth holds a width a drag asked for between the two it is allowed.
func clampColumnWidth(width int) int {
	if width < narrowestColumn {
		return narrowestColumn
	}
	if width > widestColumn {
		return widestColumn
	}
	return width
}

// gridHead is the head of one result as the grid reads it: the sort the header marks, and the
// names, the types and the labels those are read from.
//
// It is kept because reading the sort tokenizes the whole statement in the editor and reading
// the mask matches every column name, and one frame asks for the shape of the grid from
// several places.
type gridHead struct {
	// Which statement of the run the head belongs to, and how many times it changed.
	result   int
	revision int
	// True while the values of a column whose name suggests a secret are shown.
	unmasked bool
	// The sort the tab laid, and the text the sort is read from where it laid none. A
	// server that cannot order a read marks nothing, which is the last of the three.
	sortKey    string
	editorText string
	sortsRead  bool

	names     []string
	dataTypes []string
	labels    []string
	zoned     map[int]bool
	numeric   map[int]bool
}

// resolveGridHead returns the head of the result on screen, reading it only where the one it
// kept belongs to another result, another page of it, another masking or another sort.
func (model *Model) resolveGridHead(
	key tabKey, connection *app.Connection, tab *app.Tab, active *app.StatementResult,
) gridHead {
	sortsRead := connection.Session.Capabilities().SortsRead
	held, found := model.caches.readHead(key)
	if found && held.result == active.ID && held.revision == active.Revision &&
		held.unmasked == tab.Unmasked && held.sortsRead == sortsRead &&
		held.sortKey == buildSortKey(tab.Sort) && held.editorText == tab.Editor.Text {
		return held
	}

	result := active.State.Result
	sort := tab.ResolveGridSort(connection.Session)
	built := gridHead{
		result: active.ID, revision: active.Revision, unmasked: tab.Unmasked,
		sortKey: buildSortKey(tab.Sort), editorText: tab.Editor.Text, sortsRead: sortsRead,
		names:     make([]string, 0, len(result.Columns)),
		dataTypes: make([]string, 0, len(result.Columns)),
		labels:    make([]string, 0, len(result.Columns)),
		zoned:     map[int]bool{},
		numeric:   map[int]bool{},
	}
	for at, column := range result.Columns {
		if column.Zoned {
			built.zoned[at] = true
		}
		if db.IsNumericColumnType(column.DataType) {
			built.numeric[at] = true
		}
		built.names = append(built.names, column.Name)
		built.dataTypes = append(built.dataTypes, column.DataType)
		built.labels = append(built.labels,
			column.Name+describeSortMark(model.icons, sort, column.Name))
	}

	model.caches.keepHead(key, built)
	return built
}

// buildSortKey names one sort exactly. Every column name is written with its length before it,
// so two sorts whose names run together to the same text do not read as one.
func buildSortKey(sort []core.SortState) string {
	if len(sort) == 0 {
		return ""
	}
	var written strings.Builder
	for _, key := range sort {
		written.WriteString(strconv.Itoa(len(key.Column)))
		written.WriteByte(':')
		written.WriteString(key.Column)
		written.WriteString(string(key.Direction))
		written.WriteByte(';')
	}
	return written.String()
}

// resolveGridWidths returns the width of each column of the shown rows, measuring only the
// rows added at the end since the widths it kept were measured.
func (model *Model) resolveGridWidths(
	key tabKey, rows app.GridRows, labels []string, numeric map[int]bool,
) ([]int, map[int]int) {
	written := strings.Join(labels, "\x00")
	held, found := model.caches.readWidths(key)
	holds := found && held.result == rows.ResultID && held.revision == rows.Revision &&
		held.version == rows.Version && held.labels == written && held.measured <= len(rows.Text)
	if holds && held.measured == len(rows.Text) {
		return held.decimalWidths, held.fractions
	}
	from := 0
	widths := held.widths
	wholes, fractions := map[int]int{}, map[int]int{}
	if !holds {
		widths = layout.CalculateColumnWidths(labels, nil)
	} else {
		from = held.measured
		maps.Copy(wholes, held.wholes)
		maps.Copy(fractions, held.fractions)
	}
	widths = layout.WidenColumns(widths, rows.Text[from:])
	measureDecimalColumns(rows.Text[from:], numeric, wholes, fractions)
	decimalWidths := widenDecimalColumns(widths, wholes, fractions)
	model.caches.keepWidths(key, gridWidths{
		result: rows.ResultID, revision: rows.Revision, version: rows.Version, labels: written,
		measured: len(rows.Text), widths: widths, wholes: wholes, fractions: fractions,
		decimalWidths: decimalWidths,
	})
	return decimalWidths, fractions
}

// gridWidths is the widths of the shown rows of one result, kept between frames.
type gridWidths struct {
	result   int
	revision int
	version  int
	labels   string
	measured int
	widths   []int
	// The most digits before and after the point in each column of numbers, and the widths
	// with room for both.
	wholes        map[int]int
	fractions     map[int]int
	decimalWidths []int
}

// describeSortMark returns the mark a sorted column carries. A sort of several keys is
// numbered, because an arrow cannot show the order.
func describeSortMark(icons theme.IconSet, sort []core.SortState, name string) string {
	for at, key := range sort {
		if key.Column != name {
			continue
		}
		arrow := " " + icons.Icon(cfg.IconSortUp)
		if key.Direction == core.SortDescending {
			arrow = " " + icons.Icon(cfg.IconSortDown)
		}
		if len(sort) == 1 {
			return arrow
		}
		return arrow + strconv.Itoa(at+1)
	}
	return ""
}

// minLookaheadRows is the smallest lookahead, so a page reaches a short pane before the reader
// needs it.
const minLookaheadRows = 10

// resolveGridLookahead returns how far above the last row read the next page is asked for.
// Half a pane: a whole pane reads too early on a tall terminal, and less is too late for a
// fast scroll.
func resolveGridLookahead(paneRows int) int {
	return max(minLookaheadRows, paneRows/2)
}

// canPrefetchGrid is true where the next page may be read without being asked for. A screen
// filter drops rows after the server has sent them, so reading ahead under one would walk the
// whole relation for rows the filter then throws away.
func (model *Model) canPrefetchGrid(tab *app.Tab) bool {
	return tab.Results.CanFetchMore() && tab.Screen.IsEmpty()
}

// approachGridEnd reads the next page where that row stands inside the lookahead of the last
// row read, so a reader who walks to the foot of the grid is not stopped at the end of the
// page. A key moves the cursor, so the caller names the row of the cursor; the wheel moves no
// cursor, so it names the last row on screen.
func (model *Model) approachGridEnd(
	connection *app.Connection, tab *app.Tab, position, rows int,
) tea.Cmd {
	if rows == 0 || !model.canPrefetchGrid(tab) {
		return nil
	}
	if position < rows-resolveGridLookahead(model.layout.gridRows.count) {
		return nil
	}
	return model.readMoreRows(connection, tab)
}

// approachDrawnGridEnd reads the next page where the foot of the grid stands inside the
// lookahead of the last row read. Nothing here moved the cursor: the wheel rolled, or a page
// arrived and made the grid longer, so the row that approaches the end is the last one drawn.
func (model *Model) approachDrawnGridEnd(
	connection *app.Connection, tab *app.Tab,
) tea.Cmd {
	if app.ResolveDrawnView(tab.Views(connection.Session), tab.View) != app.ViewData {
		return nil
	}
	return model.approachGridEnd(connection, tab,
		model.readPaneView(tab).gridRowOffset+model.layout.gridRows.count,
		len(model.buildGridShape(connection, tab).Text))
}

// approachDrawnResultEnd tops up whichever view of the result is drawn. A page arrives for
// the read and not for one way of looking at it, so the tree pages itself as the grid does.
func (model *Model) approachDrawnResultEnd(
	connection *app.Connection, tab *app.Tab,
) tea.Cmd {
	switch app.ResolveDrawnView(tab.Views(connection.Session), tab.View) {
	case app.ViewData:
		return model.approachDrawnGridEnd(connection, tab)
	case app.ViewTree:
		return model.approachDrawnDocumentEnd(connection, tab)
	}
	return nil
}

// runGridAction returns the keys of the result grid.
func (model *Model) runGridAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	if active := tab.Results.Active(); active != nil && active.State.Kind == app.QueryFailed {
		if next, command, taken := model.runFailedResultAction(connection, tab, active, match); taken {
			return next, command
		}
	}
	shape := model.buildGridShape(connection, tab)

	switch match.Action {
	case keymap.ActionCursorUp, keymap.ActionCursorDown, keymap.ActionCursorPageUp, keymap.ActionCursorPageDown,
		keymap.ActionCursorFirstRow, keymap.ActionCursorLastRow, keymap.ActionCursorLeft, keymap.ActionCursorRight:
		return model.moveGridCursor(connection, tab, match.Action, len(shape.Text),
			len(shape.Columns))
	}
	for _, run := range []func(*app.Connection, *app.Tab, GridShape, keymap.Match) (tea.Model, tea.Cmd, bool){
		model.runGridResultAction, model.runGridFilterAction, model.runGridColumnAction,
		model.runGridRowAction, model.runGridMenuAction,
	} {
		if next, command, taken := run(connection, tab, shape, match); taken {
			return next, command
		}
	}
	return model, nil
}

func (model *Model) runFailedResultAction(
	connection *app.Connection, tab *app.Tab, active *app.StatementResult, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	paneState := model.readPaneView(tab)
	switch match.Action {
	case keymap.ActionCopyCell, keymap.ActionCopyMenu:
		text := strings.TrimSpace(active.State.Message)
		if text == "" {
			return model, nil, true
		}
		connection.Show("error copied")
		return model, model.keepOnClipboard(text), true
	case keymap.ActionCursorUp:
		paneState.gridRowOffset = max(paneState.gridRowOffset-1, 0)
		return model, nil, true
	case keymap.ActionCursorDown:
		paneState.gridRowOffset++
		return model, nil, true
	case keymap.ActionCursorPageUp:
		paneState.gridRowOffset = max(paneState.gridRowOffset-listPage, 0)
		return model, nil, true
	case keymap.ActionCursorPageDown:
		paneState.gridRowOffset += listPage
		return model, nil, true
	case keymap.ActionCursorFirstRow:
		paneState.gridRowOffset = 0
		return model, nil, true
	}
	return model, nil, false
}

// selectFailedStatement selects the statement of a failed run in the editor, and gives the
// editor the keyboard.
func (model *Model) selectFailedStatement(tab *app.Tab) {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != app.QueryFailed || tab.Kind == app.TabNotebook ||
		!tab.EditorVisible() {
		return
	}
	start, end, found := tab.Editor.FindStatement(active.Source)
	if !found {
		return
	}
	tab.Editor.SelectRange(start, end)
	model.readTabView(tab).focus = app.PaneEditor
}

// moveGridCursor moves the cursor of the grid.
func (model *Model) moveGridCursor(
	connection *app.Connection, tab *app.Tab, action keymap.ActionID, rowCount, columnCount int,
) (tea.Model, tea.Cmd) {
	paneState := model.readPaneView(tab)
	paneState.clearGridSelection()
	switch action {
	case keymap.ActionCursorLeft:
		model.moveGridColumn(tab, columnCount, -1)
		return model, nil
	case keymap.ActionCursorRight:
		model.moveGridColumn(tab, columnCount, 1)
		return model, nil
	}

	// A move of the cursor brings it back into view, whatever the wheel rolled to.
	paneState.gridRolled = false
	switch action {
	case keymap.ActionCursorUp:
		paneState.gridRow = clamp(paneState.gridRow-1, rowCount)
	case keymap.ActionCursorDown:
		paneState.gridRow = clamp(paneState.gridRow+1, rowCount)
	case keymap.ActionCursorPageUp:
		paneState.gridRow = clamp(paneState.gridRow-listPage, rowCount)
	case keymap.ActionCursorPageDown:
		paneState.gridRow = clamp(paneState.gridRow+listPage, rowCount)
	case keymap.ActionCursorFirstRow:
		paneState.gridRow = 0
		return model, nil
	case keymap.ActionCursorLastRow:
		paneState.gridRow = clamp(rowCount-1, rowCount)
	}

	// A move towards the foot of the grid reads the next page before the cursor gets
	// there. A move to the first row needs none, and a move between columns moves no row.
	return model, model.approachGridEnd(connection, tab, paneState.gridRow, rowCount)
}

// runGridResultAction counts, pins or compares the result. It reports whether the action was
// one.
func (model *Model) runGridResultAction(
	connection *app.Connection, tab *app.Tab, _ GridShape, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionCountRows:
		return markTaken(model.countRows(connection, tab))
	case keymap.ActionPinResult:
		return markTaken(model.pinResult(connection, tab))
	case keymap.ActionCompareResult:
		return markTaken(model.compareWithPinned(connection, tab))
	}
	return model, nil, false
}

// runGridFilterAction sorts, filters or searches the rows. It reports whether the action was
// one.
func (model *Model) runGridFilterAction(
	connection *app.Connection, tab *app.Tab, shape GridShape, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionSortColumn, keymap.ActionAddSortColumn:
		return markTaken(model.sortByColumn(
			connection, tab, shape, match.Action == keymap.ActionAddSortColumn))
	case keymap.ActionClearRewrites:
		return markTaken(model.clearRewrites(connection, tab))
	case keymap.ActionPopFilter:
		return markTaken(model.popFilter(connection, tab))
	case keymap.ActionFilterByCell, keymap.ActionExcludeCell:
		return markTaken(model.filterByCell(
			connection, tab, shape, match.Action == keymap.ActionExcludeCell))
	case keymap.ActionFilterWhere:
		written := tab.FindRawFilter()
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptWhere, Title: "where",
			Hint:  "a WHERE condition; leave empty to remove it",
			Draft: app.NewEditorBuffer(written, len(written)),
		})
	case keymap.ActionSearchColumns:
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptSearch, Title: "search",
			Hint:  "searches the rows on screen; empty clears it",
			Draft: app.NewEditorBuffer(tab.Screen.Search, len(tab.Screen.Search)),
		})
	case keymap.ActionGoToColumn:
		if len(shape.Columns) == 0 {
			return model, nil, true
		}
		values := make([]present.ValueCount, 0, len(shape.Columns))
		lines := make([]string, 0, len(shape.Columns))
		for _, column := range shape.Columns {
			values = append(values, present.ValueCount{Value: column.DescribeType()})
			lines = append(lines, column.Name)
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayColumns, Prompt: app.PromptGoToColumn, Title: " go to column ",
			Values: values, Lines: lines, Draft: app.NewEditorBuffer("", 0),
		})
	case keymap.ActionFilterByValues:
		return markTaken(model.askValueFilter(connection, tab, shape))
	default:
		return model, nil, false
	}
	return model, nil, true
}

// runGridColumnAction freezes, hides, chooses or moves the columns. It reports whether the
// action was one.
func (model *Model) runGridColumnAction(
	connection *app.Connection, tab *app.Tab, shape GridShape, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionFreezeColumns:
		return model.freezeColumns(tab), nil, true
	case keymap.ActionHideColumn:
		model.hideColumn(connection, tab, len(shape.Columns))
	case keymap.ActionChooseColumns:
		return markTaken(model.askColumns(connection, tab, shape))
	case keymap.ActionMoveColumnLeft:
		model.stepColumn(tab, len(shape.Columns), -1)
	case keymap.ActionMoveColumnRight:
		model.stepColumn(tab, len(shape.Columns), 1)
	case keymap.ActionToggleMasking:
		return markTaken(model.runGridCommand(connection, tab, model.resultService.ToggleMasking, nil))
	default:
		return model, nil, false
	}
	return model, nil, true
}

// runGridRowAction opens, edits or stages a change to the row under the cursor. It reports
// whether the action was one.
func (model *Model) runGridRowAction(
	connection *app.Connection, tab *app.Tab, shape GridShape, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	rowCount := len(shape.Text)
	switch match.Action {
	case keymap.ActionViewCell:
		return markTaken(model.viewCell(connection, tab, shape))
	case keymap.ActionOpenRow:
		if rowCount == 0 {
			model.selectFailedStatement(tab)
			return model, nil, true
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayRowDetail,
			Window: app.RowWindow{
				Columns: shape.Columns, Rows: shape.Rows,
				Index:     shape.RowIndexes[clamp(model.readPaneView(tab).gridRow, rowCount)],
				Truncated: isResultTruncated(tab),
			},
			List: app.ListState{Cursor: clamp(model.readPaneView(tab).gridColumn, len(shape.Columns))},
		})
	case keymap.ActionEditCell:
		return markTaken(model.editCell(connection, tab, shape))
	case keymap.ActionToggleDelete:
		return markTaken(model.toggleRowDelete(connection, tab, shape))
	case keymap.ActionDuplicateRow:
		return markTaken(model.duplicateRow(connection, tab, shape))
	case keymap.ActionInsertRow:
		return markTaken(model.insertRow(connection, tab))
	case keymap.ActionReviewChanges:
		return markTaken(model.reviewChanges(connection, tab))
	case keymap.ActionUndoChange:
		return markTaken(model.runGridCommand(connection, tab, model.editService.UndoChange, nil))
	case keymap.ActionRedoChange:
		return markTaken(model.runGridCommand(connection, tab, model.editService.RedoChange, nil))
	case keymap.ActionFollowForeignKey:
		row, column, found := model.findCellPlaceUnderCursor(tab, shape)
		if !found {
			return model, nil, true
		}
		return markTaken(model.followForeignKey(connection, tab, row, column))
	case keymap.ActionDiscardChanges:
		return markTaken(model.requestDiscardChanges(connection, tab))
	default:
		return model, nil, false
	}
	return model, nil, true
}

// runGridMenuAction opens a menu of the grid, or copies the result. It reports whether the
// action was one.
func (model *Model) runGridMenuAction(
	connection *app.Connection, tab *app.Tab, shape GridShape, match keymap.Match,
) (tea.Model, tea.Cmd, bool) {
	switch match.Action {
	case keymap.ActionCopyMenu:
		connection.Open(app.Overlay{
			Kind: app.OverlayCopyMenu, Title: " copy to clipboard ", Actions: buildCopyMenuActions(),
			Draft: app.NewEditorBuffer("", 0),
		})
	case keymap.ActionCopyCSV:
		return markTaken(model.runCopy(connection, tab, copyResultCSV))
	case keymap.ActionCopyJSON:
		return markTaken(model.runCopy(connection, tab, copyResultJSON))
	case keymap.ActionCopyMarkdown:
		return markTaken(model.runCopy(connection, tab, copyResultMarkdown))
	case keymap.ActionCopyInserts:
		return markTaken(model.runCopy(connection, tab, copyResultInsert))
	case keymap.ActionOpenMenu:
		connection.Open(app.Overlay{
			Kind: app.OverlayActionMenu, Title: model.describeGridMenuTitle(tab, shape),
			Draft:   app.NewEditorBuffer("", 0),
			Actions: model.buildGridMenu(connection, tab, shape),
		})
	default:
		return model, nil, false
	}
	return model, nil, true
}

// runPlanAction returns the keys of the plan view, which is drawn in place of the grid.
func (model *Model) runPlanAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	paneState := model.readPaneView(tab)
	switch match.Action {
	case keymap.ActionToggleRawPlan:
		tab.RawPlan = !tab.RawPlan
		paneState.detailOffset = 0
		paneState.detailColumnOffset = 0
	case keymap.ActionCopyPlan:
		if tab.ViewData.Kind != app.DataPlan {
			return model, nil
		}
		connection.Show("plan copied")
		return model, model.keepOnClipboard(tab.ViewData.Plan.Raw)
	case keymap.ActionAiCheckPlan:
		return model.askAiToCheckPlan(connection, tab)
	}
	return model, nil
}

// runDefinitionAction returns the keys of the DDL view.
func (model *Model) runDefinitionAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	paneState := model.readPaneView(tab)
	if tab.View == app.ViewCompare {
		switch match.Action {
		case keymap.ActionScrollLeft:
			paneState.detailColumnOffset = max(paneState.detailColumnOffset-1, 0)
		case keymap.ActionScrollRight:
			paneState.detailColumnOffset++
		}
		return model, nil
	}
	if tab.ViewData.Kind == app.DataDiff {
		return model.writeCompareScript(connection, tab, match.Action == keymap.ActionEditDefinition)
	}
	if tab.ViewData.Kind != app.DataDDL {
		return model, nil
	}
	written := strings.Join(tab.ViewData.Lines, "\n")
	switch match.Action {
	case keymap.ActionScrollLeft:
		paneState.detailColumnOffset = max(paneState.detailColumnOffset-detailColumnStep, 0)
	case keymap.ActionScrollRight:
		paneState.detailColumnOffset += detailColumnStep
	case keymap.ActionCopyDefinition:
		connection.Show("definition copied")
		return model, model.keepOnClipboard(written)
	case keymap.ActionEditDefinition:
		opened := connection.OpenQueryTab(written)
		model.readTabView(opened).focus = app.PaneEditor
		connection.Show("the definition is open in the editor")
	}
	return model, nil
}

// runGridRead runs a command of a grid service that reads the tab again, as a run of the tab.
func (model *Model) runGridRead(
	connection *app.Connection, tab *app.Tab, command func(connectionID, tabID int) app.Outcome,
) (tea.Model, tea.Cmd) {
	if tab.Kind == app.TabTable {
		tab.View = resolveRowView(tab.View)
	}
	id, tabID := model.workspace.FindConnectionID(connection), tab.ID
	return model, model.startRun(connection, tab, func() app.Outcome { return command(id, tabID) })
}

// runGridCommand runs a command of a grid service on a tab, and shows its outcome.
func (model *Model) runGridCommand(
	connection *app.Connection, tab *app.Tab, command func(connectionID, tabID int) app.Outcome,
	after func(app.Outcome) tea.Cmd,
) (tea.Model, tea.Cmd) {
	id, tabID := model.workspace.FindConnectionID(connection), tab.ID
	return model, model.runOutcome(connection, func() app.Outcome { return command(id, tabID) }, after)
}

// clearRewrites throws away the sort, the filter and the screen filter, and reads the
// relation again.
func (model *Model) clearRewrites(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	return model.runGridRead(connection, tab, model.resultService.ClearRewrites)
}

// popFilter drops the last step of the filter and reads the relation again.
func (model *Model) popFilter(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	return model.runGridRead(connection, tab, model.resultService.PopFilter)
}

// sortByColumn sorts by the column under the cursor, and toggles the direction.
func (model *Model) sortByColumn(
	connection *app.Connection, tab *app.Tab, shape GridShape, add bool,
) (tea.Model, tea.Cmd) {
	paneState := model.readPaneView(tab)
	if paneState.gridColumn < 0 || paneState.gridColumn >= len(shape.Columns) {
		return model, nil
	}
	name := shape.Columns[paneState.gridColumn].Name
	return model.runGridRead(connection, tab, func(id, tabID int) app.Outcome {
		return model.resultService.SortColumn(id, tabID, name, add)
	})
}

// filterByCell filters by the value under the cursor, or excludes it.
func (model *Model) filterByCell(
	connection *app.Connection, tab *app.Tab, shape GridShape, exclude bool,
) (tea.Model, tea.Cmd) {
	row, column, found := model.findCellPlaceUnderCursor(tab, shape)
	if !found {
		return model, nil
	}
	return model.runGridRead(connection, tab, func(id, tabID int) app.Outcome {
		return model.resultService.FilterByCell(id, tabID, row, column, exclude)
	})
}

// findCellPlaceUnderCursor returns the result row and the result column the cursor stands on.
func (model *Model) findCellPlaceUnderCursor(tab *app.Tab, shape GridShape) (int, int, bool) {
	if len(shape.Text) == 0 || len(shape.Columns) == 0 {
		return 0, 0, false
	}
	paneState := model.readPaneView(tab)
	return shape.RowIndexes[clamp(paneState.gridRow, len(shape.Text))], clamp(paneState.gridColumn, len(shape.Columns)), true
}

// findCellUnderCursor returns the value and the column the cursor stands on.
func (model *Model) findCellUnderCursor(
	tab *app.Tab, shape GridShape,
) (any, db.ResultColumn, bool) {
	paneState := model.readPaneView(tab)
	if len(shape.Text) == 0 || len(shape.Columns) == 0 {
		return nil, db.ResultColumn{}, false
	}
	row := shape.RowIndexes[clamp(paneState.gridRow, len(shape.Text))]
	columnIndex := clamp(paneState.gridColumn, len(shape.Columns))
	if row < 0 || row >= len(shape.Rows) || columnIndex >= len(shape.Rows[row]) {
		return nil, db.ResultColumn{}, false
	}
	return shape.Rows[row][columnIndex], shape.Columns[columnIndex], true
}

// stepColumn moves the column under the cursor one place left or right among the columns the
// grid draws.
func (model *Model) stepColumn(tab *app.Tab, count, step int) {
	paneState := model.readPaneView(tab)
	if tab.StepColumn(count, paneState.gridColumn, step) {
		paneState.gridColumnRolled = false
	}
}

// hideColumn hides the column under the cursor and moves the cursor to the next column drawn.
// The last column drawn stays.
func (model *Model) hideColumn(connection *app.Connection, tab *app.Tab, count int) {
	paneState := model.readPaneView(tab)
	next, problem := tab.HideColumn(count, paneState.gridColumn)
	if problem != "" {
		connection.Show(problem)
		return
	}
	paneState.gridColumn = next
	paneState.gridColumnRolled = false
}

// askColumns opens the column list of the grid.
func (model *Model) askColumns(
	connection *app.Connection, tab *app.Tab, shape GridShape,
) (tea.Model, tea.Cmd) {
	if len(shape.Columns) == 0 {
		return model, nil
	}
	values := []present.ValueCount{}
	names := []string{}
	kept := map[string]bool{}
	for _, index := range tab.ResolveColumnOrder(len(shape.Columns)) {
		key := strconv.Itoa(index)
		values = append(values, present.ValueCount{Value: key, Count: index})
		names = append(names, shape.Columns[index].Name)
		if !tab.HiddenColumns[index] {
			kept[key] = true
		}
	}
	connection.Open(app.Overlay{
		Kind: app.OverlayColumns, Title: " columns ", Values: values, Kept: kept,
		Lines: names,
	})
	return model, nil
}

// applyColumns hides every column the card left unchecked. At least one column stays.
func (model *Model) applyColumns(connection *app.Connection, tab *app.Tab, overlay app.Overlay) {
	paneState := model.readPaneView(tab)
	shown := []int{}
	for _, value := range overlay.Values {
		if overlay.Kept[value.Value] {
			shown = append(shown, value.Count)
		}
	}
	next, problem := tab.ShowColumns(len(overlay.Values), paneState.gridColumn, shown)
	if problem != "" {
		connection.Overlay.Notice = problem
		return
	}
	connection.CloseEveryOverlay()
	paneState.gridColumn = next
	paneState.gridColumnRolled = false
}

// moveGridColumn steps the cursor through the order the columns are drawn in, so a freeze
// moves the walk with the columns.
func (model *Model) moveGridColumn(tab *app.Tab, count, step int) {
	paneState := model.readPaneView(tab)
	paneState.gridColumnRolled = false
	order := tab.ListDrawnColumns(count)
	if len(order) == 0 {
		return
	}
	place := -1
	for at, index := range order {
		if index == paneState.gridColumn {
			place = at
			break
		}
	}
	if place == -1 {
		paneState.gridColumn = order[0]
		return
	}
	paneState.gridColumn = order[clamp(place+step, len(order))]
}

// freezeColumns keeps the column under the cursor on screen, whatever the window shows.
func (model *Model) freezeColumns(tab *app.Tab) tea.Model {
	tab.ToggleFrozen(model.readPaneView(tab).gridColumn)
	return model
}

// viewCell opens the cell under the cursor full size, showing any staged edit value.
func (model *Model) viewCell(
	connection *app.Connection, tab *app.Tab, shape GridShape,
) (tea.Model, tea.Cmd) {
	value, column, found := model.findCellUnderCursor(tab, shape)
	if !found {
		return model, nil
	}
	if rowIndex, columnIndex, ok := model.findCellPlaceUnderCursor(tab, shape); ok {
		if edit, staged := tab.Pending.Edits[core.BuildEditKey(rowIndex, columnIndex)]; staged {
			if edit.Value.Kind == core.CellNull {
				value = nil
			} else {
				value = edit.Value.Text
			}
		}
	}
	connection.Open(app.Overlay{
		Kind: app.OverlayCell, Cell: app.CellTarget{Column: column, Value: value},
	})
	model.openRememberedJSONTree(&connection.Overlay)
	return model, nil
}

// refusesEdit is true where the result cannot be written to, and reports why in the bar. Every
// key that stages a change asks this first.
func refusesEdit(connection *app.Connection, tab *app.Tab) bool {
	problem, notice := connection.FindStageRefusal(tab)
	switch {
	case problem != "":
		connection.ShowError(problem)
	case notice != "":
		connection.Show(notice)
	default:
		return false
	}
	return true
}

// editCell opens the cell editor on the cell under the cursor.
func (model *Model) editCell(
	connection *app.Connection, tab *app.Tab, shape GridShape,
) (tea.Model, tea.Cmd) {
	if refusesEdit(connection, tab) {
		return model, nil
	}
	_, column, found := model.findCellUnderCursor(tab, shape)
	if !found {
		return model, nil
	}
	if problem := tab.Target.FindColumnProblem(column.Name); problem != "" {
		connection.Show(problem)
		return model, nil
	}

	rowIndex, columnIndex, _ := model.findCellPlaceUnderCursor(tab, shape)
	draft := tab.BuildCellDraft(rowIndex, columnIndex)
	connection.Open(buildCellEditor(app.Overlay{
		Kind: app.OverlayCellEdit,
		Cell: app.CellTarget{
			Column: column, RowIndex: rowIndex, ColumnIndex: columnIndex, Choices: draft.Choices,
		},
	}, draft.Text))
	model.openRememberedJSONTree(&connection.Overlay)
	return model, nil
}

// minCellEditorRows is the rows the card gives a cell with one line or with no value.
const minCellEditorRows = 6

// buildCellEditor fills in what the card of a cell editor needs: the list to pick from with
// the value already held marked, or a field with the value in it. The rows of the content are
// read here, so the card does not grow while the user types.
func buildCellEditor(overlay app.Overlay, initial string) app.Overlay {
	if len(overlay.Cell.Choices) > 0 {
		overlay.ContentRows = len(overlay.Cell.Choices)
		for at, choice := range overlay.Cell.Choices {
			if choice == initial {
				overlay.List.Cursor = at
			}
			overlay.ContentWidth = max(overlay.ContentWidth, present.MeasureText(choice)+1)
		}
		return overlay
	}
	overlay.Draft = app.NewEditorBuffer(initial, len(initial))
	overlay.ContentRows = max(strings.Count(initial, "\n")+1, minCellEditorRows)
	for line := range strings.SplitSeq(initial, "\n") {
		overlay.ContentWidth = max(overlay.ContentWidth, present.MeasureText(line)+1)
	}
	return overlay
}

func (model *Model) extendGridSelection(
	connection *app.Connection, tab *app.Tab, code rune,
) (tea.Model, tea.Cmd) {
	shape := model.buildGridShape(connection, tab)
	rowCount, colCount := len(shape.Text), len(shape.Columns)
	if rowCount == 0 || colCount == 0 {
		return model, nil
	}
	paneState := model.readPaneView(tab)
	if !paneState.gridSelecting {
		paneState.gridAnchorRow = clamp(paneState.gridRow, rowCount)
		paneState.gridAnchorColumn = clamp(paneState.gridColumn, colCount)
		paneState.gridSelecting = true
	}
	paneState.gridRolled = false
	switch code {
	case tea.KeyUp:
		paneState.gridRow = clamp(paneState.gridRow-1, rowCount)
	case tea.KeyDown:
		paneState.gridRow = clamp(paneState.gridRow+1, rowCount)
	case tea.KeyLeft:
		model.moveGridColumn(tab, colCount, -1)
	case tea.KeyRight:
		model.moveGridColumn(tab, colCount, 1)
	}
	return model, model.approachGridEnd(connection, tab, paneState.gridRow, rowCount)
}

// toggleRowDelete marks the row under the cursor for delete, or takes the mark off.
func (model *Model) toggleRowDelete(
	connection *app.Connection, tab *app.Tab, shape GridShape,
) (tea.Model, tea.Cmd) {
	if refusesEdit(connection, tab) {
		return model, nil
	}
	paneState := model.readPaneView(tab)
	if r0, r1, _, _, ok := paneState.readGridSelectionRange(); ok && len(shape.RowIndexes) > 0 {
		rows := make([]int, 0, r1-r0+1)
		for at := max(r0, 0); at <= r1 && at < len(shape.RowIndexes); at++ {
			rows = append(rows, shape.RowIndexes[at])
		}
		if len(rows) > 0 {
			return model.runGridCommand(connection, tab, func(id, tabID int) app.Outcome {
				return model.editService.ToggleDelete(id, tabID, rows, nil)
			}, nil)
		}
	}
	row, _, found := model.findCellPlaceUnderCursor(tab, shape)
	if !found {
		return model, nil
	}
	return model.runGridCommand(connection, tab, func(id, tabID int) app.Outcome {
		return model.editService.ToggleDelete(id, tabID, []int{row}, nil)
	}, nil)
}

// duplicateRow stages a new row with the values of the one under the cursor, without its
// primary key.
func (model *Model) duplicateRow(
	connection *app.Connection, tab *app.Tab, shape GridShape,
) (tea.Model, tea.Cmd) {
	row, _, found := model.findCellPlaceUnderCursor(tab, shape)
	if refusesEdit(connection, tab) || !found {
		return model, nil
	}
	return model.runGridCommand(connection, tab, func(id, tabID int) app.Outcome {
		return model.editService.DuplicateRow(id, tabID, row)
	}, nil)
}

// insertRow opens the form a new row is written into, as JSON.
func (model *Model) insertRow(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	if refusesEdit(connection, tab) {
		return model, nil
	}
	connection.Open(buildCellEditor(app.Overlay{
		Kind: app.OverlayCellEdit,
		Cell: app.CellTarget{
			RowIndex: app.WholeRow, ColumnIndex: app.WholeRow,
			Column: db.ResultColumn{Name: "new row", DataType: "json"},
		},
	}, tab.Target.BuildRowForm()))
	return model, nil
}

// reviewChanges shows the staged changes as the statements that will run.
func (model *Model) reviewChanges(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.editService
	return model, runService(func() app.ReviewView {
		return service.ReviewChanges(id, tabID)
	}, func(review app.ReviewView) tea.Cmd {
		switch {
		case review.Problem != "":
			connection.ShowError(review.Problem)
		case review.Notice != "":
			connection.Show(review.Notice)
		default:
			connection.Open(app.Overlay{
				Kind: app.OverlayChanges, Title: " review the changes ", Changes: review.Changes,
			})
		}
		return nil
	})
}

// applyStagedChanges writes the staged changes of a tab with the edits service, and reads the
// tab again.
func (model *Model) applyStagedChanges(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	model.readTabView(tab).cursorRowKey = model.readCursorRowKey(connection, tab)
	return model.runGridRead(connection, tab, model.editService.ApplyChanges)
}

// requestDiscardChanges throws the staged changes away without closing the tab, after the
// question of the edits service.
func (model *Model) requestDiscardChanges(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	return model.runGridCommand(connection, tab, model.editService.DiscardChanges, nil)
}

// openFilteredTable opens the tab of a table of the catalog with this filter, and reads it.
func (model *Model) openFilteredTable(
	connection *app.Connection, schema, name string, step core.FilterStep,
) (tea.Model, tea.Cmd) {
	opened, notice := connection.OpenCatalogRelation(schema, name, false)
	if opened == nil {
		connection.Show(notice)
		return model, nil
	}
	opened.Filter = []core.FilterStep{step}
	model.readTabView(opened).focus = app.PaneResult
	return model.runTabRead(connection, opened)
}

// followForeignKey opens the row a foreign key points at, in the tab of its table.
func (model *Model) followForeignKey(
	connection *app.Connection, tab *app.Tab, row, column int,
) (tea.Model, tea.Cmd) {
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.resultService
	openedID := 0
	return model, model.runOutcome(connection, func() app.Outcome {
		followed := service.FollowForeignKey(id, tabID, row, column)
		openedID = followed.Tab
		return followed.Outcome
	}, func(outcome app.Outcome) tea.Cmd {
		at := connection.IndexOfTab(openedID)
		if !outcome.Done || at < 0 || openedID == tabID {
			return nil
		}
		opened := connection.Tabs[at]
		model.readTabView(opened).focus = app.PaneResult
		return model.finishRun(connection, opened)
	})
}

// askValueFilter asks which values of the column stay on screen.
func (model *Model) askValueFilter(
	connection *app.Connection, tab *app.Tab, shape GridShape,
) (tea.Model, tea.Cmd) {
	paneState := model.readPaneView(tab)
	if paneState.gridColumn < 0 || paneState.gridColumn >= len(shape.Columns) {
		return model, nil
	}
	// The counts are of the rows already read, before this filter hides any of them.
	names := make([]string, 0, len(shape.Columns))
	for _, column := range shape.Columns {
		names = append(names, column.Name)
	}
	values := present.CountColumnValues(tab.ReadLoadedText(), model.readPaneView(tab).gridColumn)

	kept := map[string]bool{}
	held, filtered := tab.Screen.Values[model.readPaneView(tab).gridColumn]
	for _, value := range values {
		if !filtered || held[value.Value] {
			kept[value.Value] = true
		}
	}

	connection.Open(app.Overlay{
		Kind: app.OverlayValueFilter, Title: " " + names[model.readPaneView(tab).gridColumn] + " ",
		Values: values, Kept: kept,
		Cell: app.CellTarget{ColumnIndex: model.readPaneView(tab).gridColumn},
	})
	return model, nil
}

// The ids of the copy menu, so a typo is a build error rather than a row that copies nothing.
const (
	copyCell           = "cell"
	copyRowJSON        = "row-json"
	copyResultCSV      = "result-csv"
	copyResultJSON     = "result-json"
	copyResultMarkdown = "result-markdown"
	copyResultInsert   = "result-insert"
	copyColumnIn       = "column-in"
)

// buildCopyMenuActions returns what the copy menu offers.
func buildCopyMenuActions() []app.MenuAction {
	return []app.MenuAction{
		{ID: copyCell, Label: "Cell", Detail: "the selected value"},
		{ID: copyRowJSON, Label: "Row as JSON", Detail: "the selected row"},
		{ID: copyResultCSV, Label: "Result as CSV", Detail: "every loaded row"},
		{ID: copyResultJSON, Label: "Result as JSON", Detail: "every loaded row"},
		{ID: copyResultMarkdown, Label: "Result as Markdown", Detail: "every loaded row"},
		{ID: copyResultInsert, Label: "Result as INSERT", Detail: "every loaded row"},
		{
			ID: copyColumnIn, Label: "Column as IN clause",
			Detail: "selected column values for a WHERE condition",
		},
	}
}

// buildGridMenu returns what the menu offers on the row and the cell under the cursor.
func (model *Model) buildGridMenu(
	connection *app.Connection, tab *app.Tab, shape GridShape,
) []app.MenuAction {
	capabilities := connection.Session.Capabilities()
	hasRow := len(shape.Text) > 0
	editable := tab.Target.Editable
	pointsAtRow := false
	if _, column, found := model.findCellUnderCursor(tab, shape); found {
		_, pointsAtRow = build.FindForeignKeyTarget(tab.Target.ForeignKeys, column.Name)
	}

	// Each entry runs the grid action of the same id, so the menu offers what a key
	// also reaches. An action that does not fit the row or the cell is left out. Copy
	// is always offered, so the menu is never empty on a result with no rows.
	offered := []struct {
		id      keymap.ActionID
		label   string
		detail  string
		needs   bool
		harmful bool
	}{
		{keymap.ActionViewCell, "View value", "", hasRow, false},
		{keymap.ActionEditCell, "Edit value", "", hasRow && editable, false},
		{keymap.ActionFilterByCell, "Filter by value", "keep rows that match", hasRow, false},
		{keymap.ActionExcludeCell, "Exclude value", "drop rows that match", hasRow, false},
		{keymap.ActionFollowForeignKey, "Follow foreign key", "open the row it points to", pointsAtRow, false},
		{keymap.ActionFilterByValues, "Filter by values", "choose values to keep", hasRow, false},
		{keymap.ActionSortColumn, "Sort by column", "", capabilities.SortsRead, false},
		{
			keymap.ActionAddSortColumn, "Add column to sort", "",
			capabilities.SortsRead, false,
		},
		{keymap.ActionFreezeColumns, "Freeze column", "freeze or unfreeze this column", true, false},
		{keymap.ActionHideColumn, "Hide column", "", len(shape.Columns) > 1, false},
		{keymap.ActionChooseColumns, "Choose columns…", "show or hide columns", true, false},
		{keymap.ActionOpenRow, "Open row", "all columns in the row", hasRow, false},
		{keymap.ActionCopyMenu, "Copy", "the cell, row, or result", true, false},
		{keymap.ActionInsertRow, "Insert row", "stage a new row", editable, false},
		{
			keymap.ActionDuplicateRow, "Duplicate row", "copy the row without its key",
			hasRow && editable, false,
		},
		{keymap.ActionToggleDelete, "Delete row", "mark or unmark for deletion", hasRow && editable, true},
	}

	actions := make([]app.MenuAction, 0, len(offered))
	for _, entry := range offered {
		if !entry.needs ||
			!keymap.AnswersFor(capabilities, keymap.FindActionCapability(cfg.ScopeGrid, entry.id)) {
			continue
		}
		actions = append(actions, app.MenuAction{
			ID: string(entry.id), Label: entry.label, Detail: entry.detail,
			Chord:       model.registry.FormatFirstActionChordName(cfg.ScopeGrid, entry.id),
			Destructive: entry.harmful,
		})
	}
	return actions
}

// describeGridMenuTitle names the row and the column the menu opens on, so the entries
// are read against the cell they act on.
func (model *Model) describeGridMenuTitle(tab *app.Tab, shape GridShape) string {
	paneState := model.readPaneView(tab)
	if len(shape.Text) == 0 {
		return " the result "
	}
	row := shape.RowIndexes[clamp(paneState.gridRow, len(shape.Text))]
	written := " row " + format.FormatCount(int64(row+1))
	if paneState.gridColumn < len(shape.Columns) {
		written += " · " + shape.Columns[paneState.gridColumn].Name
	}
	return written + " "
}

// resolveVisualColumnRange returns the visible column indices between c0 and c1 in visual
// order, excluding hidden columns.
func resolveVisualColumnRange(drawn []int, c0, c1 int) []int {
	v0, v1 := slices.Index(drawn, c0), slices.Index(drawn, c1)
	if v0 < 0 || v1 < 0 {
		out := []int{}
		for _, col := range drawn {
			if col >= c0 && col <= c1 {
				out = append(out, col)
			}
		}
		return out
	}
	if v0 > v1 {
		v0, v1 = v1, v0
	}
	return drawn[v0 : v1+1]
}

func isInVisualColumnRange(drawn []int, c0, c1, index int) bool {
	return slices.Contains(resolveVisualColumnRange(drawn, c0, c1), index)
}

// runCopy runs a row of the copy menu, and puts the text on the clipboard.
func (model *Model) runCopy(
	connection *app.Connection, tab *app.Tab, id string,
) (tea.Model, tea.Cmd) {
	shape := model.buildGridShape(connection, tab)
	if len(shape.Columns) == 0 {
		connection.Show(format.NothingToCopy)
		return model, nil
	}
	if id == copyCell {
		if r0, r1, c0, c1, ok := model.readPaneView(tab).readGridSelectionRange(); ok &&
			(r1 > r0 || c1 > c0) && len(shape.Text) > 0 {
			selectedCols := resolveVisualColumnRange(tab.ListDrawnColumns(len(shape.Columns)), c0, c1)
			if len(selectedCols) > 0 {
				var lines []string
				for r := max(r0, 0); r <= r1 && r < len(shape.Text); r++ {
					cells := make([]string, 0, len(selectedCols))
					for _, c := range selectedCols {
						if c >= 0 && c < len(shape.Text[r]) {
							cells = append(cells, shape.Text[r][c])
						}
					}
					lines = append(lines, strings.Join(cells, "\t"))
				}
				connection.Show("copied " + strconv.Itoa(r1-r0+1) + " × " + strconv.Itoa(len(selectedCols)) + " cells")
				return model, model.keepOnClipboard(strings.Join(lines, "\n"))
			}
		}
	}
	row, column, found := model.findCellPlaceUnderCursor(tab, shape)
	if !found && (id == copyCell || id == copyRowJSON) {
		return model, nil
	}
	connectionID, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.resultService
	copyRows := func() results.CopyView {
		switch id {
		case copyCell:
			return service.CopyCell(connectionID, tabID, row, column)
		case copyRowJSON:
			return service.CopyRow(connectionID, tabID, row)
		case copyResultCSV:
			return service.CopyResult(connectionID, tabID, string(result.ExportCSV))
		case copyResultJSON:
			return service.CopyResult(connectionID, tabID, string(result.ExportJSON))
		case copyResultMarkdown:
			return service.CopyResult(connectionID, tabID, string(result.ExportMarkdown))
		case copyResultInsert:
			return service.CopyResult(connectionID, tabID, string(result.ExportInserts))
		}
		return service.CopyColumnValues(connectionID, tabID, model.readPaneView(tab).gridColumn)
	}
	return model, runService(copyRows, func(copied results.CopyView) tea.Cmd {
		if copied.Problem != "" {
			connection.Show(copied.Problem)
			return nil
		}
		connection.Show("copied " + format.FormatCountOf(
			int64(len(strings.Split(copied.Text, "\n"))), "line", "lines"))
		return model.keepOnClipboard(copied.Text)
	})
}

// openExport asks for the file and the options of an export, in the directory the client was
// started in.
func (model *Model) openExport(
	connection *app.Connection, tab *app.Tab, exportFormat result.ExportFormat,
) (tea.Model, tea.Cmd) {
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.resultService
	return model, runService(func() results.ExportView {
		return service.ReadExport(id, tabID, string(exportFormat))
	}, func(offered results.ExportView) tea.Cmd {
		if offered.Problem != "" {
			connection.Show(offered.Problem)
			return nil
		}
		path := offered.Name
		if directory, err := os.Getwd(); err == nil {
			path = filepath.Join(directory, path)
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayExport, Title: " export ",
			Export: app.ExportRequest{
				Path: path, Format: exportFormat, CSV: result.DefaultCSVOptions(), RowCount: offered.Loaded,
			},
			Draft: app.NewEditorBuffer(path, len(path)),
		})
		return nil
	})
}

// writeExport writes the result to the file of the form with the results service.
func (model *Model) writeExport(
	connection *app.Connection, tab *app.Tab, overlay app.Overlay,
) (tea.Model, tea.Cmd) {
	if problem := FindExportProblem(overlay); problem != "" {
		connection.ShowError(problem)
		return model, nil
	}
	request := results.ExportRequest{
		Path: overlay.Export.Path, Format: overlay.Export.Format, CSV: overlay.Export.CSV,
		WholeRead: overlay.Export.WholeRead,
	}
	return model.runGridCommand(connection, tab, func(id, tabID int) app.Outcome {
		return model.resultService.Export(id, tabID, request)
	}, func(outcome app.Outcome) tea.Cmd {
		switch {
		case outcome.Problem != "":
			model.keepExportOutcome(connection, "export failed: "+outcome.Problem, true)
		case outcome.Done:
			connection.CloseEveryOverlay()
			model.keepExportOutcome(connection, outcome.Notice, false)
		}
		return nil
	})
}

// goToColumn moves the cursor of the grid to the column of that name.
func (model *Model) goToColumn(
	connection *app.Connection, tab *app.Tab, name string,
) (tea.Model, tea.Cmd) {
	paneState := model.readPaneView(tab)
	shape := model.buildGridShape(connection, tab)
	wanted := strings.TrimSpace(name)
	if wanted == "" {
		return model, nil
	}
	for at, column := range shape.Columns {
		if present.MatchesText(column.Name, wanted) {
			paneState.gridColumn, paneState.gridColumnRolled = at, false
			return model, nil
		}
	}
	connection.Show(format.DescribeNoColumnMatch(wanted))
	return model, nil
}

// describeResultSize writes how many rows the result holds, how many of them the screen
// filter shows, and what the server is still doing about either. Every view of the result
// reports it the same way, because it is the result and not the view that holds the rows.
func (model *Model) describeResultSize(
	tab *app.Tab, active *app.StatementResult, shown int,
) string {
	result := active.State.Result
	size := format.FormatResultSize(
		len(result.Rows), result.Truncated, active.TotalRows, active.HasTotalRows)
	// The count runs on the server, so the wheel turns where its answer will stand.
	if active.Counting {
		size = format.FormatCount(int64(len(result.Rows))) + " of " +
			readSpinnerFrame(model.spinnerAt) + " rows"
	}
	// The page read runs on the server, so the wheel turns where the rows will arrive.
	if active.FetchingMore {
		size += " · " + readSpinnerFrame(model.spinnerAt) + " reading more…"
	}
	if !tab.Screen.IsEmpty() {
		size += " · " + strconv.Itoa(shown) + " shown"
	}
	return size
}

// isResultTruncated is true while the server holds more rows than the active result.
func isResultTruncated(tab *app.Tab) bool {
	active := tab.Results.Active()
	return active != nil && active.State.Kind == app.QuerySucceeded &&
		active.State.Result.Truncated
}

// describeGridFooter writes the size of the result on the left, and the row the cursor is on
// at the right.
func (model *Model) describeGridFooter(tab *app.Tab, shape GridShape) (string, string) {
	paneState := model.readPaneView(tab)
	active := tab.Results.Active()
	if active == nil || active.State.Kind != app.QuerySucceeded {
		return "", ""
	}
	size := model.describeResultSize(tab, active, len(shape.Text))

	where := ""
	if len(shape.Text) > 0 {
		// The footer names the result row, so it agrees with the gutter.
		row := shape.RowIndexes[clamp(paneState.gridRow, len(shape.Text))]
		where = "row " + format.FormatCount(int64(row+1))
		if paneState.gridColumn < len(shape.Columns) {
			// A result of more than one column says which of them the cursor is on, because
			// the ones outside the window are counted at the edges of the header and not
			// named there.
			if len(shape.Columns) > 1 {
				where += " · col " + strconv.Itoa(paneState.gridColumn+1) +
					"/" + strconv.Itoa(len(shape.Columns))
			}
			column := shape.Columns[paneState.gridColumn]
			where += " · " + column.Name + " " + column.DescribeType()
		}
		if r0, r1, c0, c1, ok := paneState.readGridSelectionRange(); ok && (r1 > r0 || c1 > c0) {
			where += " · " + strconv.Itoa(r1-r0+1) + " × " + strconv.Itoa(c1-c0+1) + " selected"
		}
	}
	return size, where
}
