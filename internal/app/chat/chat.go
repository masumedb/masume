// Package chat runs the AI chat of the connections: the replies of the model with their calls
// and the statements they ask to run, the source the chat sends to, and the conversations of
// the history store.
package chat

import (
	"context"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/ai"
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/chatrun"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/mcp"
	"github.com/masumedb/masume/internal/present"
)

// Service runs the AI chat.
type Service struct {
	workspace *app.Workspace
	// openResponder opens the model or the agent of a source.
	openResponder func(source chatrun.Source, cacheKey string, tools []mcp.Tool) (ai.Responder, func(), error)
}

// NewService returns the chat service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace, openResponder: chatrun.Source.OpenResponder}
}

// SourceView is the agent or the provider the chat sends to, its model, and why it cannot
// send now.
type SourceView struct {
	Source  string `json:"source"`
	Model   string `json:"model"`
	Problem string `json:"problem"`
}

// PartView is one part of a reply: "text", "step" or "ask". Done is true for a call that
// finished. ID is the number of an ask, Pending is true for the ask that waits, and Answer is
// the answer to an ask: "run", "skip" or empty.
type PartView struct {
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	Done    bool     `json:"done"`
	Summary string   `json:"summary"`
	SQL     string   `json:"sql"`
	Plan    []string `json:"plan"`
	ID      int      `json:"id"`
	Pending bool     `json:"pending"`
	Answer  string   `json:"answer"`
}

// MessageView is one turn of the conversation.
type MessageView struct {
	Role  string     `json:"role"`
	Parts []PartView `json:"parts"`
}

// ChatView is the conversation of a connection. Problem is why the last reply failed, and
// Usage what the chat spent this session. Question is the last question, Reply the text of
// the last reply, and Query the most recent statement of the replies.
type ChatView struct {
	Messages  []MessageView `json:"messages"`
	Streaming bool          `json:"streaming"`
	Problem   string        `json:"problem"`
	Usage     string        `json:"usage"`
	Question  string        `json:"question"`
	Reply     string        `json:"reply"`
	Query     string        `json:"query"`
}

// ReplyView is the outcome of a question. Sent is true once the question reached the model;
// the outcome is done once the reply ended with no problem and was not stopped.
type ReplyView struct {
	app.Outcome
	Sent bool `json:"sent"`
}

// ConversationView is one stored conversation of the profile of a connection.
type ConversationView struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Updated string `json:"updated"`
	Turns   int    `json:"turns"`
}

// ReadSource returns the source of the chat and the reason it cannot send now.
func (service *Service) ReadSource() SourceView {
	source := service.workspace.BuildAiSource()
	view := SourceView{Problem: source.DescribeProblem()}
	if settings, held := source.FindAgent(); held {
		view.Source, view.Model = settings.Name+" agent", settings.Model
	} else {
		view.Source, view.Model = string(source.Provider), source.Config.Providers[source.Provider].Model
	}
	return view
}

// ChooseProvider makes the chat send to a provider, and returns false for an unknown one.
func (service *Service) ChooseProvider(id string) bool {
	return service.workspace.ChooseAiProvider(cfg.AiProviderID(id))
}

// ChooseAgent makes the chat send to an agent of the settings, and returns false for an
// agent the settings do not hold.
func (service *Service) ChooseAgent(name string) bool {
	return service.workspace.ChooseAiAgent(name)
}

// ReadChat returns the conversation of a connection.
func (service *Service) ReadChat(connectionID int) ChatView {
	view := ChatView{Messages: []MessageView{}}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return view
	}
	connection.Lock()
	defer connection.Unlock()
	held := connection.Chat
	for _, message := range held.Messages {
		view.Messages = append(view.Messages, buildMessageView(message, held))
	}
	view.Streaming = held.IsStreaming()
	if held.Status == app.ChatFailed {
		view.Problem = held.Problem
	}
	view.Usage = held.DescribeUsage()
	view.Question, _ = held.FindLastQuestion()
	view.Reply, _ = held.FindLastReply()
	view.Query, _ = held.FindLastQuery()
	return view
}

func buildMessageView(message app.ChatMessage, chat *app.Chat) MessageView {
	view := MessageView{Role: message.Role, Parts: []PartView{}}
	if len(message.Parts) == 0 && message.Content != "" {
		view.Parts = append(view.Parts, PartView{Kind: "text", Text: message.Content})
	}
	for _, part := range message.Parts {
		switch {
		case part.IsAsk():
			view.Parts = append(view.Parts, PartView{
				Kind: "ask", Summary: part.Ask.Summary, SQL: part.Ask.SQL,
				Plan: append([]string{}, part.Ask.Plan...), ID: part.AskID,
				Pending: chat.Pending != nil && part.AskID == chat.PendingID, Answer: part.Answer,
			})
		case part.IsStep():
			view.Parts = append(view.Parts, PartView{Kind: "step", Text: part.Step, Done: part.Done})
		default:
			view.Parts = append(view.Parts, PartView{Kind: "text", Text: part.Text})
		}
	}
	return view
}

// Ask sends a question to the model with the statement of the editor and the error of its
// last run, and returns once the reply ended. The reply arrives as ChatChanged events.
func (service *Service) Ask(connectionID int, question, editorSQL, lastError string) ReplyView {
	return service.ask(connectionID, strings.TrimSpace(question), ai.EditorContext{SQL: editorSQL, LastError: lastError})
}

// AskForNotebook asks the model for a notebook of a subject, and returns once the reply
// ended. A reply that is done opens as a notebook with the notebook service.
func (service *Service) AskForNotebook(connectionID int, subject, editorSQL, lastError string) ReplyView {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return ReplyView{}
	}
	return service.ask(connectionID, app.BuildNotebookRequest(subject), ai.EditorContext{SQL: editorSQL, LastError: lastError})
}

// ask sends a question and pumps the events of its reply into the chat until the reply ends.
func (service *Service) ask(connectionID int, question string, editor ai.EditorContext) ReplyView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found || question == "" {
		return ReplyView{}
	}
	connection.Lock()
	chat := connection.Chat
	if chat.IsStreaming() {
		connection.Unlock()
		return ReplyView{}
	}
	source := service.workspace.BuildAiSource()
	problem := source.DescribeProblem()
	if problem == "" && !source.Config.Enabled {
		problem = format.AiChatOff
	}
	if problem != "" {
		chat.Fail(problem)
		connection.Unlock()
		service.publishChanged(connectionID)
		return ReplyView{Outcome: app.Outcome{Problem: problem}}
	}
	history := chat.StartTurn(question, ai.DescribeEditorContext(editor))
	ctx, stop := context.WithCancel(context.Background())
	run, events := chat.Begin(stop)
	profile, tables := connection.Profile(), connection.Catalog.Tables
	tools := mcp.BuildTools(mcp.BindConnection(chatrun.BuildToolDeps(ctx, chatrun.Connection{
		Session: connection.Session, Autocommit: connection.Autocommit, Tables: tables, Profile: profile,
		Log: service.workspace.FindHistory(), StatementTimeout: source.Config.StatementTimeout,
	}, run, events)))
	request := chatrun.BuildRequest(connection.Session, profile, tables, app.BuildAIMessages(history), tools)
	connection.Unlock()
	service.publishChanged(connectionID)

	responder, closeSource, err := service.openResponder(source, "masume/"+profile.Name, tools)
	if err != nil {
		stop()
		connection.Lock()
		if chat.Run == run {
			chat.Stopped()
			chat.Fail(db.DescribeError(err))
		}
		connection.Unlock()
		service.publishChanged(connectionID)
		return ReplyView{Outcome: app.Outcome{Problem: db.DescribeError(err)}}
	}
	ai.LogEvent("> " + responder.Describe() + ": " + question)
	go chatrun.RunReply(ctx, chatrun.Reply{
		Responder: responder, Request: request, Tools: tools, Run: run, Events: events,
		Provider: responder.Describe(), Profile: profile, MaxSteps: source.ResolveSteps(), Close: closeSource,
	})
	return service.pumpReply(connectionID, connection, run, events)
}

// pumpReply applies the events of a run to the chat until the run closes its channel, then
// keeps the conversation in the history store.
func (service *Service) pumpReply(connectionID int, connection *app.Connection, run int, events chan chatrun.Event) ReplyView {
	for first := range events {
		batch := []chatrun.Event{first}
		for len(batch) < app.ChatEventRoom {
			next, open := readWaitingEvent(events)
			if !open {
				break
			}
			batch = append(batch, next)
		}
		connection.Lock()
		wrote, failure := false, ""
		for _, event := range batch {
			applied := service.applyEvent(connection, run, event)
			wrote = wrote || applied.wrote
			if applied.failure != "" {
				failure = applied.failure
			}
		}
		connection.Unlock()
		service.publishChanged(connectionID)
		if wrote {
			service.workspace.Publish(app.ChatWrote{Connection: connectionID})
		}
		if failure != "" {
			service.workspace.PublishNotice(connectionID, failure, app.NoticeError)
		}
	}

	connection.Lock()
	chat := connection.Chat
	current := chat.Run == run
	if current {
		chat.End(run)
	}
	done := current && chat.Status == app.ChatIdle
	connection.Unlock()
	if current {
		service.keepConversation(connectionID, connection)
	}
	service.publishChanged(connectionID)
	return ReplyView{Outcome: app.Outcome{Done: done}, Sent: true}
}

// readWaitingEvent returns an event that waits in the channel, and false where none waits or
// the channel closed.
func readWaitingEvent(events chan chatrun.Event) (chatrun.Event, bool) {
	select {
	case event, open := <-events:
		return event, open
	default:
		return chatrun.Event{}, false
	}
}

// appliedEvent is what one event of a run changed besides the chat: a write that ran, and the
// problem of a history write that failed.
type appliedEvent struct {
	wrote   bool
	failure string
}

// applyEvent applies one event of a run to the chat. An event of a run that was stopped
// changes nothing, and its statement is refused. The caller holds the lock.
func (service *Service) applyEvent(connection *app.Connection, run int, event chatrun.Event) appliedEvent {
	chat := connection.Chat
	if event.Run != chat.Run || run != chat.Run {
		if event.Allowed != nil {
			event.Allowed <- false
		}
		return appliedEvent{}
	}
	switch event.Kind {
	case chatrun.TextStarted:
		chat.StartTextBlock()
	case chatrun.TextArrived:
		chat.AppendDelta(event.Text)
	case chatrun.StepStarted:
		chat.StartStep(event.StepID, event.Text)
	case chatrun.StepFinished:
		chat.FinishStep(event.StepID)
	case chatrun.RunAsked:
		chat.Ask(event.Ask, event.Allowed)
	case chatrun.TableRead:
		connection.Catalog.Details[present.BuildTableID(event.Table)] =
			present.TableDetailState{Kind: present.DetailReady, Detail: event.Detail}
	case chatrun.UndoKept:
		connection.KeepUndo(0, event.Undo, event.Text, time.Now())
		return appliedEvent{wrote: true}
	case chatrun.HistoryFailed:
		return appliedEvent{failure: service.workspace.ReportHistoryFailure(event.Problem)}
	case chatrun.Ended:
		chat.Usage = chat.Usage.Add(event.Usage)
		if event.Problem != "" {
			chat.Fail(event.Problem)
		} else {
			chat.Status = app.ChatIdle
		}
	}
	return appliedEvent{}
}

// keepConversation writes the turns of the conversation of a connection into the history
// store, and opens a conversation there for them where there is none.
func (service *Service) keepConversation(connectionID int, connection *app.Connection) {
	store := service.workspace.FindHistory()
	connection.Lock()
	chat := connection.Chat
	if store == nil || len(chat.Messages) == 0 {
		connection.Unlock()
		return
	}
	profile, openID, generation, turns := connection.Profile().Name, chat.OpenID, chat.Generation, chat.WriteTurns()
	connection.Unlock()

	id, err := store.SaveConversation(profile, openID, turns)
	if err != nil {
		service.workspace.PublishNotice(connectionID, format.DescribeConversationNotSaved(db.DescribeError(err)), app.NoticeError)
		return
	}
	conversations := app.ListStoredConversations(store, profile)
	connection.Lock()
	chat.KeepSavedID(generation, openID, id)
	chat.Conversations = conversations
	connection.Unlock()
	service.publishChanged(connectionID)
}

// AnswerRun answers the statement with the ask number that a reply waits on: run it, or
// skip it. It returns false where that statement does not wait.
func (service *Service) AnswerRun(connectionID, askID int, allowed bool) bool {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return false
	}
	connection.Lock()
	answered := connection.Chat.AnswerAsk(askID, allowed)
	connection.Unlock()
	if answered {
		service.publishChanged(connectionID)
	}
	return answered
}

// StopReply stops the reply that is written now, keeps what arrived and writes the
// conversation into the history store. It returns false where no reply is written.
func (service *Service) StopReply(connectionID int) bool {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return false
	}
	connection.Lock()
	chat := connection.Chat
	if !chat.IsStreaming() {
		connection.Unlock()
		return false
	}
	chat.Stopped()
	chat.Notice = format.ReplyStopped
	connection.Unlock()
	service.keepConversation(connectionID, connection)
	service.publishChanged(connectionID)
	return true
}

// NewChat stops the reply that runs and starts an empty conversation. The conversation before
// it stays in the history store.
func (service *Service) NewChat(connectionID int) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return
	}
	connection.Lock()
	connection.Chat.StartNew()
	connection.Unlock()
	service.publishChanged(connectionID)
}

// ListConversations returns the stored conversations of the profile of a connection, the most
// recent first.
func (service *Service) ListConversations(connectionID int) []ConversationView {
	listed := []ConversationView{}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return listed
	}
	connection.Lock()
	profile := connection.Profile().Name
	connection.Unlock()
	conversations := app.ListStoredConversations(service.workspace.FindHistory(), profile)
	connection.Lock()
	connection.Chat.Conversations = conversations
	connection.Unlock()
	for _, held := range conversations {
		listed = append(listed, ConversationView{
			ID: held.ID, Title: held.Title, Updated: held.UpdatedAt.Local().Format("2006-01-02 15:04"), Turns: held.TurnCount,
		})
	}
	return listed
}

// OpenConversation stops the reply that runs and continues a stored conversation.
func (service *Service) OpenConversation(connectionID int, id int64) ChatView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return ChatView{Messages: []MessageView{}}
	}
	turns, read := app.FindStoredTurns(service.workspace.FindHistory(), id)
	connection.Lock()
	connection.Chat.OpenStoredConversation(id, turns, read)
	connection.Unlock()
	service.publishChanged(connectionID)
	return service.ReadChat(connectionID)
}

// DeleteConversation removes a stored conversation. The chat empties where it was the
// conversation on show.
func (service *Service) DeleteConversation(connectionID int, id int64) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	store := service.workspace.FindHistory()
	if !found || store == nil {
		return app.Outcome{}
	}
	if err := store.DeleteConversation(id); err != nil {
		return app.Outcome{Problem: format.ConversationNotRemoved + db.DescribeError(err)}
	}
	connection.Lock()
	connection.Chat.ForgetConversation(id)
	connection.Unlock()
	service.publishChanged(connectionID)
	return app.Outcome{Done: true}
}

func (service *Service) publishChanged(connectionID int) {
	service.workspace.Publish(app.ChatChanged{Connection: connectionID})
}
