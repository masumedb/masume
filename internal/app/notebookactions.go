package app

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/query/statement"
)

// CellFollow is the step a front end takes after an action of the cell list.
type CellFollow string

// The steps after an action of the cell list.
const (
	CellFollowNone CellFollow = ""
	// CellFollowFocus shows the result of the cell the list moved to.
	CellFollowFocus      CellFollow = "focus"
	CellFollowEdit       CellFollow = "edit"
	CellFollowRun        CellFollow = "run"
	CellFollowAskKind    CellFollow = "ask-kind"
	CellFollowAskNewKind CellFollow = "ask-new-kind"
	CellFollowAskName    CellFollow = "ask-name"
	// CellFollowChart opens the form of the focused chart cell.
	CellFollowChart CellFollow = "chart"
)

// CellActionResult is what one action of the cell list did.
type CellActionResult struct {
	Message string
	Follow  CellFollow
	// The cells a run sends.
	Scope RunScope
	// The name a cell name prompt opens with.
	Name string
	// True where the result pane moved to a result of the focused cell.
	ShowsResult bool
}

// RunCellAction runs one action of the cell list of a notebook tab.
func (connection *Connection) RunCellAction(tab *Tab, action keymap.ActionID) CellActionResult {
	book := tab.Notebook
	if book == nil {
		return CellActionResult{}
	}
	focus := func(index int) CellActionResult {
		return CellActionResult{Follow: CellFollowFocus, ShowsResult: tab.FocusNotebookCell(index)}
	}
	switch action {
	case keymap.ActionCursorUp:
		return focus(book.Focused - 1)
	case keymap.ActionCursorDown:
		return focus(book.Focused + 1)
	case keymap.ActionCursorFirstRow:
		return focus(0)
	case keymap.ActionCursorLastRow:
		return focus(book.CountCells() - 1)

	case keymap.ActionEditCellSource:
		if book.GetFocusedCell().Kind == notebook.CellChart {
			return CellActionResult{Follow: CellFollowChart}
		}
		return CellActionResult{Follow: CellFollowEdit}

	case keymap.ActionRunCell:
		return CellActionResult{Follow: CellFollowRun, Scope: RunCell}
	case keymap.ActionRunFromCell:
		return CellActionResult{Follow: CellFollowRun, Scope: RunFromCell}
	case keymap.ActionRunMarkedCells:
		if len(book.ListMarkedCells()) == 0 {
			return CellActionResult{Message: "no marked cell; mark one first"}
		}
		return CellActionResult{Follow: CellFollowRun, Scope: RunMarkedCells}

	case keymap.ActionAddCellBelow, keymap.ActionAddCellAbove:
		tab.KeepFocusedCell()
		book.AddCell(action == keymap.ActionAddCellBelow)
		tab.SettleFocusedCell()
		return CellActionResult{Follow: CellFollowAskNewKind}

	case keymap.ActionSetCellKind:
		return CellActionResult{Follow: CellFollowAskKind}

	case keymap.ActionDeleteCell:
		tab.KeepFocusedCell()
		if book.DeleteCell() {
			tab.SettleFocusedCell()
			return CellActionResult{Message: "cell deleted; undo brings it back"}
		}
	case keymap.ActionUndoCellChange:
		tab.KeepFocusedCell()
		defer tab.SettleFocusedCell()
		if !book.UndoCellChange() {
			return CellActionResult{Message: "nothing to undo"}
		}
	case keymap.ActionRedoCellChange:
		tab.KeepFocusedCell()
		defer tab.SettleFocusedCell()
		if !book.RedoCellChange() {
			return CellActionResult{Message: "nothing to redo"}
		}

	case keymap.ActionMoveCellUp:
		book.MoveCell(-1)
	case keymap.ActionMoveCellDown:
		book.MoveCell(1)

	case keymap.ActionCopyCell:
		connection.NotebookClip = book.CopyCell()
		return CellActionResult{Message: "cell " + strconv.Itoa(book.Focused+1) + " copied"}
	case keymap.ActionCutCell:
		connection.NotebookClip = book.CopyCell()
		tab.KeepFocusedCell()
		if book.DeleteCell() {
			tab.SettleFocusedCell()
			return CellActionResult{Message: "cell cut"}
		}
	case keymap.ActionPasteCell:
		tab.KeepFocusedCell()
		if !book.PasteCell(connection.NotebookClip) {
			return CellActionResult{Message: "no copied cell"}
		}
		tab.SettleFocusedCell()

	case keymap.ActionToggleCellOutput:
		book.FoldCell()
	case keymap.ActionToggleEveryOutput:
		book.FoldEveryCell()
	case keymap.ActionMarkCell:
		book.MarkCell()

	case keymap.ActionNameCell:
		return CellActionResult{
			Follow: CellFollowAskName, Name: statement.FindQueryName(book.GetFocusedCell().Editor.Text),
		}
	}
	return CellActionResult{}
}

// FocusNotebookCell moves the list to one cell, and returns true where the result pane
// follows it to a result of that cell.
func (tab *Tab) FocusNotebookCell(index int) bool {
	book := tab.Notebook
	// The sort and the filter belong to the cell the reader set them on, so they are kept
	// with it and the next cell brings its own.
	tab.KeepFocusedCell()
	book.FocusCell(index)
	tab.SettleFocusedCell()
	cell := book.GetFocusedCell()
	tab.Completion.Close()
	if cell.FirstResult >= 0 {
		tab.Results.SelectResult(cell.FirstResult)
		return true
	}
	return false
}

// NameFocusedCell writes the name as a comment on the first line of the focused cell.
func (tab *Tab) NameFocusedCell(written string) {
	if tab.Notebook == nil {
		return
	}
	cell := tab.Notebook.GetFocusedCell()
	cell.Editor.SetText(statement.ApplyQueryName(cell.Editor.Text, written))
	tab.Notebook.Dirty = true
}

// The ids of the rows of the menu that sets the kind of a cell. A cell that was just added
// carries the second prefix, so the kind it takes opens it for writing.
const (
	CellKindPrefix    = "cell-kind:"
	NewCellKindPrefix = "new-cell-kind:"
)

// CellKinds are the kinds the menu offers, in the order it draws them.
var CellKinds = []notebook.CellKind{
	notebook.CellSQL, notebook.CellText, notebook.CellParam, notebook.CellChart,
}

// DescribeCellKind returns what one kind of cell holds.
func DescribeCellKind(kind notebook.CellKind) string {
	switch kind {
	case notebook.CellSQL:
		return "statements of the engine"
	case notebook.CellText:
		return "prose"
	case notebook.CellParam:
		return "values every cell binds"
	case notebook.CellChart:
		return "a bar or a line from another cell"
	}
	return ""
}

// BuildCellKindActions returns the rows of the menu of the kinds a cell can hold.
func BuildCellKindActions(current notebook.CellKind, isNew bool) []MenuAction {
	prefix := CellKindPrefix
	if isNew {
		prefix = NewCellKindPrefix
	}
	actions := []MenuAction{}
	for _, kind := range CellKinds {
		detail := DescribeCellKind(kind)
		if kind == current && !isNew {
			detail += " · current"
		}
		actions = append(actions, MenuAction{
			ID: prefix + string(kind), Label: string(kind), Detail: detail,
		})
	}
	return actions
}

// ReadCellKindChoice returns the kind a row of the kind menu sets, and true for a cell that
// was just added.
func ReadCellKindChoice(id string) (notebook.CellKind, bool, bool) {
	if written, isNew := strings.CutPrefix(id, NewCellKindPrefix); isNew {
		return notebook.CellKind(written), true, true
	}
	if written, found := strings.CutPrefix(id, CellKindPrefix); found {
		return notebook.CellKind(written), false, true
	}
	return "", false, false
}

// ChooseCellKind sets the kind a row of the kind menu chose. A chart cell takes the source
// nearest to it and follows to its form, and a cell that was just added follows to its text.
func (tab *Tab) ChooseCellKind(id string) CellActionResult {
	kind, isNew, found := ReadCellKindChoice(id)
	if tab.Notebook == nil || !found {
		return CellActionResult{}
	}
	tab.Notebook.SetCellKind(kind)
	switch {
	case kind == notebook.CellChart:
		tab.SeedChartAttrs()
		return CellActionResult{Follow: CellFollowChart}
	case isNew:
		return CellActionResult{Follow: CellFollowEdit}
	}
	return CellActionResult{Message: "cell " + strconv.Itoa(tab.Notebook.Focused+1) + " holds " + string(kind)}
}

// EditFocusedCell puts the caret in the focused cell. A chart cell holds no text, and
// follows to its form instead.
func (tab *Tab) EditFocusedCell() CellFollow {
	book := tab.Notebook
	if book == nil {
		return CellFollowNone
	}
	cell := book.GetFocusedCell()
	cell.Folded = false
	if cell.Kind == notebook.CellChart {
		return CellFollowChart
	}
	book.Editing = true
	tab.Editor = cell.Editor
	return CellFollowEdit
}

// The ids of the rows of the menu that sets the run policy.
const (
	PolicyTransactionPrefix = "notebook-transaction:"
	PolicyErrorPrefix       = "notebook-on-error:"
)

// BuildPolicyActions returns the rows of the menu that sets the transaction and the error
// policy.
func BuildPolicyActions(policy notebook.RunPolicy) []MenuAction {
	mark := func(held bool) string {
		if held {
			return " · current"
		}
		return ""
	}
	return []MenuAction{
		{
			ID:    PolicyTransactionPrefix + notebook.TransactionAutocommit,
			Label: "Autocommit", Detail: "each statement commits" +
				mark(!policy.RunsInOneTransaction()),
		},
		{
			ID:    PolicyTransactionPrefix + notebook.TransactionSingle,
			Label: "One transaction", Detail: "commit after the last cell" +
				mark(policy.RunsInOneTransaction()),
		},
		{
			ID: PolicyErrorPrefix + notebook.ErrorStop, Label: "Stop on error",
			Detail: "the first failure ends it" + mark(policy.StopsOnError()),
		},
		{
			ID: PolicyErrorPrefix + notebook.ErrorContinue, Label: "Continue on error",
			Detail: "the later cells still run" + mark(!policy.StopsOnError()),
		},
	}
}

// ApplyPolicyChoice sets the policy a row of the policy menu chose, and returns the message
// that reports it.
func (book *Notebook) ApplyPolicyChoice(id string) string {
	if written, held := strings.CutPrefix(id, PolicyTransactionPrefix); held {
		book.Run.Transaction = written
		book.Dirty = true
		return "run policy: " + DescribeTransactionPolicy(written)
	}
	if written, held := strings.CutPrefix(id, PolicyErrorPrefix); held {
		book.Run.OnError = written
		book.Dirty = true
		return "run policy: " + written + " on error"
	}
	return ""
}

// DescribeTransactionPolicy returns the transaction policy as a reader reads it.
func DescribeTransactionPolicy(held string) string {
	if held == notebook.TransactionSingle {
		return "one transaction"
	}
	return notebook.TransactionAutocommit
}

// DescribeRunPolicy returns the transaction and the error policy in one line.
func DescribeRunPolicy(policy notebook.RunPolicy) string {
	return DescribeTransactionPolicy(policy.Transaction) + " · " + policy.OnError + " on error"
}

// DescribeNotebookPlace returns what the foot of the border says about the focused cell.
func DescribeNotebookPlace(book *Notebook) string {
	if book.Editing {
		return "editing"
	}
	if marked := len(book.ListMarkedCells()); marked > 0 {
		return format.FormatCount(int64(marked)) + " marked"
	}
	return string(book.GetFocusedCell().Kind)
}

// DescribeNotebookTitle returns the title of the cell list, with the connection the cells
// run on.
func (connection *Connection) DescribeNotebookTitle(tab *Tab) string {
	book := tab.Notebook
	written := "notebook · " + tab.NotebookName() + " · " + connection.Profile().Name
	written = format.SafeText(written)
	if book.Origin != "" && book.Path != "" {
		written += " · " + string(book.Origin)
	}
	if book.Path == "" {
		written += " · unsaved"
	}
	return written
}

// DescribeOutcomeMark returns the glyph of one state of a cell.
func DescribeOutcomeMark(kind CellOutcomeKind) string {
	switch kind {
	case CellDone:
		return "✓"
	case CellFailed:
		return "✗"
	case CellRunning:
		return "•"
	case CellStale:
		return "~"
	}
	return " "
}

// The tones of the text of a view: the report of a cell header and the lines of a compare.
const (
	ToneMuted   = "muted"
	ToneError   = "error"
	ToneAccent  = "accent"
	ToneWarning = "warning"
	ToneSuccess = "success"
	ToneText    = "text"
)

// CellReport is the report at the right of a cell header, and its tone.
type CellReport struct {
	Text string
	Tone string
}

// DescribeCellReport returns the report at the right of a cell header.
func DescribeCellReport(cell *NotebookCell, outcome CellOutcome) CellReport {
	report := CellReport{Tone: ToneMuted}
	switch {
	case outcome.Kind == CellFailed:
		report = CellReport{Text: "failed", Tone: ToneError}
	case outcome.Kind == CellRunning:
		report = CellReport{Text: "running", Tone: ToneAccent}
	case outcome.Kind == CellStale:
		report = CellReport{Text: "stale · run again", Tone: ToneWarning}
	case outcome.Kind == CellDone:
		report = CellReport{
			Text: format.FormatCountOf(int64(outcome.Rows), "row", "rows"), Tone: ToneSuccess,
		}
	case cell.Kind == notebook.CellText:
		report.Text = "prose"
	case cell.Kind == notebook.CellParam:
		report.Text = "values"
	case cell.Kind == notebook.CellChart:
		report.Text = "from " + DescribeChartSource(cell)
	case cell.AsksConfirmation():
		report = CellReport{Text: "write · asks first", Tone: ToneWarning}
	default:
		report.Text = "not run"
	}
	if outcome.Kind == CellDone && cell.AsksConfirmation() {
		report = CellReport{Text: "write · " + report.Text, Tone: ToneWarning}
	}
	return report
}

// DescribeChartSource returns the cell a chart draws from.
func DescribeChartSource(cell *NotebookCell) string {
	if source, held := cell.FindAttr("source"); held {
		return format.SafeText(source)
	}
	return "no source cell"
}

// NotebookEntry is one row of the notebooks card.
type NotebookEntry struct {
	Name   string `json:"name"`
	Title  string `json:"title"`
	Path   string `json:"path"`
	Origin string `json:"origin"`
	Detail string `json:"detail"`
}

// BuildNotebookEntries returns the rows of the notebooks card, with their details at now.
func BuildNotebookEntries(entries []notebook.Entry, now time.Time) []NotebookEntry {
	rows := make([]NotebookEntry, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, NotebookEntry{
			Name: entry.Name, Title: entry.Title, Path: entry.Path, Origin: string(entry.Origin),
			Detail: DescribeNotebookEntry(entry, now),
		})
	}
	return rows
}

// FilterNotebookEntries returns the rows whose name, title or place contain the term, in any
// case.
func FilterNotebookEntries(entries []NotebookEntry, term string) []NotebookEntry {
	term = strings.ToLower(term)
	if term == "" {
		return entries
	}
	kept := make([]NotebookEntry, 0, len(entries))
	for _, entry := range entries {
		if strings.Contains(strings.ToLower(entry.Name+" "+entry.Title+" "+entry.Origin), term) {
			kept = append(kept, entry)
		}
	}
	return kept
}

// DescribeNotebookEntry returns what one row of the notebooks card says about a notebook:
// what it holds, when it changed, and the directory it is kept in.
func DescribeNotebookEntry(entry notebook.Entry, now time.Time) string {
	parts := []string{
		format.FormatCountOf(int64(entry.Cells), "cell", "cells"),
	}
	if !entry.ChangedAt.IsZero() {
		parts = append(parts, format.FormatWhen(entry.ChangedAt, now))
	}
	if entry.Writes > 0 {
		parts = append(parts, format.FormatCountOf(int64(entry.Writes), "write", "writes"))
	}
	if entry.Title != "" && entry.Title != entry.Name {
		parts = append(parts, entry.Title)
	}
	// The place of a project or a personal notebook is the label of its row, so only a
	// notebook of an extra directory says which directory it is.
	if entry.Origin == notebook.OriginExtra {
		parts = append(parts, core.ShortenHomePath(filepath.Dir(entry.Path)))
	}
	return strings.Join(parts, " · ")
}

// DescribeWriteCells returns the message of an opened notebook that holds write cells, and
// nothing for one that holds none.
func DescribeWriteCells(book notebook.Notebook) string {
	if book.CountWriteCells() == 0 {
		return ""
	}
	return format.FormatCountOf(int64(book.CountWriteCells()), "write cell", "write cells") +
		"; nothing ran yet"
}

// FollowNotebookRename points every tab that holds the renamed file at its new name.
func (connection *Connection) FollowNotebookRename(from, to string) {
	for _, tab := range connection.Tabs {
		if tab.Kind != TabNotebook || tab.Notebook == nil {
			continue
		}
		if tab.Notebook.Path == from {
			tab.Notebook.Path = to
		}
	}
}
