package app_test

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
)

// fakeFlow asks one question of each kind in a row and records every answer.
type fakeFlow struct {
	workspace    *app.Workspace
	connectionID int
	answers      []app.Answer
}

func (flow *fakeFlow) start() app.Outcome {
	return flow.workspace.Ask(flow.connectionID, app.Question{
		Kind: app.ConfirmQuestion, Title: "close connection", Body: "Close the connection?",
		Choices: []app.QuestionChoice{{ID: "yes", Label: "close connection"}, {ID: "no", Label: "cancel"}},
	}, flow.continueAfterConfirm)
}

func (flow *fakeFlow) continueAfterConfirm(answer app.Answer) app.Outcome {
	flow.answers = append(flow.answers, answer)
	if answer.Choice != "yes" {
		return app.Outcome{}
	}
	return flow.workspace.Ask(flow.connectionID, app.Question{
		Kind: app.ChoiceQuestion, Title: "quit",
		Choices: []app.QuestionChoice{
			{ID: "discard", Label: "quit and discard"},
			{ID: "rollBack", Label: "roll back and quit"},
			{ID: "keep", Label: "keep working"},
		},
	}, flow.continueAfterChoice)
}

func (flow *fakeFlow) continueAfterChoice(answer app.Answer) app.Outcome {
	flow.answers = append(flow.answers, answer)
	return flow.workspace.Ask(flow.connectionID, app.Question{
		Kind: app.FormQuestion, Title: "export",
		Fields: []app.QuestionField{
			{ID: "path", Label: "file"},
			{ID: "format", Label: "format", Value: "csv", Options: []string{"csv", "json"}},
		},
	}, flow.continueAfterForm)
}

func (flow *fakeFlow) continueAfterForm(answer app.Answer) app.Outcome {
	flow.answers = append(flow.answers, answer)
	return flow.workspace.Ask(flow.connectionID, app.Question{
		Kind: app.WritePlanQuestion, Title: "write plan",
		Plan: []app.PlanRow{{Label: "rows", Value: "3"}, {Label: "undo", Value: "kept"}},
		Choices: []app.QuestionChoice{
			{ID: "run", Label: "update"}, {ID: "cancel", Label: "cancel"},
		},
	}, flow.continueAfterPlan)
}

func (flow *fakeFlow) continueAfterPlan(answer app.Answer) app.Outcome {
	flow.answers = append(flow.answers, answer)
	return flow.workspace.Ask(flow.connectionID, app.Question{
		Kind: app.PasswordQuestion, Title: "password",
		Fields: []app.QuestionField{{ID: "password", Label: "password", Secret: true}},
	}, flow.continueAfterPassword)
}

func (flow *fakeFlow) continueAfterPassword(answer app.Answer) app.Outcome {
	flow.answers = append(flow.answers, answer)
	return app.Outcome{Notice: "done with " + answer.Values["password"]}
}

func TestAnswerContinuesAFlowThroughEveryQuestionKind(t *testing.T) {
	workspace := app.NewWorkspace()
	connectionID := workspace.AddConnection(&app.Connection{})
	flow := &fakeFlow{workspace: workspace, connectionID: connectionID}

	outcome := flow.start()
	replies := []struct {
		kind   app.QuestionKind
		answer app.Answer
	}{
		{app.ConfirmQuestion, app.Answer{Choice: "yes"}},
		{app.ChoiceQuestion, app.Answer{Choice: "rollBack"}},
		{app.FormQuestion, app.Answer{Values: map[string]string{"path": "out.csv", "format": "json"}}},
		{app.WritePlanQuestion, app.Answer{Choice: "run"}},
		{app.PasswordQuestion, app.Answer{Values: map[string]string{"password": "secret"}}},
	}
	seen := map[int]bool{}
	for _, reply := range replies {
		if outcome.Question == nil {
			t.Fatalf("the flow ended before the %s question", reply.kind)
		}
		question := *outcome.Question
		if question.Kind != reply.kind {
			t.Fatalf("the flow asked a %s question, wanted %s", question.Kind, reply.kind)
		}
		if question.Connection != connectionID || seen[question.ID] || question.ID == 0 {
			t.Fatalf("question %+v has a reused ID or the wrong connection", question)
		}
		seen[question.ID] = true
		pending, found := workspace.FindPendingQuestion(connectionID)
		if !found || pending.ID != question.ID {
			t.Fatalf("the pending question is %+v, wanted ID %d", pending, question.ID)
		}
		outcome = workspace.Answer(question.ID, reply.answer)
	}
	if outcome.Question != nil || outcome.Notice != "done with secret" {
		t.Fatalf("the flow ended with %+v", outcome)
	}
	if len(flow.answers) != len(replies) {
		t.Fatalf("the flow recorded %d answers, wanted %d", len(flow.answers), len(replies))
	}
	if flow.answers[2].Values["format"] != "json" {
		t.Errorf("the form answer reads %v", flow.answers[2].Values)
	}
	if _, found := workspace.FindPendingQuestion(connectionID); found {
		t.Error("a question is still pending after the flow ended")
	}
}

func TestAnswerStopsAFlowWhenTheUserCancels(t *testing.T) {
	workspace := app.NewWorkspace()
	flow := &fakeFlow{workspace: workspace, connectionID: workspace.AddConnection(&app.Connection{})}
	asked := flow.start()
	outcome := workspace.Answer(asked.Question.ID, app.Answer{Choice: "no"})
	if outcome != (app.Outcome{}) || len(flow.answers) != 1 {
		t.Errorf("a cancelled flow returned %+v after %d answers", outcome, len(flow.answers))
	}
}

func TestAskReturnsThePendingQuestionOfTheConnection(t *testing.T) {
	workspace := app.NewWorkspace()
	connectionID := workspace.AddConnection(&app.Connection{})
	first := workspace.Ask(connectionID, app.Question{Kind: app.ConfirmQuestion, Title: "first"},
		func(app.Answer) app.Outcome { return app.Outcome{Notice: "first"} })
	second := workspace.Ask(connectionID, app.Question{Kind: app.ConfirmQuestion, Title: "second"},
		func(app.Answer) app.Outcome { return app.Outcome{Notice: "second"} })
	if second.Question == nil || second.Question.ID != first.Question.ID || second.Question.Title != "first" {
		t.Fatalf("the second ask returned %+v, wanted the pending question", second.Question)
	}
	if outcome := workspace.Answer(first.Question.ID, app.Answer{}); outcome.Notice != "first" {
		t.Errorf("the answer continued %q, wanted the first flow", outcome.Notice)
	}
}

func TestEachConnectionHasItsOwnPendingQuestion(t *testing.T) {
	workspace := app.NewWorkspace()
	firstID := workspace.AddConnection(&app.Connection{})
	secondID := workspace.AddConnection(&app.Connection{})
	first := workspace.Ask(firstID, app.Question{Kind: app.ConfirmQuestion},
		func(app.Answer) app.Outcome { return app.Outcome{Notice: "first"} })
	second := workspace.Ask(secondID, app.Question{Kind: app.ConfirmQuestion},
		func(app.Answer) app.Outcome { return app.Outcome{Notice: "second"} })
	if first.Question.ID == second.Question.ID {
		t.Fatal("two connections share one question")
	}
	if outcome := workspace.Answer(second.Question.ID, app.Answer{}); outcome.Notice != "second" {
		t.Errorf("the answer continued %q", outcome.Notice)
	}
	if _, found := workspace.FindPendingQuestion(firstID); !found {
		t.Error("the answer to the second connection dropped the question of the first")
	}
}

func TestAStaleAnswerContinuesNothing(t *testing.T) {
	workspace := app.NewWorkspace()
	connectionID := workspace.AddConnection(&app.Connection{})
	calls := 0
	asked := workspace.Ask(connectionID, app.Question{Kind: app.ConfirmQuestion},
		func(app.Answer) app.Outcome { calls++; return app.Outcome{} })

	workspace.Answer(asked.Question.ID, app.Answer{Choice: "yes"})
	if outcome := workspace.Answer(asked.Question.ID, app.Answer{Choice: "yes"}); outcome != (app.Outcome{}) {
		t.Errorf("a second answer returned %+v", outcome)
	}
	if calls != 1 {
		t.Errorf("the continuation ran %d times, wanted once", calls)
	}
	if outcome := workspace.Answer(asked.Question.ID+100, app.Answer{}); outcome != (app.Outcome{}) {
		t.Errorf("an unknown question returned %+v", outcome)
	}
}

func TestDropQuestionForgetsThePendingQuestionOfTheWorkspace(t *testing.T) {
	workspace := app.NewWorkspace()
	asked := workspace.Ask(0, app.Question{Kind: app.ConfirmQuestion, Title: "first"},
		func(app.Answer) app.Outcome {
			t.Error("the continuation of a dropped question ran")
			return app.Outcome{}
		})

	workspace.DropQuestion(0)

	if outcome := workspace.Answer(asked.Question.ID, app.Answer{Choice: "yes"}); outcome != (app.Outcome{}) {
		t.Errorf("an answer to a dropped question returned %+v", outcome)
	}
	again := workspace.Ask(0, app.Question{Kind: app.ConfirmQuestion, Title: "second"},
		func(app.Answer) app.Outcome { return app.Outcome{} })
	if again.Question == nil || again.Question.Title != "second" {
		t.Errorf("the next ask returned %+v, wanted the new question", again.Question)
	}
}

func TestClosingAConnectionDropsItsQuestion(t *testing.T) {
	workspace := app.NewWorkspace()
	connectionID := workspace.AddConnection(&app.Connection{})
	asked := workspace.Ask(connectionID, app.Question{Kind: app.PasswordQuestion},
		func(app.Answer) app.Outcome {
			t.Error("the continuation of a closed connection ran")
			return app.Outcome{}
		})
	workspace.RemoveConnection(connectionID)
	if outcome := workspace.Answer(asked.Question.ID, app.Answer{}); outcome != (app.Outcome{}) {
		t.Errorf("an answer to a closed connection returned %+v", outcome)
	}
	if outcome := workspace.Ask(connectionID, app.Question{}, nil); outcome.Question != nil {
		t.Error("a closed connection asked a question")
	}
}
