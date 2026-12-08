// Package tabs lists, opens, orders and closes the tabs of a connection.
package tabs

import (
	"path/filepath"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/edits"
	"github.com/masumedb/masume/internal/app/files"
	"github.com/masumedb/masume/internal/app/history"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
)

// The answers of the questions before a tab closes.
const (
	AnswerSave    = "save"
	AnswerDiscard = "discard"
	AnswerApply   = "apply"
	AnswerCancel  = "cancel"
)

// Service lists, opens, orders and closes the tabs of a connection.
type Service struct {
	workspace      *app.Workspace
	historyService *history.Service
}

// NewService returns the tabs service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace, historyService: history.NewService(workspace)}
}

// CloseTab closes a tab. It asks first about unsaved file changes, then about an open
// transaction or staged changes of the tab.
func (service *Service) CloseTab(connectionID, tabID int) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	tab, held := findTab(connection, tabID)
	unsaved := held && tab.HasUnsavedFile()
	connection.Unlock()
	if !held {
		return app.Outcome{}
	}
	if !unsaved {
		return service.closePastFile(connectionID, connection, tab)
	}
	question := format.BuildCloseFileQuestion(filepath.Base(tab.File))
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.ChoiceQuestion, Title: question.Title, Body: question.Body,
		Choices: []app.QuestionChoice{
			{ID: AnswerSave, Key: "s", Label: question.Apply, Detail: question.ApplyDetail},
			{ID: AnswerDiscard, Key: "d", Label: question.Discard, Detail: question.DiscardDetail,
				Destructive: true},
			{ID: AnswerCancel, Key: "c", Label: question.Keep, Detail: question.KeepDetail},
		},
	}, func(answer app.Answer) app.Outcome {
		switch answer.Choice {
		case AnswerSave:
			connection.Lock()
			path := tab.File
			connection.Unlock()
			written := files.WriteTabFile(connection, tab, path)
			if written.Problem != "" {
				return written
			}
			closed := service.closePastFile(connectionID, connection, tab)
			closed.Notice = written.Notice
			return closed
		case AnswerDiscard:
			return service.closePastFile(connectionID, connection, tab)
		}
		return app.Outcome{}
	})
}

// closePastFile closes a tab after the question of an open transaction or staged changes.
func (service *Service) closePastFile(connectionID int, connection *app.Connection, tab *app.Tab) app.Outcome {
	connection.Lock()
	staged := core.CountChanges(tab.Pending)
	holdsTransaction := connection.HoldsTabTransaction(tab)
	connection.Unlock()
	if holdsTransaction {
		question := format.BuildCloseTabQuestion(staged, true)
		return service.workspace.Ask(connectionID, app.Question{
			Kind: app.ConfirmQuestion, Title: question.Title, Body: question.Body, Destructive: true,
			Choices: []app.QuestionChoice{
				{ID: app.AnswerYes, Label: question.RollBack},
				{ID: app.AnswerNo, Label: question.Keep},
			},
		}, func(answer app.Answer) app.Outcome {
			if answer.Choice != app.AnswerYes {
				return app.Outcome{}
			}
			return discardAndClose(connection, tab)
		})
	}
	if staged == 0 {
		return closeTab(connection, tab)
	}
	question := format.BuildCloseTabQuestion(staged, false)
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.ChoiceQuestion, Title: question.Title, Body: question.Body,
		Choices: []app.QuestionChoice{
			{ID: AnswerApply, Key: "r", Label: question.Apply, Detail: question.ApplyDetail},
			{ID: AnswerDiscard, Key: "d", Label: question.Discard, Detail: question.DiscardDetail,
				Destructive: true},
			{ID: AnswerCancel, Key: "c", Label: question.Keep, Detail: question.KeepDetail},
		},
	}, func(answer app.Answer) app.Outcome {
		switch answer.Choice {
		case AnswerDiscard:
			return discardAndClose(connection, tab)
		case AnswerApply:
			return edits.ApplyAndClose(service.workspace, connectionID, tab.ID, func() app.Outcome {
				return closeTab(connection, tab)
			})
		}
		return app.Outcome{}
	})
}

func discardAndClose(connection *app.Connection, tab *app.Tab) app.Outcome {
	connection.Lock()
	tab.DiscardChanges()
	connection.Unlock()
	return closeTab(connection, tab)
}

// closeTab closes a tab and its session. The last tab of a connection gives way to a new
// query tab.
func closeTab(connection *app.Connection, tab *app.Tab) app.Outcome {
	connection.Lock()
	if connection.IndexOfTab(tab.ID) < 0 {
		connection.Unlock()
		return app.Outcome{}
	}
	if len(connection.Tabs) == 1 {
		connection.OpenQueryTab("")
	}
	session := connection.CloseTab(connection.IndexOfTab(tab.ID))
	connection.Unlock()
	if session != nil {
		go func() { _ = session.Close() }()
	}
	return app.Outcome{Done: true}
}

func findTab(connection *app.Connection, tabID int) (*app.Tab, bool) {
	at := connection.IndexOfTab(tabID)
	if at < 0 {
		return nil, false
	}
	return connection.Tabs[at], true
}
