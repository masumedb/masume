package questions_test

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/questions"
)

func TestAnAnswerContinuesTheFlowThatAsked(t *testing.T) {
	workspace := app.NewWorkspace()
	answered := ""
	asked := workspace.Ask(0, app.Question{Kind: app.ConfirmQuestion, Title: "quit"}, func(answer app.Answer) app.Outcome {
		answered = answer.Choice
		return app.Outcome{Done: true}
	})
	if asked.Question == nil {
		t.Fatalf("the flow asked %+v", asked)
	}

	outcome := questions.NewService(workspace).Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !outcome.Done || answered != app.AnswerYes {
		t.Errorf("the answer returned %+v after the choice %q", outcome, answered)
	}
}
