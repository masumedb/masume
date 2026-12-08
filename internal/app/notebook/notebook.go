// Package notebook runs the notebook tabs: the cells, the notebook files, the chart form, the
// reports and the exports.
package notebook

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/results"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	notebookfile "github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/task"
)

// DeleteTopic is the topic of the question before a notebook file is deleted.
const DeleteTopic = "deleteNotebook"

// Service runs the notebook tabs.
type Service struct {
	workspace *app.Workspace
	results   *results.Service
}

// NewService returns the notebook service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace, results: results.NewService(workspace)}
}

// CellView is one cell of the cell list. Chart is the drawing of a chart cell, and nil for
// every other cell.
type CellView struct {
	ID      string     `json:"id"`
	Kind    string     `json:"kind"`
	Title   string     `json:"title"`
	Text    string     `json:"text"`
	Folded  bool       `json:"folded"`
	Marked  bool       `json:"marked"`
	Outcome string     `json:"outcome"`
	Mark    string     `json:"mark"`
	Report  string     `json:"report"`
	Tone    string     `json:"tone"`
	Message string     `json:"message"`
	Chart   *ChartView `json:"chart"`
}

// ChartView is the drawing of a chart cell: an SVG of the classes the stylesheet colours.
type ChartView struct {
	Describe string `json:"describe"`
	Problem  string `json:"problem"`
	Shape    string `json:"shape"`
	SVG      string `json:"svg"`
	More     string `json:"more"`
}

// NotebookView is the cell list of a notebook tab.
type NotebookView struct {
	Title   string     `json:"title"`
	Path    string     `json:"path"`
	Name    string     `json:"name"`
	Policy  string     `json:"policy"`
	Place   string     `json:"place"`
	Dirty   bool       `json:"dirty"`
	Editing bool       `json:"editing"`
	Focused int        `json:"focused"`
	Saved   bool       `json:"saved"`
	Cells   []CellView `json:"cells"`
}

// ActionView is what an action of the cell list did, and the cell list after it. Follow is
// the step the front end takes next, Scope the cells a run sends and Name the name a cell
// name prompt opens with. Result is the result of the cell the list moved to, where it has
// one.
type ActionView struct {
	app.Outcome
	Notebook NotebookView        `json:"notebook"`
	Follow   string              `json:"follow"`
	Scope    string              `json:"scope"`
	Name     string              `json:"name"`
	Result   *results.ResultView `json:"result"`
}

// OpenedView is the outcome of a command that opened a notebook tab, the tab or zero, and
// the cell list of the tab.
type OpenedView struct {
	app.Outcome
	Tab      int          `json:"tab"`
	Notebook NotebookView `json:"notebook"`
}

// MenuView is one row of the menu of the cell kinds or of the run policy.
type MenuView struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// SaveView is the outcome of a save, or the prompt for the name of a notebook that was never
// saved: AskName is true, and Name and Hint fill the prompt.
type SaveView struct {
	app.Outcome
	Notebook NotebookView `json:"notebook"`
	AskName  bool         `json:"askName"`
	Name     string       `json:"name"`
	Hint     string       `json:"hint"`
}

// ChartFieldView is one row of the form of a chart cell.
type ChartFieldView struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Value   string   `json:"value"`
	Choices []string `json:"choices"`
}

// ChartFormView is the form of a chart cell, and the problem that stops its apply.
type ChartFormView struct {
	Fields  []ChartFieldView `json:"fields"`
	Problem string           `json:"problem"`
}

// PathView is the file a report or an export is written to first, or the reason the tab
// writes none.
type PathView struct {
	Path    string `json:"path"`
	Problem string `json:"problem"`
}

// lockTab returns a notebook tab and its connection with the lock of the connection held,
// which the caller releases.
func (service *Service) lockTab(connectionID, tabID int) (*app.Connection, *app.Tab, bool) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return nil, nil, false
	}
	connection.Lock()
	at := connection.IndexOfTab(tabID)
	if at < 0 || connection.Tabs[at].Notebook == nil {
		connection.Unlock()
		return nil, nil, false
	}
	return connection, connection.Tabs[at], true
}

// buildNotebookView returns the cell list of a tab. The caller holds the lock of the
// connection.
func buildNotebookView(connection *app.Connection, tab *app.Tab) NotebookView {
	book := tab.Notebook
	view := NotebookView{
		Title: connection.DescribeNotebookTitle(tab), Path: book.Path, Name: tab.NotebookName(),
		Policy: app.DescribeRunPolicy(book.Run), Place: app.DescribeNotebookPlace(book),
		Dirty: book.Dirty, Editing: book.Editing, Focused: book.Focused, Saved: book.Path != "",
		Cells: make([]CellView, 0, len(book.Cells)),
	}
	for _, cell := range book.Cells {
		outcome := tab.ReadCellOutcome(cell)
		report := app.DescribeCellReport(cell, outcome)
		held := CellView{
			ID: cell.ID, Kind: string(cell.Kind), Title: cell.BuildTitle(), Text: cell.Editor.Text,
			Folded: cell.Folded, Marked: cell.Marked, Outcome: string(outcome.Kind),
			Mark: app.DescribeOutcomeMark(outcome.Kind), Report: report.Text, Tone: report.Tone,
			Message: outcome.Message,
		}
		if cell.Kind == notebookfile.CellChart {
			spec := notebookfile.ReadChart(notebookfile.Cell{Attrs: cell.Attrs})
			drawing := tab.DrawCellChart(spec)
			held.Chart = &ChartView{
				Describe: notebookfile.DescribeChart(spec), Shape: string(spec.Shape),
				Problem: drawing.Problem, SVG: drawing.SVG, More: drawing.More,
			}
		}
		view.Cells = append(view.Cells, held)
	}
	return view
}

// buildActionView returns the view of what an action of the cell list did, with the result
// of the focused cell where the result pane moved to it. The caller holds the lock of the
// connection, and buildActionView releases it.
func (service *Service) buildActionView(
	connection *app.Connection, connectionID int, tab *app.Tab, done app.CellActionResult,
) ActionView {
	view := ActionView{
		Outcome: app.Outcome{Notice: done.Message}, Follow: string(done.Follow), Scope: string(done.Scope),
		Name: done.Name, Notebook: buildNotebookView(connection, tab),
	}
	tabID := tab.ID
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, tabID)
	if done.ShowsResult {
		shown := service.results.ReadResult(connectionID, tabID)
		view.Result = &shown
	}
	return view
}

// NewNotebook opens an empty notebook in a tab of its own.
func (service *Service) NewNotebook(connectionID int) OpenedView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return OpenedView{}
	}
	connection.Lock()
	tab := connection.OpenNotebookInNewTab(app.NewNotebook(), "", "")
	opened := OpenedView{
		Outcome: app.Outcome{Done: true, Notice: format.NewNotebookOpened}, Tab: tab.ID,
		Notebook: buildNotebookView(connection, tab),
	}
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, opened.Tab)
	return opened
}

// OpenNotebook reads the notebook of a file and opens it, in the tab that holds the file
// already or in a tab of its own, and in a tab of its own with newTab. It runs no cell. The
// notice is the count of the write cells, and the problem the first problem of the parse.
func (service *Service) OpenNotebook(connectionID int, path string, newTab bool) OpenedView {
	project := service.workspace.ReadConfig().Project.Path
	text, problem := task.ReadNotebookFile(path)
	if problem != "" {
		return OpenedView{Outcome: app.Outcome{Problem: problem}}
	}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return OpenedView{}
	}
	book := notebookfile.Parse(text)
	origin := notebookfile.ResolveOrigin(project, path)
	connection.Lock()
	open := connection.OpenNotebook
	if newTab {
		open = connection.OpenNotebookInNewTab
	}
	tab := open(book, path, origin)
	opened := OpenedView{
		Outcome: app.Outcome{Done: true, Notice: app.DescribeWriteCells(book)}, Tab: tab.ID,
		Notebook: buildNotebookView(connection, tab),
	}
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, opened.Tab)
	if len(book.Problems) > 0 {
		opened.Problem = book.Problems[0]
	}
	return opened
}

// OpenChatNotebook opens the conversation of the chat of a connection as a notebook that no
// file holds yet.
func (service *Service) OpenChatNotebook(connectionID int) OpenedView {
	messages, found := service.readChatMessages(connectionID)
	if !found {
		return OpenedView{}
	}
	book := app.BuildChatNotebook(messages)
	if len(book.Cells) == 0 {
		return OpenedView{Outcome: app.Outcome{Notice: app.NoChatToKeep}}
	}
	return service.openEditedNotebook(connectionID, book, app.ChatNotebookOpened)
}

// OpenReplyNotebook opens the last reply of the model in the chat of a connection as a
// notebook of a subject that no file holds yet. It runs no cell.
func (service *Service) OpenReplyNotebook(connectionID int, subject string) OpenedView {
	messages, found := service.readChatMessages(connectionID)
	if !found {
		return OpenedView{}
	}
	reply, found := app.FindLastReply(messages)
	if !found {
		return OpenedView{Outcome: app.Outcome{Notice: app.NoReplyToKeep}}
	}
	book := app.BuildReplyNotebook(reply, subject)
	if len(book.Cells) == 0 {
		return OpenedView{Outcome: app.Outcome{Notice: app.NoReplyCell}}
	}
	return service.openEditedNotebook(connectionID, book, app.ReplyNotebookOpened)
}

// readChatMessages returns the turns of the chat of a connection.
func (service *Service) readChatMessages(connectionID int) ([]app.ChatMessage, bool) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return nil, false
	}
	connection.Lock()
	defer connection.Unlock()
	return slices.Clone(connection.Chat.Messages), true
}

// openEditedNotebook opens a notebook that no file holds yet.
func (service *Service) openEditedNotebook(connectionID int, book notebookfile.Notebook, notice string) OpenedView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return OpenedView{}
	}
	connection.Lock()
	tab := connection.OpenNotebook(book, "", "")
	tab.Notebook.Dirty = true
	opened := OpenedView{
		Outcome: app.Outcome{Done: true, Notice: notice}, Tab: tab.ID, Notebook: buildNotebookView(connection, tab),
	}
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, opened.Tab)
	return opened
}

// ReadNotebook returns the cell list of a notebook tab.
func (service *Service) ReadNotebook(connectionID, tabID int) NotebookView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return NotebookView{Cells: []CellView{}}
	}
	defer connection.Unlock()
	return buildNotebookView(connection, tab)
}

// SyncCell keeps the text of the focused cell and the caret, a byte offset into the text.
func (service *Service) SyncCell(connectionID, tabID int, text string, caret int) NotebookView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return NotebookView{Cells: []CellView{}}
	}
	defer connection.Unlock()
	if tab.Editor.Text != text {
		tab.Notebook.Dirty = true
	}
	tab.Editor.SetTextWithCaret(text, caret)
	return buildNotebookView(connection, tab)
}

// RunCellAction runs one action of the cell list.
func (service *Service) RunCellAction(connectionID, tabID int, action string) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Notebook: NotebookView{Cells: []CellView{}}}
	}
	done := connection.RunCellAction(tab, keymap.ActionID(action))
	return service.buildActionView(connection, connectionID, tab, done)
}

// FocusCell moves the cell list to one cell, as a press on its row does.
func (service *Service) FocusCell(connectionID, tabID, index int) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Notebook: NotebookView{Cells: []CellView{}}}
	}
	tab.Notebook.Editing = false
	done := app.CellActionResult{Follow: app.CellFollowFocus, ShowsResult: tab.FocusNotebookCell(index)}
	return service.buildActionView(connection, connectionID, tab, done)
}

// MoveCellTo moves the focused cell to a position of the list, as a drag of its head does.
// The move is one step of the undo of the cell list.
func (service *Service) MoveCellTo(connectionID, tabID, to int) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Notebook: NotebookView{Cells: []CellView{}}}
	}
	done := app.CellActionResult{}
	if tab.Notebook.MoveCellTo(to, true) {
		done.Message = format.DescribeCellMoved(to + 1)
	}
	return service.buildActionView(connection, connectionID, tab, done)
}

// SetCellEditing puts the caret in the focused cell, or takes it back to the list. A chart
// cell holds no text, and follows to its form.
func (service *Service) SetCellEditing(connectionID, tabID int, editing bool) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Notebook: NotebookView{Cells: []CellView{}}}
	}
	done := app.CellActionResult{}
	if editing {
		done.Follow = tab.EditFocusedCell()
	} else {
		tab.Notebook.Editing = false
	}
	return service.buildActionView(connection, connectionID, tab, done)
}

// ListCellKinds returns the rows of the menu of the kinds the focused cell can hold, for a
// cell that was just added with isNew.
func (service *Service) ListCellKinds(connectionID, tabID int, isNew bool) []MenuView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return []MenuView{}
	}
	defer connection.Unlock()
	return buildMenuViews(app.BuildCellKindActions(tab.Notebook.GetFocusedCell().Kind, isNew))
}

// SetCellKind sets the kind a row of the kind menu chose.
func (service *Service) SetCellKind(connectionID, tabID int, id string) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Notebook: NotebookView{Cells: []CellView{}}}
	}
	return service.buildActionView(connection, connectionID, tab, tab.ChooseCellKind(id))
}

// NameCell writes the name as a comment on the first line of the focused cell.
func (service *Service) NameCell(connectionID, tabID int, name string) NotebookView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return NotebookView{Cells: []CellView{}}
	}
	defer connection.Unlock()
	tab.NameFocusedCell(name)
	return buildNotebookView(connection, tab)
}

// ListPolicy returns the rows of the menu of the run policy.
func (service *Service) ListPolicy(connectionID, tabID int) []MenuView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return []MenuView{}
	}
	defer connection.Unlock()
	return buildMenuViews(app.BuildPolicyActions(tab.Notebook.Run))
}

// SetPolicy sets the run policy a row of the policy menu chose.
func (service *Service) SetPolicy(connectionID, tabID int, id string) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Notebook: NotebookView{Cells: []CellView{}}}
	}
	done := app.CellActionResult{Message: tab.Notebook.ApplyPolicyChoice(id)}
	return service.buildActionView(connection, connectionID, tab, done)
}

func buildMenuViews(actions []app.MenuAction) []MenuView {
	views := make([]MenuView, 0, len(actions))
	for _, action := range actions {
		views = append(views, MenuView{ID: action.ID, Label: action.Label, Detail: action.Detail})
	}
	return views
}

// SaveNotebook writes the notebook of a tab to its file. A notebook that was never saved
// needs a name, a plain name or a path, and returns the prompt for it while name is empty.
func (service *Service) SaveNotebook(connectionID, tabID int, name string) SaveView {
	project := service.workspace.ReadConfig().Project.Path
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return SaveView{Outcome: app.Outcome{Problem: format.TabHoldsNoNotebook}}
	}
	book := tab.Notebook
	tab.KeepFocusedCell()
	path, name := book.Path, strings.TrimSpace(name)
	if path == "" && name == "" {
		defer connection.Unlock()
		return SaveView{
			AskName: true, Name: book.Title, Notebook: buildNotebookView(connection, tab),
			Hint: format.DescribeNotebookSaveHint(notebookfile.ResolveSaveDirectory(project)),
		}
	}
	if path == "" {
		path = notebookfile.ResolveWrittenPath(project, name)
		if book.Title == "" {
			book.Title = name
		}
	}
	document := book.BuildDocument()
	connection.Unlock()

	if problem := task.WriteNotebookFile(path, document); problem != "" {
		return SaveView{Outcome: app.Outcome{Problem: problem}}
	}
	connection, tab, found = service.lockTab(connectionID, tabID)
	if !found {
		return SaveView{Outcome: app.Outcome{Done: true, Notice: format.DescribeNotebookWritten(path)}}
	}
	book = tab.Notebook
	book.Path, book.Origin, book.Dirty = path, notebookfile.ResolveOrigin(project, path), false
	view := SaveView{
		Outcome:  app.Outcome{Done: true, Notice: format.DescribeNotebookWritten(path)},
		Notebook: buildNotebookView(connection, tab),
	}
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, tabID)
	return view
}

// ListNotebooks returns the notebooks of the project, of the user and of the notebook
// directories of the settings whose name, title or place contain the filter.
func (service *Service) ListNotebooks(filter string) []app.NotebookEntry {
	config := service.workspace.ReadConfig()
	entries := app.BuildNotebookEntries(task.ListNotebooks(config.Project.Path, config.Notebooks.Paths), time.Now())
	return app.FilterNotebookEntries(entries, filter)
}

// RenameNotebook renames a notebook file. Every tab that holds the file follows it.
func (service *Service) RenameNotebook(path, name string) app.Outcome {
	to := notebookfile.ResolvePath(filepath.Dir(path), name)
	if name == "" || to == path {
		return app.Outcome{}
	}
	written := notebookfile.ReadName(to)
	if problem := task.RenameNotebookFile(path, to, written); problem != "" {
		return app.Outcome{Problem: problem}
	}
	for _, connection := range service.workspace.ListConnections() {
		connection.Lock()
		connection.FollowNotebookRename(path, to)
		connection.Unlock()
	}
	return app.Outcome{Done: true, Notice: format.DescribeNotebookRenamed(written)}
}

// DeleteNotebook asks before it deletes a notebook file.
func (service *Service) DeleteNotebook(connectionID int, path string) app.Outcome {
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.ConfirmQuestion, Topic: DeleteTopic, Title: format.DeleteNotebookTitle,
		Body: format.DescribeNotebookDelete(path), Destructive: true,
		Choices: []app.QuestionChoice{{ID: app.AnswerYes, Label: format.DeleteNotebookYes}, {ID: app.AnswerNo}},
	}, func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		if problem := task.RemoveNotebookFile(path); problem != "" {
			return app.Outcome{Problem: problem}
		}
		return app.Outcome{Done: true, Notice: format.DescribeNotebookDeleted(notebookfile.ReadName(path))}
	})
}

// buildChartFormView returns the open chart form of a tab. The caller holds the lock of the
// connection.
func buildChartFormView(tab *app.Tab) ChartFormView {
	view := ChartFormView{Fields: []ChartFieldView{}}
	held := tab.Notebook.ChartForm
	if held == nil {
		return view
	}
	for _, field := range tab.BuildChartFields(*held) {
		choices := field.Choices
		if choices == nil {
			choices = []string{}
		}
		view.Fields = append(view.Fields, ChartFieldView{
			Key: field.Key, Label: field.Label, Value: field.Value, Choices: choices,
		})
	}
	view.Problem = tab.FindChartProblem(*held)
	return view
}

// OpenChartForm opens the form of the focused chart cell.
func (service *Service) OpenChartForm(connectionID, tabID int) ChartFormView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ChartFormView{Fields: []ChartFieldView{}, Problem: format.TabHoldsNoNotebook}
	}
	defer connection.Unlock()
	if !tab.OpenChartForm() {
		return ChartFormView{Fields: []ChartFieldView{}, Problem: format.FocusedCellNoChart}
	}
	return buildChartFormView(tab)
}

// CloseChartForm closes the open chart form of a notebook tab without an apply.
func (service *Service) CloseChartForm(connectionID, tabID int) {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return
	}
	defer connection.Unlock()
	tab.CloseChartForm()
}

// SetChartField sets a row of the open chart form to one of its choices.
func (service *Service) SetChartField(connectionID, tabID int, key, value string) ChartFormView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ChartFormView{Fields: []ChartFieldView{}}
	}
	defer connection.Unlock()
	if tab.Notebook.ChartForm != nil {
		app.ChooseChartValue(tab.Notebook.ChartForm, key, value)
	}
	return buildChartFormView(tab)
}

// ApplyChartForm writes the open chart form onto its cell. A problem keeps the form open.
func (service *Service) ApplyChartForm(connectionID, tabID int) ActionView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return ActionView{Notebook: NotebookView{Cells: []CellView{}}}
	}
	message, problem := tab.ApplyChartForm()
	view := service.buildActionView(connection, connectionID, tab, app.CellActionResult{Message: message})
	view.Problem = problem
	if problem != "" {
		view.Notice = ""
	} else {
		view.Done = true
	}
	return view
}

// ReadReportPath returns the file the report of a notebook tab is written to first.
func (service *Service) ReadReportPath(connectionID, tabID int) PathView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return PathView{Problem: format.TabHoldsNoNotebook}
	}
	defer connection.Unlock()
	return PathView{Path: tab.ResolveReportPath()}
}

// WriteReport writes the prose, the statements and the rows of every cell of a notebook tab
// to one Markdown file.
func (service *Service) WriteReport(connectionID, tabID int, path string) app.Outcome {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return app.Outcome{Problem: format.TabHoldsNoNotebook}
	}
	tab.KeepFocusedCell()
	blocks, rows := tab.BuildNotebookReport()
	title := tab.NotebookName()
	connection.Unlock()
	if rows == 0 {
		return app.Outcome{Notice: app.NoReportRows}
	}
	path = core.ExpandHomePath(path)
	if problem := task.WriteNotebookReport(path, title, blocks); problem != "" {
		return app.Outcome{Problem: problem}
	}
	return app.Outcome{Done: true, Notice: app.DescribeReportWritten(rows, path)}
}

// ReadExportPath returns the file a notebook tab is written to first as HTML, JSON or CSV.
func (service *Service) ReadExportPath(connectionID, tabID int, written string) PathView {
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return PathView{Problem: format.TabHoldsNoNotebook}
	}
	defer connection.Unlock()
	return PathView{Path: tab.ResolveExportPath(app.NotebookFormat(written))}
}

// WriteExport writes a notebook tab as HTML or JSON, or the rows of its focused cell as CSV.
// An empty format is the format the ending of the path names. An HTML file draws with the
// colours of a theme, by colour name.
func (service *Service) WriteExport(connectionID, tabID int, path, written string, colors map[string]string) app.Outcome {
	chosen := app.NotebookFormat(written)
	if written == "" {
		held, found := app.ReadNotebookFormat(path)
		if !found {
			return app.Outcome{Problem: app.NoExportFormat}
		}
		chosen = held
	}
	connection, tab, found := service.lockTab(connectionID, tabID)
	if !found {
		return app.Outcome{Problem: format.TabHoldsNoNotebook}
	}
	tab.KeepFocusedCell()
	text, rows, problem := tab.BuildNotebookExport(chosen, colors)
	connection.Unlock()
	if problem != "" {
		return app.Outcome{Problem: problem}
	}
	path = core.ExpandHomePath(path)
	if problem := task.WriteNotebookExport(path, text); problem != "" {
		return app.Outcome{Problem: problem}
	}
	return app.Outcome{Done: true, Notice: app.DescribeReportWritten(rows, path)}
}
