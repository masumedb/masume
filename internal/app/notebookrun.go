package app

import (
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query/statement"
)

// RolledBackNotice is the message of a run that rolled a failed transaction back and goes on.
const RolledBackNotice = "the transaction failed and was rolled back; the run goes on"

// DescribeRunScope returns the cells one scope covers.
func DescribeRunScope(scope RunScope) string {
	switch scope {
	case RunCell:
		return "this cell"
	case RunFromCell:
		return "this cell and the ones below it"
	case RunMarkedCells:
		return "the marked cells"
	}
	return "this notebook"
}

// HoldsEveryValue is true while every `:name` of the statements already has a value.
func (tab *Tab) HoldsEveryValue(statements []string) bool {
	for _, written := range statements {
		for _, name := range statement.FindQueryParameters(written) {
			held, found := tab.Parameters[strings.ToLower(name)]
			if !found || held == nil || held == "" {
				return false
			}
		}
	}
	return true
}

// ApplyNotebookParameters reads the parameter cells into the values of the tab, and returns
// the reason they cannot be read.
func (tab *Tab) ApplyNotebookParameters() string {
	values, problems := tab.Notebook.ReadParameterValues()
	if len(problems) > 0 {
		return "the parameter cell cannot be read: " + problems[0]
	}
	for name, value := range values {
		tab.Parameters[name] = value
	}
	return ""
}

// FindReferenceProblem returns why a reference cannot run on this server. An engine without
// a subquery cannot hold the statement of another cell inside one of its own.
func (connection *Connection) FindReferenceProblem(book *Notebook) string {
	if !book.HoldsReferences() {
		return ""
	}
	if core.ResolveEngineInfo(connection.Profile().Engine).Family == core.FamilyMongo {
		return "a cell of this engine cannot name another cell; " +
			"write the values into the statement instead"
	}
	return ""
}

// DescribeEngineMismatch returns the warning of a notebook written for another engine, and
// nothing where the engines match.
func (connection *Connection) DescribeEngineMismatch(book *Notebook) string {
	if book.Engine == "" {
		return ""
	}
	held := string(connection.Profile().Engine)
	if strings.EqualFold(book.Engine, held) {
		return ""
	}
	return "this notebook was written for " + book.Engine + "; this connection is " + held
}

// OpensNotebookTransaction is true where the policy asks for one transaction and this run
// is the one that opens it. The message is the notice of a server without transactions.
func (connection *Connection) OpensNotebookTransaction(tab *Tab) (bool, string) {
	book := tab.Notebook
	if !book.Run.RunsInOneTransaction() || book.HoldsTransaction {
		return false, ""
	}
	if !connection.Session.Capabilities().HasTransactions {
		return false, "no transactions on this server; every cell commits itself"
	}
	// A transaction the reader opened stays theirs to close.
	if connection.ReadTabTransactionState(tab) != db.TransactionNone {
		return false, ""
	}
	book.HoldsTransaction = true
	return true, ""
}

// FocusFailedCell moves the list to the cell a failed result belongs to, and returns the
// message that names it. A result of no cell returns nothing.
func (tab *Tab) FocusFailedCell(index int) string {
	book := tab.Notebook
	if book == nil {
		return ""
	}
	at := book.FindCellOfResult(index)
	if at < 0 {
		return ""
	}
	tab.KeepFocusedCell()
	book.FocusCell(at)
	tab.SettleFocusedCell()
	written := "cell " + strconv.Itoa(at+1) + " failed"
	if book.HoldsTransaction {
		written += "; the transaction is still open"
	}
	return written
}

// ContinuesAfterFailure is true while the policy of the notebook runs the cells after a
// failed one.
func (tab *Tab) ContinuesAfterFailure() bool {
	return tab.Kind == TabNotebook && tab.Notebook != nil &&
		!tab.Notebook.Run.StopsOnError() && !tab.Notebook.Stopped
}
