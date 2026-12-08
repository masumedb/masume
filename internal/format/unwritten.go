package format

import (
	"strconv"
	"strings"
)

// DescribeUnwrittenWork returns the sentence of a question about the work that quitting,
// closing a tab or closing a connection discards.
func DescribeUnwrittenWork(verb string, staged, transactions int) string {
	parts := make([]string, 0, 2)
	if staged > 0 {
		parts = append(parts, FormatCountOf(int64(staged), "staged change", "staged changes"))
	}
	if transactions > 0 {
		parts = append(parts, FormatCountOf(int64(transactions), "open transaction", "open transactions"))
	}
	return verb + " discards " + strings.Join(parts, " and ") + "."
}

// CloseTabQuestion is the question before a tab with staged changes or an open transaction
// closes: the title, the text and the answers.
type CloseTabQuestion struct {
	Title, Body string
	// Apply, Discard and Keep are the answers before a tab with staged changes closes, each
	// with its detail.
	Apply, ApplyDetail     string
	Discard, DiscardDetail string
	Keep, KeepDetail       string
	// RollBack is the answer before a tab with an open transaction closes.
	RollBack string
}

// BuildCloseTabQuestion returns the question before a tab closes. For a tab with an open
// transaction, the body counts the transaction.
func BuildCloseTabQuestion(staged int, transaction bool) CloseTabQuestion {
	pronoun := "them"
	if staged == 1 {
		pronoun = "it"
	}
	question := CloseTabQuestion{
		Title: "close tab", Body: "This tab has " + DescribeStagedChanges(staged) + ".",
		Apply: "apply and close", ApplyDetail: "applies " + pronoun + ", then closes the tab",
		Discard: "discard and close", DiscardDetail: "discards " + pronoun,
		Keep: "keep the tab", KeepDetail: "changes nothing",
		RollBack: "roll back and close",
	}
	if transaction {
		question.Body = DescribeUnwrittenWork("Closing", staged, 1)
	}
	return question
}

// BuildCloseFileQuestion returns the question before a tab with unsaved changes to its SQL
// file closes. Apply saves the file.
func BuildCloseFileQuestion(name string) CloseTabQuestion {
	return CloseTabQuestion{
		Title: "close tab", Body: name + " has unsaved changes.",
		Apply: "save and close", ApplyDetail: "writes the file, then closes the tab",
		Discard: "discard and close", DiscardDetail: "drops the changes",
		Keep: "keep the tab", KeepDetail: "changes nothing",
	}
}

// The title and the answer of the question before a connection with several tabs or
// unwritten work closes.
const (
	CloseConnectionTitle = "close connection"
	CloseConnectionYes   = "close connection"
)

// DescribeCloseConnection returns the body of the question before a connection closes.
func DescribeCloseConnection(profileName string, tabs, staged, transactions int) string {
	body := strconv.Itoa(tabs) + " tabs are open on " + profileName + "."
	if tabs == 1 {
		body = "One tab is open on " + profileName + "."
	}
	if staged > 0 || transactions > 0 {
		body += " " + DescribeUnwrittenWork("Closing", staged, transactions)
	}
	return body + " Close the connection and every tab?"
}

// The title and the answers of the question before the client quits with unwritten work.
const (
	QuitTitle    = "quit"
	QuitDiscard  = "quit and discard"
	QuitRollBack = "roll back and quit"
	QuitCommit   = "commit and quit"
	QuitKeep     = "keep working"
)

// QuitFilesQuestion is the question before the client quits with unsaved changes to SQL
// files: the body and the answers, each with its detail.
type QuitFilesQuestion struct {
	Body                   string
	Save, SaveDetail       string
	Discard, DiscardDetail string
	Keep, KeepDetail       string
}

// BuildQuitFilesQuestion returns the question before the client quits with unsaved changes
// to the SQL files of these names.
func BuildQuitFilesQuestion(names []string) QuitFilesQuestion {
	question := QuitFilesQuestion{
		Body: names[0] + " has unsaved changes.",
		Save: "save and quit", SaveDetail: "writes the file, then quits",
		Discard: "quit without saving", DiscardDetail: "drops the changes",
		Keep: QuitKeep, KeepDetail: "changes nothing",
	}
	if len(names) > 1 {
		question.Body = strconv.Itoa(len(names)) + " files have unsaved changes: " +
			strings.Join(names, ", ") + "."
		question.SaveDetail = "writes the files, then quits"
	}
	return question
}
