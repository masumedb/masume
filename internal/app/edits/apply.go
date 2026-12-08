package edits

import (
	"reflect"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/task"
	"github.com/masumedb/masume/internal/writeplan"
)

// The labels of the writes of the grid while they run.
const (
	saveWriteLabel = "save"
	undoWriteLabel = "undo"
)

// ApplyChanges writes the staged changes of a tab and reads the tab again. It asks first where
// the server cannot apply the changes in one transaction, and with the measured plan where the
// profile measures writes.
func (service *Service) ApplyChanges(connectionID, tabID int) app.Outcome {
	return service.applyChanges(connectionID, tabID, func() app.Outcome {
		return service.reads.ReadTab(connectionID, tabID)
	})
}

// ApplyAndClose writes the staged changes of a tab with the questions of ApplyChanges, and
// runs closeTab after a write that succeeded.
func ApplyAndClose(workspace *app.Workspace, connectionID, tabID int, closeTab func() app.Outcome) app.Outcome {
	return NewService(workspace).applyChanges(connectionID, tabID, closeTab)
}

// applyChanges writes the staged changes of a tab, and runs next after a write that
// succeeded.
func (service *Service) applyChanges(connectionID, tabID int, next func() app.Outcome) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	profile := connection.Profile()
	if profile.AccessMode == cfg.AccessReadOnly {
		connection.Unlock()
		return app.Outcome{Problem: format.ReadOnlyApply}
	}
	changes, err := buildChanges(connection, tab)
	capabilities := connection.Session.Capabilities()
	risk := statement.RiskWrite
	if len(tab.Pending.DeletedRows) > 0 {
		risk = statement.RiskDelete
	}
	connection.Unlock()
	if err != nil {
		return app.Outcome{Problem: db.DescribeError(err)}
	}
	if len(changes) == 0 {
		return app.Outcome{Notice: format.NoStagedChanges}
	}
	if len(changes) > 1 && !capabilities.AppliesChangesTogether {
		return service.workspace.Ask(connectionID, app.Question{
			Kind: app.ConfirmQuestion, Title: format.ApplyOneAtATimeTitle,
			Body: format.DescribeApplyOneAtATime(len(changes)), Destructive: true,
			Choices: []app.QuestionChoice{
				{ID: app.AnswerYes, Label: format.ApplyOneAtATimeYes}, {ID: app.AnswerNo, Label: format.NoWriteSent},
			},
		}, func(answer app.Answer) app.Outcome {
			if answer.Choice != app.AnswerYes {
				return app.Outcome{}
			}
			return service.writeChanges(connectionID, connection, tab, changes, nil, "", next)
		})
	}
	if writeplan.Measures(profile, capabilities, risk, 1) {
		return service.askPlannedChanges(connectionID, connection, tab, changes, profile, risk, next)
	}
	if profile.ConfirmWrites != "" && db.NeedsConfirmation(profile.ConfirmWrites, risk) {
		return service.askPlainChanges(connectionID, connection, tab, changes, profile, risk, next)
	}
	return service.writeChanges(connectionID, connection, tab, changes, nil, "", next)
}

func (service *Service) askPlainChanges(
	connectionID int, connection *app.Connection, tab *app.Tab, changes []db.Change,
	profile cfg.Profile, risk statement.WriteRisk, next func() app.Outcome,
) app.Outcome {
	described := make([]string, 0, len(changes))
	for _, held := range changes {
		described = append(described, held.Description)
	}
	question := statement.BuildConfirmation(profile.Name, string(profile.Environment), risk, described)
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.ConfirmQuestion, Title: question.Title, Body: question.Body, Destructive: true,
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: format.ApplyOneAtATimeYes}, {ID: app.AnswerNo, Label: format.NoWriteSent},
		},
	}, func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		return service.writeChanges(connectionID, connection, tab, changes, nil, "", next)
	})
}

// askPlannedChanges measures the staged changes, and asks with their plan. Changes that do not
// measure as one plan fall back to plain confirmation if confirm_writes requires it.
func (service *Service) askPlannedChanges(
	connectionID int, connection *app.Connection, tab *app.Tab, changes []db.Change, profile cfg.Profile,
	risk statement.WriteRisk, next func() app.Outcome,
) app.Outcome {
	described := make([]string, 0, len(changes))
	for _, held := range changes {
		described = append(described, held.Description)
	}
	service.workspace.Publish(app.WriteMeasuring{
		Connection: connectionID, Tab: tab.ID, Statement: strings.Join(described, "\n"),
	})
	connection.Lock()
	session := connection.ResolveTabSession(tab)
	request := writeplan.Request{
		Tables: connection.Catalog.Tables, Mode: profile.WritePlan, UndoRows: profile.UndoRows,
		InTransaction: session.ReadTransactionState() == db.TransactionOpen,
	}
	connection.Unlock()
	measured := task.BuildStagedPlans(connectionID, tab.ID, changes, session, request)
	plan, merged := writeplan.MergePlans(measured.Plans)
	if !measured.Measured || !merged {
		if profile.ConfirmWrites != "" && db.NeedsConfirmation(profile.ConfirmWrites, risk) {
			return service.askPlainChanges(connectionID, connection, tab, changes, profile, risk, next)
		}
		return service.writeChanges(connectionID, connection, tab, changes, nil, "", next)
	}
	undo := make([]writeplan.UndoPlan, 0, len(measured.Plans))
	for _, held := range measured.Plans {
		undo = append(undo, held.Undo)
	}
	view := app.BuildWritePlanView(plan)
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.WritePlanQuestion, Title: format.WritePlanTitle + profile.Name,
		Destructive: true, Plan: app.BuildPlanRows(plan), WritePlan: &view,
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: format.ApplyOneAtATimeYes}, {ID: app.AnswerNo, Label: format.NoWriteSent},
		},
	}, func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		return service.writeChanges(connectionID, connection, tab, changes, undo, plan.SQL, next)
	})
}

// writeChanges sends the staged changes to the session of the tab. It refuses while another
// apply of the tab runs, and where the staged changes are no longer the changes. A write that
// succeeded drops the staged changes, keeps its undo on the connection, posts what it wrote and
// runs next. A write the server refused keeps the changes staged.
func (service *Service) writeChanges(
	connectionID int, connection *app.Connection, tab *app.Tab, changes []db.Change,
	undo []writeplan.UndoPlan, shown string, next func() app.Outcome,
) app.Outcome {
	connection.Lock()
	if connection.IndexOfTab(tab.ID) < 0 {
		connection.Unlock()
		return app.Outcome{}
	}
	current, err := buildChanges(connection, tab)
	switch {
	case err != nil:
		connection.Unlock()
		return app.Outcome{Problem: db.DescribeError(err)}
	case len(current) == 0:
		connection.Unlock()
		return app.Outcome{Notice: format.NoStagedChanges}
	case !reflect.DeepEqual(current, changes):
		connection.Unlock()
		return app.Outcome{Problem: format.StagedChangesChanged}
	}
	tab.Applying = true
	session, autocommit := connection.ResolveTabSession(tab), connection.Autocommit
	ctx := connection.BeginWrite(tab, saveWriteLabel)
	connection.Unlock()
	applied := task.ApplyChanges(ctx, connectionID, tab.ID, session, autocommit, changes, undo, shown)
	connection.Lock()
	connection.EndTabWrite(tab, saveWriteLabel)
	tab.Applying = false
	if applied.Problem != "" {
		connection.Unlock()
		return app.Outcome{Problem: applied.Problem}
	}
	tab.DiscardChanges()
	undoText := ""
	if applied.Undo.Table.Name != "" {
		connection.KeepUndo(tab.ID, applied.Undo, applied.SQL, time.Now())
		undoText = format.DescribeUndo(applied.Undo.IsHeld(), applied.Undo.Rows, applied.Undo.Reason)
	}
	connection.Unlock()
	service.workspace.PublishNotice(connectionID, format.DescribeAppliedChanges(applied.Applied, undoText), app.NoticeDone)
	service.workspace.PublishTabChanged(connectionID, tab.ID)
	return next()
}

// UndoWrite runs the undo of the last write of a connection, all of it or none, after a
// question. It reads the table tab on show again where the write changed its table, and marks
// the other table tabs of that table unread.
func (service *Service) UndoWrite(connectionID int) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	held := connection.Undo
	profile := connection.Profile()
	capabilities := connection.Session.Capabilities()
	flavour := connection.Session.Dialect().Syntax
	connection.Unlock()
	switch {
	case held == nil:
		return app.Outcome{Notice: format.DescribeMissingUndo(profile.WritePlan == cfg.PlanUndo, capabilities.PlansWrites)}
	case !held.Undo.IsHeld():
		return app.Outcome{Notice: format.DescribeUndoUnavailable(held.Undo.Reason)}
	case profile.AccessMode == cfg.AccessReadOnly:
		return app.Outcome{Problem: format.ReadOnlyApply}
	}
	kept := *held
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.ConfirmQuestion, Title: format.UndoWriteTitle, Body: kept.DescribeQuestion(flavour),
		Destructive: true,
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: format.DescribeUndoAnswer(kept.Undo.Rows)},
			{ID: app.AnswerNo, Label: format.NoWriteSent},
		},
	}, func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		return service.runUndo(connectionID, connection, held)
	})
}

// runUndo runs the undo of a write on the session of the tab the write ran in.
func (service *Service) runUndo(connectionID int, connection *app.Connection, held *app.HeldUndo) app.Outcome {
	connection.Lock()
	tab := connection.FindUndoTab(*held)
	session, autocommit := connection.ResolveTabSession(tab), connection.Autocommit
	ctx := connection.BeginWrite(tab, undoWriteLabel)
	connection.Unlock()
	undone := task.ApplyUndo(ctx, connectionID, session, autocommit, held.Undo)
	connection.Lock()
	connection.EndTabWrite(tab, undoWriteLabel)
	if undone.Problem != "" {
		connection.Unlock()
		return app.Outcome{Problem: undone.Problem}
	}
	if connection.Undo == held {
		connection.Undo = nil
	}
	active := connection.Active()
	for _, other := range connection.Tabs {
		if other != active && other.Kind == app.TabTable && other.Table == undone.Table {
			connection.Unread[other.ID] = true
		}
	}
	rereads := active != nil && active.Kind == app.TabTable && active.Table == undone.Table
	connection.Unlock()
	notice := format.DescribeUndone(undone.Rows)
	if !rereads {
		return app.Outcome{Done: true, Notice: notice}
	}
	service.workspace.PublishNotice(connectionID, notice, app.NoticeDone)
	return service.reads.ReadTab(connectionID, active.ID)
}

func (service *Service) findTab(connectionID, tabID int) (*app.Connection, *app.Tab, bool) {
	return service.workspace.FindTab(connectionID, tabID)
}
