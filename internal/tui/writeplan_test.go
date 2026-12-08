package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/writeplan"
)

// undoingSession records the statements the undo applied.
type undoingSession struct {
	*offlineSession
	applied []db.Change
	problem error
}

func (session *undoingSession) ApplyChanges(_ context.Context, changes []db.Change) error {
	if session.problem != nil {
		return session.problem
	}
	session.applied = append(session.applied, changes...)
	return nil
}

// buildPlannedModel answers a model whose connection measures a write before it runs.
func buildPlannedModel(t *testing.T) (*Model, *app.Connection, *undoingSession) {
	t.Helper()
	model := buildOfflineModel(t, 120, 40)
	connection := model.Active()
	session := &undoingSession{offlineSession: connection.Session.(*offlineSession)}
	session.profile.WritePlan = cfg.PlanUndo
	session.profile.UndoRows = cfg.DefaultUndoRows
	session.capabilities = core.Capabilities{SortsRead: true, PlansWrites: true}
	connection.Session = session
	return model, connection, session
}

// buildTestUndo answers an undo of one row of orders.
func buildTestUndo() writeplan.Undo {
	return writeplan.Undo{
		Table: db.TableRef{Schema: "public", Name: "orders"},
		Rows:  1,
		Changes: []db.Change{{
			Description: "put status of one row of orders back",
			Display:     `update "public"."orders" set "status" = $1 where "id" = $2`,
		}},
		Display: []string{`update "public"."orders" set "status" = 'open' where "id" = 1`},
	}
}

// buildTestPlan answers a measured write over a quarter of a relation.
func buildTestPlan() writeplan.Plan {
	return writeplan.Plan{
		SQL:     "update orders set status = 'sent' where status = 'open'",
		Kind:    "update",
		Table:   db.TableRef{Schema: "public", Name: "orders"},
		Columns: []string{"status"},
		Rows:    3, HasRows: true, Total: 12, HasTotal: true,
		Cascades: []writeplan.Cascade{{Reason: "trigger t_order_audit", Table: "orders"}},
		Undo: writeplan.UndoPlan{
			Kept: true, Rows: 1, Table: db.TableRef{Schema: "public", Name: "orders"},
		},
	}
}

func TestAWriteThatCannotBeMeasuredKeepsThePlainQuestion(t *testing.T) {
	model, connection, _ := buildPlannedModel(t)
	tab := connection.Active()
	tab.Editor = app.NewEditorBuffer("delete from orders using lines where lines.id = orders.line", 0)

	model.finishStep(model.runStatementAtCursor(connection, tab))

	if model.Active().Overlay.Kind != app.OverlayConfirm {
		t.Fatalf("the card is %q, wanted the plain question",
			model.Active().Overlay.Kind)
	}
}

// The plan takes the place of the card that said it was measured. A plan that arrives after
// the reader closed that card is not drawn, and its question is cancelled.
func TestThePlanIsDrawnOverTheLineThatSaidItWasMeasured(t *testing.T) {
	model, connection, _ := buildPlannedModel(t)
	plan := app.BuildWritePlanView(buildTestPlan())
	question := app.Question{Kind: app.WritePlanQuestion, Title: "write plan · offline", WritePlan: &plan}
	measuring := app.Overlay{Kind: app.OverlayMessage, Title: measuringPlanTitle, Body: "measuring…"}

	model.readConnectionView(connection).measuring = true
	connection.Overlay = measuring
	model.openQuestion(connection, question, func(app.Answer) tea.Cmd { return nil })
	if model.Active().Overlay.Kind != app.OverlayWritePlan {
		t.Fatalf("the card is %q", model.Active().Overlay.Kind)
	}

	model.readConnectionView(connection).measuring = true
	connection.Overlay = app.Overlay{}
	cancelled := false
	model.openQuestion(connection, question, func(answer app.Answer) tea.Cmd {
		cancelled = answer.Choice == ""
		return nil
	})
	if model.Active().Overlay.IsOpen() || !cancelled {
		t.Errorf("a closed card was drawn again as %q", model.Active().Overlay.Kind)
	}
}

func TestThePlanCardSaysWhatTheWriteDoes(t *testing.T) {
	model, connection, _ := buildPlannedModel(t)
	connection.Overlay = app.Overlay{
		Kind: app.OverlayWritePlan, Title: " write plan ", Plan: app.BuildWritePlanView(buildTestPlan()),
	}

	drawn := stripStyles(model.renderWritePlan(connection.Overlay, 100))
	for _, said := range []string{
		"3 of 12 in orders", "status", "t_order_audit", "1 row to capture", "update 3 rows", "cancel",
	} {
		if !strings.Contains(drawn, said) {
			t.Errorf("the card says nothing of %q:\n%s", said, drawn)
		}
	}
}

func TestTheUndoIsOfferedAndRun(t *testing.T) {
	model, connection, session := buildPlannedModel(t)
	connection.KeepUndo(0, buildTestUndo(), "update orders set status = 'sent'", time.Now())

	model.finishStep(model.undoLastWrite(connection))
	overlay := model.Active().Overlay
	if overlay.Kind != app.OverlayConfirm {
		t.Fatalf("the card is %q, wanted the question", overlay.Kind)
	}
	if !strings.Contains(overlay.Body, "orders") {
		t.Errorf("the question reads:\n%s", overlay.Body)
	}

	finishAnswer(model, overlay.Answers.Answer(true))
	if len(session.applied) != 1 {
		t.Fatalf("the undo applied %d changes", len(session.applied))
	}
	if model.Active().Undo != nil {
		t.Error("the undo was kept after it ran")
	}
}

func TestNothingIsUndoneWithoutAWriteThatKeptOne(t *testing.T) {
	model, connection, session := buildPlannedModel(t)
	model.finishStep(model.undoLastWrite(connection))

	if model.Active().Overlay.IsOpen() {
		t.Error("a card was opened with no undo to run")
	}
	if len(session.applied) != 0 {
		t.Error("statements were applied with no undo to run")
	}
}

// buildBlockedPlan returns a delete that rows of public.order_items block.
func buildBlockedPlan() writeplan.Plan {
	plan := buildTestPlan()
	plan.Kind = "delete"
	plan.SQL = "delete from orders where status = 'open'"
	plan.Blockers = []writeplan.Cascade{{
		Reason: "on delete no action", Table: "public.order_items", Rows: 3000, HasRows: true,
		Relation:    db.TableRef{Schema: "public", Name: "order_items"},
		Referencing: `"order_id" in (select "id" from "public"."orders")`,
	}}
	return plan
}

// readCardButtons returns the actions of the buttons on this frame row, left to right.
func readCardButtons(model *Model, row int) []keymap.ActionID {
	actions := []keymap.ActionID{}
	for _, held := range model.layout.buttons {
		if held.row == row {
			actions = append(actions, held.action)
		}
	}
	return actions
}

func TestABlockedWriteLeadsWithTheBlockingRows(t *testing.T) {
	model, connection, _ := buildPlannedModel(t)
	connection.Overlay = app.Overlay{
		Kind: app.OverlayWritePlan, Title: " write plan ", Plan: app.BuildWritePlanView(buildBlockedPlan()),
	}
	frame := strings.Split(model.render(), "\n")
	drawn := stripStyles(strings.Join(frame[:model.layout.hintRow], "\n"))

	for _, said := range []string{
		"This delete will fail",
		"3,000 rows in public.order_items still reference these rows (on delete no action).",
		"show the blocking rows", "delete anyway",
	} {
		if !strings.Contains(drawn, said) {
			t.Errorf("the card says nothing of %q:\n%s", said, drawn)
		}
	}
	if strings.Count(drawn, "cancel") != 1 {
		t.Errorf("the card shows cancel %d times:\n%s", strings.Count(drawn, "cancel"), drawn)
	}

	show, found := findCardButton(model, keymap.ActionChooseRow)
	if !found {
		t.Fatal("the card has no button that shows the blocking rows")
	}
	got := readCardButtons(model, show.row)
	wanted := []keymap.ActionID{keymap.ActionChooseRow, keymap.ActionAnswerYes, keymap.ActionClose}
	if !slices.Equal(got, wanted) {
		t.Errorf("the buttons are %v, wanted %v", got, wanted)
	}
}

func TestAPlanWithoutABlockerLeadsWithRun(t *testing.T) {
	model, connection, _ := buildPlannedModel(t)
	connection.Overlay = app.Overlay{
		Kind: app.OverlayWritePlan, Title: " write plan ", Plan: app.BuildWritePlanView(buildTestPlan()),
	}
	model.render()

	run, found := findCardButton(model, keymap.ActionAnswerYes)
	if !found {
		t.Fatal("the card has no run button")
	}
	got := readCardButtons(model, run.row)
	if !slices.Equal(got, []keymap.ActionID{keymap.ActionAnswerYes, keymap.ActionClose}) {
		t.Errorf("the buttons are %v", got)
	}
}

func TestEnterOpensTheRowsThatBlockTheWrite(t *testing.T) {
	model, connection, _ := buildPlannedModel(t)
	connection.Catalog.Tables = []db.TableRef{
		{Schema: "public", Name: "orders", Kind: db.RelationTable},
		{Schema: "public", Name: "order_items", Kind: db.RelationTable},
	}
	plan := app.BuildWritePlanView(buildBlockedPlan())
	connection.Overlay = app.Overlay{
		Kind: app.OverlayWritePlan, Title: " write plan ", Plan: plan,
	}
	model.render()

	model.readKey(tea.Key{Code: tea.KeyEnter})

	if connection.Overlay.IsOpen() {
		t.Fatalf("the card %q is still open", connection.Overlay.Kind)
	}
	tab := connection.Active()
	if tab.Kind != app.TabTable || tab.Table.Name != "order_items" {
		t.Fatalf("the active tab is %q %q", tab.Kind, tab.Table.Name)
	}
	if len(tab.Filter) != 1 || tab.Filter[0].Text != plan.Blocker.Referencing {
		t.Errorf("the tab filters with %+v", tab.Filter)
	}
	if model.readTabView(tab).focus != app.PaneResult {
		t.Errorf("the focus is on %q, wanted the result", model.readTabView(tab).focus)
	}
}
