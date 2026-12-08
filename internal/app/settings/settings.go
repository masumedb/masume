// Package settings reads and writes the settings of the workspace: the settings a front
// end applies, the settings pages, the themes, the key presets and the AI sources.
package settings

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/masumedb/masume/internal/acp"
	"github.com/masumedb/masume/internal/ai"
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/palette"
	"github.com/masumedb/masume/internal/theme"
)

// Service writes the settings of a workspace.
type Service struct {
	workspace *app.Workspace

	mu sync.Mutex
	// agentModels is the models each agent offered when ListPageAgentModels asked it.
	agentModels map[string][]string
}

// NewService returns the settings service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace, agentModels: map[string][]string{}}
}

// ChangeView is the answer of a change of one setting: the settings with the change, the
// problem that kept the change out of the config file, and whether the config file changed.
type ChangeView struct {
	Sources cfg.SettingsSources `json:"-"`
	Problem string              `json:"problem"`
	Written bool                `json:"written"`
}

// ChangeSetting writes one row of the settings pages at a path into the config file of the
// user, and keeps the settings in the workspace in place of a chosen AI source and key
// preset. A value the settings refuse changes nothing.
func (service *Service) ChangeSetting(sources cfg.SettingsSources, path []string, key, value string) ChangeView {
	built, updates, err := cfg.ApplySetting(sources, path, key, value)
	if err != nil {
		return ChangeView{Sources: sources, Problem: err.Error()}
	}
	if len(updates) == 0 {
		return ChangeView{Sources: sources}
	}
	if err := cfg.SaveTables(cfg.ResolveConfigPath(), updates); err != nil {
		return ChangeView{Sources: sources, Problem: db.DescribeError(err)}
	}
	service.workspace.KeepSettings(built)
	return ChangeView{Sources: built, Written: true}
}

// AiSourceView is one provider or agent of the AI section, with whether the chat can use it.
type AiSourceView struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Label   string `json:"label"`
	Model   string `json:"model"`
	InUse   bool   `json:"inUse"`
	Ready   bool   `json:"ready"`
	Problem string `json:"problem"`
}

// ListAiSources returns every provider and agent of the AI settings, as the providers and
// agents pages of the settings list them.
func (service *Service) ListAiSources() []AiSourceView {
	return BuildAiSources(service.workspace.ReadConfig().Ai)
}

// BuildAiSources returns every provider and agent of AI settings, with the model, whether the
// chat uses it, and what keeps it from running.
func BuildAiSources(config cfg.AiConfig) []AiSourceView {
	sources := []AiSourceView{}
	for _, id := range cfg.AiProviderIDs {
		problem := ai.DescribeMissingSetting(config, id)
		if short, _, cut := strings.Cut(problem, ":"); cut {
			problem = short
		}
		sources = append(sources, AiSourceView{
			Kind: "provider", ID: string(id), Label: palette.DescribeProvider(id),
			Model: config.Providers[id].Model, InUse: config.DefaultAgent == "" && config.DefaultProvider == id,
			Ready: problem == "", Problem: problem,
		})
	}
	for _, name := range config.ListAgentNames() {
		settings := config.Agents[name]
		problem := ""
		if !cfg.FindsAgentCommand(settings) {
			problem = format.AgentNotInstalled
		}
		sources = append(sources, AiSourceView{
			Kind: "agent", ID: name, Label: name, Model: settings.Model,
			InUse: config.DefaultAgent == name, Ready: problem == "", Problem: problem,
		})
	}
	return sources
}

// modelListTimeout is the time an agent has to report the models it offers.
const modelListTimeout = 2 * time.Minute

// AgentModelsView is the models an agent offers and the notice that counts them, or the
// problem that kept the agent from answering.
type AgentModelsView struct {
	Models  []string `json:"models"`
	Notice  string   `json:"notice"`
	Problem string   `json:"problem"`
}

// ListAgentModels starts an agent of the AI settings, reads the models it offers and closes
// it. It asks the agent nothing.
func (service *Service) ListAgentModels(name string) AgentModelsView {
	settings, held := service.workspace.ReadConfig().Ai.Agents[name]
	if !held {
		return AgentModelsView{Models: []string{}}
	}
	ctx, stop := context.WithTimeout(context.Background(), modelListTimeout)
	defer stop()
	found, err := acp.ListModels(ctx, settings)
	if err != nil {
		return AgentModelsView{Models: []string{}, Problem: db.DescribeError(err)}
	}
	models := make([]string, 0, len(found))
	for _, option := range found {
		models = append(models, option.Value)
	}
	return AgentModelsView{Models: models, Notice: format.DescribeAgentModels(name, len(models))}
}

// ThemeImportView is the theme an import wrote and the notice of the import, or the problem
// of the import.
type ThemeImportView struct {
	Name  string `json:"name"`
	Text  string `json:"text"`
	Error string `json:"error"`
}

// ImportTheme writes a VS Code colour theme file as a theme file of the config directory.
func (service *Service) ImportTheme(path string) ThemeImportView {
	imported, _, err := theme.ImportVSCodeThemeFile(
		core.ExpandHomePath(path), cfg.ResolveThemesPath(cfg.ResolveConfigPath()))
	if err != nil {
		applog.Error("theme import failed: %s", err.Error())
		return ThemeImportView{Error: format.ThemeNotImported + err.Error()}
	}
	line := theme.DescribeThemeImport(imported)
	applog.Info("%s", line)
	return ThemeImportView{Name: imported.Name, Text: line}
}
