package db

import (
	"context"
	"io"

	"github.com/masumedb/masume/internal/cfg"
)

// DatabaseLister lists the databases of the server. Only an engine whose ListsDatabases is
// true has one.
type DatabaseLister interface {
	ListDatabases(ctx context.Context) ([]string, error)
}

// FindDatabaseLister searches the session and its wrappers for a DatabaseLister.
func FindDatabaseLister(session Session) (DatabaseLister, bool) {
	for session != nil {
		if reconnecting, is := session.(*ReconnectingSession); is {
			held, done := reconnecting.hold()
			_, lists := FindDatabaseLister(held)
			done()
			if !lists {
				return nil, false
			}
			return reconnecting, true
		}
		if lister, lists := session.(DatabaseLister); lists {
			return lister, true
		}
		wrapper, wraps := session.(interface{ unwrapSession() Session })
		if !wraps {
			return nil, false
		}
		session = wrapper.unwrapSession()
	}
	return nil, false
}

// ListDatabases returns the databases of the server of the current session.
func (session *ReconnectingSession) ListDatabases(ctx context.Context) ([]string, error) {
	held, done := session.hold()
	defer done()
	lister, lists := FindDatabaseLister(held)
	if !lists {
		return nil, NewUnsupportedError("list its databases")
	}
	return lister.ListDatabases(ctx)
}

// ReadNameColumn returns the non-empty values of the "name" column of the rows.
func ReadNameColumn(rows []map[string]any) []string {
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		if name := ReadAnyText(row["name"]); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// SessionSet is an open session with the parts that close with it.
type SessionSet struct {
	Session Session
	// OpenTabSession opens the session of one tab. With nil, every tab runs on Session.
	OpenTabSession func(ctx context.Context) (Session, error)
	// OpenDatabase opens a session to another database of the same server, with the same
	// profile and password. With nil, the connection cannot switch databases.
	OpenDatabase func(database string) (SessionSet, error)
	PreConnect   *cfg.PreConnectHandle
	TabSessions  []io.Closer
}
