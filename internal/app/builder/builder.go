// Package builder runs the query builder tabs: the tables, the joins, the picked columns and
// the filters of one flat select, and the SQL the builder writes.
package builder

import (
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/task"
)

// Service runs the query builder tabs.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the builder service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// ColumnView is one column of a table of the builder.
type ColumnView struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Picked bool   `json:"picked"`
	Note   string `json:"note"`
}

// TableView is one table of the builder, as a box of the diagram.
type TableView struct {
	Title   string       `json:"title"`
	Alias   string       `json:"alias"`
	Reason  string       `json:"reason"`
	Columns []ColumnView `json:"columns"`
}

// LinkView is one pair of columns a join links.
type LinkView struct {
	From       int    `json:"from"`
	FromColumn string `json:"fromColumn"`
	To         int    `json:"to"`
	ToColumn   string `json:"toColumn"`
}

// JoinView is one join of the builder.
type JoinView struct {
	Table     int    `json:"table"`
	Kind      string `json:"kind"`
	Condition string `json:"condition"`
}

// FieldView is one picked column of the select list.
type FieldView struct {
	Table     int    `json:"table"`
	Column    int    `json:"column"`
	Name      string `json:"name"`
	Aggregate string `json:"aggregate"`
	As        string `json:"as"`
	Trail     string `json:"trail"`
}

// BuilderView is the pane of a query builder tab: the tables, the joins, the picked columns,
// the filters, the cursor and the SQL the builder writes.
type BuilderView struct {
	Tables  []TableView `json:"tables"`
	Links   []LinkView  `json:"links"`
	Joins   []JoinView  `json:"joins"`
	Fields  []FieldView `json:"fields"`
	Filters []string    `json:"filters"`
	Section string      `json:"section"`
	Table   int         `json:"table"`
	Column  int         `json:"column"`
	Row     int         `json:"row"`
	Note    string      `json:"note"`
	SQL     string      `json:"sql"`
}

// TableChoiceView is one table of the catalog the builder can add.
type TableChoiceView struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// JoinCardView is the card of the join of one table.
type JoinCardView struct {
	Table     int      `json:"table"`
	Title     string   `json:"title"`
	Note      string   `json:"note"`
	Kind      string   `json:"kind"`
	Kinds     []string `json:"kinds"`
	Condition string   `json:"condition"`
}

// ChoiceView is one value of a row of the field card.
type ChoiceView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// FieldCardView is the card of one picked column: the aggregate, the name of the result
// column and the sort, with the values each one takes.
type FieldCardView struct {
	Title      string       `json:"title"`
	Aggregate  string       `json:"aggregate"`
	As         string       `json:"as"`
	Sort       string       `json:"sort"`
	Aggregates []ChoiceView `json:"aggregates"`
	Sorts      []ChoiceView `json:"sorts"`
}

// ActionView is the pane after an action of the builder, and the card the front end opens
// next: Follow is the kind of card, Row and Filter the row and the text of a filter prompt,
// SQL the statement of a query tab, Join the join card and Field the field card.
type ActionView struct {
	app.Outcome
	Builder BuilderView    `json:"builder"`
	Follow  string         `json:"follow"`
	Row     int            `json:"row"`
	Filter  string         `json:"filter"`
	SQL     string         `json:"sql"`
	Join    *JoinCardView  `json:"join"`
	Field   *FieldCardView `json:"field"`
}

// OpenedView is the outcome of the open of a builder tab, the tab, and the card it opens.
type OpenedView struct {
	ActionView
	Tab int `json:"tab"`
}

// lockTab returns a builder tab and its connection with the lock of the connection held,
// which the caller releases.
func (service *Service) lockTab(connectionID, tabID int) (*app.Connection, *app.Tab, bool) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return nil, nil, false
	}
	connection.Lock()
	at := connection.IndexOfTab(tabID)
	if at < 0 || connection.Tabs[at].Builder == nil {
		connection.Unlock()
		return nil, nil, false
	}
	return connection, connection.Tabs[at], true
}

func buildEmptyView() BuilderView {
	return BuilderView{
		Tables: []TableView{}, Links: []LinkView{}, Joins: []JoinView{}, Fields: []FieldView{},
		Filters: []string{},
	}
}

// buildBuilderView returns the pane of a builder tab. The caller holds the lock of the
// connection.
func buildBuilderView(connection *app.Connection, tab *app.Tab) BuilderView {
	view := buildEmptyView()
	builder := tab.Builder
	view.Section, view.Table, view.Column, view.Row = string(builder.Section), builder.Table, builder.Column, builder.Row
	view.Filters = append(view.Filters, builder.Filters...)
	grouped := builder.BuildPlan(nil).GroupsRows()
	for at, table := range builder.Tables {
		box := TableView{
			Title: table.Ref.Schema + "." + table.Ref.Name, Alias: table.Alias,
			Reason: app.DescribeTableReason(table), Columns: []ColumnView{},
		}
		for index, column := range table.Columns {
			box.Columns = append(box.Columns, ColumnView{
				Name: column.Name, Type: column.DataType, Picked: column.Picked, Note: app.DescribeColumnNote(column),
			})
			if column.Picked {
				view.Fields = append(view.Fields, FieldView{
					Table: at, Column: index, Name: table.Alias + "." + column.Name, Aggregate: string(column.Aggregate),
					As: column.As, Trail: app.DescribeFieldTrail(column, grouped),
				})
			}
		}
		view.Tables = append(view.Tables, box)
	}
	for _, join := range builder.Joins {
		view.Joins = append(view.Joins, JoinView{
			Table: join.Table, Kind: builder.DescribeJoinKind(join), Condition: builder.DescribeJoin(join),
		})
		for at := 0; at < min(len(join.Columns), len(join.BaseColumns)); at++ {
			view.Links = append(view.Links, LinkView{
				From: join.Table, FromColumn: join.Columns[at], To: join.Base, ToColumn: join.BaseColumns[at],
			})
		}
	}
	if !builder.IsEmpty() {
		view.Note = format.FormatCountOf(int64(len(builder.Tables)), "table", "tables") + " · " +
			format.FormatCountOf(int64(builder.CountPicked()), "column", "columns")
	}
	view.SQL = builder.BuildSQL(connection.Session.Dialect())
	return view
}

// BuildJoinCard returns the card of the join of a table, or nil for a table no join adds.
// The caller holds the lock of the connection.
func BuildJoinCard(builder *app.Builder, table int) *JoinCardView {
	join, found := builder.FindJoin(table)
	if !found {
		return nil
	}
	kinds := make([]string, 0, len(statement.JoinKinds))
	for _, kind := range statement.JoinKinds {
		kinds = append(kinds, string(kind))
	}
	return &JoinCardView{
		Table: table, Title: "join " + builder.Tables[table].Ref.Name,
		Note: app.DescribeJoinSource(len(join.Columns) > 0), Kind: string(join.Kind), Kinds: kinds,
		Condition: builder.DescribeJoin(*join),
	}
}

// buildFieldCard returns the card of the column under the cursor, or nil where the cursor
// stands on no column. The caller holds the lock of the connection.
func buildFieldCard(builder *app.Builder) *FieldCardView {
	table, found := builder.ActiveTable()
	column, held := builder.ActiveColumn()
	if !found || !held {
		return nil
	}
	card := &FieldCardView{
		Title: table.Alias + "." + column.Name, Aggregate: string(column.Aggregate), As: column.As,
		Sort: string(column.Sort), Aggregates: []ChoiceView{}, Sorts: []ChoiceView{},
	}
	for _, aggregate := range statement.Aggregates {
		card.Aggregates = append(card.Aggregates, ChoiceView{ID: string(aggregate), Label: app.DescribeAggregateName(aggregate)})
	}
	for _, direction := range app.BuilderSorts {
		card.Sorts = append(card.Sorts, ChoiceView{ID: string(direction), Label: app.DescribeSortName(direction)})
	}
	return card
}

// buildActionView returns the view of what an action of the builder did. The caller holds
// the lock of the connection.
func buildActionView(connection *app.Connection, tab *app.Tab, done app.BuilderActionResult) ActionView {
	view := ActionView{
		Outcome: app.Outcome{Notice: done.Notice, Problem: done.Problem}, Builder: buildBuilderView(connection, tab),
		Follow: string(done.Follow), Row: done.Row, Filter: done.Filter, SQL: done.SQL,
	}
	if done.Follow == app.BuilderFollowField {
		view.Field = buildFieldCard(tab.Builder)
	}
	return view
}

// OpenBuilder opens an empty query builder tab, and follows to the picker of its first table.
func (service *Service) OpenBuilder(connectionID int) OpenedView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return OpenedView{}
	}
	connection.Lock()
	tab := connection.OpenBuilder()
	done := connection.RunBuilderAction(tab, keymap.ActionAddBuilderTable)
	opened := OpenedView{ActionView: buildActionView(connection, tab, done), Tab: tab.ID}
	connection.Unlock()
	opened.Done = true
	service.workspace.PublishTabChanged(connectionID, opened.Tab)
	return opened
}

// ReadBuilder reads the columns of every table of a builder tab that has not read them, as
// a restored builder needs, and returns the pane.
func (service *Service) ReadBuilder(connectionID, tabID int) BuilderView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return buildEmptyView()
	}
	reads := []int{}
	for at, table := range tab.Builder.Tables {
		if table.Reading {
			reads = append(reads, at)
		}
	}
	connection.Unlock()
	for _, at := range reads {
		service.ReadTable(connectionID, tabID, at, false)
	}
	connection, tab, found = service.lockTab(connectionID, tabID)
	if !found {
		return buildEmptyView()
	}
	defer connection.Unlock()
	return buildBuilderView(connection, tab)
}

// RunAction runs one action of the builder pane.
func (service *Service) RunAction(connectionID, tabID int, action string) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Builder: buildEmptyView()}
	}
	defer connection.Unlock()
	return buildActionView(connection, tab, connection.RunBuilderAction(tab, keymap.ActionID(action)))
}

// MoveCursor puts the cursor on a column of a table, or on a filter row where table is below
// zero.
func (service *Service) MoveCursor(connectionID, tabID, table, column int) BuilderView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return buildEmptyView()
	}
	defer connection.Unlock()
	builder := tab.Builder
	if table < 0 {
		builder.Section, builder.Row = app.BuilderFilters, column
		return buildBuilderView(connection, tab)
	}
	builder.Section = app.BuilderTables
	builder.MoveCursor(table, column)
	return buildBuilderView(connection, tab)
}

// ListTables returns the tables of the catalog that the builder can add.
func (service *Service) ListTables(connectionID int) []TableChoiceView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return []TableChoiceView{}
	}
	connection.Lock()
	defer connection.Unlock()
	return BuildTableChoices(connection)
}

// BuildTableChoices returns the tables of the catalog that the builder can add. The caller
// holds the lock of the connection.
func BuildTableChoices(connection *app.Connection) []TableChoiceView {
	views := make([]TableChoiceView, 0, len(connection.Catalog.Tables))
	for _, table := range connection.Catalog.Tables {
		views = append(views, TableChoiceView{
			Schema: table.Schema, Name: table.Name, Kind: string(table.Kind), Label: table.Schema + "." + table.Name,
			Detail: present.TableKindNames[table.Kind],
		})
	}
	return views
}

// AddTable puts a table of the catalog into the builder and reads its columns. Every table
// after the first is joined to one already there, and the view holds the card of that join.
func (service *Service) AddTable(connectionID, tabID int, schema, name string) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Builder: buildEmptyView()}
	}
	ref, known := connection.Catalog.FindTable(schema, name)
	if !known {
		ref = db.TableRef{Schema: schema, Name: name}
	}
	at, joins := tab.Builder.AddTable(ref)
	connection.Unlock()
	return service.ReadTable(connectionID, tabID, at, joins)
}

// ReadTable reads the columns of one table of the builder, and joins it to a table already
// there with joins. The view holds the card of that join.
func (service *Service) ReadTable(connectionID, tabID, table int, joins bool) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found || table >= len(tab.Builder.Tables) {
		if found {
			connection.Unlock()
		}
		return ActionView{Builder: buildEmptyView()}
	}
	ref, session := tab.Builder.Tables[table].Ref, connection.Session
	connection.Unlock()
	detail, problem := task.ReadBuilderTable(session, ref)
	connection, tab, found = service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Builder: buildEmptyView()}
	}
	defer connection.Unlock()
	if table >= len(tab.Builder.Tables) || tab.Builder.Tables[table].Ref != ref {
		return ActionView{Builder: buildBuilderView(connection, tab)}
	}
	_, joined := tab.Builder.KeepTableRead(table, detail, problem, joins)
	view := ActionView{Builder: buildBuilderView(connection, tab)}
	if joined {
		view.Join = BuildJoinCard(tab.Builder, table)
	}
	return view
}

// ReadJoin puts the cursor on a table and returns the card of its join.
func (service *Service) ReadJoin(connectionID, tabID, table int) *JoinCardView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return nil
	}
	defer connection.Unlock()
	tab.Builder.FocusTable(table)
	return BuildJoinCard(tab.Builder, table)
}

// SetJoin writes the kind and the condition of the join of a table.
func (service *Service) SetJoin(connectionID, tabID, table int, kind, condition string) BuilderView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return buildEmptyView()
	}
	defer connection.Unlock()
	builder := tab.Builder
	if join, held := builder.FindJoin(table); held && slices.Contains(statement.JoinKinds, statement.JoinKind(kind)) {
		join.Kind = statement.JoinKind(kind)
	}
	builder.WriteJoinCondition(table, condition)
	return buildBuilderView(connection, tab)
}

// SetField writes the aggregate, the name of the result column and the sort of the column
// under the cursor.
func (service *Service) SetField(connectionID, tabID int, aggregate, as, sort string) BuilderView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return buildEmptyView()
	}
	defer connection.Unlock()
	if column, held := tab.Builder.ActiveColumn(); held {
		if slices.Contains(statement.Aggregates, statement.Aggregate(aggregate)) {
			column.Aggregate = statement.Aggregate(aggregate)
		}
		if slices.Contains(app.BuilderSorts, core.SortDirection(sort)) {
			column.Sort = core.SortDirection(sort)
		}
		column.As = strings.TrimSpace(as)
	}
	return buildBuilderView(connection, tab)
}

// SetFilter writes a filter of the where clause. A row below zero adds a filter, and an empty
// text removes one.
func (service *Service) SetFilter(connectionID, tabID, row int, text string) BuilderView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return buildEmptyView()
	}
	defer connection.Unlock()
	tab.Builder.WriteFilter(row, text)
	return buildBuilderView(connection, tab)
}
