package ai

import (
	"context"
	"strings"
	"testing"
)

func TestFindOpenCallResolvesParallelCallsByItemID(t *testing.T) {
	first := &openBlock{callID: "call_1", name: "list_tables"}
	second := &openBlock{callID: "call_2", name: "describe_table"}
	building := map[string]*openBlock{
		"fc_1": first,
		"fc_2": second,
	}
	got := findOpenCall(building, openaiStreamEvent{Type: "response.function_call_arguments.delta", ItemID: "fc_2", Delta: `{"table":"orders"}`})
	if got != second {
		t.Fatalf("findOpenCall returned %v, want second call", got)
	}
}

func TestInvalidToolArgumentsJSONReportsErrorWithoutCallingTool(t *testing.T) {
	call := readToolCall("call_1", "list_tables", `{"limit": `)
	if call.ParseError == "" {
		t.Fatal("expected ParseError for truncated JSON")
	}
	if call.Arguments != "{}" {
		t.Errorf("sanitized Arguments = %q, want \"{}\"", call.Arguments)
	}
	called := false
	answer := runOneCall(context.Background(), call, RunHooks{
		StartToolStep:  func(string, string) {},
		FinishToolStep: func(string) {},
		LogEvent:       func(string) {},
		CallTool: func(context.Context, string, map[string]any) string {
			called = true
			return "{}"
		},
	})
	if called {
		t.Error("CallTool was invoked despite invalid JSON arguments")
	}
	if !strings.Contains(answer.Output, "invalid tool arguments JSON") {
		t.Errorf("answer output = %q, want parse error", answer.Output)
	}
}
