package connections

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/task"
)

// DatabaseList is the rows of the database menu, or why they could not be listed.
type DatabaseList struct {
	Rows    []app.MenuAction `json:"rows"`
	Problem string           `json:"problem"`
}

// ListDatabases returns the rows of the database menu of a connection.
func (service *Service) ListDatabases(connectionID int) DatabaseList {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return DatabaseList{Problem: format.NoConnectionOpen}
	}
	connection.Lock()
	refusal, refused := connection.FindSwitchRefusal()
	session, profile := connection.Session, connection.Profile()
	connection.Unlock()
	if refused {
		return DatabaseList{Problem: refusal}
	}
	listed := task.ListDatabases(connectionID, session)
	if listed.Problem != "" {
		return DatabaseList{Problem: format.DescribeDatabaseListFailure(listed.Problem)}
	}
	return DatabaseList{Rows: app.BuildDatabaseActions(listed.Names, profile.Database, profile.Engine)}
}

// SwitchDatabase puts a session to the database of a row of the database menu in place of
// the session of a connection. The tabs keep their text and their results.
func (service *Service) SwitchDatabase(connectionID int, choice string) app.Outcome {
	database, known := app.ReadDatabaseChoice(choice)
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !known || !found {
		return app.Outcome{Problem: format.NoSuchDatabase}
	}
	connection.Lock()
	current := connection.Profile().Database
	refusal, refused := connection.FindSwitchRefusal()
	open := connection.OpenDatabase
	connection.Unlock()
	switch {
	case database == current:
		return app.Outcome{Notice: format.DescribeAlreadyOnDatabase(database)}
	case refused:
		return app.Outcome{Problem: refusal}
	}

	switched := task.SwitchDatabase(connectionID, open, database)
	if switched.Problem != "" {
		return app.Outcome{Problem: format.DescribeDatabaseSwitchFailure(database, switched.Problem)}
	}
	connection.Lock()
	if _, _, open := service.workspace.FindConnection(connectionID); !open {
		connection.Unlock()
		go task.CloseSessionSet(switched.Opened)
		return app.Outcome{Problem: format.ConnectionClosed}
	}
	if refusal, refused := connection.FindSwitchRefusal(); refused {
		connection.Unlock()
		go task.CloseSessionSet(switched.Opened)
		return app.Outcome{Problem: refusal}
	}
	retired := connection.ReplaceSession(switched.Opened)
	connection.Unlock()
	go task.CloseSessionSet(retired)
	return app.Outcome{Notice: format.DescribeDatabaseSwitched(database), Done: true}
}
