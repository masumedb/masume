package agent

import (
	"context"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/language"
	"github.com/masumedb/masume/internal/query/statement"
)

type guardedExplainSession struct {
	db.Session
	dialect       *query.Dialect
	inUnit        bool
	openedUnit    bool
	closedUnit    bool
	explainedInRO bool
}

func (s *guardedExplainSession) Dialect() *query.Dialect { return s.dialect }
func (s *guardedExplainSession) Language() language.Language {
	return language.SQL
}
func (s *guardedExplainSession) Capabilities() core.Capabilities {
	return core.Capabilities{PlansStatement: true, MeasuresPlan: true, TakesReadOnlyMode: true}
}
func (s *guardedExplainSession) Describe() db.SessionDescriptor {
	return db.SessionDescriptor{Profile: cfg.Profile{AccessMode: cfg.AccessWrite}}
}
func (s *guardedExplainSession) ReadTransactionState() db.TransactionState {
	return db.TransactionNone
}
func (s *guardedExplainSession) RunQuery(_ context.Context, sql string, _ int, _ []any) (db.QueryResult, error) {
	if sql == s.dialect.ReadOnlyUnit.Open {
		s.inUnit = true
		s.openedUnit = true
	} else if sql == s.dialect.ReadOnlyUnit.Close {
		s.inUnit = false
		s.closedUnit = true
	}
	return db.QueryResult{}, nil
}
func (s *guardedExplainSession) ExplainQuery(ctx context.Context, _ string, _ bool) (db.QueryPlan, error) {
	s.explainedInRO = s.inUnit && db.IsInReadOnlyUnit(ctx)
	return db.QueryPlan{Analyzed: true}, nil
}

func TestExplainQueryAnalyzeUsesGuardedRead(t *testing.T) {
	dialect := &query.Dialect{
		ReadOnlyUnit: query.ReadOnlyUnit{
			Open:  "begin read only",
			Close: "rollback",
		},
	}
	session := &guardedExplainSession{dialect: dialect}
	deps := ToolDeps{
		Session: session,
		Runner:  StatementRunner{},
	}
	out := explainQuery.Call(context.Background(), deps, map[string]any{
		"sql":     "select 1",
		"analyze": true,
	})
	m, ok := out.(map[string]any)
	if !ok || m["error"] != nil {
		t.Fatalf("explain_query returned %#v", out)
	}
	if !session.openedUnit || !session.closedUnit || !session.explainedInRO {
		t.Errorf("expected ExplainQuery(analyze=true) inside RunGuardedRead: opened=%v closed=%v inRO=%v",
			session.openedUnit, session.closedUnit, session.explainedInRO)
	}
}

func TestPlanWriteChecksPurposePlanPermission(t *testing.T) {
	dialect := &query.Dialect{}
	session := &guardedExplainSession{dialect: dialect}
	asked := false
	measured := false
	deps := ToolDeps{
		Session: session,
		Runner: StatementRunner{
			AskToRun: func(_ context.Context, purpose RunPurpose, _ statement.WriteRisk, _ []string) RunPermission {
				asked = purpose == PurposePlan
				return RunPermission{Refusal: "forbidden by policy"}
			},
			MeasureWrite: func(context.Context, string) (MeasuredWrite, bool) {
				measured = true
				return MeasuredWrite{}, true
			},
		},
	}
	out := planWrite.Call(context.Background(), deps, map[string]any{
		"sql": "delete from users where id = 1",
	})
	m, ok := out.(map[string]any)
	if !ok || m["measured"] != false || m["reason"] != "forbidden by policy" {
		t.Fatalf("plan_write returned %#v, want refusal", out)
	}
	if !asked {
		t.Error("plan_write did not call AskToRun with PurposePlan")
	}
	if measured {
		t.Error("plan_write still invoked MeasureWrite after refusal")
	}
}
