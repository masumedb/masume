// Package objects runs the object menu of the tree and reads the views that describe one
// object: the columns, indexes, constraints and definition of a relation, and the definition
// of a schema object.
package objects

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/language"
	"github.com/masumedb/masume/internal/task"
)

// Service runs the object menu of the tree and reads the views that describe one object.
type Service struct {
	workspace *app.Workspace
	reads     *run.Service
}

// NewService returns the objects service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace, reads: run.NewService(workspace)}
}

// MenuView is the object menu of one tree row: its title, the schema of the row and its
// actions.
type MenuView struct {
	Title   string       `json:"title"`
	Schema  string       `json:"schema"`
	Actions []ActionView `json:"actions"`
}

// ActionView is one action of the object menu. Running is the line the action shows while it
// runs.
type ActionView struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Detail      string `json:"detail"`
	Icon        string `json:"icon"`
	Destructive bool   `json:"destructive"`
	Running     string `json:"running"`
}

// StatementView is the statement an action of the object menu writes into a new editor, and
// the notice of a statement that removes something.
type StatementView struct {
	Text   string `json:"text"`
	Notice string `json:"notice"`
}

// TableCopyView is the prompt for the name of the copy of a table.
type TableCopyView struct {
	Title string `json:"title"`
	Hint  string `json:"hint"`
	Name  string `json:"name"`
}

// DefinitionView is the definition of an object of the tree, or the reason it could not be
// read, and the notice of a copy.
type DefinitionView struct {
	Text    string `json:"text"`
	Notice  string `json:"notice"`
	Problem string `json:"problem"`
}

// OpenedView is the outcome of a command that opened a tab, and the tab it opened or zero.
type OpenedView struct {
	app.Outcome
	Tab int `json:"tab"`
}

// DetailView is what a view that describes one object draws: a table of text, or the text
// of a definition, or the reason it has nothing.
type DetailView struct {
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
	Text    string     `json:"text"`
	Reason  string     `json:"reason"`
	Problem string     `json:"problem"`
}

// findRow returns the connection and the node of a tree row, under the lock of the
// connection, which the caller releases.
func (service *Service) findRow(connectionID int, rowID string) (*app.Connection, present.TreeNode, bool) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return nil, present.TreeNode{}, false
	}
	connection.Lock()
	row, held := connection.FindTreeRow(rowID, time.Now())
	if !held {
		connection.Unlock()
		return nil, present.TreeNode{}, false
	}
	return connection, row.Node, true
}

// ReadObjectMenu returns the object menu of a tree row.
func (service *Service) ReadObjectMenu(connectionID int, rowID string) MenuView {
	view := MenuView{Actions: []ActionView{}}
	connection, node, found := service.findRow(connectionID, rowID)
	if !found {
		return view
	}
	defer connection.Unlock()
	view.Title, view.Schema = app.BuildObjectTitle(node), node.Schema
	for _, action := range app.BuildObjectActions(node, connection.Session.Capabilities()) {
		written := ActionView{
			ID: action.ID, Label: action.Label, Detail: action.Detail, Icon: string(action.Icon),
			Destructive: action.Destructive,
		}
		if action.ID == app.ObjectCountRows {
			written.Running = format.DescribeCounting(node.Table.Name)
		}
		view.Actions = append(view.Actions, written)
	}
	return view
}

// BuildObjectStatement returns the statement an action of the object menu writes into a new
// editor, or no text for an action that writes no statement.
func (service *Service) BuildObjectStatement(connectionID int, rowID, actionID string) StatementView {
	connection, node, found := service.findRow(connectionID, rowID)
	if !found {
		return StatementView{}
	}
	defer connection.Unlock()
	view := StatementView{Text: connection.BuildObjectStatement(actionID, node)}
	destructive := slices.ContainsFunc(app.BuildObjectActions(node, connection.Session.Capabilities()),
		func(action app.MenuAction) bool { return action.ID == actionID && action.Destructive })
	if view.Text != "" && destructive {
		view.Notice = format.StatementInEditor
	}
	return view
}

// ReadTableCopy returns the prompt for the name of the copy of the table of a tree row.
func (service *Service) ReadTableCopy(connectionID int, rowID string) TableCopyView {
	connection, node, found := service.findRow(connectionID, rowID)
	if !found {
		return TableCopyView{}
	}
	connection.Unlock()
	prompt := app.BuildTableCopyPrompt(node.Table)
	return TableCopyView{Title: prompt.Title, Hint: prompt.Hint, Name: prompt.Name}
}

// BuildTableCopy returns the statements that copy the table of a tree row under that name.
func (service *Service) BuildTableCopy(connectionID int, rowID, name string) string {
	connection, node, found := service.findRow(connectionID, rowID)
	if !found {
		return ""
	}
	defer connection.Unlock()
	return connection.BuildTableCopy(node.Table, name)
}

// ReadDefinition reads the definition of the table, the view or the schema object of a tree
// row.
func (service *Service) ReadDefinition(connectionID int, rowID string) DefinitionView {
	connection, node, found := service.findRow(connectionID, rowID)
	if !found {
		return DefinitionView{Problem: format.NoSuchRow}
	}
	session := connection.Session
	connection.Unlock()
	read := task.ReadDefinition(session, node)
	if read.Problem != "" {
		return DefinitionView{Problem: read.Problem}
	}
	return DefinitionView{Text: strings.Join(read.Lines, "\n")}
}

// CopyDefinition returns the definition of a tree row for the clipboard.
func (service *Service) CopyDefinition(connectionID int, rowID string) DefinitionView {
	read := service.ReadDefinition(connectionID, rowID)
	if read.Problem == "" {
		read.Notice = format.DefinitionCopied
	}
	return read
}

// CountRelation counts the rows of the table or the view of a tree row on the server.
func (service *Service) CountRelation(connectionID int, rowID string) app.Outcome {
	connection, node, found := service.findRow(connectionID, rowID)
	if !found {
		return app.Outcome{}
	}
	session := connection.Session
	connection.Unlock()
	counted := task.CountRelation(session, node.Table)
	if counted.Problem != "" {
		return app.Outcome{Problem: counted.Problem}
	}
	return app.Outcome{Notice: counted.Describe(), Done: true}
}

// OpenTable opens a relation of the catalog in its table tab and reads it. A newTab opens a
// tab of its own even where a tab shows the relation.
func (service *Service) OpenTable(connectionID int, schema, name string, newTab bool) OpenedView {
	return service.openTable(connectionID, schema, name, newTab, false)
}

// OpenTableWithEditor opens a relation of the catalog as OpenTable does, with the editor shown
// above the result.
func (service *Service) OpenTableWithEditor(connectionID int, schema, name string) OpenedView {
	return service.openTable(connectionID, schema, name, false, true)
}

// openTable opens a relation of the catalog in its table tab, shows the editor of the tab with
// withEditor, and reads the relation.
func (service *Service) openTable(connectionID int, schema, name string, newTab, withEditor bool) OpenedView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return OpenedView{}
	}
	connection.Lock()
	opened, notice := connection.OpenCatalogRelation(schema, name, newTab)
	if opened == nil {
		connection.Unlock()
		return OpenedView{Outcome: app.Outcome{Notice: notice}}
	}
	if withEditor {
		opened.ShowEditor()
	}
	openedID := opened.ID
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, openedID)
	return OpenedView{Outcome: service.reads.ReadTab(connectionID, openedID), Tab: openedID}
}

// OpenObject opens the tab that shows the definition of a schema object. ReadView reads the
// definition.
func (service *Service) OpenObject(connectionID int, object explorer.ObjectView) OpenedView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return OpenedView{}
	}
	connection.Lock()
	openedID := connection.OpenObject(object.BuildObject()).ID
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, openedID)
	return OpenedView{Outcome: app.Outcome{Done: true}, Tab: openedID}
}

// ReadView reads what a view that describes the object of a tab draws: the columns, the
// indexes, the constraints or the definition of the relation of a table tab, or the
// definition of the object of an object tab. The tab keeps the content while the tab is on
// that view.
func (service *Service) ReadView(connectionID, tabID int, view app.ResultView) DetailView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return DetailView{}
	}
	connection.Lock()
	at := connection.IndexOfTab(tabID)
	if at < 0 {
		connection.Unlock()
		return DetailView{}
	}
	tab := connection.Tabs[at]
	session, kind, table, object := connection.Session, tab.Kind, tab.Table, tab.Object
	if tab.View == view {
		tab.ViewData = app.PaneContent{Kind: app.DataLoading, StartedAt: time.Now()}
	}
	connection.Unlock()

	content := readContent(session, kind, table, object, view)

	connection.Lock()
	if connection.IndexOfTab(tabID) >= 0 && tab.View == view {
		tab.ViewData = content
	}
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, tabID)
	return BuildDetailView(content)
}

// readContent asks the server for what one view of a table tab or an object tab draws.
func readContent(
	session db.Session, kind app.TabKind, table db.TableRef, object db.SchemaObject, view app.ResultView,
) app.PaneContent {
	ctx, stop := context.WithTimeout(context.Background(), task.ReadTimeout)
	defer stop()
	fail := func(err error) app.PaneContent {
		return app.PaneContent{Kind: app.DataFailed, Message: db.DescribeError(err)}
	}
	if kind == app.TabObject && view == app.ViewDDL {
		lines, err := session.BuildObjectDDL(ctx, object)
		if err != nil {
			return fail(err)
		}
		return app.PaneContent{Kind: app.DataDDL, Lines: layoutDefinition(session.Language(), lines)}
	}
	if kind != app.TabTable {
		return app.PaneContent{Kind: app.DataIdle, Reason: format.TabShowsStatement}
	}
	switch view {
	case app.ViewColumns:
		detail, err := session.DescribeTable(ctx, table)
		if err != nil {
			return fail(err)
		}
		return app.PaneContent{Kind: app.DataColumns, Columns: detail.Columns, ForeignKeys: detail.ForeignKeys}
	case app.ViewIndexes:
		indexes, err := session.ListIndexes(ctx, table)
		if err != nil {
			return fail(err)
		}
		return app.PaneContent{Kind: app.DataIndexes, Indexes: indexes}
	case app.ViewConstraints:
		constraints, err := session.ListConstraints(ctx, table)
		if err != nil {
			return fail(err)
		}
		return app.PaneContent{Kind: app.DataConstraints, Constraints: constraints}
	case app.ViewDDL:
		lines, err := session.BuildTableDDL(ctx, table)
		if err != nil {
			return fail(err)
		}
		return app.PaneContent{Kind: app.DataDDL, Lines: layoutDefinition(session.Language(), lines)}
	}
	return app.PaneContent{Kind: app.DataIdle, Reason: format.NoDetailsForView}
}

// BuildDetailView returns the view of what a view that describes one object draws.
func BuildDetailView(content app.PaneContent) DetailView {
	view := DetailView{Rows: [][]string{}}
	switch content.Kind {
	case app.DataFailed:
		view.Problem = content.Message
	case app.DataIdle:
		view.Reason = content.Reason
	case app.DataColumns:
		view.Headers = format.ListColumnHeaders()
		for _, column := range content.Columns {
			nullable, key := format.ColumnNotNull, ""
			if column.Nullable {
				nullable = format.ColumnNull
			}
			if column.IsPrimaryKey {
				key = format.ColumnPrimaryKey
			}
			view.Rows = append(view.Rows, []string{column.Name, column.DataType, nullable, column.DefaultValue, key})
		}
	case app.DataIndexes:
		view.Headers = format.ListIndexHeaders()
		for _, index := range content.Indexes {
			kind := format.IndexPlain
			if index.IsPrimary {
				kind = format.IndexPrimary
			} else if index.IsUnique {
				kind = format.IndexUnique
			}
			view.Rows = append(view.Rows, []string{index.Name, kind, index.Definition})
		}
	case app.DataConstraints:
		view.Headers = format.ListConstraintHeaders()
		for _, constraint := range content.Constraints {
			view.Rows = append(view.Rows, []string{constraint.Name, string(constraint.Kind), constraint.Definition})
		}
	case app.DataDDL:
		view.Text = strings.Join(content.Lines, "\n")
	}
	return view
}

// definitionLineLimit is the longest one-line statement a definition keeps as it is.
const definitionLineLimit = 80

// layoutDefinition lays out every statement of a definition that the server returned on one
// line longer than definitionLineLimit. A statement over several lines keeps its layout.
func layoutDefinition(held language.Language, lines []string) []string {
	text := strings.Join(lines, "\n")
	var written strings.Builder
	cursor := 0
	for _, one := range held.SplitStatementRanges(text) {
		written.WriteString(text[cursor:one.Start])
		piece := text[one.Start:one.End]
		if !strings.Contains(piece, "\n") && present.MeasureText(piece) > definitionLineLimit {
			piece = held.FormatDefinition(piece)
		}
		written.WriteString(piece)
		cursor = one.End
	}
	written.WriteString(text[cursor:])
	return strings.Split(written.String(), "\n")
}
