package tui

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
)

func TestOnlyADestructiveQuestionIsDrawnAsAnError(t *testing.T) {
	model := buildOfflineModel(t, 140, 40)
	question := app.Overlay{
		Kind: app.OverlayConfirm, Title: " close connection ", Body: "Close it?",
		Yes: "close connection",
	}
	plain := model.renderConfirm(question, 60)
	question.Destructive = true
	destructive := model.renderConfirm(question, 60)
	if plain == destructive {
		t.Error("the plain question is drawn like the destructive one")
	}
	if stripEscapes(plain) != stripEscapes(destructive) {
		t.Error("the two questions differ in more than their colours")
	}
}
