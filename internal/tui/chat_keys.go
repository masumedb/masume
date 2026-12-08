package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	chatservice "github.com/masumedb/masume/internal/app/chat"
	"github.com/masumedb/masume/internal/app/notebook"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
)

// Chat actions and event handlers.

// openAiChat opens the panel, with the question already in the field.
func (model *Model) openAiChat(
	connection *app.Connection, asked string,
) (tea.Model, tea.Cmd) {
	connection.Chat.Notice = ""
	connection.Open(app.Overlay{
		Kind: app.OverlayAiChat, Draft: app.NewEditorBuffer(asked, len(asked)),
	})
	return model, model.readConversations(connection)
}

// askAi opens the panel and asks about the contents of the editor at once.
func (model *Model) askAi(
	connection *app.Connection, tab *app.Tab, prompt string,
) (tea.Model, tea.Cmd) {
	if strings.TrimSpace(tab.Editor.Text) == "" {
		connection.Show("the editor is empty")
		return model, nil
	}
	return model.openAndAskAi(connection, tab, prompt)
}

// openAndAskAi opens the chat panel, loads the conversation list, and sends the prompt.
func (model *Model) openAndAskAi(
	connection *app.Connection, tab *app.Tab, prompt string,
) (tea.Model, tea.Cmd) {
	_, loaded := model.openAiChat(connection, "")
	next, sent := model.sendChatMessage(connection, tab, prompt, nil)
	return next, tea.Batch(loaded, sent)
}

// runAiAction returns the keys that reach the chat from the workspace.
func (model *Model) runAiAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	// No chord and no palette row reaches these while the features are off. The guard
	// stands here so a surface added later cannot open the chat by accident.
	if !model.offersAi() {
		return model, nil
	}
	switch match.Action {
	case keymap.ActionShowAiChat:
		return model.openAiChat(connection, "")
	case keymap.ActionSendToAi:
		// The statement goes into the field and is not sent, so the user can write the
		// question around it. An empty editor opens the chat with an empty field.
		return model.openAiChat(connection, strings.TrimSpace(tab.Editor.Text))
	case keymap.ActionAiFixError:
		// A refused run has a message from the server. A statement marked before it runs has
		// none, so the model reads the statement and can call validate_query itself.
		if tab.ReadLastRunError() != "" {
			return model.askAi(connection, tab,
				"The query in the editor failed. Explain why, and propose a fix.")
		}
		return model.askAi(connection, tab,
			"Check the query in the editor. Explain any problems and suggest a fix.")
	case keymap.ActionAiCheckPlan:
		return model.askAiToCheckPlan(connection, tab)
	}
	return model, nil
}

// askAiToCheckPlan sends the plan on screen. A new explain_query could answer with another one.
func (model *Model) askAiToCheckPlan(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	if tab.ViewData.Kind != app.DataPlan {
		return model, nil
	}
	heading := "Estimated query plan, without executing the query:"
	if tab.ViewData.Plan.Analyzed {
		heading = "Analyzed query plan, with measured execution times:"
	}
	return model.openAndAskAi(connection, tab, heading+"\n\n"+tab.ViewData.Plan.Raw)
}

// runChatAction returns the keys of the panel, and reports whether the key belonged to it. A
// key the panel does not answer to is a character of the question, because the field holds the
// keyboard: the two answers to a statement are read only while one waits, and the key that
// stops a reply only while one is written.
func (model *Model) runChatAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	chat := connection.Chat
	switch match.Action {
	case keymap.ActionClose:
		connection.CloseEveryOverlay()
		return true, model, nil
	case keymap.ActionAnswerYes, keymap.ActionAnswerNo:
		if chat.Pending == nil {
			return false, model, nil
		}
		chat.AnswerPending(match.Action == keymap.ActionAnswerYes)
		return true, model, nil
	case keymap.ActionSendQuestion:
		if chat.Pending != nil {
			return false, model, nil
		}
		if model.blocksChat(chat) {
			connection.CloseEveryOverlay()
			held, command := model.showSettings(ScreenWorking)
			return true, held, command
		}
		held, command := model.submitChatQuestion(connection, tab)
		return true, held, command
	case keymap.ActionAskAiAgain:
		if chat.Pending != nil || chat.IsStreaming() {
			return false, model, nil
		}
		held, command := model.askChatAgain(connection, tab)
		return true, held, command
	case keymap.ActionWriteNewline:
		if connection.Overlay.Draft == nil {
			return false, model, nil
		}
		connection.Overlay.Draft.Insert("\n")
		return true, model, nil
	case keymap.ActionStopAiReply:
		if !chat.IsStreaming() {
			return false, model, nil
		}
		id, service := model.workspace.FindConnectionID(connection), model.chatService
		return true, model, runService(func() bool { return service.StopReply(id) }, func(bool) tea.Cmd { return nil })
	case keymap.ActionCopyAiReply:
		if chat.Pending != nil {
			return false, model, nil
		}
		held, command := model.copyAiReply(connection)
		return true, held, command
	case keymap.ActionInsertAiSQL:
		held, command := model.insertAiSQL(connection, tab)
		return true, held, command
	case keymap.ActionChatToNotebook:
		held, command := model.buildNotebookOfChat(connection)
		return true, held, command
	case keymap.ActionNewAiChat:
		// The conversation on screen stays in the file, so nothing is lost.
		chat.StartNew()
		model.readConnectionView(connection).chat = chatView{follow: true}
		return true, model, nil
	case keymap.ActionShowAiChats:
		connection.OpenOver(app.Overlay{
			Kind: app.OverlayAiChats, Draft: app.NewEditorBuffer("", 0),
		})
		return true, model, model.readConversations(connection)
	case keymap.ActionScrollBack:
		held, command := model.scrollChat(connection, -1)
		return true, held, command
	case keymap.ActionScrollForward:
		held, command := model.scrollChat(connection, 1)
		return true, held, command
	case keymap.ActionPreviousTurn:
		held, command := model.jumpChatTurn(connection, -1)
		return true, held, command
	case keymap.ActionNextTurn:
		held, command := model.jumpChatTurn(connection, 1)
		return true, held, command
	}
	return false, model, nil
}

// submitChatQuestion sends the question from the chat field.
func (model *Model) submitChatQuestion(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	chat := connection.Chat
	if connection.Overlay.Draft == nil {
		return model, nil
	}
	asked := connection.Overlay.Draft.Text
	if strings.TrimSpace(asked) == "" || chat.IsStreaming() {
		return model, nil
	}
	connection.Overlay.Draft = app.NewEditorBuffer("", 0)
	// The jump ends, because the next turn is the one about to be written.
	chat.Notice = ""
	model.followChat(connection)
	// A send that never reached the provider keeps the question in the field, so it can
	// be sent again once the fault is fixed.
	return model.sendChatMessage(connection, tab, asked, func(reply chatservice.ReplyView) tea.Cmd {
		if overlay := &connection.Overlay; !reply.Sent && overlay.Kind == app.OverlayAiChat &&
			overlay.Draft != nil && overlay.Draft.Text == "" {
			overlay.Draft = app.NewEditorBuffer(asked, len(asked))
		}
		return nil
	})
}

// followChat ends a jump between turns and keeps the newest row of the conversation in view.
func (model *Model) followChat(connection *app.Connection) {
	scroll := &model.readConnectionView(connection).chat
	scroll.hasTurn, scroll.follow = false, true
}

// askChatAgain sends the last question again, as a turn of its own. A reply that failed or
// was stopped stays in the conversation, so the two attempts read in order.
func (model *Model) askChatAgain(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	chat := connection.Chat
	asked, held := chat.FindLastQuestion()
	if !held {
		return model, nil
	}
	chat.Notice = ""
	model.followChat(connection)
	return model.sendChatMessage(connection, tab, asked, nil)
}

// copyAiReply puts what the model last wrote on the clipboard.
func (model *Model) copyAiReply(connection *app.Connection) (tea.Model, tea.Cmd) {
	chat := connection.Chat
	reply, held := chat.FindLastReply()
	if !held || strings.TrimSpace(reply) == "" {
		chat.Notice = "the chat has written no reply yet"
		return model, nil
	}
	chat.Notice = "the reply is on the clipboard"
	return model, model.keepOnClipboard(reply)
}

// insertAiSQL inserts the most recent statement of the conversation into the editor. A
// question answered in prose does not hide the query of the answer before it.
func (model *Model) insertAiSQL(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	chat := connection.Chat
	sql, wrote := chat.FindLastQuery()
	if !wrote {
		chat.Notice = "the chat has written no query yet"
		return model, nil
	}

	connection.CloseEveryOverlay()
	// A notebook takes the statement as a cell of its own, under the focused one.
	if tab.Kind == app.TabNotebook && tab.Notebook != nil {
		cell := tab.Notebook.AddCell(true)
		cell.Editor.SetText(sql)
		tab.Editor = cell.Editor
		model.readTabView(tab).focus = app.PaneEditor
		connection.Show("the statement is a new cell")
		return model, nil
	}
	// A tab that shows a relation has no editor, so the statement opens a query tab of its
	// own rather than a buffer nothing draws.
	return model.loadSQL(connection, tab, sql, false)
}

// askAiForNotebook asks what the notebook is to cover.
func (model *Model) askAiForNotebook(connection *app.Connection) (tea.Model, tea.Cmd) {
	connection.Open(app.Overlay{
		Kind: app.OverlayPrompt, Prompt: app.PromptAiNotebook, Title: "build a notebook",
		Hint:  app.NotebookRequestHint,
		Draft: app.NewEditorBuffer("", 0),
	})
	return model, nil
}

// sendNotebookRequest asks the model for a notebook, and opens the reply as one once it
// ended well.
func (model *Model) sendNotebookRequest(
	connection *app.Connection, tab *app.Tab, subject string,
) (tea.Model, tea.Cmd) {
	if subject == "" || connection.Chat.IsStreaming() {
		return model, nil
	}
	model.openAiChat(connection, "")
	model.readConnectionView(connection).chat.follow = true
	id, service := model.workspace.FindConnectionID(connection), model.chatService
	editorSQL, lastError := tab.Editor.Text, tab.ReadLastRunError()
	return model, runService(func() chatservice.ReplyView {
		return service.AskForNotebook(id, subject, editorSQL, lastError)
	}, func(reply chatservice.ReplyView) tea.Cmd {
		if !reply.Done {
			return nil
		}
		return model.openReplyNotebook(connection, subject)
	})
}

// openReplyNotebook opens the reply of the model as a notebook of a subject. It runs no cell.
func (model *Model) openReplyNotebook(connection *app.Connection, subject string) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.notebookService
	return model.openChatNotebook(connection, func() notebook.OpenedView {
		return service.OpenReplyNotebook(id, subject)
	})
}

// buildNotebookOfChat opens the conversation as a notebook.
func (model *Model) buildNotebookOfChat(
	connection *app.Connection,
) (tea.Model, tea.Cmd) {
	id, service := model.workspace.FindConnectionID(connection), model.notebookService
	return model, model.openChatNotebook(connection, func() notebook.OpenedView {
		return service.OpenChatNotebook(id)
	})
}

// openChatNotebook runs a command that opens a notebook of the chat. A chat that holds no
// notebook shows why in the chat.
func (model *Model) openChatNotebook(connection *app.Connection, command func() notebook.OpenedView) tea.Cmd {
	return runService(command, func(opened notebook.OpenedView) tea.Cmd {
		if !opened.Done {
			connection.Chat.Notice = opened.Notice
			return nil
		}
		connection.CloseEveryOverlay()
		return model.showOpenedNotebook(connection, opened)
	})
}

// scrollChat moves the conversation by a page.
func (model *Model) scrollChat(connection *app.Connection, pages int) (tea.Model, tea.Cmd) {
	scroll := &model.readConnectionView(connection).chat
	// The mark belongs to the jump, and this is a page.
	scroll.hasTurn, connection.Chat.Notice = false, ""
	scroll.offset += pages * model.countChatViewRows(connection)
	if scroll.offset < 0 {
		scroll.offset = 0
	}
	scroll.follow = pages > 0 && scroll.offset >= model.findChatLastOffset(connection)
	return model, nil
}

// rollChat moves the conversation by rows, which is what one turn of the wheel does.
func (model *Model) rollChat(connection *app.Connection, rows int) (tea.Model, tea.Cmd) {
	scroll := &model.readConnectionView(connection).chat
	// The mark belongs to the jump, and this is a scroll.
	scroll.hasTurn, connection.Chat.Notice = false, ""
	last := model.findChatLastOffset(connection)
	scroll.offset = core.ClampWithin(scroll.offset+rows, last)
	scroll.follow = scroll.offset >= last
	return model, nil
}

// jumpChatTurn steps from turn to turn, so a long reply need not be scrolled. The first jump
// lands on the last turn, in either direction.
func (model *Model) jumpChatTurn(connection *app.Connection, step int) (tea.Model, tea.Cmd) {
	chat, scroll := connection.Chat, &model.readConnectionView(connection).chat
	count := len(chat.Messages)
	if count == 0 {
		return model, nil
	}
	from := count
	if scroll.hasTurn {
		from = scroll.turnAt
	}
	scroll.turnAt = core.ClampIndex(from+step, count)
	scroll.hasTurn, scroll.follow = true, false
	chat.Notice = "turn " + format.FormatCount(int64(scroll.turnAt+1)) +
		" of " + format.FormatCount(int64(count))
	// The turn goes to the top of the view, so every press moves the page.
	scroll.offset = model.findChatTurnRow(connection, scroll.turnAt)
	return model, nil
}

// chooseConversation puts the conversation under the cursor of the list on screen.
func (model *Model) chooseConversation(connection *app.Connection) (tea.Model, tea.Cmd) {
	held := connection.Chat.FilterConversations(connection.Overlay.Draft.Text)
	if connection.Overlay.List.Cursor >= len(held) {
		return model, nil
	}
	return model.openConversation(connection, held[connection.Overlay.List.Cursor].ID)
}

func (model *Model) askDeleteConversation(
	connection *app.Connection,
) (tea.Model, tea.Cmd) {
	held := connection.Chat.FilterConversations(connection.Overlay.Draft.Text)
	if connection.Overlay.List.Cursor < 0 || connection.Overlay.List.Cursor >= len(held) {
		return model, nil
	}
	chosen := held[connection.Overlay.List.Cursor]
	title := chosen.Title
	if title == "" {
		title = "this conversation"
	}
	connection.OpenOver(app.Overlay{
		Kind: app.OverlayConfirm, Title: " delete conversation ",
		Body: "Delete conversation " + title + "?", Destructive: true,
		Yes: "delete", No: "cancel",
		Answers: app.OverlayAnswers{Answer: func(yes bool) app.AnswerCommand {
			if !yes {
				return nil
			}
			_, command := model.dropConversation(connection, chosen.ID)
			return carryAnswer(command)
		}},
	})
	return model, nil
}

// openConversation puts one conversation of this profile back on screen with the chat
// service.
func (model *Model) openConversation(
	connection *app.Connection, id int64,
) (tea.Model, tea.Cmd) {
	connectionID, service := model.workspace.FindConnectionID(connection), model.chatService
	return model, runService(func() chatservice.ChatView {
		return service.OpenConversation(connectionID, id)
	}, func(chatservice.ChatView) tea.Cmd {
		model.readConnectionView(connection).chat = chatView{follow: true}
		_, command := model.openAiChat(connection, "")
		return command
	})
}

// dropConversation removes one conversation from the file with the chat service. The panel
// opens an empty one where the conversation removed was the one on screen.
func (model *Model) dropConversation(
	connection *app.Connection, id int64,
) (tea.Model, tea.Cmd) {
	connectionID, service := model.workspace.FindConnectionID(connection), model.chatService
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.DeleteConversation(connectionID, id)
	}, func(app.Outcome) tea.Cmd {
		shown := connection.Chat.FilterConversations(connection.Overlay.Draft.Text)
		connection.Overlay.List.Cursor = clamp(connection.Overlay.List.Cursor, len(shown))
		return nil
	})
}

// readConversations reads the list of conversations of this profile again with the chat
// service.
func (model *Model) readConversations(connection *app.Connection) tea.Cmd {
	connectionID, service := model.workspace.FindConnectionID(connection), model.chatService
	return runService(func() []chatservice.ConversationView {
		return service.ListConversations(connectionID)
	}, func([]chatservice.ConversationView) tea.Cmd { return nil })
}
