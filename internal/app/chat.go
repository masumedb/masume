package app

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/ai"
	"github.com/masumedb/masume/internal/chatrun"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query"
)

// ChatStatus is the response state.
type ChatStatus string

// The three states the chat can be in.
const (
	ChatIdle      ChatStatus = "idle"
	ChatStreaming ChatStatus = "streaming"
	ChatFailed    ChatStatus = "failed"
)

// ChatMessage is one turn of the conversation.
type ChatMessage struct {
	Role    string
	Content string
	// Parts is the reply in the order it arrived: blocks of text and the calls between
	// them. Content is the text of those blocks, which is what a later question sends.
	Parts []ChatPart
	// Context is the editor snapshot sent with the question and omitted from display.
	Context string
}

// IsAsked is true for a turn the user wrote.
func (message ChatMessage) IsAsked() bool { return message.Role == hist.ChatRoleUser }

// IsReply is true for a turn the assistant wrote.
func (message ChatMessage) IsReply() bool { return message.Role == hist.ChatRoleAssistant }

// FilterConversations returns the stored conversations whose title matches the term. An empty
// term keeps every conversation.
func (chat *Chat) FilterConversations(term string) []hist.ChatConversation {
	term = strings.TrimSpace(term)
	if term == "" {
		return chat.Conversations
	}
	kept := []hist.ChatConversation{}
	for _, conversation := range chat.Conversations {
		if present.MatchesText(conversation.Title, term) {
			kept = append(kept, conversation)
		}
	}
	return kept
}

// BuildAIMessages returns the turns of the conversation as the model reads them, each with
// its editor snapshot.
func BuildAIMessages(history []ChatMessage) []ai.Message {
	messages := make([]ai.Message, 0, len(history))
	for _, message := range history {
		written := message.Content
		if message.Context != "" {
			written += "\n\n" + message.Context
		}
		messages = append(messages, ai.Message{Role: message.Role, Text: written})
	}
	return messages
}

// ChatPart is one piece of a reply: a block of text, one call the model made, or a statement
// a call asked to run.
type ChatPart struct {
	// Step is the call this part is. A part with none is a block of text.
	Step string
	// StepID is the id of the call, which its end names.
	StepID string
	Text   string
	// Done is true for a call that finished.
	Done bool
	// Ask is the statement a call asked to run, and nil for every other part.
	Ask *chatrun.PendingRun
	// AskID is the ask number.
	AskID int
	// Answer is ChatAnswerRun or ChatAnswerSkip once the user answered the ask.
	Answer string
}

// The answers to a statement a call asked to run.
const (
	ChatAnswerRun  = "run"
	ChatAnswerSkip = "skip"
)

// IsStep is true for a part that is a call.
func (part ChatPart) IsStep() bool { return part.Step != "" }

// IsAsk is true for a part that is a statement a call asked to run.
func (part ChatPart) IsAsk() bool { return part.Ask != nil }

// IsText is true for a part that is a block of text.
func (part ChatPart) IsText() bool { return !part.IsStep() && !part.IsAsk() }

// Chat is the chat of one connection.
type Chat struct {
	Messages []ChatMessage
	Status   ChatStatus
	Problem  string
	// Activity is the call that runs now. The calls that finished are in the reply.
	Activity string
	Usage    chatrun.Usage
	// Pending is the statement awaiting confirmation, or nil, and PendingID its ask number.
	Pending   *chatrun.PendingRun
	PendingID int
	// allowed is where the answer to the waiting statement goes.
	allowed chan bool
	// asks counts the statements the chat was asked to run.
	asks int

	// Conversations is the profile history, newest first. OpenID is zero until the conversation has a stored turn.
	Conversations []hist.ChatConversation
	OpenID        int64
	// Generation counts the conversations put on show: a new, an opened or an emptied one.
	Generation int

	// Run is the current response sequence.
	Run int
	// stop ends the run that writes now.
	stop func()

	// StartedAt is the response start time.
	StartedAt time.Time
	// Notice is the line under the field, in place of what the chat spent.
	Notice string
}

// NewChat builds the chat of one connection.
func NewChat() *Chat {
	return &Chat{Status: ChatIdle}
}

// IsStreaming is true while a reply is being written.
func (chat *Chat) IsStreaming() bool {
	return chat.Status == ChatStreaming
}

// StartTurn appends a question and an empty reply. The request includes editor context only when the context changes.
func (chat *Chat) StartTurn(prompt, context string) []ChatMessage {
	sent := ""
	for _, message := range chat.Messages {
		if message.Context != "" {
			sent = message.Context
		}
	}
	asked := ChatMessage{Role: hist.ChatRoleUser, Content: prompt}
	if context != "" && context != sent {
		asked.Context = context
	}

	// Cap request history before the empty reply.
	held := make([]ChatMessage, 0, len(chat.Messages)+2)
	held = append(append(held, chat.Messages...), asked)
	history := held[:len(held):len(held)]
	chat.Messages = append(held, ChatMessage{Role: hist.ChatRoleAssistant})
	return history
}

// AppendDelta writes what arrived into the block of text at the end of the reply.
func (chat *Chat) AppendDelta(delta string) {
	chat.writeReply(func(reply ChatMessage) (ChatMessage, bool) {
		reply.Content += delta
		at := len(reply.Parts) - 1
		if at < 0 || !reply.Parts[at].IsText() {
			reply.Parts = append(reply.Parts, ChatPart{Text: delta})
			return reply, true
		}
		reply.Parts[at].Text += delta
		return reply, true
	})
}

// StartTextBlock separates response text blocks when the previous text has no trailing whitespace.
func (chat *Chat) StartTextBlock() {
	chat.writeReply(func(reply ChatMessage) (ChatMessage, bool) {
		if reply.Content == "" || endsInBlank.MatchString(reply.Content) {
			return reply, false
		}
		reply.Content += "\n\n"
		at := len(reply.Parts) - 1
		if at >= 0 && reply.Parts[at].IsText() {
			reply.Parts[at].Text += "\n\n"
		}
		return reply, true
	})
}

// endsInBlank matches a reply that already ends in a blank.
var endsInBlank = regexp.MustCompile(`\s$`)

// DropEmptyReply removes a trailing empty assistant message.
func (chat *Chat) DropEmptyReply() {
	if len(chat.Messages) == 0 {
		return
	}
	last := chat.Messages[len(chat.Messages)-1]
	if last.Role == hist.ChatRoleAssistant && last.Content == "" && len(last.Parts) == 0 {
		chat.Messages = chat.Messages[:len(chat.Messages)-1]
	}
}

// writeReply updates the final assistant message when present.
func (chat *Chat) writeReply(rewrite func(reply ChatMessage) (ChatMessage, bool)) {
	if len(chat.Messages) == 0 {
		return
	}
	at := len(chat.Messages) - 1
	if chat.Messages[at].Role != hist.ChatRoleAssistant {
		return
	}
	written, changed := rewrite(chat.Messages[at])
	if changed {
		chat.Messages[at] = written
	}
}

// StartStep puts the call that starts into the reply, where it happened.
func (chat *Chat) StartStep(id, label string) {
	chat.Activity = label
	chat.writeReply(func(reply ChatMessage) (ChatMessage, bool) {
		reply.Parts = append(reply.Parts, ChatPart{Step: label, StepID: id})
		return reply, true
	})
}

// FinishStep marks the call with this id as one that finished. An empty id marks the call at
// the end of the reply.
func (chat *Chat) FinishStep(id string) {
	chat.Activity = ""
	chat.writeReply(func(reply ChatMessage) (ChatMessage, bool) {
		for at := len(reply.Parts) - 1; at >= 0; at-- {
			part := reply.Parts[at]
			if id == "" && at < len(reply.Parts)-1 {
				return reply, false
			}
			if !part.IsStep() || part.Done || (id != "" && part.StepID != id) {
				continue
			}
			reply.Parts[at].Done = true
			return reply, true
		}
		return reply, false
	})
}

// ClearActivity drops the call that was running, which no longer is.
func (chat *Chat) ClearActivity() {
	chat.Activity = ""
}

// DropUnfinishedStep removes a call the reply never finished, which a stopped run leaves.
func (chat *Chat) DropUnfinishedStep() {
	chat.writeReply(func(reply ChatMessage) (ChatMessage, bool) {
		at := len(reply.Parts) - 1
		if at < 0 || !reply.Parts[at].IsStep() || reply.Parts[at].Done {
			return reply, false
		}
		reply.Parts = reply.Parts[:at]
		return reply, true
	})
}

// Ask keeps the statement that waits for a yes, and puts it into the reply where it was
// asked.
func (chat *Chat) Ask(pending chatrun.PendingRun, allowed chan bool) {
	held := pending
	chat.asks++
	chat.Pending, chat.PendingID, chat.allowed = &held, chat.asks, allowed
	chat.writeReply(func(reply ChatMessage) (ChatMessage, bool) {
		reply.Parts = append(reply.Parts, ChatPart{Ask: &held, AskID: chat.asks})
		return reply, true
	})
}

// AnswerAsk answers the statement with the ask number, and returns false where that
// statement does not wait.
func (chat *Chat) AnswerAsk(id int, confirmed bool) bool {
	if chat.Pending == nil || id != chat.PendingID {
		return false
	}
	chat.AnswerPending(confirmed)
	return true
}

// AnswerPending sends the confirmation response, marks the answer on the ask of the reply,
// and clears the pending request.
func (chat *Chat) AnswerPending(confirmed bool) {
	if chat.allowed == nil {
		return
	}
	chat.allowed <- confirmed
	answer := ChatAnswerSkip
	if confirmed {
		answer = ChatAnswerRun
	}
	chat.writeReply(func(reply ChatMessage) (ChatMessage, bool) {
		for at := len(reply.Parts) - 1; at >= 0; at-- {
			if reply.Parts[at].IsAsk() && reply.Parts[at].AskID == chat.PendingID {
				reply.Parts[at].Answer = answer
				return reply, true
			}
		}
		return reply, false
	})
	chat.Pending, chat.PendingID, chat.allowed = nil, 0, nil
}

// Fail reports why the reply stopped.
func (chat *Chat) Fail(problem string) {
	chat.DropEmptyReply()
	chat.Problem = problem
	chat.Status = ChatFailed
}

// Stopped ends the run that writes now, and keeps what it had written.
func (chat *Chat) Stopped() {
	// Refuse pending execution before cancelling the response.
	chat.AnswerPending(false)
	if chat.stop != nil {
		chat.stop()
		chat.stop = nil
	}
	chat.Run++
	// A call that never finished is not a call the reply made.
	chat.DropUnfinishedStep()
	chat.DropEmptyReply()
	chat.ClearActivity()
	chat.Status = ChatIdle
}

// Begin starts a response and returns its sequence and event channel.
func (chat *Chat) Begin(stop func()) (int, chan chatrun.Event) {
	chat.Run++
	chat.stop = stop
	chat.StartedAt = time.Now()
	chat.Notice = ""
	chat.Problem = ""
	chat.ClearActivity()
	chat.Status = ChatStreaming
	// Each response has a separate event channel.
	return chat.Run, make(chan chatrun.Event, ChatEventRoom)
}

// ChatEventRoom is the response event buffer capacity.
const ChatEventRoom = 256

// End closes the run, and does nothing for a run that is not the one writing.
func (chat *Chat) End(run int) {
	if run != chat.Run {
		return
	}
	chat.stop = nil
	chat.FinishStep("")
}

// OpenConversation puts a conversation read from the file on screen.
func (chat *Chat) OpenConversation(id int64, turns []hist.ChatTurn) {
	chat.Messages = make([]ChatMessage, 0, len(turns))
	for _, turn := range turns {
		chat.Messages = append(chat.Messages, ChatMessage{
			Role: turn.Role, Content: turn.Content, Context: turn.Context,
		})
	}
	chat.OpenID = id
	chat.Generation++
}

// StartNew stops the reply that runs and starts an empty conversation. The conversation
// before it stays in the store.
func (chat *Chat) StartNew() {
	chat.Stopped()
	chat.Messages, chat.OpenID = nil, 0
	chat.Generation++
	chat.Notice, chat.Problem, chat.Status = "", "", ChatIdle
}

// KeepSavedID takes the ID the store gave a conversation saved from the generation and the
// open ID. A conversation put on show since the save keeps its own ID.
func (chat *Chat) KeepSavedID(generation int, openID, id int64) {
	if chat.Generation == generation && chat.OpenID == openID {
		chat.OpenID = id
	}
}

// ListStoredConversations returns the conversations of a profile in the store, the most
// recent first. A store that cannot be read returns none.
func ListStoredConversations(store *hist.Store, profile string) []hist.ChatConversation {
	if store == nil {
		return nil
	}
	conversations, err := store.ListConversations(profile)
	if err != nil {
		return nil
	}
	return conversations
}

// FindStoredTurns returns the turns of a conversation in the store, and false where the store
// cannot read them.
func FindStoredTurns(store *hist.Store, id int64) ([]hist.ChatTurn, bool) {
	if store == nil {
		return nil, false
	}
	turns, err := store.ListChatTurns(id)
	return turns, err == nil
}

// OpenStoredConversation stops the reply that runs and puts the turns of a stored
// conversation in place of the conversation. Turns the store could not read leave the chat
// failed.
func (chat *Chat) OpenStoredConversation(id int64, turns []hist.ChatTurn, found bool) {
	chat.Stopped()
	chat.Problem, chat.Status, chat.Notice = "", ChatIdle, ""
	if !found {
		chat.Fail(format.ConversationNotLoaded)
		return
	}
	chat.OpenConversation(id, turns)
}

// ForgetConversation takes a conversation the store removed out of the list, and empties the
// chat where it was the conversation on show.
func (chat *Chat) ForgetConversation(id int64) {
	if chat.OpenID == id {
		chat.Messages, chat.OpenID = nil, 0
		chat.Generation++
	}
	chat.Conversations = slices.DeleteFunc(slices.Clone(chat.Conversations),
		func(conversation hist.ChatConversation) bool { return conversation.ID == id })
}

// WriteTurns returns the turns of the conversation as the file keeps them.
func (chat *Chat) WriteTurns() []hist.ChatTurn {
	turns := make([]hist.ChatTurn, 0, len(chat.Messages))
	for _, message := range chat.Messages {
		turns = append(turns, hist.ChatTurn{
			Role: message.Role, Content: message.Content, Context: message.Context,
		})
	}
	return turns
}

// FindLastQuestion returns the last question of the conversation, and whether it has one.
func (chat *Chat) FindLastQuestion() (string, bool) {
	for at := len(chat.Messages) - 1; at >= 0; at-- {
		if chat.Messages[at].Role == hist.ChatRoleUser {
			return chat.Messages[at].Content, true
		}
	}
	return "", false
}

// FindLastReply returns what the model last wrote, and whether it wrote anything.
func (chat *Chat) FindLastReply() (string, bool) {
	return FindLastReply(chat.Messages)
}

// FindLastReply returns the text of the last reply of the model in the messages, and whether
// they hold one.
func FindLastReply(messages []ChatMessage) (string, bool) {
	for _, message := range slices.Backward(messages) {
		if message.Role == hist.ChatRoleAssistant {
			return message.Content, true
		}
	}
	return "", false
}

// FindLastQuery returns the most recent statement of the conversation, and whether it has
// one. A reply that answered in prose does not hide the query of the reply before it.
func (chat *Chat) FindLastQuery() (string, bool) {
	for _, held := range slices.Backward(chat.Messages) {
		if held.Role != hist.ChatRoleAssistant {
			continue
		}
		if sql, wrote := query.FindSQLBlock(held.Content); wrote {
			return sql, true
		}
	}
	return "", false
}

// DescribeUsage summarizes session token usage, or returns an empty string before usage is recorded.
func (chat *Chat) DescribeUsage() string {
	if chat.Usage.InputTokens == 0 && chat.Usage.OutputTokens == 0 {
		return ""
	}
	written := format.FormatCount(int64(chat.Usage.InputTokens)) + " in"
	if chat.Usage.CachedInputTokens > 0 {
		written += " (" + format.FormatCount(int64(chat.Usage.CachedInputTokens)) + " cached)"
	}
	return written + " / " +
		format.FormatCount(int64(chat.Usage.OutputTokens)) + " out this session"
}
