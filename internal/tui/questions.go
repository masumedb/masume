package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/activity"
	"github.com/masumedb/masume/internal/app/notebook"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/statement"
)

// serviceDoneMsg is the rest of a service command, which runs on the loop after the command
// returned.
type serviceDoneMsg struct {
	finish func() tea.Cmd
}

// runService runs a command of a service in a tea.Cmd, then finish on the loop with its
// result.
func runService[Result any](command func() Result, finish func(Result) tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		result := command()
		return serviceDoneMsg{finish: func() tea.Cmd { return finish(result) }}
	}
}

// runOutcome runs a command of a service in a tea.Cmd, and shows its outcome on a
// connection.
func (model *Model) runOutcome(
	connection *app.Connection, command func() app.Outcome, after func(app.Outcome) tea.Cmd,
) tea.Cmd {
	return runService(command, func(outcome app.Outcome) tea.Cmd {
		return model.showOutcome(connection, outcome, after)
	})
}

// showOutcome shows the problem or the notice of an outcome on a connection and draws its
// question as a card. An outcome with no question goes to after.
func (model *Model) showOutcome(
	connection *app.Connection, outcome app.Outcome, after func(app.Outcome) tea.Cmd,
) tea.Cmd {
	return model.showOutcomeWith(connection, outcome, after, func(command func() app.Outcome) tea.Cmd {
		return model.runOutcome(connection, command, after)
	})
}

// showOutcomeWith shows an outcome as showOutcome does. The answer to its question runs with
// dispatch.
func (model *Model) showOutcomeWith(
	connection *app.Connection, outcome app.Outcome, after func(app.Outcome) tea.Cmd,
	dispatch func(func() app.Outcome) tea.Cmd,
) tea.Cmd {
	if outcome.Problem != "" {
		connection.ShowError(outcome.Problem)
	} else if outcome.Notice != "" {
		connection.Show(outcome.Notice)
	}
	if question := outcome.Question; question != nil {
		workspace := model.workspace
		return model.openQuestion(connection, *question, func(answer app.Answer) tea.Cmd {
			return dispatch(func() app.Outcome { return workspace.Answer(question.ID, answer) })
		})
	}
	if after == nil {
		return nil
	}
	return after(outcome)
}

// openQuestion draws a question as a card of a connection. A card closed without an answer
// answers an empty choice. A question that no card draws is reported and answered with an
// empty choice.
func (model *Model) openQuestion(
	connection *app.Connection, question app.Question, answer func(app.Answer) tea.Cmd,
) tea.Cmd {
	if connectionState := model.readConnectionView(connection); connectionState.measuring {
		connectionState.measuring = false
		if !isMeasuringCard(connection.Overlay) {
			return answer(app.Answer{})
		}
	}
	title := " " + question.Title + " "
	switch question.Kind {
	case app.ConfirmQuestion:
		yes, _ := question.FindChoice(app.AnswerYes)
		no, _ := question.FindChoice(app.AnswerNo)
		open := connection.Open
		if question.Topic == app.OverwriteTopic || question.Topic == notebook.DeleteTopic ||
			question.Topic == activity.StopTopic {
			open = connection.OpenOver
		}
		open(app.Overlay{
			Kind: app.OverlayConfirm, Title: title, Body: question.Body,
			Yes: yes.Label, No: no.Label, Destructive: question.Destructive,
			Answers: app.OverlayAnswers{Answer: func(confirmed bool) app.AnswerCommand {
				choice := app.AnswerNo
				if confirmed {
					choice = app.AnswerYes
				}
				return carryAnswer(answer(app.Answer{Choice: choice}))
			}},
		})
		return nil
	case app.ChoiceQuestion:
		choices := make([]app.Choice, 0, len(question.Choices))
		for _, choice := range question.Choices {
			choices = append(choices, app.Choice{Key: choice.Key, MenuAction: app.MenuAction{
				ID: choice.ID, Label: choice.Label, Detail: choice.Detail,
				Destructive: choice.Destructive,
			}})
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayChoice, Title: title, Body: question.Body, Choices: choices,
			Answers: app.OverlayAnswers{ID: func(chosen string) app.AnswerCommand {
				return carryAnswer(answer(app.Answer{Choice: chosen}))
			}},
		})
		return nil
	case app.WritePlanQuestion:
		if question.WritePlan == nil {
			break
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayWritePlan, Plan: *question.WritePlan, Title: title,
			Answers: app.OverlayAnswers{Answer: func(confirmed bool) app.AnswerCommand {
				choice := app.AnswerNo
				if confirmed {
					choice = app.AnswerYes
				}
				return carryAnswer(answer(app.Answer{Choice: choice}))
			}},
		})
		return nil
	case app.FormQuestion:
		if len(question.Fields) != 1 {
			break
		}
		if question.Topic == run.ParametersTopic {
			model.openParameters(connection, question, answer)
			return nil
		}
		field := question.Fields[0]
		yes, _ := question.FindChoice(app.AnswerYes)
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptQuestion,
			Title: question.Title, Hint: question.Body, Placeholder: field.Label, Yes: yes.Label,
			Draft: app.NewEditorBuffer(field.Value, len(field.Value)),
			Answers: app.OverlayAnswers{
				ID: func(string) app.AnswerCommand { return carryAnswer(answer(app.Answer{})) },
				Text: func(written string) app.AnswerCommand {
					return carryAnswer(answer(app.Answer{
						Choice: app.AnswerYes, Values: map[string]string{field.ID: written}}))
				},
			},
		})
		return nil
	}
	connection.ShowError(format.DescribeQuestionNotShown(question.Title))
	return answer(app.Answer{})
}

// openParameters draws the question about the values of the `:name` marks as a structured
// form with a toggle to raw JSON.
func (model *Model) openParameters(
	connection *app.Connection, question app.Question, answer func(app.Answer) tea.Cmd,
) {
	field := question.Fields[0]
	names, values := parseParameterFields(field.Value)
	overlay := app.Overlay{
		Kind: app.OverlayParameters, Title: question.Title,
		ParamNames: names, ParamValues: values,
		Answers: app.OverlayAnswers{
			ID: func(string) app.AnswerCommand { return carryAnswer(answer(app.Answer{})) },
			Text: func(written string) app.AnswerCommand {
				return carryAnswer(answer(app.Answer{
					Choice: app.AnswerYes, Values: map[string]string{field.ID: written}}))
			},
		},
	}
	if len(names) > 0 {
		overlay.Field = 0
		overlay.Draft = app.NewEditorBuffer(values[0], len(values[0]))
		overlay.ContentRows = max(len(names)+1, 3)
	} else {
		overlay.ParamRaw = true
		overlay.Draft = app.NewEditorBuffer(field.Value, statement.FindFirstFormValue(field.Value))
		overlay.ContentRows = strings.Count(field.Value, "\n") + 1
	}
	connection.Open(overlay)
}
