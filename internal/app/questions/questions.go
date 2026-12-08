// Package questions answers the questions that the flows of the workspace ask.
package questions

import "github.com/masumedb/masume/internal/app"

// Service answers the questions of a workspace.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the questions service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// Answer continues the flow that asked a question, and returns the next outcome of the flow.
// An empty choice cancels the question.
func (service *Service) Answer(questionID int, answer app.Answer) app.Outcome {
	return service.workspace.Answer(questionID, answer)
}
