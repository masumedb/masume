package tui

import (
	"strings"

	settingsservice "github.com/masumedb/masume/internal/app/settings"
	"github.com/masumedb/masume/internal/cfg"
)

// The keys of the rows the AI page draws besides the rows of the config: a group heading, a
// provider or an agent, and the key that reads the models of an agent.
const (
	settingsHeadingKey = "settings.heading"
	aiSourceKeyPrefix  = "ai.source:"
	aiModelsKey        = "ai.models"
)

// isAiRoot is true while the page on show is the AI section itself, which lists the
// providers and the agents in place.
func (state *SettingsState) isAiRoot() bool {
	return state.SectionKey() == cfg.SectionAi && len(state.Path) == 0 && !state.IsSearching()
}

// buildAiPage returns the rows of the AI section, with the path and the depth of each row:
// the chat switch and its timeout, then every provider and every agent. The source of
// Expanded draws its own rows and its actions under it.
func (state *SettingsState) buildAiPage() ([]cfg.SettingItem, [][]string, []int) {
	items, paths, depths := []cfg.SettingItem{}, [][]string{}, []int{}
	add := func(item cfg.SettingItem, path []string, depth int) {
		items, paths, depths = append(items, item), append(paths, path), append(depths, depth)
	}
	enabled := false
	for _, item := range cfg.BuildSettingItems(state.Sources, cfg.SectionAi, nil) {
		switch item.Key {
		case cfg.ItemChatEnabled:
			enabled = cfg.IsSettingOn(item.Value)
			add(item, nil, 0)
		case cfg.ItemChatSource:
			add(item, nil, 0)
		case cfg.ItemChatTimeout:
			add(item, nil, 0)
		}
	}
	if !enabled {
		return items, paths, depths
	}
	sources := settingsservice.BuildAiSources(state.Sources.Ai)
	for _, group := range []struct{ kind, page, title string }{
		{"provider", cfg.PageProviders, "API providers"},
		{"agent", cfg.PageAgents, "ACP agents"},
	} {
		if len(items) > 0 {
			add(cfg.SettingItem{Key: settingsHeadingKey}, nil, 0)
		}
		add(cfg.SettingItem{Key: settingsHeadingKey, Label: group.title}, nil, 0)
		for _, source := range sources {
			if source.Kind != group.kind {
				continue
			}
			path := []string{group.page, source.ID}
			add(buildSourceRow(source), path, 0)
			if state.Expanded != source.Kind+":"+source.ID {
				continue
			}
			for _, item := range state.listSourceItems(path, source) {
				add(item, path, 1)
			}
		}
		if group.kind == "agent" {
			for _, item := range cfg.BuildSettingItems(state.Sources, cfg.SectionAi, []string{cfg.PageAgents}) {
				if item.Key == cfg.ItemAddAgent {
					add(item, []string{cfg.PageAgents}, 0)
				}
			}
		}
	}
	return items, paths, depths
}

// buildSourceRow returns the row of one provider or agent: its name, its model, and whether
// the chat uses it or what keeps it from running.
func buildSourceRow(source settingsservice.AiSourceView) cfg.SettingItem {
	model := source.Model
	if model == "" {
		model = "no model"
		if source.Kind == "agent" {
			model = "agent default model"
		}
	}
	value := ""
	switch {
	case !source.Ready:
		value = source.Problem
	case source.InUse:
		value = "in use"
	}
	label := source.Label
	if label == "" {
		label = source.ID
	}
	return cfg.SettingItem{
		Key: aiSourceKeyPrefix + source.Kind + ":" + source.ID, Label: label, Detail: model,
		Kind: cfg.SettingGroup, Value: value, Faint: !source.Ready,
	}
}

// listSourceItems returns the rows of an opened provider or agent, then its actions: the
// switch of the chat to it, the models of an agent, and the removal of an agent.
func (state *SettingsState) listSourceItems(
	path []string, source settingsservice.AiSourceView,
) []cfg.SettingItem {
	built := cfg.BuildSettingItems(state.Sources, cfg.SectionAi, path)
	if source.Kind == "agent" {
		built = cfg.OfferAgentModels(built, state.Models)
	}
	items, actions := []cfg.SettingItem{}, []cfg.SettingItem{}
	for _, item := range built {
		switch item.Key {
		case cfg.ItemUseSource:
			if !source.InUse {
				item.Label = "use for AI chat"
				actions = append(actions, item)
			}
		case cfg.ItemRemoveAgent:
			item.Label = "remove"
			actions = append(actions, item)
		default:
			items = append(items, item)
		}
	}
	if source.Kind == "agent" {
		actions = append([]cfg.SettingItem{{
			Key: aiModelsKey, Label: "list models", Kind: cfg.SettingAction,
			Detail: "read the models the agent offers",
		}}, actions...)
	}
	return append(items, actions...)
}

// resolveItemPath returns the page path of a row: its own path on the AI section, and the
// page on show anywhere else.
func (state *SettingsState) resolveItemPath(index int) []string {
	if index >= 0 && index < len(state.ItemPaths) {
		return state.ItemPaths[index]
	}
	return state.Path
}

// resolveItemDepth returns how far a row is indented under the row it belongs to.
func (state *SettingsState) resolveItemDepth(index int) int {
	if index >= 0 && index < len(state.ItemDepths) {
		return state.ItemDepths[index]
	}
	return 0
}

// isSettingHeading is true for a row that names a group and takes no caret.
func isSettingHeading(item cfg.SettingItem) bool {
	return item.Key == settingsHeadingKey
}

// readSourceKey returns the kind and the name of the provider or agent of a source row, as
// Expanded holds it, and false for any other row.
func readSourceKey(item cfg.SettingItem) (string, bool) {
	return strings.CutPrefix(item.Key, aiSourceKeyPrefix)
}

// closeExpandedSource closes the opened provider or agent and puts the caret on it.
func (state *SettingsState) closeExpandedSource() bool {
	held := state.Expanded
	state.Expanded = ""
	state.readItems()
	state.focusItem(aiSourceKeyPrefix + held)
	return true
}

// setSourceOpen opens or closes the rows of the source under the caret. Closing a row inside
// an opened source closes that source and puts the caret on it.
func (state *SettingsState) setSourceOpen(open bool) bool {
	item, found := state.FocusedItem()
	if !found {
		return false
	}
	if key, isSource := readSourceKey(item); isSource {
		if open == (state.Expanded == key) {
			return false
		}
		state.Expanded = ""
		if open {
			state.Expanded = key
		}
		state.readItems()
		return true
	}
	if open || state.resolveItemDepth(state.Item) == 0 || state.Expanded == "" {
		return false
	}
	held := state.Expanded
	state.Expanded = ""
	state.readItems()
	state.focusItem(aiSourceKeyPrefix + held)
	return true
}
