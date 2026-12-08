package chat_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/chat"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/chatrun"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/hist"
)

// buildEvent returns one event of a stream.
func buildEvent(name, data string) string {
	return "event: " + name + "\ndata: " + data + "\n\n"
}

// answerStream is a reply of Anthropic that writes one line of text.
var answerStream = buildEvent("message_start",
	`{"type":"message_start","message":{"usage":{"input_tokens":30,"output_tokens":1,`+
		`"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`) +
	buildEvent("content_block_start",
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`) +
	buildEvent("content_block_delta",
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Two tables."}}`) +
	buildEvent("content_block_stop", `{"type":"content_block_stop","index":0}`) +
	buildEvent("message_delta",
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`) +
	buildEvent("message_stop", `{"type":"message_stop"}`)

// serveAnswer returns the address of a server that answers every request with the stream.
func serveAnswer(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("content-type", "text/event-stream")
		_, _ = writer.Write([]byte(answerStream))
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// openWorkspace returns a workspace with a history store and one SQLite connection.
func openWorkspace(t *testing.T) (*app.Workspace, int, *app.Connection) {
	t.Helper()
	directory := t.TempDir()
	path := filepath.Join(directory, "shop.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := engines.CreateAdapters().Open(context.Background(), cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: path, AccessMode: cfg.AccessWrite, Autocommit: true,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	store, err := hist.Open(filepath.Join(directory, "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	workspace := app.NewClientWorkspace(cli.Client{History: store})
	connection := app.NewConnection(session, nil, false)
	return workspace, workspace.AddConnection(connection), connection
}

// useProvider points the chat at a provider that answers from the address.
func useProvider(workspace *app.Workspace, address string) {
	workspace.SetConfig(cfg.LoadedConfig{Ai: cfg.AiConfig{
		Enabled: true, DefaultProvider: cfg.ProviderAnthropic,
		Providers: map[cfg.AiProviderID]cfg.AiProviderSettings{
			cfg.ProviderAnthropic: {Model: "claude", APIKey: "probe-key", BaseURL: address},
		},
	}})
}

func TestAskWritesTheReplyAndKeepsTheConversation(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	useProvider(workspace, serveAnswer(t))
	service := chat.NewService(workspace)

	reply := service.Ask(id, "  how many tables?  ", "select 1", "")

	if !reply.Sent || !reply.Done || reply.Problem != "" {
		t.Fatalf("the question returned %+v", reply)
	}
	view := service.ReadChat(id)
	if len(view.Messages) != 2 || view.Messages[0].Parts[0].Text != "how many tables?" ||
		view.Messages[1].Parts[0].Text != "Two tables." {
		t.Fatalf("the conversation reads %+v", view.Messages)
	}
	if view.Streaming || view.Problem != "" || view.Usage == "" {
		t.Errorf("the chat reads %+v", view)
	}
	listed := service.ListConversations(id)
	if len(listed) != 1 || listed[0].Turns != 2 || connection.Chat.OpenID != listed[0].ID {
		t.Errorf("the store holds %+v", listed)
	}
}

func TestAskWithNoSourceFailsAndSendsNothing(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	workspace.SetConfig(cfg.LoadedConfig{Ai: cfg.AiConfig{Enabled: true, DefaultProvider: cfg.ProviderAnthropic}})
	service := chat.NewService(workspace)

	reply := service.Ask(id, "how many tables?", "", "")

	if reply.Sent || reply.Problem == "" {
		t.Fatalf("the question returned %+v", reply)
	}
	if view := service.ReadChat(id); view.Problem != reply.Problem || len(view.Messages) != 0 {
		t.Errorf("the chat reads %+v", view)
	}
}

func TestAskIsRefusedWhileTheChatIsOff(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	useProvider(workspace, serveAnswer(t))
	config := workspace.BuildAiSource().Config
	config.Enabled = false
	workspace.SetConfig(cfg.LoadedConfig{Ai: config})

	reply := chat.NewService(workspace).Ask(id, "how many tables?", "", "")

	if reply.Sent || reply.Problem == "" {
		t.Errorf("the question returned %+v", reply)
	}
}

func TestAskForANotebookOfNoSubjectSendsNothing(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	useProvider(workspace, serveAnswer(t))

	reply := chat.NewService(workspace).AskForNotebook(id, " ", "", "")

	if reply.Sent || len(connection.Chat.Messages) != 0 {
		t.Errorf("the request returned %+v", reply)
	}
}

func TestAnswerRunSendsTheAnswerAndMarksTheAsk(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := chat.NewService(workspace)
	connection.Chat.StartTurn("delete the old rows", "")
	allowed := make(chan bool, 1)
	connection.Chat.Ask(chatrun.PendingRun{Summary: "deletes rows", SQL: "delete from t"}, allowed)

	asked := service.ReadChat(id).Messages[1].Parts[0]
	if !asked.Pending {
		t.Fatalf("the ask reads %+v", asked)
	}

	if !service.AnswerRun(id, asked.ID, true) || !<-allowed {
		t.Fatal("the answer did not reach the statement")
	}
	parts := service.ReadChat(id).Messages[1].Parts
	if len(parts) != 1 || parts[0].Kind != "ask" || parts[0].Answer != app.ChatAnswerRun ||
		parts[0].Pending || parts[0].SQL != "delete from t" {
		t.Errorf("the reply reads %+v", parts)
	}
	if service.AnswerRun(id, asked.ID, false) {
		t.Error("a second answer found a statement")
	}
}

func TestAnswerRunRefusesTheAskOfAStoppedReply(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := chat.NewService(workspace)
	connection.Chat.StartTurn("delete the old rows", "")
	connection.Chat.Ask(chatrun.PendingRun{SQL: "delete from t"}, make(chan bool, 1))
	stale := service.ReadChat(id).Messages[1].Parts[0]
	connection.Chat.Stopped()
	connection.Chat.StartTurn("drop the table", "")
	allowed := make(chan bool, 1)
	connection.Chat.Ask(chatrun.PendingRun{SQL: "drop table t"}, allowed)

	if service.AnswerRun(id, stale.ID, true) || len(allowed) != 0 || connection.Chat.Pending == nil {
		t.Fatal("the answer to the stopped reply reached the new statement")
	}
	waiting := service.ReadChat(id).Messages[3].Parts[0]
	if !waiting.Pending || waiting.ID == stale.ID || !service.AnswerRun(id, waiting.ID, false) || <-allowed {
		t.Errorf("the new statement reads %+v", waiting)
	}
}

func TestStopReplyWithNoReplyStopsNothing(t *testing.T) {
	workspace, id, _ := openWorkspace(t)

	if chat.NewService(workspace).StopReply(id) {
		t.Error("a chat with no reply stopped one")
	}
}

func TestNewChatEmptiesTheConversationAndDeleteRemovesIt(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	useProvider(workspace, serveAnswer(t))
	service := chat.NewService(workspace)
	service.Ask(id, "how many tables?", "", "")
	kept := connection.Chat.OpenID

	service.NewChat(id)
	if view := service.ReadChat(id); len(view.Messages) != 0 || connection.Chat.OpenID != 0 {
		t.Fatalf("the new chat reads %+v", view)
	}
	if view := service.OpenConversation(id, kept); len(view.Messages) != 2 {
		t.Fatalf("the stored conversation reads %+v", view)
	}
	if deleted := service.DeleteConversation(id, kept); !deleted.Done {
		t.Fatalf("the delete returned %+v", deleted)
	}
	if view := service.ReadChat(id); len(view.Messages) != 0 || len(service.ListConversations(id)) != 0 {
		t.Errorf("the deleted conversation stayed: %+v", view)
	}
}

func TestReadSourceNamesTheChosenSource(t *testing.T) {
	workspace, _, _ := openWorkspace(t)
	useProvider(workspace, "http://localhost:1")
	service := chat.NewService(workspace)

	if source := service.ReadSource(); source.Source != "anthropic" || source.Model != "claude" || source.Problem != "" {
		t.Fatalf("the source reads %+v", source)
	}
	if service.ChooseAgent("missing") || service.ChooseProvider("nobody") {
		t.Error("an unknown source was chosen")
	}
	if !service.ChooseProvider(string(cfg.ProviderOpenai)) || service.ReadSource().Source != "openai" {
		t.Errorf("the chosen provider reads %+v", service.ReadSource())
	}
	useProvider(workspace, "http://localhost:1")
	if service.ReadSource().Source != "openai" {
		t.Error("new settings dropped the chosen provider")
	}
	workspace.KeepSettings(cfg.SettingsSources{Ai: workspace.ReadAiConfig()})
	if service.ReadSource().Source != "anthropic" {
		t.Error("the reset kept the chosen provider")
	}
}
