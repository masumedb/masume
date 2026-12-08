package chatrun

import (
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/writeplan"
)

// Usage is the connection token usage for the current client session.
type Usage struct {
	InputTokens  int
	OutputTokens int
	// CachedInputTokens is the cached portion of InputTokens.
	CachedInputTokens int
}

// Add sums what a run spent into the total of the connection.
func (usage Usage) Add(spent Usage) Usage {
	return Usage{
		InputTokens:       usage.InputTokens + spent.InputTokens,
		OutputTokens:      usage.OutputTokens + spent.OutputTokens,
		CachedInputTokens: usage.CachedInputTokens + spent.CachedInputTokens,
	}
}

// PendingRun is a statement the chat wants to run, waiting for the user to allow it.
type PendingRun struct {
	// Summary is the statement risk and environment.
	Summary string
	SQL     string
	// The measured write plan as text, or empty when unavailable.
	Plan []string
}

// EventKind is the response event category.
type EventKind string

// The things a run reports.
const (
	// TextStarted opens a block of text that follows an earlier one.
	TextStarted  EventKind = "text-started"
	TextArrived  EventKind = "text"
	StepStarted  EventKind = "step-started"
	StepFinished EventKind = "step-finished"
	// RunAsked asks the user whether a statement may run.
	RunAsked EventKind = "run-asked"
	// TableRead marks a relation the chat described as read in the tree as well.
	TableRead EventKind = "table-read"
	// UndoKept hands over the undo of a write that ran.
	UndoKept EventKind = "undo-kept"
	// HistoryFailed reports a failed history write.
	HistoryFailed EventKind = "history-failed"
	// Ended is the final event with usage and error details.
	Ended EventKind = "ended"
)

// Event is one thing a run reported.
type Event struct {
	// Run is the response sequence for rejecting stale events.
	Run  int
	Kind EventKind
	Text string
	// StepID is the id of the call a step event is about.
	StepID string
	Ask    PendingRun
	// Allowed carries the answer of the user back to the statement that waits for it.
	Allowed chan bool
	Usage   Usage
	Problem string
	// The relation the chat described, and what the server said about it.
	Table  db.TableRef
	Detail db.TableDetail
	Undo   writeplan.Undo
}
