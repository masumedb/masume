package settings

import (
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/help"
	"github.com/masumedb/masume/internal/keymap"
)

// SettingSectionView is one section of the settings dialog.
type SettingSectionView struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// SettingItemView is one row of a settings page.
type SettingItemView struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Detail  string   `json:"detail"`
	Kind    string   `json:"kind"`
	Value   string   `json:"value"`
	Unit    string   `json:"unit"`
	Choices []string `json:"choices"`
	Page    string   `json:"page"`
	Faint   bool     `json:"faint"`
	// Chords is the name of each chord of the value of a key row.
	Chords []string `json:"chords"`
}

// SettingsPageView is the sections and the rows of the page at a path. Message is the notice
// of a change, and Problem the reason a change or a read failed. UI is the settings a front
// end applies after a change.
type SettingsPageView struct {
	Sections []SettingSectionView `json:"sections"`
	Section  string               `json:"section"`
	Path     []string             `json:"path"`
	Items    []SettingItemView    `json:"items"`
	Message  string               `json:"message"`
	Problem  string               `json:"problem"`
	Saved    bool                 `json:"saved"`
	UI       *UIView              `json:"ui"`
}

// hiddenSettings are the rows the settings pages leave out.
var hiddenSettings = []string{cfg.ItemKeyHints}

// ReadSettingsPage returns the rows of one page of the settings dialog.
func (service *Service) ReadSettingsPage(section string, path []string) SettingsPageView {
	return service.buildSettingsPage(buildSettingsSources(service.workspace.ReloadConfig()), section, path)
}

func (service *Service) buildSettingsPage(sources cfg.SettingsSources, section string, path []string) SettingsPageView {
	if path == nil {
		path = []string{}
	}
	view := SettingsPageView{Section: section, Path: path, Items: []SettingItemView{}}
	for _, held := range cfg.ListSettingSections() {
		view.Sections = append(view.Sections, SettingSectionView{Key: held.Key, Label: held.Label, Detail: held.Detail})
	}
	items := cfg.BuildSettingItems(sources, section, path)
	var agentChoices []string
	if section == cfg.SectionAi && len(path) == 2 && path[0] == cfg.PageAgents {
		service.mu.Lock()
		agentChoices = slices.Clone(service.agentModels[path[1]])
		service.mu.Unlock()
	}
	if len(agentChoices) > 0 {
		for at, item := range items {
			if item.Key == cfg.ItemModel {
				items[at].Kind = cfg.SettingChoice
				items[at].Choices = append([]string{""}, agentChoices...)
			}
		}
	}
	for _, item := range items {
		if slices.Contains(hiddenSettings, item.Key) {
			continue
		}
		choices := item.Choices
		if choices == nil {
			choices = []string{}
		}
		view.Items = append(view.Items, SettingItemView{
			Key: item.Key, Label: item.Label, Detail: item.Detail, Kind: string(item.Kind), Value: item.Value,
			Unit: item.Unit, Choices: choices, Page: item.Page, Faint: item.Faint, Chords: nameChords(item),
		})
	}
	return view
}

// nameChords returns the name of each chord of a key row, and nothing for another row.
func nameChords(item cfg.SettingItem) []string {
	names := []string{}
	if !strings.HasPrefix(item.Key, cfg.ItemChordPrefix) {
		return names
	}
	sequences, parsed := cfg.ParseChordChoice(item.Value)
	if !parsed {
		return names
	}
	for _, sequence := range sequences {
		names = append(names, keymap.FormatChordName(sequence))
	}
	return names
}

// ChangePageSetting writes one row of a page of the settings dialog into the config file, and
// returns the page again with the settings a front end applies. A value the settings refuse
// changes nothing and returns the reason.
func (service *Service) ChangePageSetting(section string, path []string, key, value string) SettingsPageView {
	sources := buildSettingsSources(service.workspace.ReloadConfig())
	changed := service.ChangeSetting(sources, path, key, value)
	if changed.Problem != "" {
		view := service.buildSettingsPage(sources, section, path)
		view.Problem = changed.Problem
		return view
	}
	built := changed.Sources
	path = slices.Clone(path)
	switch key {
	case cfg.ItemAgentName:
		if len(path) > 0 {
			path[len(path)-1] = strings.TrimSpace(value)
		}
	case cfg.ItemAddAgent:
		if name := cfg.FindAddedAgent(sources.Ai, built.Ai); name != "" {
			path = []string{cfg.PageAgents, name}
		}
	case cfg.ItemRemoveAgent:
		path = path[:max(0, len(path)-1)]
	}
	ui := service.ApplyUI()
	view := service.ReadSettingsPage(section, path)
	view.UI = &ui
	view.Saved, view.Message = true, "Saved"
	if section == cfg.SectionKeys {
		for _, problem := range ui.Problems {
			if strings.HasPrefix(problem, keyProblemPrefix) {
				view.Saved, view.Message, view.Problem = false, "", problem
				break
			}
		}
	}
	return view
}

// AskSettingAction returns the question before an action row of the settings pages that
// removes an agent or a notebook directory. The yes answer, and an action row that removes
// nothing, are done, and the front end then runs the row.
func (service *Service) AskSettingAction(path []string, key string) app.Outcome {
	title, body := "", ""
	switch {
	case key == cfg.ItemRemoveAgent && cfg.ReadEditedAgent(path) != "":
		title, body = format.RemoveAgentTitle, format.DescribeRemoveAgent(cfg.ReadEditedAgent(path))
	case strings.HasPrefix(key, cfg.ItemPathPrefix):
		title = format.RemoveDirectoryTitle
		body = format.DescribeRemoveDirectory(core.ShortenHomePath(strings.TrimPrefix(key, cfg.ItemPathPrefix)))
	default:
		return app.Outcome{Done: true}
	}
	return service.workspace.Ask(0, app.Question{
		Kind: app.ConfirmQuestion, Title: title, Body: body, Destructive: true,
		Choices: []app.QuestionChoice{{ID: app.AnswerYes}, {ID: app.AnswerNo}},
	}, func(answer app.Answer) app.Outcome {
		return app.Outcome{Done: answer.Choice == app.AnswerYes}
	})
}

// ListPageAgentModels starts an agent, reads the models it offers and closes it, and returns
// the page of the agent, where the model row offers them.
func (service *Service) ListPageAgentModels(name string) SettingsPageView {
	path := []string{cfg.PageAgents, name}
	read := service.ListAgentModels(name)
	if read.Problem != "" {
		view := service.ReadSettingsPage(cfg.SectionAi, path)
		view.Problem = read.Problem
		return view
	}
	if read.Notice == "" {
		return service.ReadSettingsPage(cfg.SectionAi, path)
	}
	service.mu.Lock()
	service.agentModels[name] = read.Models
	service.mu.Unlock()
	view := service.ReadSettingsPage(cfg.SectionAi, path)
	view.Message = read.Notice
	return view
}

// WriteSetting writes one setting of the config file by its key.
func (service *Service) WriteSetting(key, value string) app.Outcome {
	loaded := service.workspace.ReloadConfig()
	sources := cfg.SettingsSources{UI: loaded.Settings, Keys: loaded.Keys, Ai: loaded.Ai, Mcp: loaded.Mcp, Notebooks: loaded.Notebooks}
	changed := service.ChangeSetting(sources, nil, key, value)
	switch {
	case changed.Problem != "":
		return app.Outcome{Problem: changed.Problem}
	case !changed.Written:
		return app.Outcome{}
	}
	return app.Outcome{Notice: key + " = " + value, Done: true}
}

// buildSettingsSources returns everything the settings dialog reads.
func buildSettingsSources(loaded cfg.LoadedConfig) cfg.SettingsSources {
	registry, _ := buildKeyRegistry(loaded.Keys, loaded.Ai.Enabled)
	themes := []string{}
	for _, choice := range buildThemeRegistry(loaded).ListThemeChoices() {
		themes = append(themes, choice.Name)
	}
	return cfg.SettingsSources{
		Ai: loaded.Ai, UI: loaded.Settings, Keys: loaded.Keys, Mcp: loaded.Mcp,
		Notebooks: loaded.Notebooks, Themes: themes,
		Profiles: append([]cfg.Profile{}, loaded.Profiles...),
		Actions:  help.BuildKeyActions(registry, loaded.Ai.Enabled),
	}
}
