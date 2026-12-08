package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/chatrun"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/writeplan"
)

// The two answers of the panel reach the statement the chat waits on.
func TestTheChatKeysAnswerTheStatementThatWaits(t *testing.T) {
	for _, held := range []struct {
		key     tea.KeyPressMsg
		allowed bool
	}{
		{tea.KeyPressMsg{Code: 'y', Text: "y"}, true},
		{tea.KeyPressMsg{Code: 'n', Text: "n"}, false},
	} {
		model := buildOfflineModel(t, 160, 48)
		chat := openChatPanel(model)
		chat.StartTurn("hold order 3", "")
		allowed := make(chan bool, 1)
		chat.Ask(chatrun.PendingRun{Summary: "writes to the database", SQL: "update orders set status = 'held'"}, allowed)

		model.Update(held.key)

		if answer := <-allowed; answer != held.allowed || chat.Pending != nil {
			t.Errorf("%s answered %v and left %+v", held.key.Text, answer, chat.Pending)
		}
	}
}

// A write the chat ran shows its undo under the field of the chat.
func TestAWriteOfTheChatShowsItsUndo(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	chat := openChatPanel(model)
	connection := model.Active()
	connection.KeepUndo(0, writeplan.Undo{Table: db.TableRef{Name: "orders"}, Reason: "no key"},
		"update orders set status = 'held'", time.Now())

	model.readChatWrote(model.ActiveID())

	if chat.Notice != "undo is not available: no key" {
		t.Errorf("the panel reports %q", chat.Notice)
	}
}
