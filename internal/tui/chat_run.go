package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	chatservice "github.com/masumedb/masume/internal/app/chat"
)

// sendChatMessage asks the model with the chat service. The reply arrives in the chat of the
// connection. A finish that is not nil runs once the reply ended.
func (model *Model) sendChatMessage(
	connection *app.Connection, tab *app.Tab, prompt string, finish func(chatservice.ReplyView) tea.Cmd,
) (tea.Model, tea.Cmd) {
	asked := strings.TrimSpace(prompt)
	if asked == "" || connection.Chat.IsStreaming() {
		return model, nil
	}
	if finish == nil {
		finish = func(chatservice.ReplyView) tea.Cmd { return nil }
	}
	model.readConnectionView(connection).chat.follow = true
	id, service := model.workspace.FindConnectionID(connection), model.chatService
	editorSQL, lastError := tab.Editor.Text, tab.ReadLastRunError()
	return model, runService(func() chatservice.ReplyView {
		return service.Ask(id, asked, editorSQL, lastError)
	}, finish)
}

// readChatWrote shows the undo of a write of the chat under the field of the chat.
func (model *Model) readChatWrote(connectionID int) {
	connection, _, found := model.findConnection(connectionID)
	if !found || connection.Undo == nil {
		return
	}
	undo := connection.Undo.Undo
	connection.Chat.Notice = model.describeWriteOutcome(undo.IsHeld(), undo.Rows, undo.Reason)
}
