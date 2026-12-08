package app

import (
	"github.com/masumedb/masume/internal/format"
)

// QuestionKind is the form of a question.
type QuestionKind string

// The question kinds.
const (
	ConfirmQuestion   QuestionKind = "confirm"
	ChoiceQuestion    QuestionKind = "choice"
	FormQuestion      QuestionKind = "form"
	WritePlanQuestion QuestionKind = "writePlan"
	PasswordQuestion  QuestionKind = "password"
)

// Question is a flow that stopped for an answer.
type Question struct {
	ID         int              `json:"id"`
	Connection int              `json:"connection"`
	Kind       QuestionKind     `json:"kind"`
	Title      string           `json:"title"`
	Body       string           `json:"body"`
	Choices    []QuestionChoice `json:"choices"`
	Fields     []QuestionField  `json:"fields"`
	// Topic is the subject of a question that a front end treats apart, or empty.
	Topic string `json:"topic"`
	// Destructive is true for a question whose yes cannot be taken back.
	Destructive bool `json:"destructive"`
	// Plan is the plan rows of a write.
	Plan []PlanRow `json:"plan"`
	// WritePlan is the measured write of a write plan question. It is not sent as JSON.
	WritePlan *WritePlanView `json:"-"`
}

// QuestionChoice is one answer of a question. An empty label of a confirm question is the
// default label of the front end.
type QuestionChoice struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Label       string `json:"label"`
	Detail      string `json:"detail"`
	Destructive bool   `json:"destructive"`
}

// The answers of a confirm question. An empty choice cancels a question of any kind.
const (
	AnswerYes    = "yes"
	AnswerNo     = "no"
	AnswerCommit = "commit"
)

// OverwriteTopic is the topic of the question before a file is written over.
const OverwriteTopic = "overwrite"

// BuildOverwriteQuestion returns the question before a file is written over.
func BuildOverwriteQuestion(path string) Question {
	return Question{
		Kind: ConfirmQuestion, Topic: OverwriteTopic, Title: format.OverwriteTitle,
		Body: format.DescribeOverwrite(path), Destructive: true,
		Choices: []QuestionChoice{
			{ID: AnswerYes, Label: format.OverwriteYes}, {ID: AnswerNo, Label: format.DiscardNo},
		},
	}
}

// FindChoice returns the answer of a question with an ID.
func (question Question) FindChoice(id string) (QuestionChoice, bool) {
	for _, choice := range question.Choices {
		if choice.ID == id {
			return choice, true
		}
	}
	return QuestionChoice{}, false
}

// FindField returns the input of a question with an ID.
func (question Question) FindField(id string) (QuestionField, bool) {
	for _, field := range question.Fields {
		if field.ID == id {
			return field, true
		}
	}
	return QuestionField{}, false
}

// QuestionField is one input of a form or password question.
type QuestionField struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Value   string   `json:"value"`
	Secret  bool     `json:"secret"`
	Options []string `json:"options"`
}

// PlanRow is one line of a write plan.
type PlanRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Answer is the reply to a question: the ID of the chosen answer and the field values by
// field ID.
type Answer struct {
	Choice string            `json:"choice"`
	Values map[string]string `json:"values"`
}

// Outcome is the result of a command or an answer: the next question, a notice, a problem,
// and whether the flow did what the command asked. An empty outcome is a flow that stopped
// with no change.
type Outcome struct {
	Question *Question `json:"question"`
	Notice   string    `json:"notice"`
	Problem  string    `json:"problem"`
	Done     bool      `json:"done"`
}

// Continuation is the rest of a flow after its question is answered.
type Continuation func(Answer) Outcome

type pendingQuestion struct {
	question     Question
	continuation Continuation
}

// Ask stops a flow of a connection with a question and keeps the continuation. While
// another question of the connection is pending, Ask returns that question and drops the
// continuation. A connection that is not open returns an empty outcome. Connection ID 0 is
// the workspace itself, for a flow of no connection.
func (workspace *Workspace) Ask(connectionID int, question Question, continuation Continuation) Outcome {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	pending := workspace.findPending(connectionID)
	if pending == nil {
		return Outcome{}
	}
	if *pending != nil {
		held := (*pending).question
		return Outcome{Question: &held}
	}
	workspace.nextQuestionID++
	question.ID, question.Connection = workspace.nextQuestionID, connectionID
	*pending = &pendingQuestion{question: question, continuation: continuation}
	asked := question
	return Outcome{Question: &asked}
}

// FindPendingQuestion returns the question a connection waits on.
func (workspace *Workspace) FindPendingQuestion(connectionID int) (Question, bool) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	pending := workspace.findPending(connectionID)
	if pending == nil || *pending == nil {
		return Question{}, false
	}
	return (*pending).question, true
}

// DropQuestion forgets the pending question of a connection, or of the workspace for ID 0.
// An answer to it returns an empty outcome.
func (workspace *Workspace) DropQuestion(connectionID int) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	if pending := workspace.findPending(connectionID); pending != nil {
		*pending = nil
	}
}

// findPending returns the pending question slot of a connection, or of the workspace for
// ID 0, and nil for a connection that is not open. The caller holds the lock.
func (workspace *Workspace) findPending(connectionID int) **pendingQuestion {
	if connectionID == 0 {
		return &workspace.pending
	}
	entry := workspace.findEntry(connectionID)
	if entry == nil {
		return nil
	}
	return &entry.pending
}

// Answer continues the flow that asked a question and returns its next outcome. An answer
// to a question that is no longer pending returns an empty outcome.
func (workspace *Workspace) Answer(questionID int, answer Answer) Outcome {
	workspace.mu.Lock()
	var continuation Continuation
	if workspace.pending != nil && workspace.pending.question.ID == questionID {
		continuation = workspace.pending.continuation
		workspace.pending = nil
	}
	for at := range workspace.entries {
		entry := &workspace.entries[at]
		if entry.pending != nil && entry.pending.question.ID == questionID {
			continuation = entry.pending.continuation
			entry.pending = nil
			break
		}
	}
	workspace.mu.Unlock()
	if continuation == nil {
		return Outcome{}
	}
	return continuation(answer)
}

// findEntry returns the entry of a connection ID, or nil. The caller holds the lock.
func (workspace *Workspace) findEntry(connectionID int) *workspaceEntry {
	for at := range workspace.entries {
		if workspace.entries[at].id == connectionID {
			return &workspace.entries[at]
		}
	}
	return nil
}
