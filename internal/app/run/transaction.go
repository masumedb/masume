package run

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/task"
)

// RunTransaction begins, commits or rolls back the transaction of the session of a tab. The
// step is "begin", "commit" or "rollback".
func (service *Service) RunTransaction(connectionID, tabID int, step string) app.Outcome {
	transactionStep, known := task.ParseTransactionStep(step)
	if !known {
		return app.Outcome{}
	}
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	session := connection.ResolveTabSession(tab)
	ctx := connection.BeginWrite(tab, step)
	connection.Unlock()
	problem := task.RunTransaction(ctx, session, transactionStep)
	connection.Lock()
	connection.EndTabWrite(tab, step)
	connection.Unlock()
	if problem != "" {
		return app.Outcome{Problem: problem}
	}
	switch transactionStep {
	case task.TransactionBegin:
		return app.Outcome{Notice: format.TransactionOpened, Done: true}
	case task.TransactionCommit:
		return app.Outcome{Notice: format.TransactionCommit, Done: true}
	}
	return app.Outcome{Notice: format.TransactionRollback, Done: true}
}

// SetAutocommit switches autocommit of a connection. With autocommit off, a statement opens a
// transaction first.
func (service *Service) SetAutocommit(connectionID int, on bool) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	connection.Autocommit = on
	connection.Unlock()
	if on {
		return app.Outcome{Notice: format.AutocommitOn, Done: true}
	}
	return app.Outcome{Notice: format.AutocommitOff, Done: true}
}
