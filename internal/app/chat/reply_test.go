package chat

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/ai"
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/chatrun"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/mcp"
)

// scriptedCall is one tool call of the scripted model.
type scriptedCall struct {
	tool  string
	input map[string]any
}

// scriptedResponder is a model that calls the tools in order and keeps every tool result.
type scriptedResponder struct {
	calls   []scriptedCall
	answers []string
}

func (responder *scriptedResponder) Describe() string { return "scripted" }

func (responder *scriptedResponder) Reply(
	ctx context.Context, _ ai.Request, hooks ai.RunHooks,
) (ai.RunResult, error) {
	for _, call := range responder.calls {
		hooks.StartToolStep(call.tool, call.tool)
		responder.answers = append(responder.answers, hooks.CallTool(ctx, call.tool, call.input))
		hooks.FinishToolStep(call.tool)
		if err := ctx.Err(); err != nil {
			return ai.RunResult{}, err
		}
	}
	hooks.AppendText("done")
	return ai.RunResult{ReceivedChars: len("done"), FinishReason: ai.FinishStop}, nil
}

// callRunQuery returns a run_query call of this statement.
func callRunQuery(sql string) scriptedCall {
	return scriptedCall{tool: "run_query", input: map[string]any{"sql": sql}}
}

// decodeToolAnswer reads one tool result as the model reads it.
func decodeToolAnswer(t *testing.T, text string) map[string]any {
	t.Helper()
	decoded := map[string]any{}
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		t.Fatalf("the tool result is not JSON: %v: %s", err, text)
	}
	return decoded
}

// liveChat is a chat service on a real connection of three orders.
type liveChat struct {
	workspace  *app.Workspace
	service    *Service
	id         int
	connection *app.Connection
}

// openLiveChat opens a SQLite connection of three orders with the access mode, which asks
// before every write and measures it.
func openLiveChat(t *testing.T, access cfg.AccessMode) liveChat {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: path, AccessMode: cfg.AccessWrite,
		PageSize: cfg.DefaultPageSize, Autocommit: true,
	}
	setup, err := engines.CreateAdapters().Open(context.Background(), profile, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"create table orders (id integer primary key, total_cents integer, status text)",
		"insert into orders (total_cents, status) values (4990, 'paid'), (1200, 'paid'), (99, 'cancelled')",
	} {
		if _, err := setup.RunQuery(context.Background(), statement, 10, nil); err != nil {
			t.Fatal(err)
		}
	}
	_ = setup.Close()
	profile.AccessMode, profile.ConfirmWrites, profile.WritePlan = access, cfg.ConfirmWrite, cfg.PlanUndo
	session, err := engines.CreateAdapters().Open(context.Background(), profile, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	workspace := app.NewWorkspace()
	workspace.SetConfig(cfg.LoadedConfig{Ai: cfg.AiConfig{
		Enabled: true, DefaultProvider: cfg.ProviderAnthropic, StatementTimeout: cfg.DefaultAiStatementTimeout,
		Providers: map[cfg.AiProviderID]cfg.AiProviderSettings{
			cfg.ProviderAnthropic: {Model: "claude", APIKey: "probe-key"},
		},
	}})
	connection := app.NewConnection(session, nil, true)
	id := workspace.AddConnection(connection)
	explorer.NewService(workspace).ReadCatalog(id, false)
	return liveChat{workspace: workspace, service: NewService(workspace), id: id, connection: connection}
}

// runScriptedChat asks the scripted model one question and calls answer each time the chat
// waits for a yes. It returns once the reply ended.
func (held liveChat) runScriptedChat(t *testing.T, responder *scriptedResponder, answer func()) ReplyView {
	t.Helper()
	held.service.openResponder = func(chatrun.Source, string, []mcp.Tool) (ai.Responder, func(), error) {
		return responder, func() {}, nil
	}
	changed := make(chan struct{}, 1)
	t.Cleanup(held.workspace.Subscribe(func(event app.Event) {
		if _, is := event.(app.ChatChanged); is {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}))
	replied := make(chan ReplyView, 1)
	go func() { replied <- held.service.Ask(held.id, "hold order 3", "", "") }()
	for {
		select {
		case reply := <-replied:
			return reply
		case <-changed:
			held.connection.Lock()
			waits := held.connection.Chat.Pending != nil
			held.connection.Unlock()
			if waits {
				answer()
			}
		}
	}
}

// readPending returns the statement the chat waits on.
func (held liveChat) readPending() chatrun.PendingRun {
	held.connection.Lock()
	defer held.connection.Unlock()
	return *held.connection.Chat.Pending
}

// answerRun answers the statement the chat waits on.
func (held liveChat) answerRun(allowed bool) {
	held.connection.Lock()
	askID := held.connection.Chat.PendingID
	held.connection.Unlock()
	held.service.AnswerRun(held.id, askID, allowed)
}

// readStatusOfOrder returns the status of one order.
func (held liveChat) readStatusOfOrder(t *testing.T, id int) string {
	t.Helper()
	answered, err := held.connection.Session.RunQuery(context.Background(),
		"select status from orders where id = "+strconv.Itoa(id), 10, nil)
	if err != nil || len(answered.Rows) != 1 {
		t.Fatalf("the row cannot be read: %v", err)
	}
	return core.FormatCell(answered.Rows[0][0], "text")
}

// The chat asks before a read as well, and the rows of the read go back to the model.
func TestTheChatReturnsTheRowsOfAnAllowedRead(t *testing.T) {
	held := openLiveChat(t, cfg.AccessWrite)
	responder := &scriptedResponder{calls: []scriptedCall{
		callRunQuery("select count(*) as paid from orders where status = 'paid'"),
	}}

	asked := 0
	reply := held.runScriptedChat(t, responder, func() {
		asked++
		pending := held.readPending()
		if !strings.Contains(pending.Summary, "is classified as read-only") || len(pending.Plan) != 0 {
			t.Errorf("the question reads %q with the plan %q", pending.Summary, pending.Plan)
		}
		held.answerRun(true)
	})

	if asked != 1 || !reply.Done {
		t.Errorf("the chat asked %d times and ended %+v", asked, reply)
	}
	answer := decodeToolAnswer(t, responder.answers[0])
	if answer["ran"] != true || answer["rowCount"] != float64(1) {
		t.Fatalf("the model reads %v", answer)
	}
	if rows := answer["rows"].([]any); rows[0].([]any)[0] != float64(2) {
		t.Errorf("the model reads the rows %v", rows)
	}
}

// A write shows its plan in the question. A no goes back to the model and writes nothing.
func TestTheChatWritesNothingTheUserRefuses(t *testing.T) {
	held := openLiveChat(t, cfg.AccessWrite)
	write := "update orders set status = 'held' where id = 3"
	responder := &scriptedResponder{calls: []scriptedCall{
		{tool: "plan_write", input: map[string]any{"sql": write}},
		callRunQuery(write),
	}}

	held.runScriptedChat(t, responder, func() {
		pending := held.readPending()
		if !strings.Contains(pending.Summary, "writes to the database") || pending.SQL != write {
			t.Errorf("the question reads %q for %q", pending.Summary, pending.SQL)
		}
		plan := strings.Join(pending.Plan, "\n")
		for _, wanted := range []string{"1 of 3 in orders", "status", "1 row to capture before the write"} {
			if !strings.Contains(plan, wanted) {
				t.Errorf("the plan does not hold %q:\n%s", wanted, plan)
			}
		}
		held.answerRun(false)
	})

	measured := decodeToolAnswer(t, responder.answers[0])
	if measured["measured"] != true || measured["rows"] != float64(1) || measured["table"] != "main.orders" {
		t.Errorf("the plan reads %v", measured)
	}
	refused := decodeToolAnswer(t, responder.answers[1])
	if refused["ran"] != false || refused["reason"] != chatrun.RefusedByUser {
		t.Errorf("the model reads %v", refused)
	}
	if status := held.readStatusOfOrder(t, 3); status != "cancelled" {
		t.Errorf("order 3 is %q after a no", status)
	}
	if held.connection.Undo != nil {
		t.Errorf("a refused write kept the undo %+v", held.connection.Undo)
	}
	parts := held.service.ReadChat(held.id).Messages[1].Parts
	if !strings.Contains(describeParts(parts), "ask:skip") {
		t.Errorf("the reply reads %s", describeParts(parts))
	}
}

// describeParts returns the kinds of the parts of a reply, with the answer of each ask.
func describeParts(parts []PartView) string {
	written := []string{}
	for _, part := range parts {
		written = append(written, part.Kind+":"+part.Answer)
	}
	return strings.Join(written, " ")
}

// A yes runs the write, and its undo goes back to the model and to the connection.
func TestTheChatRunsAnAllowedWriteAndKeepsItsUndo(t *testing.T) {
	held := openLiveChat(t, cfg.AccessWrite)
	write := "update orders set status = 'held' where id = 3"
	responder := &scriptedResponder{calls: []scriptedCall{callRunQuery(write)}}
	wrote := make(chan app.Event, 4)
	t.Cleanup(held.workspace.Subscribe(func(event app.Event) {
		if _, is := event.(app.ChatWrote); is {
			wrote <- event
		}
	}))

	held.runScriptedChat(t, responder, func() { held.answerRun(true) })

	answer := decodeToolAnswer(t, responder.answers[0])
	if answer["ran"] != true || answer["affected"] != float64(1) {
		t.Fatalf("the model reads %v", answer)
	}
	undo, _ := answer["undo"].([]any)
	if len(undo) != 1 || !strings.Contains(undo[0].(string), "'cancelled'") {
		t.Errorf("the model reads the undo %v", answer["undo"])
	}
	if status := held.readStatusOfOrder(t, 3); status != "held" {
		t.Errorf("order 3 is %q after a yes", status)
	}
	kept := held.connection.Undo
	if kept == nil || !kept.Undo.IsHeld() || kept.SQL != write {
		t.Fatalf("the connection keeps the undo %+v", kept)
	}
	if event := <-wrote; event.(app.ChatWrote).Connection != held.id {
		t.Errorf("the write reached %+v", event)
	}
}

// A read-only connection refuses a write before the user is asked, and writes nothing.
func TestTheChatRefusesAWriteOnAReadOnlyConnection(t *testing.T) {
	held := openLiveChat(t, cfg.AccessReadOnly)
	responder := &scriptedResponder{calls: []scriptedCall{
		callRunQuery("update orders set status = 'held' where id = 3"),
	}}

	held.runScriptedChat(t, responder, func() {
		t.Errorf("the chat asks %q on a read-only connection", held.readPending().Summary)
		held.answerRun(true)
	})

	answer := decodeToolAnswer(t, responder.answers[0])
	if answer["ran"] != false || !strings.Contains(answer["reason"].(string), "read-only") {
		t.Errorf("the model reads %v", answer)
	}
	if status := held.readStatusOfOrder(t, 3); status != "cancelled" {
		t.Errorf("order 3 is %q on a read-only connection", status)
	}
}

// An update with no WHERE clause is asked about as a write to every row.
func TestTheChatNamesAWriteToEveryRow(t *testing.T) {
	held := openLiveChat(t, cfg.AccessWrite)
	responder := &scriptedResponder{calls: []scriptedCall{callRunQuery("update orders set status = 'held'")}}

	held.runScriptedChat(t, responder, func() {
		pending := held.readPending()
		if !strings.Contains(pending.Summary, "has no WHERE clause and may affect every row") {
			t.Errorf("the question reads %q", pending.Summary)
		}
		if plan := strings.Join(pending.Plan, "\n"); !strings.Contains(plan, "3 of 3 in orders") ||
			!strings.Contains(plan, "every row") {
			t.Errorf("the plan reads:\n%s", plan)
		}
		held.answerRun(false)
	})

	for id := 1; id <= 3; id++ {
		if status := held.readStatusOfOrder(t, id); status == "held" {
			t.Errorf("order %d is held after a no", id)
		}
	}
}

// A reply stopped while a write waits refuses the write, keeps what arrived and ends idle.
func TestStoppingTheChatRefusesTheWriteThatWaits(t *testing.T) {
	held := openLiveChat(t, cfg.AccessWrite)
	responder := &scriptedResponder{calls: []scriptedCall{
		callRunQuery("update orders set status = 'held' where id = 3"),
	}}

	reply := held.runScriptedChat(t, responder, func() {
		if !held.service.StopReply(held.id) {
			t.Error("the stop found no reply")
		}
	})

	answer := decodeToolAnswer(t, responder.answers[0])
	if answer["ran"] != false || answer["reason"] != chatrun.RefusedByUser {
		t.Errorf("the model reads %v", answer)
	}
	if status := held.readStatusOfOrder(t, 3); status != "cancelled" {
		t.Errorf("order 3 is %q after the stop", status)
	}
	view := held.service.ReadChat(held.id)
	held.connection.Lock()
	notice, pending := held.connection.Chat.Notice, held.connection.Chat.Pending
	held.connection.Unlock()
	if reply.Done || view.Streaming || notice == "" || pending != nil {
		t.Errorf("the chat ends %+v with %q after %+v", view, notice, reply)
	}
}

// A tool the chat does not have is an error the model reads.
func TestTheChatReportsAnUnknownTool(t *testing.T) {
	held := openLiveChat(t, cfg.AccessWrite)
	responder := &scriptedResponder{calls: []scriptedCall{{tool: "drop_everything", input: map[string]any{}}}}

	held.runScriptedChat(t, responder, func() {
		t.Error("an unknown tool asks the user")
		held.answerRun(false)
	})

	answer := decodeToolAnswer(t, responder.answers[0])
	if answer["error"] != "no tool named drop_everything" {
		t.Errorf("the model reads %v", answer)
	}
}
