package task

import (
	"context"

	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
)

// DatabasesListed returns the databases of the server of one connection.
type DatabasesListed struct {
	ConnectionID int
	Names        []string
	Problem      string
}

// ListDatabases asks the server for its databases.
func ListDatabases(connectionID int, session db.Session) DatabasesListed {
	answered := DatabasesListed{ConnectionID: connectionID}
	lister, lists := db.FindDatabaseLister(session)
	if !lists {
		answered.Problem = string(session.Describe().Profile.Engine) + " cannot list databases"
		return answered
	}
	ctx, stop := context.WithTimeout(context.Background(), ReadTimeout)
	defer stop()
	names, err := lister.ListDatabases(ctx)
	if err != nil {
		answered.Problem = db.DescribeError(err)
		return answered
	}
	answered.Names = names
	return answered
}

// DatabaseSwitched returns one attempt at opening a session to another database.
type DatabaseSwitched struct {
	ConnectionID int
	Database     string
	Opened       db.SessionSet
	Problem      string
}

// SwitchDatabase opens a session to another database of the server of the connection.
func SwitchDatabase(
	connectionID int, open func(database string) (db.SessionSet, error), database string,
) DatabaseSwitched {
	answered := DatabaseSwitched{ConnectionID: connectionID, Database: database}
	opened, err := open(database)
	if err != nil {
		answered.Problem = err.Error()
		return answered
	}
	applog.Info("%s: switched to database %s",
		opened.Session.Describe().Profile.Name, format.DescribeDatabase(database))
	answered.Opened = opened
	return answered
}

// CloseSessionSet closes a session with its tab sessions and what was started to reach
// the server.
func CloseSessionSet(retired db.SessionSet) {
	CloseConnection(retired.Session, retired.PreConnect, retired.TabSessions...)
}
