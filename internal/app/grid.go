package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/statement"
)

// GridRows is the result on show as the grid draws it: every loaded row as the server sent
// it, the rows the screen filter shows as cell text, and the result row of each shown row.
type GridRows struct {
	ResultID int
	Revision int
	Columns  []db.ResultColumn
	Values   [][]any
	Text     [][]string
	Indexes  []int
	Masked   map[int]bool
	// Version changes when the shown rows change other than by rows added at the end.
	Version int
}

// gridCache is the text of the rows of the result on show and the rows the screen filter
// shows, kept while the result, its page count, the masking, the zone and the filter stay.
type gridCache struct {
	result   int
	revision int
	unmasked bool
	zone     string
	masked   map[int]bool
	text     [][]string
	screen   uint64
	shown    [][]string
	indexes  []int
	filtered int
	version  int
}

// ReadGridRows returns the result on show as the grid draws it, with moments written in the
// zone. A result of other column names than the one before resets the column order and the
// hidden columns. The caller holds the lock of the connection.
func (tab *Tab) ReadGridRows(zone *time.Location) GridRows {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != QuerySucceeded {
		return GridRows{}
	}
	answered := active.State.Result
	tab.KeepColumnKey()
	cache := &tab.grid
	zoneName := ""
	if zone != nil {
		zoneName = zone.String()
	}
	sameText := cache.result == active.ID && cache.revision == active.Revision &&
		cache.unmasked == tab.Unmasked && cache.zone == zoneName && len(cache.text) <= len(answered.Rows) &&
		cache.text != nil
	if !sameText {
		cache.result, cache.revision, cache.unmasked, cache.zone = active.ID, active.Revision, tab.Unmasked, zoneName
		cache.masked = map[int]bool{}
		names := make([]string, len(answered.Columns))
		for at, column := range answered.Columns {
			names[at] = column.Name
		}
		if !tab.Unmasked {
			cache.masked = present.FindMaskedColumns(names, present.DefaultMasking())
		}
		cache.text = [][]string{}
		cache.filtered = -1
	}
	if len(cache.text) < len(answered.Rows) {
		rowFormat := format.RowFormat{
			DataTypes: make([]string, len(answered.Columns)), Masked: cache.masked, Zoned: map[int]bool{}, Zone: zone,
		}
		for at, column := range answered.Columns {
			rowFormat.DataTypes[at] = column.DataType
			if column.Zoned {
				rowFormat.Zoned[at] = true
			}
		}
		cache.text = append(cache.text, format.FormatRows(answered.Rows[len(cache.text):], rowFormat)...)
	}
	screen := tab.Screen.Fingerprint()
	if cache.filtered < 0 || cache.screen != screen {
		cache.screen, cache.filtered = screen, 0
		cache.shown, cache.indexes = [][]string{}, []int{}
		cache.version++
	}
	for at := cache.filtered; at < len(cache.text); at++ {
		if present.IsRowShown(cache.text[at], answered.Rows[at], tab.Screen) {
			cache.shown = append(cache.shown, cache.text[at])
			cache.indexes = append(cache.indexes, at)
		}
	}
	cache.filtered = len(cache.text)
	return GridRows{
		ResultID: active.ID, Revision: active.Revision, Columns: answered.Columns, Values: answered.Rows,
		Text: cache.shown, Indexes: cache.indexes, Masked: cache.masked, Version: cache.version,
	}
}

// ReadLoadedText returns every loaded row of the result on show as cell text, as the last
// ReadGridRows wrote it. The caller holds the lock of the connection.
func (tab *Tab) ReadLoadedText() [][]string {
	return tab.grid.text
}

// KeepColumnKey resets the column order and the hidden columns where the result on show has
// other column names than the result they were set on. The caller holds the lock of the
// connection.
func (tab *Tab) KeepColumnKey() {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != QuerySucceeded {
		return
	}
	names := make([]string, len(active.State.Result.Columns))
	for at, column := range active.State.Result.Columns {
		names[at] = column.Name
	}
	key := strings.Join(names, "\x00")
	if key == tab.columnKey {
		return
	}
	tab.columnKey = key
	tab.ColumnOrder, tab.HiddenColumns = nil, nil
}

// ResolveColumnOrder returns every result column, hidden ones too, in the order the user set,
// or in the order of the result where the order set belongs to other columns.
func (tab *Tab) ResolveColumnOrder(count int) []int {
	order := slices.Clone(tab.ColumnOrder)
	sorted := slices.Sorted(slices.Values(order))
	for at, index := range sorted {
		if index != at {
			order = nil
			break
		}
	}
	if len(order) != count {
		order = make([]int, count)
		for index := range order {
			order[index] = index
		}
	}
	return order
}

// ColumnWindow is the columns of the grid in the order they are drawn: the frozen ones, then
// the ones the window scrolls through. A hidden column is in neither.
type ColumnWindow struct {
	Frozen    []int
	Scrolling []int
}

// BuildColumnWindow returns the columns of the grid in the order they are drawn.
func (tab *Tab) BuildColumnWindow(count int) ColumnWindow {
	window := ColumnWindow{Frozen: []int{}, Scrolling: []int{}}
	for _, index := range tab.ResolveColumnOrder(count) {
		switch {
		case tab.HiddenColumns[index]:
		case tab.Frozen[index]:
			window.Frozen = append(window.Frozen, index)
		default:
			window.Scrolling = append(window.Scrolling, index)
		}
	}
	return window
}

// ListDrawnColumns returns the columns the grid draws, the frozen ones first.
func (tab *Tab) ListDrawnColumns(count int) []int {
	window := tab.BuildColumnWindow(count)
	return append(window.Frozen, window.Scrolling...)
}

// MoveColumnTo moves a column to the place of another one in the order of the grid.
func (tab *Tab) MoveColumnTo(count, column, target int) {
	order := tab.ResolveColumnOrder(count)
	from, to := slices.Index(order, column), slices.Index(order, target)
	if from < 0 || to < 0 || from == to {
		return
	}
	order = slices.Delete(order, from, from+1)
	tab.ColumnOrder = slices.Insert(order, to, column)
}

// StepColumn moves a column one place left or right among the columns the grid draws, and
// reports whether it moved.
func (tab *Tab) StepColumn(count, column, step int) bool {
	order := tab.ListDrawnColumns(count)
	place := slices.Index(order, column)
	if place < 0 || place+step < 0 || place+step >= len(order) {
		return false
	}
	tab.MoveColumnTo(count, column, order[place+step])
	return true
}

// HideColumn hides a column and returns the column drawn in its place. The last drawn column
// stays; the second return value is then format.LastColumnStays.
func (tab *Tab) HideColumn(count, column int) (int, string) {
	order := tab.ListDrawnColumns(count)
	if len(order) < 2 {
		return column, format.LastColumnStays
	}
	place := slices.Index(order, column)
	if place < 0 {
		return column, ""
	}
	if tab.HiddenColumns == nil {
		tab.HiddenColumns = map[int]bool{}
	}
	tab.HiddenColumns[column] = true
	order = slices.Delete(order, place, place+1)
	return order[min(place, len(order)-1)], ""
}

// ShowColumns hides every column that shown leaves out and shows the others, and returns the
// column the cursor moves to: the first shown column in the order of the grid where column is
// hidden. One column at least stays; the second return value is then format.KeepOneColumn.
func (tab *Tab) ShowColumns(count, column int, shown []int) (int, string) {
	kept := map[int]bool{}
	for _, index := range shown {
		if index >= 0 && index < count {
			kept[index] = true
		}
	}
	if len(kept) == 0 {
		return column, format.KeepOneColumn
	}
	hidden := map[int]bool{}
	for index := range count {
		if !kept[index] {
			hidden[index] = true
		}
	}
	tab.HiddenColumns = hidden
	if !hidden[column] {
		return column, ""
	}
	for _, index := range tab.ResolveColumnOrder(count) {
		if !hidden[index] {
			return index, ""
		}
	}
	return column, ""
}

// ToggleFrozen freezes a column, or takes the freeze off.
func (tab *Tab) ToggleFrozen(column int) {
	if tab.Frozen[column] {
		delete(tab.Frozen, column)
		return
	}
	if tab.Frozen == nil {
		tab.Frozen = map[int]bool{}
	}
	tab.Frozen[column] = true
}

// ResolveGridSort returns the sort the header marks: the one the grid laid on, or the one the
// statement writes itself where the grid laid none. A server that cannot order a read marks
// nothing.
func (tab *Tab) ResolveGridSort(session db.SessionInfo) []core.SortState {
	if !session.Capabilities().SortsRead {
		return nil
	}
	if tab.Kind == TabTable {
		return tab.ResolveReadSort()
	}
	if len(tab.Sort) > 0 {
		return tab.Sort
	}
	return statement.FindOrderByColumns(tab.Editor.Text, session.Dialect().Syntax)
}

// FindRawFilter returns the text of the last typed condition of the filter, or an empty text.
// The caller holds the lock of the connection.
func (tab *Tab) FindRawFilter() string {
	written := ""
	for _, step := range tab.Filter {
		if step.Kind == core.FilterRaw {
			written = step.Text
		}
	}
	return written
}

// ResolveEditTarget returns the relation the result on show of a tab can be edited as. The
// caller holds the lock of the connection.
func (connection *Connection) ResolveEditTarget(tab *Tab) EditTarget {
	if tab.Kind == TabTable {
		return connection.buildEditTarget(tab.Table)
	}
	active := tab.Results.Active()
	if active == nil || active.State.Kind != QuerySucceeded {
		return EditTarget{Reason: format.NoResultToEdit}
	}
	source, single := connection.Session.Composer().FindStatementSource(active.Source)
	if !single {
		return EditTarget{Reason: format.NoSourceTable}
	}
	table, known := connection.FindCatalogTable(source)
	if !known {
		return EditTarget{Reason: format.TableNotInCatalog + source.Name}
	}
	return connection.buildEditTarget(table)
}

// buildEditTarget returns what a result of that relation can be edited as.
func (connection *Connection) buildEditTarget(table db.TableRef) EditTarget {
	target := EditTarget{Table: table}
	if table.Kind != db.RelationTable {
		target.Reason = format.DescribeNotEditableKind(string(table.Kind))
		return target
	}
	state, read := connection.Catalog.Details[present.BuildTableID(table)]
	switch {
	case read && state.Kind == present.DetailFailed:
		target.Reason = format.DescribeColumnsReadFailed(table.Name, state.Message)
		return target
	case !read || state.Kind != present.DetailReady:
		target.Reason = format.DescribeReadingColumns(table.Name)
		return target
	}
	target.Columns = state.Detail.Columns
	target.ForeignKeys = state.Detail.ForeignKeys
	for _, column := range state.Detail.Columns {
		if column.IsPrimaryKey {
			target.KeyColumns = append(target.KeyColumns, column.Name)
		}
	}
	if len(target.KeyColumns) == 0 {
		target.Reason = format.DescribeNoPrimaryKey(table.Name)
		return target
	}
	target.Editable = true
	return target
}

// FindStageRefusal returns why the result on show of a tab takes no staged change: the
// problem of a read-only connection, or the notice of a result that cannot be edited. The
// caller holds the lock of the connection.
func (connection *Connection) FindStageRefusal(tab *Tab) (string, string) {
	if connection.Profile().AccessMode == cfg.AccessReadOnly {
		return format.ReadOnlyStaging, ""
	}
	if !tab.Target.Editable {
		return "", tab.Target.Reason
	}
	return "", ""
}

// BuildRowForm returns the JSON form of a new row: every column of the target that the server
// does not fill itself, with an empty value.
func (target EditTarget) BuildRowForm() string {
	form := map[string]any{}
	names := []string{}
	for _, column := range target.Columns {
		if column.IsGenerated || column.IsIdentityAlways || column.HasDefault {
			continue
		}
		form[column.Name] = ""
		names = append(names, column.Name)
	}
	return statement.BuildParameterForm(names, form)
}

// CellDraft is the first text of the cell editor. Null is true for a NULL, whose text is
// empty. Choices is the values of an enum column.
type CellDraft struct {
	Text    string   `json:"text"`
	Null    bool     `json:"null"`
	Choices []string `json:"choices"`
}

// BuildCellDraft returns the draft of a cell of a loaded row of the result on show: the staged
// value of the cell, else the loaded value. The caller holds the lock of the connection.
func (tab *Tab) BuildCellDraft(row, column int) CellDraft {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != QuerySucceeded {
		return CellDraft{}
	}
	answered := active.State.Result
	if column < 0 || column >= len(answered.Columns) || row < 0 || row >= len(answered.Rows) ||
		column >= len(answered.Rows[row]) {
		return CellDraft{}
	}
	resultColumn := answered.Columns[column]
	draft := CellDraft{Choices: tab.Target.FindColumnChoices(resultColumn.Name)}
	if staged, held := tab.Pending.Edits[core.BuildEditKey(row, column)]; held {
		if staged.Value.Kind == core.CellNull {
			draft.Null = true
		} else {
			draft.Text = core.DescribeCellValue(staged.Value)
		}
		return draft
	}
	value := answered.Rows[row][column]
	if value == nil {
		draft.Null = true
		return draft
	}
	draft.Text = format.FormatForViewer(value, resultColumn.DataType)
	return draft
}

// BuildNewCellDraft returns the draft of a cell of a staged new row. A cell the row leaves out
// is NULL. The caller holds the lock of the connection.
func (tab *Tab) BuildNewCellDraft(insert, column int) CellDraft {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != QuerySucceeded {
		return CellDraft{}
	}
	columns := active.State.Result.Columns
	if column < 0 || column >= len(columns) || insert < 0 || insert >= len(tab.Pending.Inserts) {
		return CellDraft{}
	}
	draft := CellDraft{Choices: tab.Target.FindColumnChoices(columns[column].Name)}
	value := tab.Pending.Inserts[insert][columns[column].Name]
	if value == nil {
		draft.Null = true
		return draft
	}
	draft.Text = fmt.Sprint(value)
	return draft
}
