package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
)

// describeChatSource returns the agent or the provider and model the chat sends to.
func (model *Model) describeChatSource() string {
	return model.workspace.BuildAiSource().Describe()
}

// describeChatProblem returns what to configure before the chat can ask, and an empty string
// where it can ask now.
func (model *Model) describeChatProblem() string {
	return model.workspace.BuildAiSource().DescribeProblem()
}

// switchAiAgent changes the agent the chat would send to.
func (model *Model) switchAiAgent(
	connection *app.Connection, name string,
) (tea.Model, tea.Cmd) {
	if !model.chatService.ChooseAgent(name) {
		return model, nil
	}
	connection.Show("ai agent set to " + name)
	return model, nil
}
