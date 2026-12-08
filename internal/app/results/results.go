// Package results reads the result on show of a tab for the grid, and runs the commands of
// the grid: the sort and the filter of the read, the screen filter, the columns, copies,
// exports and the follow of a foreign key.
package results

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
)

// firstRowsWindow is the number of rows the view of a result carries.
const firstRowsWindow = 200

// numericSampleRows is the number of rows read to find the columns of numbers.
const numericSampleRows = 200

// Service reads the result on show of a tab and runs the commands of the grid.
type Service struct {
	workspace *app.Workspace
	reads     *run.Service
}

// NewService returns the results service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace, reads: run.NewService(workspace)}
}

// ColumnView is one result column. Numeric is true for a column of numbers, and Masked for a
// column whose values the grid hides. Sort is the direction the header marks: asc, desc or
// empty.
type ColumnView struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Numeric bool   `json:"numeric"`
	Masked  bool   `json:"masked"`
	Sort    string `json:"sort"`
}

// RowsView is a window of the rows the screen filter shows, as cell text with nil for a NULL.
// Indexes is the result row of each row. Version changes when the shown rows change other
// than by rows added at the end.
type RowsView struct {
	Version int     `json:"version"`
	From    int     `json:"from"`
	Rows    [][]any `json:"rows"`
	Indexes []int   `json:"indexes"`
	Total   int     `json:"total"`
	Loaded  int     `json:"loaded"`
	Screen  string  `json:"screen"`
	Search  string  `json:"search"`
}

// ResultLabelView is one statement of the last run, for the statement strip.
type ResultLabelView struct {
	Label   string `json:"label"`
	Failed  bool   `json:"failed"`
	Running bool   `json:"running"`
}

// ResultView is the result on show of a tab: its columns and the first window of its rows,
// or its message.
type ResultView struct {
	Columns []ColumnView `json:"columns"`
	Rows    RowsView     `json:"rows"`
	// Order is the result columns the grid draws, the Frozen first ones frozen.
	Order   []int  `json:"order"`
	Frozen  int    `json:"frozen"`
	More    bool   `json:"more"`
	Elapsed string `json:"elapsed"`
	Count   string `json:"count"`
	// Total is the count of every row of the result, after a count.
	Total   string `json:"total"`
	Message string `json:"message"`
	Error   bool   `json:"error"`
	Sort    string `json:"sort"`
	Source  string `json:"source"`
	// Undo is what the undo of a planned write restores, or why it has none.
	Undo     string `json:"undo"`
	UndoHeld bool   `json:"undoHeld"`
	// Results is the statements of the last run, and Active the one on show.
	Results []ResultLabelView `json:"results"`
	Active  int               `json:"active"`
	// Running is true while a statement of the tab runs, and Fetching while a page is read.
	Running  bool `json:"running"`
	Fetching bool `json:"fetching"`
	Unmasked bool `json:"unmasked"`
	// Views is the views the tab offers and the view it draws.
	Views app.ViewListView `json:"views"`
}

// ReadResult returns the result on show of a tab.
func (service *Service) ReadResult(connectionID, tabID int) ResultView {
	view := ResultView{Results: []ResultLabelView{}, Order: []int{}, Views: app.ViewListView{Views: []string{}}}
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return view
	}
	zone := service.workspace.FindTimeZone()
	connection.Lock()
	defer connection.Unlock()
	results := tab.Results
	view.Active, view.Running, view.Unmasked = results.ActiveIndex(), results.IsRunning(), tab.Unmasked
	view.Views = tab.BuildViewList(connection.Session)
	for _, held := range results.Results() {
		view.Results = append(view.Results, ResultLabelView{
			Label: held.Label, Failed: held.State.Kind == app.QueryFailed, Running: held.State.Kind == app.QueryRunning,
		})
	}
	active := results.Active()
	if active == nil {
		return view
	}
	view.Source, view.Fetching = active.Source, active.FetchingMore
	switch active.State.Kind {
	case app.QueryRunning:
		view.Message = format.RunningMessage
		return view
	case app.QueryFailed:
		view.Error, view.Message = true, active.State.Message
		if view.Message != format.SkippedStatement {
			view.Message = format.DescribeFailedStatement(view.Message)
		}
		return view
	case app.QueryIdle:
		return view
	}
	answer := active.State.Result
	view.Elapsed = format.FormatDuration(answer.Elapsed)
	if active.Undo.Table.Name != "" {
		view.Undo = format.DescribeUndo(active.Undo.IsHeld(), active.Undo.Rows, active.Undo.Reason)
		view.UndoHeld = active.Undo.IsHeld()
	}
	if len(answer.Columns) == 0 && !answer.HoldsResultSet {
		view.Message = describeCommand(answer)
		return view
	}
	rows := tab.ReadGridRows(zone)
	numeric := findNumericColumns(rows)
	sort := tab.ResolveGridSort(connection.Session)
	view.Columns = make([]ColumnView, len(rows.Columns))
	for at, column := range rows.Columns {
		view.Columns[at] = ColumnView{
			Name: column.Name, Type: column.DescribeType(), Numeric: numeric[at], Masked: rows.Masked[at],
			Sort: string(core.FindSortDirection(sort, column.Name)),
		}
	}
	window := tab.BuildColumnWindow(len(rows.Columns))
	view.Order, view.Frozen = append(window.Frozen, window.Scrolling...), len(window.Frozen)
	view.Rows = buildRowsView(tab, rows, 0, firstRowsWindow)
	view.More = answer.Truncated && active.Read.Pageable
	view.Count = format.FormatCountOf(int64(len(answer.Rows)), "row", "rows")
	view.Sort = describeSort(tab.Sort)
	if active.HasTotalRows {
		view.Total = format.FormatRowCount(active.TotalRows)
	}
	return view
}

// ReadRows returns a window of the rows of the result on show that the screen filter shows.
func (service *Service) ReadRows(connectionID, tabID, from, count int) RowsView {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return RowsView{Rows: [][]any{}, Indexes: []int{}}
	}
	zone := service.workspace.FindTimeZone()
	connection.Lock()
	defer connection.Unlock()
	return buildRowsView(tab, tab.ReadGridRows(zone), from, count)
}

// buildRowsView returns a window of the shown rows. The caller holds the lock of the
// connection.
func buildRowsView(tab *app.Tab, rows app.GridRows, from, count int) RowsView {
	from = max(from, 0)
	end := min(from+max(count, 0), len(rows.Text))
	view := RowsView{
		Version: rows.Version, From: from, Rows: [][]any{}, Indexes: []int{}, Total: len(rows.Text),
		Loaded: len(rows.Values), Screen: describeScreen(tab, rows.Columns), Search: tab.Screen.Search,
	}
	for at := from; at < end; at++ {
		index := rows.Indexes[at]
		cells := make([]any, len(rows.Text[at]))
		for column, text := range rows.Text[at] {
			if column < len(rows.Values[index]) && rows.Values[index][column] != nil {
				cells[column] = text
			}
		}
		view.Rows = append(view.Rows, cells)
		view.Indexes = append(view.Indexes, index)
	}
	return view
}

// describeScreen returns the screen filter of a tab with the names of the columns.
func describeScreen(tab *app.Tab, columns []db.ResultColumn) string {
	names := make([]string, len(columns))
	for at, column := range columns {
		names[at] = column.Name
	}
	return present.DescribeScreenFilter(tab.Screen, names)
}

// findNumericColumns returns the columns whose values in the first shown rows are numbers.
func findNumericColumns(rows app.GridRows) []bool {
	numeric := make([]bool, len(rows.Columns))
	for at := range numeric {
		seen := false
		numeric[at] = true
		for shown := range min(len(rows.Text), numericSampleRows) {
			index := rows.Indexes[shown]
			if at >= len(rows.Values[index]) || rows.Values[index][at] == nil {
				continue
			}
			seen = true
			if !format.IsNumberText(rows.Text[shown][at]) {
				numeric[at] = false
				break
			}
		}
		numeric[at] = numeric[at] && seen
	}
	return numeric
}

// describeSort returns the sort of the grid, each column with its direction.
func describeSort(sort []core.SortState) string {
	parts := make([]string, 0, len(sort))
	for _, key := range sort {
		parts = append(parts, key.Column+" "+string(key.Direction))
	}
	return strings.Join(parts, ", ")
}

// describeCommand returns what a statement that returns no rows answered.
func describeCommand(answer db.QueryResult) string {
	if answer.HasAffected {
		return format.DescribeAffected(answer.Affected)
	}
	if answer.Command != "" {
		return answer.Command
	}
	return format.StatementRan
}

// CellView is one value of the result for the cell viewer: the text with JSON indented, and
// the value as JSON.
type CellView struct {
	Column  string `json:"column"`
	Type    string `json:"type"`
	Text    string `json:"text"`
	JSON    bool   `json:"json"`
	Null    bool   `json:"null"`
	AsJSON  string `json:"asJSON"`
	Problem string `json:"problem"`
}

// ReadCell returns one value of a loaded row of the result on show.
func (service *Service) ReadCell(connectionID, tabID, row, column int) CellView {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return CellView{Problem: format.NoSuchCell}
	}
	zone := service.workspace.FindTimeZone()
	connection.Lock()
	defer connection.Unlock()
	value, resultColumn, held := findCell(tab, row, column)
	if !held {
		return CellView{Problem: format.NoSuchCell}
	}
	view := CellView{Column: resultColumn.Name, Type: resultColumn.DescribeType()}
	if value == nil {
		view.Null, view.Text, view.AsJSON = true, format.NullDisplay, "null"
		return view
	}
	view.Text = format.FormatColumnForViewer(value, resultColumn, zone)
	if indented, isJSON := format.PrettifyJSON(core.FormatCell(value, resultColumn.DataType)); isJSON {
		view.Text, view.JSON = indented, true
	}
	if view.JSON {
		view.AsJSON, _ = format.CompactJSON(view.Text)
	} else if encoded, err := json.Marshal(value); err == nil {
		view.AsJSON = string(encoded)
	} else {
		view.AsJSON = strconv.Quote(view.Text)
	}
	return view
}

// findCell returns one value of a loaded row of the result on show and its column. The caller
// holds the lock of the connection.
func findCell(tab *app.Tab, row, column int) (any, db.ResultColumn, bool) {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != app.QuerySucceeded {
		return nil, db.ResultColumn{}, false
	}
	answer := active.State.Result
	if row < 0 || row >= len(answer.Rows) || column < 0 || column >= len(answer.Columns) ||
		column >= len(answer.Rows[row]) {
		return nil, db.ResultColumn{}, false
	}
	return answer.Rows[row][column], answer.Columns[column], true
}

func (service *Service) findTab(connectionID, tabID int) (*app.Connection, *app.Tab, bool) {
	return service.workspace.FindTab(connectionID, tabID)
}

// ReadViews returns the views a tab offers and the view it draws.
func (service *Service) ReadViews(connectionID, tabID int) app.ViewListView {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.ViewListView{Views: []string{}}
	}
	connection.Lock()
	defer connection.Unlock()
	return tab.BuildViewList(connection.Session)
}

// SetView puts a view of the result pane of a tab on show, and returns the views the tab
// offers and the view it draws.
func (service *Service) SetView(connectionID, tabID int, view string) app.ViewListView {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.ViewListView{Views: []string{}}
	}
	connection.Lock()
	defer connection.Unlock()
	tab.View = app.ResultView(view)
	return tab.BuildViewList(connection.Session)
}
