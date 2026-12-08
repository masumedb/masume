package app

import "fmt"

// notebookRequest is what the model is asked for when it builds a notebook. The system
// prompt asks for one fenced block per answer, and a notebook is several, so this asks for
// several plainly.
const notebookRequest = "Build a notebook of this database for: %s\n\n" +
	"Answer as a notebook, not as one query. Write a short line of prose for each step, " +
	"and one fenced sql block per query. Use several fenced blocks in this answer, one " +
	"for each query, and open every query with a `-- name` comment line that names it. " +
	"Where a value belongs to the reader, write it as a :name mark rather than a literal. " +
	"Run nothing."

// BuildNotebookRequest returns the message that asks the model for a notebook of a subject.
func BuildNotebookRequest(subject string) string {
	return fmt.Sprintf(notebookRequest, subject)
}

// The lines of a notebook built from the chat.
const (
	NotebookRequestHint = "the model answers with one cell per query, and runs nothing"
	NoReplyToKeep       = "the model wrote no reply to keep"
	NoReplyCell         = "the reply holds no cell to keep"
	ReplyNotebookOpened = "the reply is a notebook; nothing ran"
	NoChatToKeep        = "this conversation holds nothing to keep yet"
	ChatNotebookOpened  = "the conversation is a notebook; the save key writes it to a file"
)
