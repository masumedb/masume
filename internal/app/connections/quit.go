package connections

import (
	"context"
	"path/filepath"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/files"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/secret"
	"github.com/masumedb/masume/internal/task"
)

// The answers of the question about unsaved SQL files before the client ends.
const (
	AnswerSaveFiles    = "save"
	AnswerDiscardFiles = "discard"
	AnswerCancel       = "cancel"
)

// SaveProfilesTopic is the topic of the question about the connections that no config file
// holds.
const SaveProfilesTopic = "saveProfiles"

// Quit ends the client after its questions: the staged changes and open transactions the end
// drops, the SQL files with unsaved changes, and the connections that no config file holds.
// The questions belong to the workspace, and a quit drops the question of an earlier quit. A
// done outcome is a client that may end.
func (service *Service) Quit() app.Outcome {
	service.workspace.DropQuestion(0)
	staged, transactions := service.countUnwrittenWork()
	if staged == 0 && transactions == 0 {
		return service.askFiles()
	}
	question := app.Question{
		Kind: app.ConfirmQuestion, Title: format.QuitTitle,
		Body:        format.DescribeUnwrittenWork("Quitting", staged, transactions),
		Destructive: true,
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: format.QuitDiscard},
			{ID: app.AnswerNo, Label: format.QuitKeep},
		},
	}
	if transactions > 0 {
		question.Choices[0].Label = format.QuitRollBack
	}
	open := service.findOpenTransactions()
	if len(open) > 0 {
		question.Choices = append(question.Choices,
			app.QuestionChoice{ID: app.AnswerCommit, Label: format.QuitCommit})
	}
	return service.workspace.Ask(0, question, func(answer app.Answer) app.Outcome {
		switch answer.Choice {
		case app.AnswerYes:
			return service.askFiles()
		case app.AnswerCommit:
			if problem := commitBeforeQuit(open); problem != "" {
				return app.Outcome{Problem: problem}
			}
			return service.askFiles()
		}
		return app.Outcome{}
	})
}

// HasQuitQuestion is true where Quit asks a question.
func (service *Service) HasQuitQuestion() bool {
	staged, transactions := service.countUnwrittenWork()
	return staged > 0 || transactions > 0 || len(service.findUnsavedFiles()) > 0 ||
		len(service.workspace.ListUnsavedProfiles()) > 0
}

// countUnwrittenWork returns the staged changes of every tab, and the number of sessions
// that hold an open transaction.
func (service *Service) countUnwrittenWork() (staged int, transactions int) {
	for _, connection := range service.workspace.ListConnections() {
		connection.Lock()
		held, open := connection.CountUnwrittenWork()
		connection.Unlock()
		staged, transactions = staged+held, transactions+open
	}
	return staged, transactions
}

// openTransaction is a session that holds a transaction a commit can end, and its tab. The
// connection session has no tab.
type openTransaction struct {
	connection   *app.Connection
	connectionID int
	tab          *app.Tab
	session      db.Session
}

// findOpenTransactions returns every session that holds a transaction a commit can end.
func (service *Service) findOpenTransactions() []openTransaction {
	transactions := []openTransaction{}
	for _, connectionID := range service.workspace.ListConnectionIDs() {
		connection, _, found := service.workspace.FindConnection(connectionID)
		if !found {
			continue
		}
		connection.Lock()
		if connection.Session.ReadTransactionState() == db.TransactionOpen {
			transactions = append(transactions, openTransaction{
				connection: connection, connectionID: connectionID, session: connection.Session})
		}
		for _, tab := range connection.Tabs {
			session, found := connection.FindTabSession(tab)
			if found && session.ReadTransactionState() == db.TransactionOpen {
				transactions = append(transactions, openTransaction{
					connection: connection, connectionID: connectionID, tab: tab, session: session})
			}
		}
		connection.Unlock()
	}
	return transactions
}

// commitBeforeQuit commits every open transaction, and stops at the first that fails. Each
// commit runs on the run context of its tab, within task.QuitCommitTimeout. It returns the
// reason of a failed commit.
func commitBeforeQuit(transactions []openTransaction) string {
	label := string(task.TransactionCommit)
	ids := make([]int, 0, len(transactions))
	sessions := make([]db.Session, 0, len(transactions))
	contexts := make([]context.Context, 0, len(transactions))
	for _, held := range transactions {
		held.connection.Lock()
		contexts = append(contexts, held.connection.BeginWrite(held.tab, label))
		held.connection.Unlock()
		ids = append(ids, held.connectionID)
		sessions = append(sessions, held.session)
	}
	answered := task.CommitBeforeQuit(ids, contexts, sessions)
	for _, held := range transactions {
		held.connection.Lock()
		held.connection.EndWrite(label)
		held.connection.Unlock()
	}
	return answered.Problem
}

type fileTab struct {
	connection *app.Connection
	tab        *app.Tab
}

// findUnsavedFiles returns the query tabs with unsaved changes to their SQL file.
func (service *Service) findUnsavedFiles() []fileTab {
	unsaved := []fileTab{}
	for _, connection := range service.workspace.ListConnections() {
		connection.Lock()
		for _, tab := range connection.Tabs {
			if tab.HasUnsavedFile() {
				unsaved = append(unsaved, fileTab{connection: connection, tab: tab})
			}
		}
		connection.Unlock()
	}
	return unsaved
}

// askFiles asks about the SQL files with unsaved changes before the client ends.
func (service *Service) askFiles() app.Outcome {
	unsaved := service.findUnsavedFiles()
	if len(unsaved) == 0 {
		return service.askProfiles()
	}
	names := make([]string, 0, len(unsaved))
	for _, held := range unsaved {
		held.connection.Lock()
		names = append(names, filepath.Base(held.tab.File))
		held.connection.Unlock()
	}
	question := format.BuildQuitFilesQuestion(names)
	return service.workspace.Ask(0, app.Question{
		Kind: app.ChoiceQuestion, Title: format.QuitTitle, Body: question.Body,
		Choices: []app.QuestionChoice{
			{ID: AnswerSaveFiles, Key: "s", Label: question.Save, Detail: question.SaveDetail},
			{ID: AnswerDiscardFiles, Key: "d", Label: question.Discard, Detail: question.DiscardDetail,
				Destructive: true},
			{ID: AnswerCancel, Key: "c", Label: question.Keep, Detail: question.KeepDetail},
		},
	}, func(answer app.Answer) app.Outcome {
		switch answer.Choice {
		case AnswerSaveFiles:
			for _, held := range unsaved {
				held.connection.Lock()
				path := held.tab.File
				held.connection.Unlock()
				if written := files.WriteTabFile(held.connection, held.tab, path); written.Problem != "" {
					return written
				}
			}
			return service.askProfiles()
		case AnswerDiscardFiles:
			return service.askProfiles()
		}
		return app.Outcome{}
	})
}

// askProfiles asks whether the connections that no config file holds are written to it
// before the client ends.
func (service *Service) askProfiles() app.Outcome {
	unsaved := service.workspace.ListUnsavedProfiles()
	if len(unsaved) == 0 {
		return app.Outcome{Done: true}
	}
	return service.workspace.Ask(0, app.Question{
		Kind: app.ConfirmQuestion, Topic: SaveProfilesTopic, Title: format.SaveConnectionTitle,
		Body: format.DescribeSaveOnExit(unsaved, secret.IsAvailable()),
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: format.SaveConnectionYes},
			{ID: app.AnswerNo, Label: format.SaveConnectionNo},
		},
	}, func(answer app.Answer) app.Outcome {
		switch answer.Choice {
		case app.AnswerYes:
			if problem := service.saveProfiles(unsaved); problem != "" {
				return app.Outcome{Problem: problem}
			}
			return app.Outcome{Done: true}
		case app.AnswerNo:
			return app.Outcome{Done: true}
		}
		return app.Outcome{}
	})
}

// saveProfiles writes the connections to the config file, publishes each one written, and
// returns the reason the first one could not be written.
func (service *Service) saveProfiles(unsaved []cfg.Profile) string {
	for saved, profile := range unsaved {
		profile, keyringErr := task.KeepPasswordOutOfTheFile(profile)
		if keyringErr != nil {
			return format.DescribeKeyringFailure(profile.Name, keyringErr.Error(), saved)
		}
		if err := cfg.SaveProfileToFile(profile, "", cfg.ResolveConfigPath()); err != nil {
			return format.DescribeProfileWriteFailure(profile.Name, err.Error(), saved)
		}
		profile.InConfigFile = true
		service.workspace.DropUnsavedProfile(profile.Name)
		service.workspace.KeepProfile(profile.Name, profile)
		service.workspace.Publish(app.ProfileSaved{Profile: profile})
	}
	return ""
}
