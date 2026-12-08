package connections

import (
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/task"
)

// CheckHealth asks the server of a connection whether it still answers, checks the user
// connections that were idle for the keepalive period, and opens a session that stopped
// answering again where it can. The notices are those of the connection. It returns the wait
// before the next check, and 0 for a connection that is not open.
func (service *Service) CheckHealth(connectionID int) time.Duration {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return 0
	}
	connection.Lock()
	session, checkers := connection.Session, connection.ListIdleCheckers()
	connection.Unlock()
	if len(checkers) > 0 {
		go task.CheckIdleConnections(checkers)
	}
	problem := task.PingSession(session)

	connection.Lock()
	keepalive := connection.Profile().Keepalive
	if !connection.IsCurrentSession(session) {
		backoff := task.ResolveHealthBackoff(0, keepalive)
		connection.Unlock()
		return backoff
	}
	if problem == "" {
		if connection.Health != app.HealthOk {
			connection.Show(format.ServerRespondsAgain)
		}
		connection.Health, connection.HealthFailures, connection.HealthProblem = app.HealthOk, 0, ""
		backoff := task.ResolveHealthBackoff(connection.HealthFailures, keepalive)
		connection.Unlock()
		return backoff
	}
	connection.HealthFailures++
	connection.HealthProblem = problem
	if reconnectable, reopens := db.FindReconnectable(connection.Session); reopens {
		connection.Health = app.HealthReconnecting
		connection.Unlock()
		outcome := task.Reconnect(reconnectable)
		connection.Lock()
		defer connection.Unlock()
		service.keepReconnect(connection, outcome)
		return task.ResolveHealthBackoff(connection.HealthFailures, keepalive)
	}
	if connection.Health == app.HealthOk {
		connection.ShowError(format.ServerDidNotAnswer + ": " + problem)
	}
	connection.Health = app.HealthDown
	backoff := task.ResolveHealthBackoff(connection.HealthFailures, keepalive)
	connection.Unlock()
	return backoff
}

// keepReconnect keeps what an attempt at opening the connection again did. A connection that
// comes back does not bring the work back: the server rolled it back already. The caller
// holds the lock of the connection.
func (service *Service) keepReconnect(connection *app.Connection, outcome db.ReconnectOutcome) {
	if outcome.Reconnected {
		connection.Health, connection.HealthFailures, connection.HealthProblem = app.HealthOk, 0, ""
		if outcome.TransactionLost {
			connection.ShowError(format.Reconnected + format.TransactionLost)
		} else {
			connection.Show(format.Reconnected)
		}
		detached := connection.DetachIdleTabSessions()
		go func() {
			for _, session := range detached {
				_ = session.Close()
			}
		}()
		return
	}
	connection.Health = app.HealthDown
	problem := outcome.Problem
	if problem == "" {
		problem = format.ServerDidNotAnswer
	}
	lost := ""
	if outcome.TransactionLost {
		lost = format.TransactionLost
	}
	connection.ShowError(format.CannotReconnect + problem + lost)
}

// CloseAll closes every connection of the workspace with its sessions, and stops their runs
// and chats.
func (service *Service) CloseAll() {
	for _, connection := range service.workspace.CloseAllConnections() {
		connection.Lock()
		session, preConnect := connection.Session, connection.PreConnect
		tabSessions := connection.TakeTabSessions()
		applog.Info("%s: disconnected", connection.Profile().Name)
		connection.StopRuns()
		connection.StopExport()
		connection.StopImport()
		connection.StopDump()
		connection.Chat.Stopped()
		connection.Unlock()
		task.CloseConnection(session, preConnect, tabSessions...)
	}
}
