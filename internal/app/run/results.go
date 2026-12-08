package run

import (
	"context"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/task"
)

// allRowsPage is the page size of a read of every row.
const allRowsPage = 5000

// FetchPage reads the page after the loaded rows of the result on show. A read of that page
// already on its way reads nothing. The outcome is done where the page added rows.
func (service *Service) FetchPage(connectionID, tabID int) app.Outcome {
	return service.fetchPage(connectionID, tabID, 0)
}

// FetchAllRows reads the pages after the loaded rows of the result on show until the server
// has no more rows.
func (service *Service) FetchAllRows(connectionID, tabID int) app.Outcome {
	for {
		outcome := service.fetchPage(connectionID, tabID, allRowsPage)
		if !outcome.Done {
			return outcome
		}
		connection, tab, found := service.findTab(connectionID, tabID)
		if !found {
			return outcome
		}
		connection.Lock()
		more := tab.Results.CanFetchMore()
		connection.Unlock()
		if !more {
			return outcome
		}
	}
}

// fetchPage reads one page after the loaded rows of the result on show, of the page size of
// the result where the limit is 0.
func (service *Service) fetchPage(connectionID, tabID, limit int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	active := tab.Results.Active()
	if active != nil && active.State.Kind == app.QuerySucceeded && active.State.Result.Truncated &&
		!active.Read.Pageable {
		loaded := len(active.State.Result.Rows)
		connection.Unlock()
		return app.Outcome{Notice: format.DescribeNotPageable(loaded)}
	}
	if active == nil || !tab.Results.CanFetchMore() {
		connection.Unlock()
		return app.Outcome{Notice: format.EveryRowLoaded}
	}
	if active.FetchingMore {
		connection.Unlock()
		return app.Outcome{}
	}
	active.FetchingMore = true
	if limit == 0 {
		limit = active.PageSize
	}
	index, resultID, read := tab.Results.ActiveIndex(), active.ID, active.Read
	window := db.ReadWindow{Limit: limit, Offset: len(active.State.Result.Rows)}
	ctx, session := connection.RunContext(tab), connection.ResolveTableReadSession(tab)
	autocommit := connection.Autocommit
	connection.Unlock()

	answered := task.ReadNextPage(ctx, session, read, window, autocommit)
	connection.Lock()
	paged := tab.Results.ResultAt(index)
	if paged == nil || paged.ID != resultID {
		connection.Unlock()
		return app.Outcome{}
	}
	if answered.Problem != "" {
		paged.FetchingMore = false
		connection.Unlock()
		return app.Outcome{Problem: answered.Problem}
	}
	tab.Results.AppendRows(index, answered.Result)
	connection.Unlock()
	service.workspace.Publish(app.PageArrived{Connection: connectionID, Tab: tabID, Index: index})
	return app.Outcome{Done: len(answered.Result.Rows) > 0}
}

// CountRows counts the rows of the whole result on show, once.
func (service *Service) CountRows(connectionID, tabID int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	active := tab.Results.Active()
	if active == nil || !tab.Results.CanCountRows() {
		connection.Unlock()
		return app.Outcome{Notice: format.NotCountable}
	}
	if active.HasTotalRows || active.Counting {
		connection.Unlock()
		return app.Outcome{Done: active.HasTotalRows}
	}
	active.Counting = true
	index, resultID, read := tab.Results.ActiveIndex(), active.ID, active.Read
	ctx, session := connection.RunContext(tab), connection.ResolveTableReadSession(tab)
	autocommit := connection.Autocommit
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, tabID)

	answered := task.CountRows(ctx, session, read, autocommit)
	connection.Lock()
	counted := tab.Results.ResultAt(index)
	if counted == nil || counted.ID != resultID {
		connection.Unlock()
		return app.Outcome{}
	}
	counted.Counting = false
	if answered.Problem != "" {
		connection.Unlock()
		service.workspace.PublishTabChanged(connectionID, tabID)
		return app.Outcome{Problem: answered.Problem}
	}
	counted.TotalRows, counted.HasTotalRows = answered.Total, answered.HasTotal
	connection.Unlock()
	service.workspace.Publish(app.PageArrived{Connection: connectionID, Tab: tabID, Index: index})
	return app.Outcome{Done: answered.HasTotal}
}

// SelectResult puts the result of another statement of the last run on show. It refuses
// while the result on show reads a page.
func (service *Service) SelectResult(connectionID, tabID, index int) app.Outcome {
	return service.moveResult(connectionID, tabID, func(results *app.ResultStore) {
		results.SelectResult(index)
	})
}

// StepResult puts the result a number of statements further on show, and wraps round the
// ends of the run. It refuses while the result on show reads a page.
func (service *Service) StepResult(connectionID, tabID, step int) app.Outcome {
	return service.moveResult(connectionID, tabID, func(results *app.ResultStore) {
		results.SelectNextResult(step)
	})
}

// moveResult puts another result of a tab on show with move, unless the result on show
// reads a page.
func (service *Service) moveResult(connectionID, tabID int, move func(*app.ResultStore)) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	if active := tab.Results.Active(); active != nil && active.FetchingMore {
		connection.Unlock()
		return app.Outcome{Notice: format.RunningInTab}
	}
	move(tab.Results)
	connection.Unlock()
	KeepEditTarget(connection, tab)
	service.workspace.PublishTabChanged(connectionID, tabID)
	return app.Outcome{Done: true}
}

// Cancel stops the running statement of a tab, and an export that streams at the same time.
// On a session that every tab shares, it stops what the server runs now, which can be a
// statement of any tab. The problem of a cancel the server refused is the server error.
func (service *Service) Cancel(connectionID, tabID int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	exporting := connection.IsExporting()
	connection.StopExport()
	shared := !connection.HasTabSessions()
	running := connection.HasTabWrite(tab)
	if shared {
		_, running = connection.FindWrite()
	}
	for _, held := range connection.Tabs {
		if (shared || held == tab) && held.Results.IsRunning() {
			running = true
			if held.Notebook != nil {
				held.Notebook.Stopped = true
			}
		}
	}
	if !running && !exporting {
		connection.Unlock()
		return app.Outcome{Notice: format.NothingToCancel}
	}
	session := connection.ResolveTabSession(tab)
	if session.Capabilities().CancelsByContext {
		if shared {
			connection.StopRuns()
		} else {
			connection.StopTabRuns(tab)
		}
		connection.Unlock()
		if running {
			return app.Outcome{Notice: format.CancelSent, Done: true}
		}
		return app.Outcome{Notice: format.NothingToCancel}
	}
	connection.Unlock()
	ctx, stop := context.WithTimeout(context.Background(), task.PingTimeout)
	defer stop()
	stopped, err := session.CancelRunningQuery(ctx)
	if err != nil {
		return app.Outcome{Problem: db.DescribeError(err)}
	}
	if stopped {
		return app.Outcome{Notice: format.CancelSent, Done: true}
	}
	return app.Outcome{Notice: format.NothingToCancel}
}
