package app

import (
	"strings"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/query/statement"
)

// EmptyBuilderProblem is the error of a run or a copy of a builder that holds no table.
const EmptyBuilderProblem = "the builder holds no table"

// NoBuilderTable is the error of an added table where the catalog holds none.
const NoBuilderTable = "the explorer holds no table yet"

// BuilderQuerySent is the notice of the statement of a builder sent to a query tab.
const BuilderQuerySent = "the query is in a tab of its own"

// BuilderFollow is the card a front end opens after an action of the builder pane.
type BuilderFollow string

// The cards after an action of the builder pane.
const (
	BuilderFollowNone BuilderFollow = ""
	// BuilderFollowTables opens the picker of the tables of the catalog.
	BuilderFollowTables BuilderFollow = "tables"
	// BuilderFollowFilter opens the prompt of the filter of a row, or of a new filter for a
	// row below zero.
	BuilderFollowFilter BuilderFollow = "filter"
	// BuilderFollowField opens the card of the column under the cursor.
	BuilderFollowField BuilderFollow = "field"
	// BuilderFollowEditor opens a query tab on the statement the builder wrote.
	BuilderFollowEditor BuilderFollow = "editor"
)

// BuilderActionResult is what one action of the builder pane did: the card to open, the row
// and the text of a filter prompt, the statement of a query tab, the notice or the problem.
type BuilderActionResult struct {
	Follow  BuilderFollow
	Row     int
	Filter  string
	SQL     string
	Notice  string
	Problem string
}

// RunBuilderAction runs one action of the builder pane of a tab.
func (connection *Connection) RunBuilderAction(tab *Tab, action keymap.ActionID) BuilderActionResult {
	builder := tab.Builder
	if builder == nil {
		return BuilderActionResult{}
	}
	switch action {
	case keymap.ActionCursorUp:
		builder.StepCursor(-1)
	case keymap.ActionCursorDown:
		builder.StepCursor(1)
	case keymap.ActionPreviousTable:
		builder.StepTable(-1)
	case keymap.ActionNextTable:
		builder.StepTable(1)
	case keymap.ActionPickColumn:
		builder.PickActiveColumn()
	case keymap.ActionDropBuilderRow:
		builder.DropActiveRow()
	case keymap.ActionEditBuilderRow:
		return builder.EditActiveRow()
	case keymap.ActionAddBuilderTable:
		if len(connection.Catalog.Tables) == 0 {
			return BuilderActionResult{Problem: NoBuilderTable}
		}
		return BuilderActionResult{Follow: BuilderFollowTables}
	case keymap.ActionAddBuilderFilter:
		return BuilderActionResult{Follow: BuilderFollowFilter, Row: -1}
	case keymap.ActionSendToEditor:
		written := builder.BuildSQL(connection.Session.Dialect())
		if strings.TrimSpace(written) == "" {
			return BuilderActionResult{Problem: EmptyBuilderProblem}
		}
		return BuilderActionResult{Follow: BuilderFollowEditor, SQL: written, Notice: BuilderQuerySent}
	}
	return BuilderActionResult{}
}

// EditActiveRow returns the card of the row the cursor stands on: the prompt of a filter
// row, or the card of a column, which it picks.
func (builder *Builder) EditActiveRow() BuilderActionResult {
	if builder.Section == BuilderFilters {
		if builder.Row < 0 || builder.Row >= len(builder.Filters) {
			return BuilderActionResult{}
		}
		return BuilderActionResult{Follow: BuilderFollowFilter, Row: builder.Row, Filter: builder.Filters[builder.Row]}
	}
	column, found := builder.ActiveColumn()
	if !found {
		return BuilderActionResult{}
	}
	column.Picked = true
	return BuilderActionResult{Follow: BuilderFollowField}
}

// wrapIndex keeps an index inside a list, and wraps at each end.
func wrapIndex(index, count int) int {
	if count <= 0 {
		return 0
	}
	return ((index % count) + count) % count
}

// StepCursor moves the cursor down the columns of a table, and into the filters under the
// last one.
func (builder *Builder) StepCursor(step int) {
	if builder.Section == BuilderFilters {
		builder.Row += step
		if builder.Row < 0 {
			builder.Section, builder.Row = BuilderTables, 0
			return
		}
		builder.Row = min(builder.Row, len(builder.Filters)-1)
		return
	}

	table, found := builder.ActiveTable()
	if !found {
		return
	}
	held := builder.Column + step
	if held >= len(table.Columns) && len(builder.Filters) > 0 {
		builder.Section, builder.Row = BuilderFilters, 0
		return
	}
	builder.MoveCursor(builder.Table, clampIndex(held, len(table.Columns)))
}

// StepTable moves the cursor to the table before or after this one.
func (builder *Builder) StepTable(step int) {
	if len(builder.Tables) == 0 {
		return
	}
	builder.Section = BuilderTables
	builder.MoveCursor(wrapIndex(builder.Table+step, len(builder.Tables)), builder.Column)
	table, found := builder.ActiveTable()
	if !found {
		return
	}
	builder.MoveCursor(builder.Table, clampIndex(builder.Column, len(table.Columns)))
}

// PickActiveColumn takes the column under the cursor into the select list, or out of it.
func (builder *Builder) PickActiveColumn() {
	if builder.Section != BuilderTables {
		return
	}
	column, found := builder.ActiveColumn()
	if !found {
		return
	}
	column.Picked = !column.Picked
	if !column.Picked {
		column.Aggregate, column.As, column.Sort = statement.AggregateNone, "", ""
	}
}

// DropActiveRow removes the table or the filter the cursor stands on.
func (builder *Builder) DropActiveRow() {
	if builder.Section == BuilderFilters {
		builder.DropFilter(builder.Row)
		return
	}
	builder.DropTable(builder.Table)
}

// WriteFilter takes the answer of the filter prompt. An empty answer removes the filter of
// that row, and a row past the filters adds one.
func (builder *Builder) WriteFilter(row int, written string) {
	written = strings.TrimSpace(written)
	if written == "" {
		if row >= 0 {
			builder.DropFilter(row)
		}
		return
	}
	if row >= 0 && row < len(builder.Filters) {
		builder.Filters[row] = written
		return
	}
	builder.Filters = append(builder.Filters, written)
	builder.Section, builder.Row = BuilderFilters, len(builder.Filters)-1
}

// DescribeJoin returns the condition of one join as the pane shows it.
func (builder *Builder) DescribeJoin(join BuilderJoin) string {
	if written := strings.TrimSpace(join.On); written != "" {
		return written
	}
	if join.Table >= len(builder.Tables) || join.Base >= len(builder.Tables) {
		return ""
	}
	pairs := make([]string, 0, len(join.Columns))
	for at := 0; at < min(len(join.Columns), len(join.BaseColumns)); at++ {
		pairs = append(pairs, builder.Tables[join.Table].Alias+"."+join.Columns[at]+" = "+
			builder.Tables[join.Base].Alias+"."+join.BaseColumns[at])
	}
	return strings.Join(pairs, " and ")
}

// DescribeJoinKind returns the kind a join is written with. A join without a condition is a
// cross join.
func (builder *Builder) DescribeJoinKind(join BuilderJoin) string {
	if builder.DescribeJoin(join) == "" {
		return string(statement.JoinCross)
	}
	return string(join.Kind)
}

// WriteJoinCondition takes the condition of the join card. A condition equal to the one the
// foreign key writes keeps the column pairs.
func (builder *Builder) WriteJoinCondition(table int, written string) {
	join, found := builder.FindJoin(table)
	if !found {
		return
	}
	written = strings.TrimSpace(written)
	if written == builder.DescribeJoin(*join) {
		written = ""
	}
	join.On = written
}

// StepJoinKind steps the join of a table through the kinds.
func (builder *Builder) StepJoinKind(table, step int) {
	join, found := builder.FindJoin(table)
	if !found {
		return
	}
	join.Kind = statement.JoinKinds[wrapIndex(
		indexOfJoinKind(join.Kind)+step, len(statement.JoinKinds))]
}

// indexOfJoinKind returns the position of a kind in the list the card steps through.
func indexOfJoinKind(held statement.JoinKind) int {
	for at, kind := range statement.JoinKinds {
		if kind == held {
			return at
		}
	}
	return 0
}

// KeepTableRead writes the columns of a table into the builder that asked for them, and
// joins the table where it was added to be joined. Proposed is true for a join the foreign
// keys wrote, and joined is true where a join was added.
func (builder *Builder) KeepTableRead(table int, detail db.TableDetail, problem string, joins bool) (bool, bool) {
	if problem != "" {
		builder.WriteProblem(table, problem)
		return false, false
	}
	builder.WriteColumns(table, detail)
	if !joins {
		return false, false
	}
	join, proposed := builder.FindForeignKeyJoin(table)
	if !proposed {
		join = BuilderJoin{Kind: statement.JoinInner, Table: table, Base: 0}
	}
	builder.AddJoin(join)
	return proposed, true
}

// DescribeJoinSource returns the line of the join card that says where its condition came
// from.
func DescribeJoinSource(proposed bool) string {
	if proposed {
		return "from the foreign key"
	}
	return "no foreign key; write the condition"
}

// The rows of the field card.
const (
	BuilderFieldAggregate = 0
	BuilderFieldAlias     = 1
	BuilderFieldSort      = 2
	BuilderFieldRows      = 3
)

// BuilderSorts are the directions a field steps through.
var BuilderSorts = []core.SortDirection{"", core.SortAscending, core.SortDescending}

// StepField steps one row of the field card of the active column through its values.
func (builder *Builder) StepField(field, step int) {
	column, found := builder.ActiveColumn()
	if !found {
		return
	}
	switch field {
	case BuilderFieldAggregate:
		column.Aggregate = statement.Aggregates[wrapIndex(
			indexOfAggregate(column.Aggregate)+step, len(statement.Aggregates))]
	case BuilderFieldSort:
		column.Sort = BuilderSorts[wrapIndex(
			indexOfSort(column.Sort)+step, len(BuilderSorts))]
	}
}

// indexOfAggregate returns the position of an aggregate in the list the card steps through.
func indexOfAggregate(held statement.Aggregate) int {
	for at, aggregate := range statement.Aggregates {
		if aggregate == held {
			return at
		}
	}
	return 0
}

// indexOfSort returns the position of a direction in the list the card steps through.
func indexOfSort(held core.SortDirection) int {
	for at, direction := range BuilderSorts {
		if direction == held {
			return at
		}
	}
	return 0
}

// DescribeAggregateName returns the aggregate as the card writes it.
func DescribeAggregateName(held statement.Aggregate) string {
	if held == statement.AggregateNone {
		return "none"
	}
	return string(held)
}

// DescribeSortName returns the direction as the card writes it.
func DescribeSortName(held core.SortDirection) string {
	if held == "" {
		return "none"
	}
	return string(held)
}

// DescribeTableReason returns what stands in place of the columns of a table.
func DescribeTableReason(table BuilderTable) string {
	switch {
	case table.Problem != "":
		return table.Problem
	case table.Reading:
		return "reading the columns…"
	case len(table.Columns) == 0:
		return "no column"
	}
	return ""
}

// DescribeColumnNote returns the aggregate and the sort drawn after a column name.
func DescribeColumnNote(column BuilderColumn) string {
	note := ""
	if column.Aggregate != statement.AggregateNone {
		note = string(column.Aggregate)
	}
	if column.Sort != "" {
		note = strings.TrimSpace(note + " " + string(column.Sort))
	}
	return note
}

// DescribeFieldTrail returns what a row of the fields section writes after the name: the
// sort, and `group by` for a column without an aggregate in a grouped select.
func DescribeFieldTrail(column BuilderColumn, grouped bool) string {
	trail := string(column.Sort)
	if column.Aggregate == statement.AggregateNone && grouped {
		trail = strings.TrimSpace("group by " + trail)
	}
	return trail
}
