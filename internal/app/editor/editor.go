// Package editor runs the commands of an editor that a front end draws itself: the tokens,
// the completion, the line edits, the format, the search and the check of the statements.
// Every offset is a byte offset of the text.
package editor

import (
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/format"
	queryeditor "github.com/masumedb/masume/internal/query/editor"
	"github.com/masumedb/masume/internal/query/syntax"
)

// Service is the editor service of a workspace.
type Service struct {
	workspace       *app.Workspace
	explorerService *explorer.Service
	runService      *run.Service
}

// NewService returns the editor service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{
		workspace: workspace, explorerService: explorer.NewService(workspace), runService: run.NewService(workspace),
	}
}

// TokenView is one token of the lexer of a connection.
type TokenView struct {
	Kind string `json:"kind"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

// Tokenize returns the tokens of the text that the editor colours. Identifiers are left out.
func (service *Service) Tokenize(connectionID int, text string) []TokenView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	views := []TokenView{}
	if !found {
		return views
	}
	connection.Lock()
	language := connection.Session.Language()
	connection.Unlock()
	for _, token := range language.Tokenize(text) {
		start, end := max(0, min(token.Start, len(text))), max(0, min(token.End, len(text)))
		if token.Kind == syntax.TokenIdentifier || end <= start {
			continue
		}
		views = append(views, TokenView{Kind: string(token.Kind), From: start, To: end})
	}
	return views
}

// CompletionOption is one candidate of a completion.
type CompletionOption struct {
	Text   string `json:"text"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

// CompletionView is the candidates at the caret and the start of the typed prefix.
type CompletionView struct {
	From    int                `json:"from"`
	Options []CompletionOption `json:"options"`
}

// Complete returns the completion candidates at the caret, with the columns of the result on
// show of the tab as a source.
func (service *Service) Complete(connectionID, tabID int, text string, caret int) CompletionView {
	caret = max(0, min(caret, len(text)))
	prefix := queryeditor.ReadPrefix(text, caret)
	view := CompletionView{From: caret - len(prefix), Options: []CompletionOption{}}
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return view
	}
	zone := service.workspace.FindTimeZone()
	connection.Lock()
	defer connection.Unlock()
	columns := []queryeditor.CompletionColumn{}
	for _, column := range tab.ReadGridRows(zone).Columns {
		columns = append(columns, queryeditor.CompletionColumn{Name: column.Name, Detail: column.DescribeType()})
	}
	for _, completion := range connection.BuildCompletions(text, caret, columns) {
		view.Options = append(view.Options, CompletionOption{
			Text: completion.Text, Kind: string(completion.Kind), Detail: completion.Detail,
		})
	}
	return view
}

// EditView is a whole buffer and its caret.
type EditView struct {
	Text  string `json:"text"`
	Caret int    `json:"caret"`
}

// ApplyCompletion writes the chosen candidate into the text.
func (service *Service) ApplyCompletion(connectionID int, text string, caret int, option CompletionOption) EditView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return EditView{Text: text, Caret: caret}
	}
	connection.Lock()
	dialect := connection.Session.Dialect()
	connection.Unlock()
	written, at := queryeditor.ApplyCompletion(text, max(0, min(caret, len(text))), queryeditor.Completion{
		Text: option.Text, Kind: queryeditor.CompletionKind(option.Kind), Detail: option.Detail,
	}, dialect)
	return EditView{Text: written, Caret: at}
}

// LinesView is the text after a change to its lines, with the selection, or the notice of a
// change the language does not have.
type LinesView struct {
	Text    string `json:"text"`
	Anchor  int    `json:"anchor"`
	Caret   int    `json:"caret"`
	Changed bool   `json:"changed"`
	Notice  string `json:"notice"`
}

// EditLines comments, indents or outdents the lines of the selection: comment-lines,
// indent-lines or outdent-lines.
func (service *Service) EditLines(connectionID int, text string, anchor, caret int, action string) LinesView {
	buffer := app.NewEditorBuffer(text, max(0, min(caret, len(text))))
	buffer.Anchor = max(0, min(anchor, len(text)))
	changed := false
	switch action {
	case "comment-lines":
		mark := ""
		if connection, _, found := service.workspace.FindConnection(connectionID); found {
			connection.Lock()
			mark = connection.Session.Language().LineComment()
			connection.Unlock()
		}
		if mark == "" {
			return LinesView{Notice: format.NoLineComments}
		}
		changed = buffer.CommentLines(mark)
	case "indent-lines":
		changed = buffer.IndentLines(app.IndentWidth)
	case "outdent-lines":
		changed = buffer.OutdentLines(app.IndentWidth)
	}
	return LinesView{Text: buffer.Text, Anchor: buffer.Anchor, Caret: buffer.Caret, Changed: changed}
}

// FormatStatement writes the statement out again, one clause per line, with the formatter of
// the language of the connection.
func (service *Service) FormatStatement(connectionID int, text string) string {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return text
	}
	connection.Lock()
	language := connection.Session.Language()
	connection.Unlock()
	return language.FormatStatement(text)
}

// PrettifyJSON indents a JSON text, and returns another text as it is.
func (service *Service) PrettifyJSON(text string) string {
	if indented, isJSON := format.PrettifyJSON(text); isJSON {
		return indented
	}
	return text
}

// FindView is the text after a step of the search, the field the search asks to open, and
// the message of the step.
type FindView struct {
	Text    string `json:"text"`
	Anchor  int    `json:"anchor"`
	Caret   int    `json:"caret"`
	Changed bool   `json:"changed"`
	Moved   bool   `json:"moved"`
	Message string `json:"message"`
	// Ask is the field to open: "find", "replace", or empty. Title and Initial fill it.
	Ask       string `json:"ask"`
	Title     string `json:"title"`
	Initial   string `json:"initial"`
	WholeWord bool   `json:"wholeWord"`
	// Faulty is true where the message reports a search with no term or no match.
	Faulty bool `json:"faulty"`
}

// Find runs one action of the search of the editor with the find state of the tab: find-in-
// statement, replace-in-statement, answer-find, answer-replace, next-match, previous-match,
// replace-match or toggle-whole-word. Written is the text of the field an answer carries.
func (service *Service) Find(connectionID, tabID int, text string, anchor, caret int, action, written string) FindView {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return FindView{Text: text, Anchor: anchor, Caret: caret}
	}
	connection.Lock()
	defer connection.Unlock()
	anchor, caret = max(0, min(anchor, len(text))), max(0, min(caret, len(text)))
	buffer := tab.Editor
	buffer.SetTextWithCaret(text, caret)
	buffer.Anchor = anchor
	view := FindView{}
	askReplace := func() {
		view.Ask, view.Title, view.Initial = "replace", "replace "+tab.Find.Term+" with", tab.BuildFindText(true)
	}
	switch action {
	case "find-in-statement":
		view.Ask, view.Title, view.Initial = "find", "find", tab.BuildFindText(false)
	case "replace-in-statement":
		if written != "" {
			tab.Find.Term = written
		}
		if tab.Find.Term == "" {
			view.Message, view.Faulty = app.NoFindTerm, true
			break
		}
		askReplace()
	case "answer-find":
		tab.Find.Term = written
		if written != "" {
			view.Message, view.Faulty = describeStep(tab.StepFindMatch(1))
		}
	case "answer-replace":
		view.Message, view.Changed = tab.ReplaceEveryMatch(written)
		view.Faulty = !view.Changed
	case "next-match":
		view.Message, view.Faulty = describeStep(tab.StepFindMatch(1))
	case "previous-match":
		view.Message, view.Faulty = describeStep(tab.StepFindMatch(-1))
	case "replace-match":
		message, asks, edited, selected := tab.ReplaceFindMatch()
		if asks {
			askReplace()
		}
		view.Message, view.Changed, view.Faulty = message, edited, !asks && !selected
	case "toggle-whole-word":
		tab.Find.WholeWord = !tab.Find.WholeWord
	}
	view.WholeWord = tab.Find.WholeWord
	view.Text, view.Anchor, view.Caret = buffer.Text, buffer.Anchor, buffer.Caret
	view.Moved = buffer.Anchor != anchor || buffer.Caret != caret
	return view
}

// describeStep returns the message of a step of the search, and true where the step took no
// match.
func describeStep(message string, selected bool) (string, bool) {
	return message, !selected
}

// FaultView is one fault of the editor.
type FaultView struct {
	From       int    `json:"from"`
	To         int    `json:"to"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
}

// CheckView is the faults of the editor and the line that reports one.
type CheckView struct {
	Faults []FaultView `json:"faults"`
	Shown  string      `json:"shown"`
	Place  string      `json:"place"`
	Count  string      `json:"count"`
}

// CheckEditor checks the text of a tab with the local check and the server, and returns its
// faults.
func (service *Service) CheckEditor(connectionID, tabID int, text string, caret int) CheckView {
	view := CheckView{Faults: []FaultView{}}
	caret = max(0, min(caret, len(text)))
	faults := service.resolveFaults(connectionID, tabID, text, caret)
	for _, fault := range faults {
		view.Faults = append(view.Faults, FaultView{
			From: fault.Start, To: min(fault.End, len(text)), Message: fault.Message, Suggestion: fault.Suggestion,
		})
	}
	if shown, found := app.FindShownFault(faults, text, strings.Count(text[:caret], "\n")); found {
		view.Shown, view.Place = app.DescribeFault(text, shown), app.DescribeFaultPlace(faults, shown)
	}
	if len(faults) > 0 {
		view.Count = format.FormatCountOf(int64(len(faults)), "error", "errors")
	}
	return view
}

// StepProblemView is the caret after a step to the next fault, and the message of the step.
type StepProblemView struct {
	Caret   int    `json:"caret"`
	Message string `json:"message"`
	// Clean is true where the text has no fault.
	Clean bool `json:"clean"`
}

// StepProblem moves the caret to the fault after it.
func (service *Service) StepProblem(connectionID, tabID int, text string, caret int) StepProblemView {
	caret = max(0, min(caret, len(text)))
	faults := service.resolveFaults(connectionID, tabID, text, caret)
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return StepProblemView{Caret: caret}
	}
	connection.Lock()
	defer connection.Unlock()
	message := tab.StepProblem(faults)
	return StepProblemView{Caret: tab.Editor.Caret, Message: message, Clean: len(faults) == 0}
}

// resolveFaults returns the faults of the text of a tab, and asks the server where the local
// check found none.
func (service *Service) resolveFaults(connectionID, tabID int, text string, caret int) []queryeditor.Diagnostic {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return nil
	}
	connection.Lock()
	tab.Editor.SetTextWithCaret(text, caret)
	connection.Unlock()
	service.explorerService.ReadNamedTables(connectionID, text)
	connection.Lock()
	if tab.Editor.Text != text {
		connection.Unlock()
		return nil
	}
	connection.Unlock()
	service.runService.CheckStatements(connectionID, tabID, text)
	connection.Lock()
	defer connection.Unlock()
	if tab.Editor.Text != text {
		return nil
	}
	return tab.ChooseDiagnostics(connection.FindLocalDiagnostics(tab))
}

func (service *Service) findTab(connectionID, tabID int) (*app.Connection, *app.Tab, bool) {
	return service.workspace.FindTab(connectionID, tabID)
}
