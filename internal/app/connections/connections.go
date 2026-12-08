// Package connections closes connections, switches their database and ends the client.
package connections

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/task"
)

// Service closes connections, switches their database and ends the client.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the connections service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// CloseConnection closes a connection with every tab on it. It asks first when the
// connection has more than one tab, staged changes or an open transaction.
func (service *Service) CloseConnection(connectionID int) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	staged, transactions := connection.CountUnwrittenWork()
	tabs, name := len(connection.Tabs), connection.Profile().Name
	connection.Unlock()
	if tabs <= 1 && staged == 0 && transactions == 0 {
		return service.closeNow(connectionID)
	}
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.ConfirmQuestion, Title: format.CloseConnectionTitle,
		Body:        format.DescribeCloseConnection(name, tabs, staged, transactions),
		Destructive: staged > 0 || transactions > 0,
		Choices: []app.QuestionChoice{
			{ID: app.AnswerYes, Label: format.CloseConnectionYes},
			{ID: app.AnswerNo},
		},
	}, func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		return service.closeNow(connectionID)
	})
}

// closeNow takes a connection out of the workspace, stops its runs and its chat, and closes
// its sessions.
func (service *Service) closeNow(connectionID int) app.Outcome {
	connection, found := service.workspace.RemoveConnection(connectionID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	session, preConnect := connection.Session, connection.PreConnect
	tabSessions := connection.TakeTabSessions()
	name := connection.Profile().Name
	connection.StopRuns()
	connection.StopExport()
	connection.StopImport()
	connection.StopDump()
	connection.Chat.Stopped()
	connection.Unlock()
	applog.Info("%s: disconnected", name)
	go task.CloseConnection(session, preConnect, tabSessions...)
	return app.Outcome{Done: true}
}
