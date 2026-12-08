package app

import (
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/build"
	"github.com/masumedb/masume/internal/query/editor"
	"github.com/masumedb/masume/internal/query/statement"
)

// EditTarget is the table and key columns for result edits.
type EditTarget struct {
	Table      db.TableRef
	KeyColumns []string
	// The reason the rows cannot be edited, if they cannot.
	Reason string
	// True if the result can be edited.
	Editable bool
	// The columns of the table after the read, so the cell editor can offer their values.
	Columns []db.ColumnDetail
	// The foreign keys of the table, so `g` can follow one.
	ForeignKeys []query.ForeignKey
}

// booleanTypes is the set of column types with boolean choices.
var booleanTypes = map[string]bool{"boolean": true, "bool": true, "tinyint(1)": true}

// FindColumnChoices returns catalog enum values or boolean choices for a column.
func (target EditTarget) FindColumnChoices(name string) []string {
	for _, column := range target.Columns {
		if !strings.EqualFold(column.Name, name) {
			continue
		}
		if len(column.Choices) > 0 {
			return column.Choices
		}
		if booleanTypes[strings.ToLower(strings.TrimSpace(column.DataType))] {
			return []string{"true", "false"}
		}
		return nil
	}
	return nil
}

// FindColumnProblem reports generated columns that cannot be edited.
func (target EditTarget) FindColumnProblem(name string) string {
	for _, column := range target.Columns {
		if strings.EqualFold(column.Name, name) && column.IsGenerated {
			return name + " is a generated column and cannot be edited"
		}
	}
	return ""
}

// FindState is the tab search term and replacement text.
type FindState struct {
	Term        string
	Replacement string
	// True where the term matches a whole word only.
	WholeWord bool
}

// Tab is the editor, result, view, and staged changes for one connection tab.
type Tab struct {
	ID   int
	Kind TabKind
	// The query tab number in its connection, from 1. An empty query tab is labelled with it.
	Number int
	// The SQL file a query tab is bound to, and the text of that file at the last read or
	// write.
	File     string
	FileText string
	// The table a table tab is bound to.
	Table db.TableRef
	// The object an object tab shows.
	Object db.SchemaObject
	// The cells a notebook tab holds. Only a notebook tab has one.
	Notebook *Notebook
	// The tables and the joins a builder tab holds. Only a builder tab has one.
	Builder *Builder
	// The two schemas a compare tab compares. Only a compare tab has one.
	Compare *SchemaCompare
	// True after the result of the tab was compared with the pinned result, which adds the
	// compare view.
	ComparesPinned bool
	// The rows the pane above the result takes in this tab. Zero uses the height of the
	// kind of the tab.
	PaneHeight int
	// True while the pane above the result is drawn.
	EditorShown bool

	Editor  *EditorBuffer
	Results *ResultStore
	// The completion suggestions of the statement. Each tab has its own.
	Completion CompletionList
	// The sort and the filter the grid applies to the read, stored outside the text.
	Sort   []core.SortState
	Filter []core.FilterStep
	// The primary key order of a table tab. The read uses it where Sort is empty.
	KeySort []core.SortState
	// The values of the `:name` placeholders of the statement.
	Parameters map[string]any

	View ResultView
	// The content the pane draws for a view that is not the grid.
	ViewData PaneContent
	// True while the plan view draws the text of the server and not the tree.
	RawPlan bool

	// The staged changes of the grid. They are data until the run.
	Pending core.PendingChanges
	// PendingResultID is the result associated with the staged changes.
	PendingResultID int
	// True while applying staged changes. Further staging is disabled.
	Applying bool
	// The undo stack of the staged changes, so a change can be undone.
	undone []core.PendingChanges
	redone []core.PendingChanges
	Target EditTarget
	// The columns that always draw at the left, whatever the window shows.
	Frozen map[int]bool
	// The result columns in the order the grid draws them. Empty is the order of the result.
	ColumnOrder []int
	// The result columns the grid does not draw.
	HiddenColumns map[int]bool
	// True while the values of a masked column are shown.
	Unmasked bool
	// The filter over the rows already read. It hides rows and reads none.
	Screen present.ScreenFilter
	// The column names of the result the column order and the hidden columns belong to.
	columnKey string
	// The rows of the result on show as the grid draws them.
	grid gridCache
	// The last compare of the result on show with the pinned result.
	rowDiff rowDiffCache
	// The expanded document nodes.
	Opened map[string]bool
	// What a search of the statement looks for, and what a replace writes in its place.
	Find FindState
	// Server diagnostics and the checked buffer text.
	Served ServedDiagnostics
}

// ServedDiagnostics is the answer of the server about one buffer.
type ServedDiagnostics struct {
	SQL   string
	Found []editor.Diagnostic
}

// Pane is the pane of a tab that has the keyboard focus.
type Pane string

// The three panes of a workspace.
const (
	PaneSidebar Pane = "sidebar"
	PaneEditor  Pane = "editor"
	PaneResult  Pane = "result"
)

// NewQueryTab returns a tab bound to the text in its editor.
func NewQueryTab(id int, sql string) *Tab {
	return newTab(id, TabQuery, sql)
}

// NewTableTab returns a tab bound to one table, so it can describe that table.
func NewTableTab(id int, table db.TableRef, preview string) *Tab {
	tab := newTab(id, TabTable, preview)
	tab.Table = table
	return tab
}

// NewBuilderTab returns a tab that builds one query from tables and joins. The keyboard
// opens in the diagram, because a builder tab draws no tree.
func NewBuilderTab(id int) *Tab {
	tab := newTab(id, TabBuilder, "")
	tab.Builder = NewBuilder()
	return tab
}

// NewObjectTab returns a tab that shows the definition of one schema object.
func NewObjectTab(id int, object db.SchemaObject) *Tab {
	tab := newTab(id, TabObject, "")
	tab.Object = object
	tab.View = ViewDDL
	return tab
}

func newTab(id int, kind TabKind, sql string) *Tab {
	return &Tab{
		ID: id, Kind: kind, Editor: NewEditorBuffer(sql, len(sql)),
		Results: NewResultStore(), View: DefaultView,
		Pending: core.NewPendingChanges(), Frozen: map[int]bool{},
		Screen: present.NoScreenFilter(), Parameters: map[string]any{},
		Opened:      map[string]bool{},
		ViewData:    PaneContent{Kind: DataIdle, Reason: "write a query and run it"},
		EditorShown: kind == TabQuery || kind == TabNotebook || kind == TabBuilder,
	}
}

// IsBlank is true for a query tab with an empty editor and no execution state.
func (tab *Tab) IsBlank() bool {
	return tab.Kind == TabQuery && tab.File == "" && strings.TrimSpace(tab.Editor.Text) == "" &&
		tab.Results.State().Kind == QueryIdle
}

// EditorVisible is true while the pane above the result is drawn. A query tab and a table
// tab draw the editor there, a notebook tab draws its cells, and a builder tab its diagram.
func (tab *Tab) EditorVisible() bool {
	return tab.EditorShown
}

// TogglesEditor is true for a tab that can show and hide its editor: a query tab and a table
// tab.
func (tab *Tab) TogglesEditor() bool {
	return tab.Kind == TabQuery || tab.Kind == TabTable
}

// ToggleEditor shows or hides the editor of a query tab or a table tab. It returns false for a
// tab of another kind, which keeps its pane.
func (tab *Tab) ToggleEditor() bool {
	if !tab.TogglesEditor() {
		return false
	}
	tab.EditorShown = !tab.EditorShown
	return true
}

// ShowEditor shows the editor of a query tab or a table tab.
func (tab *Tab) ShowEditor() {
	if tab.TogglesEditor() {
		tab.EditorShown = true
	}
}

// ShowsResult is true while the result pane is drawn: where the result is not hidden, and
// always where the editor is hidden.
func (tab *Tab) ShowsResult(resultVisible bool) bool {
	return resultVisible || !tab.EditorVisible()
}

// BuildsQuery is true for a builder tab that holds its state.
func (tab *Tab) BuildsQuery() bool {
	return tab.Kind == TabBuilder && tab.Builder != nil
}

// EditsText is true while the pane above the result takes typed characters.
func (tab *Tab) EditsText() bool {
	if tab.Kind == TabNotebook {
		return tab.Notebook != nil && tab.Notebook.Editing
	}
	return (tab.Kind == TabQuery || tab.Kind == TabTable) && tab.EditorShown
}

// EditsStatements is true while the text being written is statements of the engine. The
// prose of a notebook is checked against no schema and coloured as no SQL.
func (tab *Tab) EditsStatements() bool {
	if tab.Kind != TabNotebook {
		return true
	}
	if tab.Notebook == nil {
		return false
	}
	return tab.Notebook.GetFocusedCell().RunsStatements()
}

// ListsCells is true while the cell list of a notebook holds the keyboard.
func (tab *Tab) ListsCells() bool {
	return tab.Kind == TabNotebook && tab.Notebook != nil && !tab.Notebook.Editing
}

// ReadCellOutcome returns what the last run of one cell left behind.
func (tab *Tab) ReadCellOutcome(cell *NotebookCell) CellOutcome {
	if cell == nil {
		return CellOutcome{Kind: CellIdle}
	}
	if cell.FirstResult < 0 || cell.ResultCount == 0 {
		if cell.Stale {
			return CellOutcome{Kind: CellStale}
		}
		return CellOutcome{Kind: CellIdle}
	}
	outcome := CellOutcome{Kind: CellDone}
	for at := cell.FirstResult; at < cell.FirstResult+cell.ResultCount; at++ {
		held := tab.Results.ResultAt(at)
		if held == nil {
			return CellOutcome{Kind: CellIdle}
		}
		switch held.State.Kind {
		case QueryRunning:
			return CellOutcome{Kind: CellRunning}
		case QueryFailed:
			return CellOutcome{Kind: CellFailed, Message: held.State.Message}
		case QueryIdle:
			return CellOutcome{Kind: CellIdle}
		}
		outcome.Rows += len(held.State.Result.Rows)
	}
	return outcome
}

// Label returns the table name, object name, notebook name, file name, query name, or
// shortened editor text.
func (tab *Tab) Label() string {
	switch tab.Kind {
	case TabTable:
		return tab.Table.Name
	case TabObject:
		return tab.Object.Name
	case TabCompare:
		return present.TruncateText(tab.Compare.DescribeTitle(), tabLabelWidth+2)
	case TabNotebook:
		return present.TruncateText(tab.NotebookName(), tabLabelWidth+2)
	case TabBuilder:
		if tab.Builder == nil {
			return "builder"
		}
		return present.TruncateText(tab.Builder.DescribeTitle(), tabLabelWidth+2)
	}
	if tab.File != "" {
		return present.TruncateText(filepath.Base(tab.File), tabLabelWidth+2)
	}
	if named := statement.FindQueryName(tab.Editor.Text); named != "" {
		return present.TruncateText(named, tabLabelWidth+2)
	}
	written := strings.TrimSpace(core.CollapseWhitespace(tab.Editor.Text))
	if written == "" && tab.Number > 0 {
		return "query " + strconv.Itoa(tab.Number)
	}
	if written == "" {
		return "query"
	}
	return present.TruncateText(written, tabLabelWidth)
}

// NotebookName returns the name of the notebook of this tab.
// FindNameRefusal returns the notice of a tab that takes its name from what it shows, and
// nothing for a tab that takes a name.
func (tab *Tab) FindNameRefusal() string {
	switch tab.Kind {
	case TabTable:
		return "a table tab takes the name of its table"
	case TabObject:
		return "this tab takes the name of the " + string(tab.Object.Kind) + " it shows"
	case TabCompare:
		return "this tab takes the names of the schemas it compares"
	}
	return ""
}

// ReadName returns the name a name prompt starts from: the notebook title of a notebook tab,
// else the query name comment.
func (tab *Tab) ReadName() string {
	if tab.Kind == TabNotebook {
		return tab.NotebookName()
	}
	return statement.FindQueryName(tab.Editor.Text)
}

// ApplyName sets the title of a notebook tab, else writes the name as a comment on the first
// line of the query.
func (tab *Tab) ApplyName(name string) {
	if tab.Kind == TabNotebook && tab.Notebook != nil {
		tab.Notebook.Title = name
		tab.Notebook.Dirty = true
		return
	}
	tab.Editor.SetText(statement.ApplyQueryName(tab.Editor.Text, name))
}

func (tab *Tab) NotebookName() string {
	if tab.Notebook == nil {
		return "notebook"
	}
	if tab.Notebook.Title != "" {
		return tab.Notebook.Title
	}
	return "notebook"
}

// tabLabelWidth is the maximum width of the name of a tab.
const tabLabelWidth = 16

// Views returns available views, excluding unsupported plans and non-document tree views.
func (tab *Tab) Views(session db.SessionInfo) []ResultView {
	hasResultSet := true
	active := tab.Results.Active()
	if active != nil && active.State.Kind == QuerySucceeded {
		hasResultSet = len(active.State.Result.Columns) > 0
	}
	offered := ListOfferedViews(tab.Kind, hasResultSet)

	opensDocuments := tab.opensDocuments()
	kept := make([]ResultView, 0, len(offered)+1)
	for _, view := range offered {
		switch {
		case view == ViewPlan && !tab.canExplain(session):
			continue
		// The document view requires document values.
		case view == ViewTree && !opensDocuments:
			continue
		}
		kept = append(kept, view)
	}
	if tab.ComparesPinned && hasResultSet {
		kept = append(kept, ViewCompare)
	}
	return kept
}

// opensDocuments is true if the result holds a value the tree can open.
func (tab *Tab) opensDocuments() bool {
	active := tab.Results.Active()
	if active == nil || active.State.Kind != QuerySucceeded {
		return false
	}
	return present.HasDocumentColumn(active.State.Result.Columns, active.State.Result.Rows)
}

// ViewListView is the views a tab offers and the view it draws.
type ViewListView struct {
	Views []string `json:"views"`
	View  string   `json:"view"`
}

// BuildViewList returns the views the tab offers and the view it draws.
func (tab *Tab) BuildViewList(session db.SessionInfo) ViewListView {
	offered := tab.Views(session)
	view := ViewListView{Views: make([]string, 0, len(offered)), View: string(ResolveDrawnView(offered, tab.View))}
	for _, held := range offered {
		view.Views = append(view.Views, string(held))
	}
	return view
}

// ActiveView returns the selected view when available, or the first available view.
func (tab *Tab) ActiveView(session db.SessionInfo) ResultView {
	return ResolveDrawnView(tab.Views(session), tab.View)
}

// ResolveDrawnView selects an available view, defaulting to ViewData for an empty list.
func ResolveDrawnView(offered []ResultView, asked ResultView) ResultView {
	if slices.Contains(offered, asked) {
		return asked
	}
	if len(offered) > 0 {
		return offered[0]
	}
	return ViewData
}

// canExplain is true if the server has a plan for the read of this tab.
func (tab *Tab) canExplain(session db.SessionInfo) bool {
	if !session.Capabilities().PlansStatement {
		return false
	}
	if tab.Kind == TabTable {
		return true
	}
	if tab.Kind == TabObject || tab.Kind == TabCompare {
		return false
	}
	statement := tab.StatementToExplain(session)
	if strings.TrimSpace(statement) == "" {
		return false
	}
	if session.Capabilities().PlansEveryStatement {
		return true
	}
	return session.Language().CanExplain(statement)
}

// BindParameters binds named parameters through the connection composer.
func (tab *Tab) BindParameters(
	session db.SessionInfo, written string,
) (db.BoundText, error) {
	return session.Composer().BindParameters(written, tab.Parameters)
}

// ComposeWrittenRead binds the `:name` marks of the statement and composes the read with
// the rewrite. The read keeps the marks in Written.
func (tab *Tab) ComposeWrittenRead(
	session db.SessionInfo, written string, rewrite core.ReadRewrite,
) (db.ComposedRead, error) {
	bound, err := tab.BindParameters(session, written)
	if err != nil {
		return db.ComposedRead{}, err
	}
	composer := session.Composer()
	read := composer.ComposeStatementRead(bound, rewrite)
	read.Written = composer.ComposeStatementRead(db.BoundText{Text: written}, rewrite).Display
	return read, nil
}

// InlineParameters substitutes literals for display and plan requests, preserving the original text on failure.
func (tab *Tab) InlineParameters(session db.SessionInfo, written string) string {
	shown, err := statement.InlineQueryParameters(
		written, tab.Parameters, session.Dialect())
	if err != nil {
		return written
	}
	return shown
}

// StatementToExplain returns the statement the plan view sends to the server.
func (tab *Tab) StatementToExplain(session db.SessionInfo) string {
	// Plan requests use inline parameter values.
	if tab.Kind == TabTable {
		return tab.ComposeRelationRead(session).Display
	}
	// Apply the tab rewrite after parameter substitution.
	shown := tab.InlineParameters(session, tab.StatementToPlan(session))
	return strings.TrimSpace(
		tab.ComposeStatementRead(session, db.BoundText{Text: shown}).Display)
}

// ClearOtherResult clears the result of a single run of a statement other than planned. A run
// in progress and a result with staged changes are kept.
func (tab *Tab) ClearOtherResult(planned string) {
	if tab.Kind != TabQuery || len(tab.Results.Results()) != 1 || tab.Results.IsRunning() ||
		core.CountChanges(tab.Pending) > 0 {
		return
	}
	if strings.TrimSpace(tab.Results.Active().Source) == strings.TrimSpace(planned) {
		return
	}
	tab.Results.Clear()
	tab.Screen = present.NoScreenFilter()
}

// StatementToPlan returns the active batch statement or the statement under the caret.
func (tab *Tab) StatementToPlan(session db.SessionInfo) string {
	if len(tab.Results.Results()) < 2 {
		return tab.StatementUnderCaret(session)
	}
	active := tab.Results.Active()
	if active == nil || active.Source == "" {
		return tab.StatementUnderCaret(session)
	}
	return active.Source
}

// StatementUnderCaret returns the selection, or the statement at the caret.
func (tab *Tab) StatementUnderCaret(session db.SessionInfo) string {
	if tab.Editor.HasSelection() {
		return strings.TrimSpace(tab.Editor.Selection())
	}
	return tab.Editor.ReadStatementAtCaret(session.Language())
}

// Rewrite returns the grid sort and filter.
func (tab *Tab) Rewrite() core.ReadRewrite {
	return core.ReadRewrite{Sort: tab.Sort, Filter: tab.Filter}
}

// DropRewriteOfAnotherStatement throws away the grid sort and the grid filter where this
// batch is not the statement the rows on show came from.
func (tab *Tab) DropRewriteOfAnotherStatement(statements []string) {
	if !tab.HasRewrite() {
		return
	}
	written := make([]string, 0, len(statements))
	for _, held := range statements {
		if strings.TrimSpace(held) != "" {
			written = append(written, strings.TrimSpace(held))
		}
	}
	active := tab.Results.Active()
	if len(written) == 1 && active != nil && written[0] == strings.TrimSpace(active.Source) {
		return
	}
	tab.Sort, tab.Filter = nil, nil
}

// HasRewrite is true while the grid applies a sort or a filter to the read.
func (tab *Tab) HasRewrite() bool {
	return len(tab.Sort) > 0 || len(tab.Filter) > 0
}

// RewriteSummary returns the sort and the filter in the form of the banner.
func (tab *Tab) RewriteSummary(session db.SessionInfo) string {
	inlined := build.InlineFilter(tab.Filter, session.Dialect())
	text := ""
	if inlined != nil {
		text = inlined.Text
	}
	return statement.DescribeRewrite(tab.Sort, text)
}

// ComposeRelationRead returns the read of the table a table tab is bound to.
func (tab *Tab) ComposeRelationRead(session db.SessionInfo) db.ComposedRead {
	return session.Composer().ComposeRelationRead(tab.Table, core.ReadRewrite{
		Sort: tab.buildReadOrder(), Filter: tab.Filter,
	})
}

// buildReadOrder returns the grid sort followed by the primary key columns it does not hold.
func (tab *Tab) buildReadOrder() []core.SortState {
	if len(tab.Sort) == 0 {
		return tab.KeySort
	}
	order := slices.Clone(tab.Sort)
	for _, key := range tab.KeySort {
		if !slices.ContainsFunc(tab.Sort, func(held core.SortState) bool {
			return held.Column == key.Column
		}) {
			order = append(order, key)
		}
	}
	return order
}

// ResolveReadSort returns the order of the rows of a read: the grid sort, or the primary key
// order where the grid has none.
func (tab *Tab) ResolveReadSort() []core.SortState {
	if len(tab.Sort) > 0 {
		return tab.Sort
	}
	return tab.KeySort
}

// ComposeStatementRead composes a query with the tab rewrite.
func (tab *Tab) ComposeStatementRead(session db.SessionInfo, statement db.BoundText) db.ComposedRead {
	return session.Composer().ComposeStatementRead(statement, tab.Rewrite())
}

// EffectiveSQL returns the statement the run sends, for the editor to show.
func (tab *Tab) EffectiveSQL(session db.SessionInfo) string {
	if tab.Kind == TabTable {
		return tab.ComposeRelationRead(session).Display
	}
	return tab.ComposeStatementRead(session, db.BoundText{Text: tab.Editor.Text}).Display
}

// ReadActiveResultID returns the active result ID, or zero when absent.
func (tab *Tab) ReadActiveResultID() int {
	active := tab.Results.Active()
	if active == nil {
		return 0
	}
	return active.ID
}

// StageChange snapshots staged changes and applies a new change. Staging is refused during execution or for a different result.
func (tab *Tab) StageChange(change func(*core.PendingChanges)) bool {
	if tab.Applying {
		return false
	}
	active := tab.ReadActiveResultID()
	if core.CountChanges(tab.Pending) == 0 {
		tab.PendingResultID = active
	} else if tab.PendingResultID != active {
		return false
	}
	tab.undone = append(tab.undone, copyPending(tab.Pending))
	tab.redone = nil
	pending := copyPending(tab.Pending)
	change(&pending)
	tab.Pending = pending
	return true
}

// HoldsChangesOfAnotherResult is true for staged changes on a different result.
func (tab *Tab) HoldsChangesOfAnotherResult() bool {
	return core.CountChanges(tab.Pending) > 0 &&
		tab.PendingResultID != tab.ReadActiveResultID()
}

// CanUndoChange is true where a staged change can be undone.
func (tab *Tab) CanUndoChange() bool { return len(tab.undone) > 0 }

// CanRedoChange is true where an undone change can be restored.
func (tab *Tab) CanRedoChange() bool { return len(tab.redone) > 0 }

// UndoChange undoes the last staged change.
func (tab *Tab) UndoChange() bool {
	if len(tab.undone) == 0 {
		return false
	}
	tab.redone = append(tab.redone, copyPending(tab.Pending))
	tab.Pending = tab.undone[len(tab.undone)-1]
	tab.undone = tab.undone[:len(tab.undone)-1]
	return true
}

// RedoChange restores an undone change.
func (tab *Tab) RedoChange() bool {
	if len(tab.redone) == 0 {
		return false
	}
	tab.undone = append(tab.undone, copyPending(tab.Pending))
	tab.Pending = tab.redone[len(tab.redone)-1]
	tab.redone = tab.redone[:len(tab.redone)-1]
	return true
}

// DiscardChanges deletes the staged changes.
func (tab *Tab) DiscardChanges() {
	tab.undone = nil
	tab.redone = nil
	tab.Pending = core.NewPendingChanges()
	tab.PendingResultID = 0
}

func copyPending(pending core.PendingChanges) core.PendingChanges {
	copied := core.NewPendingChanges()
	maps.Copy(copied.Edits, pending.Edits)
	for row := range pending.DeletedRows {
		copied.DeletedRows[row] = true
	}
	// Copy each inserted row map for the undo snapshot.
	for _, row := range pending.Inserts {
		held := make(map[string]any, len(row))
		maps.Copy(held, row)
		copied.Inserts = append(copied.Inserts, held)
	}
	return copied
}

// ReadLastRunError returns the message of the server from the last run of this tab, where it
// failed.
func (tab *Tab) ReadLastRunError() string {
	state := tab.Results.State()
	if state.Kind == QueryFailed {
		return state.Message
	}
	return ""
}
