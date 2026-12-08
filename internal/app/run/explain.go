package run

import (
	"strings"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/task"
)

// Explain reads the plan of the statement of a tab from the server and puts the plan view on
// show: the selection or the statement at the caret, the statement on show of a batch, or the
// read of a table tab. It asks for the values of the `:name` marks first. Analyze runs the
// statement and measures it; a statement that may write is only estimated.
func (service *Service) Explain(connectionID, tabID int, analyze bool) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	asked := tab.StatementUnderCaret(connection.Session)
	connection.Unlock()
	if len(statement.FindQueryParameters(asked)) == 0 {
		return service.explainBound(connectionID, connection, tab, analyze)
	}
	compose := func(written string) (db.ComposedRead, error) {
		connection.Lock()
		defer connection.Unlock()
		return tab.ComposeWrittenRead(connection.Session, written, tab.Rewrite())
	}
	return service.askParameters(connectionID, connection, tab, []string{asked}, 0, nil, compose,
		func([]db.ComposedRead) app.Outcome {
			return service.explainBound(connectionID, connection, tab, analyze)
		})
}

// explainBound reads the plan once every `:name` mark has a value.
func (service *Service) explainBound(connectionID int, connection *app.Connection, tab *app.Tab, analyze bool) app.Outcome {
	connection.Lock()
	session := connection.Session
	written := tab.StatementToExplain(session)
	if strings.TrimSpace(written) == "" {
		connection.Unlock()
		return app.Outcome{Notice: format.NoStatementToPlan}
	}
	if !session.Capabilities().PlansEveryStatement && !session.Language().CanExplain(written) {
		connection.Unlock()
		return app.Outcome{Notice: format.NoPlanForStatement}
	}
	notice := ""
	if analyze && session.Language().ResolveWriteRisk(written) != statement.RiskNone {
		analyze = false
		notice = format.EstimatedPlanOnly
	}
	tab.ClearOtherResult(tab.StatementToPlan(session))
	tab.View = app.ViewPlan
	tab.ViewData = app.PaneContent{Kind: app.DataLoading, StartedAt: time.Now()}
	if active := tab.Results.Active(); active != nil {
		active.Plan = app.PlanState{Kind: app.PlanLoading}
	}
	resultID := tab.ReadActiveResultID()
	ctx, tabSession, autocommit := connection.RunContext(tab), connection.ResolveTabSession(tab), connection.Autocommit
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, tab.ID)

	answered := task.ReadPlan(ctx, tabSession, written, analyze, autocommit)
	connection.Lock()
	if tab.ReadActiveResultID() != resultID {
		connection.Unlock()
		return app.Outcome{}
	}
	active := tab.Results.Active()
	if answered.Problem != "" {
		if active != nil {
			active.Plan = app.PlanState{Kind: app.PlanFailed, Message: answered.Problem}
		}
		tab.ViewData = app.PaneContent{Kind: app.DataFailed, Message: answered.Problem}
	} else {
		if active != nil {
			active.Plan = app.PlanState{Kind: app.PlanReady, Plan: answered.Plan}
		}
		tab.ViewData = app.PaneContent{Kind: app.DataPlan, Plan: answered.Plan}
	}
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, tab.ID)
	return app.Outcome{Notice: notice, Done: true}
}
