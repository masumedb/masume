// Package palette lists the rows of the command palette and of the help with the key
// settings in use, and switches the key preset.
package palette

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/help"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/palette"
)

// Service lists the palette and help rows of a workspace.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the palette service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// buildRegistry returns the key bindings of the key settings in use.
func (service *Service) buildRegistry(offersAi bool) *keymap.Registry {
	keys := service.workspace.ResolveKeySettings()
	registry := keymap.NewRegistry()
	registry.ApplyKeySettings(keymap.FindPreset(keys.Preset), keys.Choices, offersAi)
	return registry
}

// ChooseKeyPreset makes a key preset the preset in use without a change to the config file,
// and returns false for an unknown preset.
func (service *Service) ChooseKeyPreset(id string) bool {
	preset, known := cfg.FindPresetID(id)
	if known {
		service.workspace.ChooseKeyPreset(preset)
	}
	return known
}

// RowsRequest is the state of a front end the palette rows depend on: the tab, its editor
// text, whether the result view on show is the plan, the split view, the rows run last and
// the count of the config file problems.
type RowsRequest struct {
	Connection int      `json:"connection"`
	Tab        int      `json:"tab"`
	Text       string   `json:"text"`
	Plan       bool     `json:"plan"`
	Split      bool     `json:"split"`
	Stacked    bool     `json:"stacked"`
	Recent     []string `json:"recent"`
	Problems   int      `json:"problems"`
}

// RowView is one row of the command palette.
type RowView struct {
	ID     string `json:"id"`
	Group  string `json:"group"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Chord  string `json:"chord"`
}

// ListRows returns the rows of the command palette for a tab with the editor text and the
// result view of the request, with the sidebar and the result shown.
func (service *Service) ListRows(request RowsRequest) []RowView {
	connection, _, found := service.workspace.FindConnection(request.Connection)
	if !found {
		return []RowView{}
	}
	ai := service.workspace.BuildAiSource().Config
	registry := service.buildRegistry(ai.Enabled)
	connection.Lock()
	defer connection.Unlock()
	at := connection.IndexOfTab(request.Tab)
	if at < 0 {
		return []RowView{}
	}
	shown := *connection.Tabs[at]
	shown.Editor = app.NewEditorBuffer(request.Text, len(request.Text))
	shown.ViewData.Kind = app.DataIdle
	if request.Plan {
		shown.ViewData.Kind = app.DataPlan
	}
	actions := palette.BuildActions(palette.Inputs{
		Scene: palette.Scene{
			Connection: connection, Tab: &shown, SplitOpen: request.Split, SplitStacked: request.Stacked,
			SidebarVisible: true, ResultVisible: true,
		},
		Registry: registry, Ai: ai, Problems: request.Problems, Recent: request.Recent,
	})
	rows := make([]RowView, 0, len(actions))
	for _, action := range actions {
		rows = append(rows, RowView{
			ID: action.ID, Group: action.Group, Label: action.Label, Detail: action.Detail, Chord: action.Chord,
		})
	}
	return rows
}

// HelpRowView is one row of the help: a key and what it does, under the name of a section.
type HelpRowView struct {
	Section string `json:"section"`
	Chord   string `json:"chord"`
	Label   string `json:"label"`
}

// ReadHelp returns the rows of the help that hold the term, with the keys in use.
func (service *Service) ReadHelp(term string) []HelpRowView {
	offersAi := service.workspace.ReadConfig().Ai.Enabled
	rows := []HelpRowView{}
	for _, row := range help.FindRows(help.BuildRows(service.buildRegistry(offersAi), offersAi), term) {
		rows = append(rows, HelpRowView{Section: row.Section, Chord: row.Chord, Label: row.Label})
	}
	return rows
}
