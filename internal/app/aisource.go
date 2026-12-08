package app

import (
	"slices"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/chatrun"
)

// aiSource is the provider or the agent the chat sends to. Chosen is true once the user chose
// a source in place of the default of the AI settings.
type aiSource struct {
	provider cfg.AiProviderID
	agent    string
	chosen   bool
}

// followAiDefaults makes the default provider or agent of the AI settings the source of the
// chat where the user chose none. The caller holds the lock of the workspace.
func (workspace *Workspace) followAiDefaults() {
	if !workspace.ai.chosen {
		workspace.ai.provider, workspace.ai.agent = workspace.config.Ai.DefaultProvider, workspace.config.Ai.DefaultAgent
	}
}

// ReadAiConfig returns the AI settings.
func (workspace *Workspace) ReadAiConfig() cfg.AiConfig {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	return workspace.config.Ai
}

// ChooseAiProvider makes the chat send to a provider, and returns false for an unknown one.
func (workspace *Workspace) ChooseAiProvider(id cfg.AiProviderID) bool {
	if !slices.Contains(cfg.AiProviderIDs, id) {
		return false
	}
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	workspace.ai.provider, workspace.ai.agent, workspace.ai.chosen = id, "", true
	return true
}

// ChooseAiAgent makes the chat send to an agent of the settings, and returns false for an
// agent the settings do not hold.
func (workspace *Workspace) ChooseAiAgent(name string) bool {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	if _, held := workspace.config.Ai.Agents[name]; !held {
		return false
	}
	workspace.ai.agent, workspace.ai.chosen = name, true
	return true
}

// BuildAiSource returns the provider or the agent the chat sends to, with the AI settings.
func (workspace *Workspace) BuildAiSource() chatrun.Source {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	return chatrun.Source{Config: workspace.config.Ai, Provider: workspace.ai.provider, Agent: workspace.ai.agent}
}
