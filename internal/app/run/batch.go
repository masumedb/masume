package run

import (
	"context"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/task"
	"github.com/masumedb/masume/internal/writeplan"
)

// batch is the statements of one run and their reads.
type batch struct {
	statements []string
	reads      []db.ComposedRead
	// undo is the undo plan of a write the user answered with its plan.
	undo writeplan.UndoPlan
	// notebook is true for a run of the cells of a notebook, which opens the one transaction
	// of the notebook where its policy asks for one. plan is the cells of that run.
	notebook         bool
	asksConfirmation bool
	plan             app.RunPlan
	// table is true for the read of the relation of a table tab.
	table bool
	// replaces is true for a run that takes the place of a run of the tab that has not
	// ended.
	replaces bool
}

// startBatch replaces the results of the tab with one entry per statement, and runs the
// statements in order. A failed statement stops the run, unless the policy of a notebook
// runs the cells after it. The notices of the run are NoticePosted events. It returns once
// the run ended, or once a newer run of the tab replaced it.
func (service *Service) startBatch(connectionID int, connection *app.Connection, tab *app.Tab, run batch) app.Outcome {
	connection.Lock()
	if connection.IndexOfTab(tab.ID) < 0 {
		connection.Unlock()
		return app.Outcome{}
	}
	if !run.replaces && tab.Results.IsRunning() {
		connection.Unlock()
		return app.Outcome{Notice: format.RunningInTab}
	}
	profile := connection.Profile()
	dropped := core.CountChanges(tab.Pending)
	notebook := run.notebook && tab.Notebook != nil
	if notebook {
		tab.Notebook.Stopped = false
		tab.Notebook.ApplyRunPlan(run.plan)
	}
	tab.Results.Start(run.statements, profile.PageSize)
	if tab.Kind == app.TabNotebook && tab.Notebook != nil {
		tab.Results.ApplyLabels(tab.Notebook.BuildResultLabels(run.statements))
	}
	tab.Screen = present.NoScreenFilter()
	tab.DiscardChanges()
	ids := listResultIDs(tab.Results)
	session := connection.ResolveTabSession(tab)
	if run.table {
		session = connection.ResolveTableReadSession(tab)
		if held, own := connection.ResolveOwnTabSession(tab); own && held.ClaimOpen() {
			go func() { _ = held.OpenAhead(context.Background()) }()
		}
	}
	ctx := connection.RunContext(tab)
	autocommit := connection.Autocommit
	opens, transactionNotice := false, ""
	if notebook {
		opens, transactionNotice = connection.OpensNotebookTransaction(tab)
	}
	connection.Unlock()
	if dropped > 0 {
		service.workspace.PublishNotice(connectionID, format.DescribeDroppedChanges(dropped), app.NoticeInfo)
	}
	service.workspace.Publish(app.RunStarted{Connection: connectionID, Tab: tab.ID})
	service.postNotice(connectionID, transactionNotice)
	applog.Info("%s: run started", profile.Name)

	if opens {
		if err := session.BeginTransaction(ctx); err != nil {
			problem := task.DescribeRunError(ctx, err)
			connection.Lock()
			if tab.Notebook != nil {
				tab.Notebook.HoldsTransaction = false
			}
			if isSameRun(tab, ids) {
				tab.Results.Fail(0, problem)
				tab.Results.SkipRest(1, format.SkippedStatement)
			}
			connection.Unlock()
			service.postProblem(connectionID, problem)
			service.workspace.PublishTabChanged(connectionID, tab.ID)
			return app.Outcome{Done: true}
		}
	}

	changesCatalog := false
	failed := false
	for at, read := range run.reads {
		last := at == len(run.reads)-1
		answered := task.RunStatement(task.Statement{
			Ctx: ctx, Session: session, Read: read, RowLimit: profile.PageSize, Undo: run.undo,
			Log: service.workspace.FindHistory(), ProfileName: profile.Name, Autocommit: autocommit,
		})
		if answered.HistoryProblem != "" {
			service.postProblem(connectionID, service.workspace.ReportHistoryFailure(answered.HistoryProblem))
		}
		connection.Lock()
		if !isSameRun(tab, ids) || connection.IndexOfTab(tab.ID) < 0 {
			connection.Unlock()
			return app.Outcome{}
		}
		if answered.Problem == "" {
			failed = false
			tab.Results.Succeed(at, read, answered.Result)
			if answered.Undo.Table.Name != "" {
				tab.Results.ResultAt(at).Undo = answered.Undo
				connection.KeepUndo(tab.ID, answered.Undo, read.Display, time.Now())
			}
			changesCatalog = changesCatalog || connection.Session.Language().ChangesCatalog(run.statements[at])
			connection.Unlock()
			service.workspace.Publish(app.StatementAnswered{Connection: connectionID, Tab: tab.ID, Index: at})
			continue
		}
		failed = true
		tab.Results.Fail(at, answered.Problem)
		goesOn := tab.ContinuesAfterFailure() && !last
		if !goesOn {
			tab.Results.SkipRest(at+1, format.SkippedStatement)
		}
		failedCell := tab.FocusFailedCell(at)
		rollsBack := goesOn && connection.ReadTabTransactionState(tab) == db.TransactionFailed
		if rollsBack && tab.Notebook != nil {
			tab.Notebook.HoldsTransaction = false
		}
		connection.Unlock()
		service.workspace.Publish(app.StatementAnswered{Connection: connectionID, Tab: tab.ID, Index: at})
		service.postProblem(connectionID, failedCell)
		if !goesOn {
			break
		}
		if rollsBack {
			service.postNotice(connectionID, app.RolledBackNotice)
			if err := session.RollbackTransaction(ctx); err != nil {
				service.postProblem(connectionID, task.DescribeRunError(ctx, err))
				connection.Lock()
				if isSameRun(tab, ids) {
					tab.Results.SkipRest(at+1, format.SkippedStatement)
				}
				connection.Unlock()
				break
			}
		}
	}
	if !failed && len(run.reads) > 0 {
		service.commitNotebook(connectionID, connection, tab, session)
	}
	KeepEditTarget(connection, tab)
	if changesCatalog {
		service.workspace.PublishCatalogChanged(connectionID)
	}
	return app.Outcome{Done: true}
}

// commitNotebook commits the one transaction of a notebook after its last cell succeeded.
func (service *Service) commitNotebook(connectionID int, connection *app.Connection, tab *app.Tab, session db.Session) {
	connection.Lock()
	book := tab.Notebook
	if book == nil || !book.HoldsTransaction {
		connection.Unlock()
		return
	}
	book.HoldsTransaction = false
	label := string(task.TransactionCommit)
	ctx := connection.BeginWrite(tab, label)
	connection.Unlock()
	err := session.CommitTransaction(ctx)
	connection.Lock()
	connection.EndTabWrite(tab, label)
	connection.Unlock()
	if err != nil {
		service.postProblem(connectionID, task.DescribeRunError(ctx, err))
		return
	}
	service.postNotice(connectionID, format.TransactionCommit)
}

// postNotice publishes a notice of a connection. An empty text publishes nothing.
func (service *Service) postNotice(connectionID int, text string) {
	if text != "" {
		service.workspace.PublishNotice(connectionID, text, app.NoticeInfo)
	}
}

// postProblem publishes a problem of a connection. An empty text publishes nothing.
func (service *Service) postProblem(connectionID int, text string) {
	if text != "" {
		service.workspace.PublishNotice(connectionID, text, app.NoticeError)
	}
}

// listResultIDs returns the IDs of the results of a run.
func listResultIDs(results *app.ResultStore) []int {
	ids := []int{}
	for _, held := range results.Results() {
		ids = append(ids, held.ID)
	}
	return ids
}

// isSameRun is true while the results of the tab are the ones of a run. A newer run of the
// tab replaced them otherwise. The caller holds the lock of the connection.
func isSameRun(tab *app.Tab, ids []int) bool {
	results := tab.Results.Results()
	if len(results) != len(ids) {
		return false
	}
	for at, held := range results {
		if held.ID != ids[at] {
			return false
		}
	}
	return true
}
