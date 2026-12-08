package run_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/format"
)

// answerValues answers a parameters question with the values as JSON.
func answerValues(workspace *app.Workspace, question *app.Question, values string) app.Outcome {
	return workspace.Answer(question.ID, app.Answer{
		Choice: app.AnswerYes, Values: map[string]string{run.ValuesField: values},
	})
}

func TestRunAsksForTheValuesOfEachStatementApart(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select name from items where id = :first; select name from items where id = :second")

	asked := run.NewService(workspace).RunAll(id, tab.ID)
	if asked.Question == nil || asked.Question.Topic != run.ParametersTopic {
		t.Fatalf("the run returned %+v", asked)
	}
	second := answerValues(workspace, asked.Question, `{"first": 1}`)
	if second.Question == nil || second.Question.Topic != run.ParametersTopic {
		t.Fatalf("the first answer returned %+v", second)
	}
	if field, _ := second.Question.FindField(run.ValuesField); !strings.Contains(field.Value, `"second"`) ||
		strings.Contains(field.Value, `"first"`) {
		t.Fatalf("the second question has the fields %+v", second.Question.Fields)
	}
	ran := answerValues(workspace, second.Question, `{"second": 5}`)

	if !ran.Done || len(tab.Results.Results()) != 2 {
		t.Fatalf("the second answer returned %+v", ran)
	}
	if cells := readCells(t, tab); !slices.Equal(cells, []string{"a"}) {
		t.Errorf("the first statement read %q", cells)
	}
	tab.Results.SelectResult(1)
	if cells := readCells(t, tab); !slices.Equal(cells, []string{"e"}) {
		t.Errorf("the second statement read %q", cells)
	}
}

func TestTheParametersQuestionAnswers(t *testing.T) {
	for _, test := range []struct {
		name    string
		choice  string
		values  string
		problem bool
	}{
		{"a cancel runs nothing", "", "", false},
		{"values that are not JSON are a problem", app.AnswerYes, "{not json", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			workspace, id, _, tab := openWorkspace(t, nil)
			writeEditor(tab, "select name from items where id = :id")

			asked := run.NewService(workspace).Run(id, tab.ID)
			if asked.Question == nil {
				t.Fatalf("the run returned %+v", asked)
			}
			answered := workspace.Answer(asked.Question.ID, app.Answer{
				Choice: test.choice, Values: map[string]string{run.ValuesField: test.values},
			})

			if answered.Done || (answered.Problem != "") != test.problem || len(tab.Results.Results()) != 0 {
				t.Errorf("the answer returned %+v with %d results", answered, len(tab.Results.Results()))
			}
		})
	}
}

func TestTheWritePlanQuestionAnswers(t *testing.T) {
	for _, test := range []struct {
		name   string
		choice string
		rows   string
	}{
		{"a yes writes", app.AnswerYes, "4"},
		{"a no writes nothing", app.AnswerNo, "5"},
		{"a cancel writes nothing", "", "5"},
	} {
		t.Run(test.name, func(t *testing.T) {
			workspace, id, _, tab := openWorkspace(t, func(profile *cfg.Profile) {
				profile.WritePlan, profile.UndoRows = cfg.PlanUndo, cfg.DefaultUndoRows
			})
			writeEditor(tab, "delete from items where id = 2")
			service := run.NewService(workspace)

			asked := service.Run(id, tab.ID)
			if asked.Question == nil || asked.Question.Kind != app.WritePlanQuestion {
				t.Fatalf("the run returned %+v", asked)
			}
			answered := workspace.Answer(asked.Question.ID, app.Answer{Choice: test.choice})
			if answered.Done != (test.choice == app.AnswerYes) {
				t.Errorf("the answer returned %+v", answered)
			}

			writeEditor(tab, "select count(*) from items")
			service.Run(id, tab.ID)
			if cells := readCells(t, tab); !slices.Equal(cells, []string{test.rows}) {
				t.Errorf("the table holds %q rows", cells)
			}
		})
	}
}

func TestAWriteThatCannotBeMeasuredAsksThePlainQuestion(t *testing.T) {
	workspace, id, connection, tab := openWorkspace(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.ConfirmWrites = cfg.PlanUndo, cfg.ConfirmWrite
	})
	connection.Catalog.Tables = nil
	writeEditor(tab, "delete from items where id = 2")
	events := recordEvents(t, workspace)

	asked := run.NewService(workspace).Run(id, tab.ID)

	if asked.Question == nil || asked.Question.Kind != app.ConfirmQuestion || !asked.Question.Destructive {
		t.Fatalf("the run returned %+v", asked)
	}
	if topics := listTopics(events("writeMeasuring")); !slices.Equal(topics, []string{"writeMeasuring"}) {
		t.Errorf("the measure published %q", topics)
	}
}

func TestTheEventsOfAPlannedWrite(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.UndoRows = cfg.PlanUndo, cfg.DefaultUndoRows
	})
	writeEditor(tab, "delete from items where id = 2")
	events := recordEvents(t, workspace)

	asked := run.NewService(workspace).Run(id, tab.ID)
	workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	want := []string{"writeMeasuring", "runStarted", "statementAnswered"}
	if topics := listTopics(events("statementAnswered")); !slices.Equal(topics, want) {
		t.Errorf("the write published %q, wanted %q", topics, want)
	}
}

func TestAStatementThatChangesTheCatalogPublishesIt(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.ConfirmWrites = cfg.PlanOff, cfg.ConfirmOff
	})
	writeEditor(tab, "create table others (id integer)")
	events := recordEvents(t, workspace)

	run.NewService(workspace).Run(id, tab.ID)

	held := events("catalogChanged")
	want := []string{"runStarted", "statementAnswered", "catalogChanged"}
	if topics := listTopics(held); !slices.Equal(topics, want) {
		t.Fatalf("the statement published %q, wanted %q", topics, want)
	}
	if changed := held[2].(app.CatalogChanged); changed.Connection != id {
		t.Errorf("the catalog of connection %d changed, wanted %d", changed.Connection, id)
	}
}

func TestExplainAsksForTheValuesOfTheMarks(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select name from items where id = :id")

	asked := run.NewService(workspace).Explain(id, tab.ID, false)
	if asked.Question == nil || asked.Question.Topic != run.ParametersTopic {
		t.Fatalf("the plan returned %+v", asked)
	}
	explained := answerValues(workspace, asked.Question, `{"id": 1}`)

	if !explained.Done || tab.ViewData.Kind != app.DataPlan {
		t.Errorf("the answer returned %+v with the pane %q", explained, tab.ViewData.Kind)
	}
}

func TestCancelStopsTheRunningStatement(t *testing.T) {
	workspace, id, connection, tab := openWorkspace(t, nil)
	writeEditor(tab, "select name from items")
	service := run.NewService(workspace)
	session := gateReads(connection)

	ran := make(chan app.Outcome, 1)
	go func() { ran <- service.Run(id, tab.ID) }()
	<-session.entered
	cancelled := service.Cancel(id, tab.ID)
	close(session.gate)

	if cancelled.Notice != format.CancelSent || !cancelled.Done {
		t.Errorf("the cancel returned %+v", cancelled)
	}
	<-ran
	if state := tab.Results.State(); state.Kind != app.QueryFailed {
		t.Errorf("the cancelled statement is %q", state.Kind)
	}
}
