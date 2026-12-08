// Package run runs the statements of tabs and reads their results: runs and batches, the
// questions before a run, pages, counts, plans, cancels and transaction steps.
package run

import (
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/language"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/task"
	"github.com/masumedb/masume/internal/writeplan"
)

// ParametersTopic is the topic of the question about the values of the `:name` marks of a
// statement. Its one field holds the values as a JSON object, and the keys of that object
// are the names in the order the statement writes them.
const ParametersTopic = "parameters"

// ValuesField is the field ID of the values of a parameters question.
const ValuesField = "values"

// Service runs the statements of tabs and reads their results.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the run service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// Run runs the selection or the statement at the caret of a query tab, the statement of a
// builder, the focused cell of a notebook, or the relation of a table tab. It asks first
// about staged changes, then for the values of the `:name` marks, then about a write.
func (service *Service) Run(connectionID, tabID int) app.Outcome {
	return service.startEditorRun(connectionID, tabID, false)
}

// RunAll runs every statement of the editor of a tab, or every cell of a notebook. It asks the
// questions of Run.
func (service *Service) RunAll(connectionID, tabID int) app.Outcome {
	return service.startEditorRun(connectionID, tabID, true)
}

// RunNotebook runs the cells of one scope of a notebook tab. It asks the questions of Run.
func (service *Service) RunNotebook(connectionID, tabID int, scope string) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	running, staged := tab.Results.IsRunning(), core.CountChanges(tab.Pending)
	connection.Unlock()
	if running {
		return app.Outcome{Notice: format.RunningInTab}
	}
	return service.askDiscard(connectionID, staged, format.DiscardByRunAll, func() app.Outcome {
		return service.runNotebook(connectionID, connection, tab, app.RunScope(scope))
	})
}

// ReadTab reads the result of a tab again with its sort and filter: the relation of a table
// tab, the statement of the result on show of a query tab, the focused cell of a notebook. A
// query tab with no result runs every statement of its editor. A tab of another kind reads
// nothing. A run of a table tab that has not ended gives way to the read.
func (service *Service) ReadTab(connectionID, tabID int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	kind := tab.Kind
	switch kind {
	case app.TabNotebook:
		connection.Unlock()
		return service.runNotebook(connectionID, connection, tab, app.RunCell)
	case app.TabTable:
		connection.Unlock()
		return service.readTable(connectionID, connection, tab)
	}
	if kind != app.TabQuery {
		connection.Unlock()
		return app.Outcome{}
	}
	active := tab.Results.Active()
	if active == nil {
		statements := connection.Session.Language().SplitStatements(tab.Editor.Text)
		connection.Unlock()
		return service.execute(connectionID, connection, tab, batch{statements: statements})
	}
	shown := active.Source
	if !tab.HoldsEveryValue([]string{shown}) {
		connection.Unlock()
		return service.execute(connectionID, connection, tab, batch{statements: []string{shown}})
	}
	read, err := tab.ComposeWrittenRead(connection.Session, shown, tab.Rewrite())
	connection.Unlock()
	if err != nil {
		return app.Outcome{Problem: db.DescribeError(err)}
	}
	return service.askWrite(connectionID, connection, tab, batch{statements: []string{shown}, reads: []db.ComposedRead{read}})
}

// startEditorRun refuses a second run of a tab, asks about the staged changes, and runs what
// the editor of the tab holds.
func (service *Service) startEditorRun(connectionID, tabID int, all bool) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	running, staged := tab.Results.IsRunning(), core.CountChanges(tab.Pending)
	connection.Unlock()
	if running {
		return app.Outcome{Notice: format.RunningInTab}
	}
	action := format.DiscardByRunning
	if all {
		action = format.DiscardByRunAll
	}
	return service.askDiscard(connectionID, staged, action, func() app.Outcome {
		return service.runEditor(connectionID, connection, tab, all)
	})
}

// askDiscard runs next at once where nothing is staged, and asks first where a run drops
// staged changes.
func (service *Service) askDiscard(
	connectionID, staged int, action format.DiscardAction, next func() app.Outcome,
) app.Outcome {
	return AskDiscard(service.workspace, connectionID, staged, action, next)
}

// AskDiscard runs next at once where nothing is staged, and asks first where the action drops
// staged changes.
func AskDiscard(
	workspace *app.Workspace, connectionID, staged int, action format.DiscardAction, next func() app.Outcome,
) app.Outcome {
	if staged == 0 {
		return next()
	}
	return workspace.Ask(connectionID, app.Question{
		Kind: app.ConfirmQuestion, Title: format.DiscardTitle, Body: action.DescribeDiscard(staged),
		Destructive: true,
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: action.Yes}, {ID: app.AnswerNo, Label: format.DiscardNo},
		},
	}, func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		return next()
	})
}

// runEditor runs what the editor of a tab holds: the selection, the statement at the caret
// or every statement, the statement of a builder, the cells of a notebook, or the relation of
// a table tab.
func (service *Service) runEditor(connectionID int, connection *app.Connection, tab *app.Tab, all bool) app.Outcome {
	connection.Lock()
	spoken := connection.Session.Language()
	selected := tab.Editor.Selection()
	switch {
	case tab.Kind == app.TabNotebook:
		edits := tab.EditsText()
		connection.Unlock()
		if !all && edits && strings.TrimSpace(selected) != "" {
			return service.runStatements(connectionID, connection, tab, spoken.SplitStatements(selected))
		}
		scope := app.RunCell
		if all {
			scope = app.RunEveryCell
		}
		return service.runNotebook(connectionID, connection, tab, app.RunScope(scope))
	case tab.BuildsQuery():
		written := tab.Builder.BuildSQL(connection.Session.Dialect())
		connection.Unlock()
		if strings.TrimSpace(written) == "" {
			return app.Outcome{Problem: app.EmptyBuilderProblem}
		}
		return service.execute(connectionID, connection, tab, batch{statements: []string{written}})
	case tab.Kind != app.TabQuery:
		connection.Unlock()
		return service.ReadTab(connectionID, tab.ID)
	}
	statements := spoken.SplitStatements(tab.Editor.Text)
	if !all {
		statements = []string{tab.Editor.ReadStatementAtCaret(spoken)}
		if strings.TrimSpace(selected) != "" {
			statements = spoken.SplitStatements(strings.TrimSpace(selected))
			if len(statements) == 0 {
				statements = []string{strings.TrimSpace(selected)}
			}
		}
	}
	connection.Unlock()
	return service.runStatements(connectionID, connection, tab, statements)
}

// runStatements drops the sort and the filter where the statements are not the one behind
// the rows on show, and runs them.
func (service *Service) runStatements(
	connectionID int, connection *app.Connection, tab *app.Tab, statements []string,
) app.Outcome {
	connection.Lock()
	tab.DropRewriteOfAnotherStatement(statements)
	connection.Unlock()
	return service.execute(connectionID, connection, tab, batch{statements: statements})
}

// execute asks for the values of every `:name` mark of the statements of a batch, then about
// a write, and runs them.
func (service *Service) execute(
	connectionID int, connection *app.Connection, tab *app.Tab, run batch,
) app.Outcome {
	kept := make([]string, 0, len(run.statements))
	for _, written := range run.statements {
		if strings.TrimSpace(written) != "" {
			kept = append(kept, written)
		}
	}
	if len(kept) == 0 {
		return app.Outcome{Notice: format.NoStatementToRun}
	}
	run.statements = kept
	compose := func(written string) (db.ComposedRead, error) {
		connection.Lock()
		defer connection.Unlock()
		return tab.ComposeWrittenRead(connection.Session, written, tab.Rewrite())
	}
	return service.askParameters(connectionID, connection, tab, kept, 0, nil, compose,
		func(reads []db.ComposedRead) app.Outcome {
			run.reads = reads
			return service.askWrite(connectionID, connection, tab, run)
		})
}

// askParameters composes the read of each statement from the one at an index on, and asks
// for the values of the `:name` marks of a statement first. A cancelled question runs
// nothing.
func (service *Service) askParameters(
	connectionID int, connection *app.Connection, tab *app.Tab, statements []string, at int,
	reads []db.ComposedRead, compose func(string) (db.ComposedRead, error),
	then func([]db.ComposedRead) app.Outcome,
) app.Outcome {
	for ; at < len(statements); at++ {
		names := statement.FindQueryParameters(statements[at])
		if len(names) == 0 {
			read, err := compose(statements[at])
			if err != nil {
				return app.Outcome{Problem: db.DescribeError(err)}
			}
			reads = append(reads, read)
			continue
		}
		connection.Lock()
		form := statement.BuildParameterForm(names, statement.ResolveParameterValues(names, tab.Parameters))
		connection.Unlock()
		asked, after, held := statements[at], at+1, reads
		return service.workspace.Ask(connectionID, app.Question{
			Kind: app.FormQuestion, Topic: ParametersTopic, Title: format.DescribeParameterTitle(len(names)),
			Choices: []app.QuestionChoice{{ID: app.AnswerYes}},
			Fields:  []app.QuestionField{{ID: ValuesField, Value: form}},
		}, func(answer app.Answer) app.Outcome {
			if answer.Choice != app.AnswerYes {
				return app.Outcome{}
			}
			given, err := statement.ReadParameterForm(answer.Values[ValuesField])
			if err != nil {
				return app.Outcome{Problem: db.DescribeError(err)}
			}
			connection.Lock()
			tab.Parameters = statement.ResolveParameterValues(names, given)
			connection.Unlock()
			read, err := compose(asked)
			if err != nil {
				return app.Outcome{Problem: db.DescribeError(err)}
			}
			return service.askParameters(connectionID, connection, tab, statements, after,
				append(held, read), compose, then)
		})
	}
	return then(reads)
}

// askWrite refuses a write on a read-only connection, asks about a write where the profile
// measures or confirms writes, and runs the batch.
func (service *Service) askWrite(connectionID int, connection *app.Connection, tab *app.Tab, run batch) app.Outcome {
	connection.Lock()
	profile := connection.Profile()
	session := connection.ResolveTabSession(tab)
	risk := language.ResolveBatchRisk(run.statements, connection.Session.Language())
	measures := writeplan.Measures(profile, connection.Session.Capabilities(), risk, len(run.reads))
	request := writeplan.Request{
		SQL: run.reads[0].Display, Tables: connection.Catalog.Tables, Mode: profile.WritePlan,
		UndoRows: profile.UndoRows, InTransaction: session.ReadTransactionState() == db.TransactionOpen,
	}
	answer := format.DescribeWriteAnswer(run.statements, connection.Session.Dialect().Syntax)
	connection.Unlock()
	if profile.AccessMode == cfg.AccessReadOnly && risk != statement.RiskNone {
		return app.Outcome{Problem: format.ReadOnlyRefusal}
	}
	if measures {
		service.workspace.Publish(app.WriteMeasuring{
			Connection: connectionID, Tab: tab.ID, Statement: run.reads[0].Display,
		})
		if plan, measured := task.BuildWritePlan(session, request); measured {
			return service.askPlannedWrite(connectionID, connection, tab, run, profile, plan, answer)
		}
		return service.askPlainWrite(connectionID, connection, tab, run, profile, risk, answer)
	}
	if db.NeedsConfirmation(profile.ConfirmWrites, risk) ||
		(run.asksConfirmation && risk != statement.RiskNone) {
		return service.askPlainWrite(connectionID, connection, tab, run, profile, risk, answer)
	}
	return service.startBatch(connectionID, connection, tab, run)
}

// askPlannedWrite asks about a write with its measured plan. A yes runs the write with the
// undo of the plan.
func (service *Service) askPlannedWrite(
	connectionID int, connection *app.Connection, tab *app.Tab, run batch, profile cfg.Profile,
	plan writeplan.Plan, answer string,
) app.Outcome {
	view := app.BuildWritePlanView(plan)
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.WritePlanQuestion, Title: format.WritePlanTitle + profile.Name,
		Destructive: true, Plan: app.BuildPlanRows(plan), WritePlan: &view,
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: answer}, {ID: app.AnswerNo, Label: format.NoWriteSent},
		},
	}, func(given app.Answer) app.Outcome {
		if given.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		run.undo = plan.Undo
		return service.startBatch(connectionID, connection, tab, run)
	})
}

// askPlainWrite asks whether the statements may run, without a measure of them.
func (service *Service) askPlainWrite(
	connectionID int, connection *app.Connection, tab *app.Tab, run batch, profile cfg.Profile,
	risk statement.WriteRisk, answer string,
) app.Outcome {
	question := statement.BuildConfirmation(profile.Name, string(profile.Environment), risk, run.statements)
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.ConfirmQuestion, Title: question.Title, Body: question.Body, Destructive: true,
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: answer}, {ID: app.AnswerNo, Label: format.NoWriteSent},
		},
	}, func(given app.Answer) app.Outcome {
		if given.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		return service.startBatch(connectionID, connection, tab, run)
	})
}

// runNotebook runs the cells of one scope: the parameter cells give the values, a cell that
// names another one carries its statement, and every statement carries the sort and the
// filter of its own cell.
func (service *Service) runNotebook(
	connectionID int, connection *app.Connection, tab *app.Tab, scope app.RunScope,
) app.Outcome {
	connection.Lock()
	book := tab.Notebook
	if book == nil {
		connection.Unlock()
		return app.Outcome{}
	}
	if tab.Results.IsRunning() {
		connection.Unlock()
		return app.Outcome{Notice: format.RunningInTab}
	}
	plan := book.BuildRunPlan(scope, connection.Session.Language().SplitStatements)
	if plan.IsEmpty() {
		connection.Unlock()
		return app.Outcome{Notice: format.NoStatementToRun + " in " + app.DescribeRunScope(scope)}
	}
	if problem := tab.ApplyNotebookParameters(); problem != "" {
		connection.Unlock()
		return app.Outcome{Problem: problem}
	}
	if problem := connection.FindReferenceProblem(book); problem != "" {
		connection.Unlock()
		return app.Outcome{Problem: problem}
	}
	expanded, err := book.ExpandRunPlan(plan)
	if err != nil {
		connection.Unlock()
		return app.Outcome{Problem: err.Error()}
	}
	asksConfirmation := false
	for _, cellIndex := range expanded.Cells {
		if cellIndex >= 0 && cellIndex < len(book.Cells) && book.Cells[cellIndex].AsksConfirmation() {
			asksConfirmation = true
			break
		}
	}
	run := batch{
		statements:       expanded.Statements,
		notebook:         true,
		asksConfirmation: asksConfirmation,
		plan:             expanded,
	}
	mismatch := connection.DescribeEngineMismatch(book)
	holdsValues := tab.HoldsEveryValue(expanded.Statements)
	connection.Unlock()
	service.postNotice(connectionID, mismatch)
	if !holdsValues {
		return service.execute(connectionID, connection, tab, run)
	}
	connection.Lock()
	for at, written := range expanded.Statements {
		var rewrite core.ReadRewrite
		if at < len(expanded.CellOf) {
			if cellIndex := expanded.CellOf[at]; cellIndex >= 0 && cellIndex < len(book.Cells) {
				rewrite = book.Cells[cellIndex].BuildRewrite()
			}
		}
		read, err := tab.ComposeWrittenRead(connection.Session, written, rewrite)
		if err != nil {
			connection.Unlock()
			return app.Outcome{Problem: db.DescribeError(err)}
		}
		run.reads = append(run.reads, read)
	}
	connection.Unlock()
	return service.askWrite(connectionID, connection, tab, run)
}

// readTable reads the relation of a table tab with its sort, its filter and the order of its
// primary key.
func (service *Service) readTable(connectionID int, connection *app.Connection, tab *app.Tab) app.Outcome {
	readKeyColumns(connection, tab)
	connection.Lock()
	read := tab.ComposeRelationRead(connection.Session)
	connection.Unlock()
	return service.startBatch(connectionID, connection, tab, batch{
		statements: []string{read.Display}, reads: []db.ComposedRead{read}, table: true, replaces: true,
	})
}

// readKeyColumns sets the primary key order of a table tab, and reads the columns of its
// table first where the catalog holds none.
func readKeyColumns(connection *app.Connection, tab *app.Tab) {
	connection.Lock()
	tab.KeySort = nil
	session, table := connection.Session, tab.Table
	if table.Kind != db.RelationTable || !session.Capabilities().SortsRead {
		connection.Unlock()
		return
	}
	tableID := present.BuildTableID(table)
	state, asked := connection.Catalog.Details[tableID]
	connection.Unlock()
	if !asked || state.Kind == present.DetailLoading {
		read := task.ReadTableDetail(session, table)
		connection.Lock()
		if connection.IsCurrentSession(session) {
			connection.KeepTableDetail(read.TableID, read.Detail, read.Problem)
		}
		state = connection.Catalog.Details[tableID]
		connection.Unlock()
	}
	if state.Kind != present.DetailReady {
		return
	}
	connection.Lock()
	defer connection.Unlock()
	for _, column := range state.Detail.Columns {
		if column.IsPrimaryKey {
			tab.KeySort = append(tab.KeySort, core.SortState{Column: column.Name, Direction: core.SortAscending})
		}
	}
}

func (service *Service) findTab(connectionID, tabID int) (*app.Connection, *app.Tab, bool) {
	return service.workspace.FindTab(connectionID, tabID)
}
