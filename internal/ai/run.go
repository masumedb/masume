package ai

import (
	"context"
	"strconv"

	"github.com/masumedb/masume/internal/core"
)

// Chat execution sends tool results to the model until the model stops requesting tools or reaches the step limit.

// RunHooks are the callbacks the caller gets during a run.
type RunHooks struct {
	// StartTextBlock reports that a block of text follows an earlier block.
	StartTextBlock func()
	AppendText     func(delta string)
	// StartToolStep reports the call that starts, and FinishToolStep reports its end.
	StartToolStep  func(id, label string)
	FinishToolStep func(id string)
	// CallTool runs one call of the catalogue and returns its result as JSON text.
	CallTool func(ctx context.Context, name string, input map[string]any) string
	// AskPermission asks the user whether one action of an agent may run. Only an agent
	// with a tool loop of its own asks; the tool loop of masume confirms a write itself.
	AskPermission func(ctx context.Context, title, detail string) bool
	LogEvent      func(message string)
}

// RunResult is the result of a whole run.
type RunResult struct {
	// ReceivedChars is the received text character count.
	ReceivedChars int
	FinishReason  string
	Usage         Usage
}

// RunChat sends a question and executes requested tools until completion, cancellation, or the step limit.
func RunChat(
	ctx context.Context, model Model, request Request, maxSteps int, hooks RunHooks,
) (RunResult, error) {
	result := RunResult{FinishReason: FinishUnknown}
	messages := append([]Message{}, request.Messages...)

	for range maxSteps {
		asked := request
		asked.Messages = messages

		answer, err := model.Stream(ctx, asked, func(event Event) {
			// Ignore text events after cancellation.
			if ctx.Err() != nil {
				return
			}
			switch event.Kind {
			case EventTextStart:
				hooks.StartTextBlock()
			case EventTextDelta:
				result.ReceivedChars += len([]rune(event.Text))
				hooks.AppendText(event.Text)
			}
		})
		result.Usage = addUsage(result.Usage, answer.Usage)
		if err != nil {
			return result, err
		}
		result.FinishReason = answer.FinishReason
		if len(answer.Calls) == 0 || ctx.Err() != nil {
			return result, nil
		}

		answers := make([]ToolAnswer, 0, len(answer.Calls))
		for _, call := range answer.Calls {
			answers = append(answers, runOneCall(ctx, call, hooks))
			if ctx.Err() != nil {
				return result, nil
			}
		}
		messages = append(messages,
			Message{Role: RoleAssistant, Text: answer.Text, Calls: answer.Calls},
			Message{Role: RoleUser, Answers: answers})
	}
	return result, nil
}

// runOneCall runs one call and reports it as a step of the reply.
func runOneCall(ctx context.Context, call ToolCall, hooks RunHooks) ToolAnswer {
	hooks.StartToolStep(call.ID, DescribeToolActivity(call.Name, call.Input))
	hooks.LogEvent("> tool " + call.Name + " " + core.CutForLog(call.Arguments))

	var output string
	if call.ParseError != "" {
		output = EncodeToolOutput(map[string]any{
			"error": "invalid tool arguments JSON: " + call.ParseError,
		})
	} else {
		output = hooks.CallTool(ctx, call.Name, call.Input)
	}
	hooks.FinishToolStep(call.ID)
	hooks.LogEvent("< tool " + call.Name + " " + core.CutForLog(output))
	return ToolAnswer{CallID: call.ID, Name: call.Name, Output: output}
}

// addUsage adds the token count of a step to the total of the run.
func addUsage(total, step Usage) Usage {
	return Usage{
		InputTokens:       total.InputTokens + step.InputTokens,
		OutputTokens:      total.OutputTokens + step.OutputTokens,
		CachedInputTokens: total.CachedInputTokens + step.CachedInputTokens,
	}
}

// FindEmptyReplyProblem describes an empty reply with an abnormal finish reason.
func FindEmptyReplyProblem(received int, finishReason string, maxSteps int) string {
	if received > 0 {
		return ""
	}
	// A run that stops at a tool call without text reached the step limit.
	if finishReason == FinishToolCalls {
		limit := "its step limit"
		if maxSteps > 0 {
			limit = "the limit of " + strconv.Itoa(maxSteps) + " steps"
		}
		return "the model reached " + limit + " without a text reply; " +
			"ask a more specific question or try again"
	}
	// No error and no text: the model stopped early, often at a content filter.
	if finishReason != FinishStop {
		return "the model returned no text (" + finishReason + ")"
	}
	return ""
}
