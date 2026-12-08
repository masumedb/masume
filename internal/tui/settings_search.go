package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/activity"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/cfg"
)

// foundSetting is one row of the settings search: its section, its page path and the page
// labels.
type foundSetting struct {
	Section string
	Path    []string
	Trail   []string
	Item    cfg.SettingItem
}

// The deepest page the search reads, counted from the section.
const deepestSearchedPage = 2

// buildSettingIndex reads every page of every section down to deepestSearchedPage.
func buildSettingIndex(sources cfg.SettingsSources) []foundSetting {
	found := []foundSetting{}
	var walk func(section string, path, trail []string)
	walk = func(section string, path, trail []string) {
		for _, item := range cfg.BuildSettingItems(sources, section, path) {
			found = append(found, foundSetting{Section: section, Path: path, Trail: trail, Item: item})
			if item.Kind == cfg.SettingGroup && len(path) < deepestSearchedPage {
				walk(section, append(append([]string{}, path...), item.Page),
					append(append([]string{}, trail...), item.Label))
			}
		}
	}
	for _, section := range cfg.ListSettingSections() {
		walk(section.Key, nil, []string{section.Label})
	}
	return found
}

// searchSettings returns the rows whose label, detail, value or pages hold the term.
func searchSettings(index []foundSetting, term string) []foundSetting {
	needle := strings.ToLower(strings.TrimSpace(term))
	matched := []foundSetting{}
	for _, held := range index {
		written := strings.ToLower(strings.Join([]string{
			held.Item.Label, held.Item.Detail, held.Item.Value, strings.Join(held.Trail, " "),
		}, " "))
		if strings.Contains(written, needle) {
			matched = append(matched, held)
		}
	}
	return matched
}

// IsSearching is true while the search field holds a term, and the right pane draws what it
// matches.
func (state *SettingsState) IsSearching() bool {
	return state.Search != nil && strings.TrimSpace(state.Search.Text) != ""
}

// openSearch puts the keyboard in the search field.
func (state *SettingsState) openSearch() {
	state.closeDraft()
	if state.Search == nil {
		state.Search = app.NewEditorBuffer("", 0)
	}
	state.Pane = paneSearch
}

// closeSearch empties the search field and shows the section under the caret again.
func (state *SettingsState) closeSearch() {
	state.Search, state.Found = nil, nil
	state.Pane = paneSections
	state.Item, state.Offset = 0, 0
	state.readItems()
}

// listFound returns the rows that match the term, each with its pages before its detail.
func (state *SettingsState) listFound() []cfg.SettingItem {
	if state.index == nil {
		state.index = buildSettingIndex(state.Sources)
	}
	state.Found = searchSettings(state.index, state.Search.Text)
	items := make([]cfg.SettingItem, 0, len(state.Found))
	for _, held := range state.Found {
		item := held.Item
		item.Detail = strings.Join(held.Trail, " › ")
		if held.Item.Detail != "" {
			item.Detail += " · " + held.Item.Detail
		}
		items = append(items, item)
	}
	return items
}

// openFound opens the page of the found row under the caret and puts the caret on the row.
func (state *SettingsState) openFound() {
	if state.Item < 0 || state.Item >= len(state.Found) {
		return
	}
	held := state.Found[state.Item]
	state.Search, state.Found = nil, nil
	for at, section := range state.Sections {
		if section.Key == held.Section {
			state.Section = at
		}
	}
	state.Path = append([]string{}, held.Path...)
	state.Trail = append([]string{}, held.Trail[1:]...)
	state.Offset = 0
	key := held.Item.Key
	if held.Section == cfg.SectionAi && len(held.Path) > 0 {
		// The AI section lists every provider and agent on itself, and opens one in place.
		kind := "provider"
		if held.Path[0] == cfg.PageAgents {
			kind = "agent"
		}
		name := held.Item.Page
		if len(held.Path) > 1 {
			name = held.Path[1]
		} else if name != "" {
			key = aiSourceKeyPrefix + kind + ":" + name
		}
		state.Path, state.Trail, state.Expanded = nil, nil, ""
		if name != "" {
			state.Expanded = kind + ":" + name
		}
	}
	state.readItems()
	state.focusItem(key)
}

// readSearchKey runs one press while the search field has the keyboard.
func (state *SettingsState) readSearchKey(key tea.Key) {
	switch key.Code {
	case tea.KeyEscape:
		state.closeSearch()
		return
	case tea.KeyEnter, tea.KeyDown, tea.KeyTab:
		if len(state.Found) > 0 {
			state.Pane, state.Item = paneItems, 0
		}
		return
	case tea.KeyLeft:
		state.Search.MoveCaret(-1, false)
		return
	case tea.KeyRight:
		state.Search.MoveCaret(1, false)
		return
	case tea.KeyHome:
		state.Search.MoveToLineStart(false)
		return
	case tea.KeyEnd:
		state.Search.MoveToLineEnd(false)
		return
	case tea.KeyBackspace:
		state.Search.DeleteBackward()
	case tea.KeyDelete:
		state.Search.DeleteForward()
	default:
		if key.Text == "" || key.Mod.Contains(uv.ModCtrl) || key.Mod.Contains(uv.ModAlt) {
			return
		}
		state.Search.Insert(key.Text)
	}
	state.Item, state.Offset = 0, 0
	state.readItems()
}

// The log section of the settings and the keys of its rows.
const (
	settingsLogSection = "log"
	logLevelKey        = "log.level"
	logFilterKey       = "log.filter"
	logSaveKey         = "log.save"
	logEntryKey        = "log.entry"
)

// The levels the log page steps through, as the page names them.
var logLevelNames = []string{"all", "warnings", "errors"}

// logLevels is the lowest level of the app log each name of logLevelNames keeps.
var logLevels = map[string]applog.Level{
	"all": applog.LevelInfo, "warnings": applog.LevelWarn, "errors": applog.LevelError,
}

// logRefresh is the wait between two reads of the app log while the log page is on show.
const logRefresh = 2 * time.Second

// settingsLogTickMsg is the timer of the next app log read.
type settingsLogTickMsg struct{}

// scheduleLogRefresh arranges the next read of the app log.
func scheduleLogRefresh() tea.Cmd {
	return tea.Tick(logRefresh, func(time.Time) tea.Msg { return settingsLogTickMsg{} })
}

// buildLogSection returns the section of the app log.
func buildLogSection() cfg.SettingSection {
	return cfg.SettingSection{
		Key: settingsLogSection, Label: "Log", Detail: "connections, runs and failed reads",
	}
}

// buildLogItems returns the rows of the log page: the level, the filter, the file the log is
// saved to, and one row per entry, the newest first.
func (state *SettingsState) buildLogItems() []cfg.SettingItem {
	items := []cfg.SettingItem{
		{Key: logLevelKey, Label: "level", Kind: cfg.SettingChoice, Choices: logLevelNames,
			Value: state.LogLevel, Detail: "lowest level of the entries"},
		{Key: logFilterKey, Label: "filter", Kind: cfg.SettingText, Value: state.LogFilter,
			Detail: "text of the entries"},
		{Key: logSaveKey, Label: "save to file", Kind: cfg.SettingText, Value: state.LogPath,
			Detail: "file the entries are written to"},
	}
	if state.readLog == nil {
		return items
	}
	for _, entry := range state.readLog(string(logLevels[state.LogLevel]), state.LogFilter) {
		items = append(items, cfg.SettingItem{
			Key: logEntryKey, Kind: cfg.SettingAction, Label: entry.At, Value: entry.Level,
			Detail: entry.Text,
		})
	}
	return items
}

// applyLogSetting changes one row of the log page, and returns false for a row of another
// page. Saving the log runs in a background command.
func (model *Model) applyLogSetting(key, value string) (bool, tea.Cmd) {
	state := model.settingsForm
	switch key {
	case logLevelKey:
		state.LogLevel = value
	case logFilterKey:
		state.LogFilter = strings.TrimSpace(value)
	case logSaveKey:
		state.LogPath = strings.TrimSpace(value)
		level, filter, path := string(logLevels[state.LogLevel]), state.LogFilter, state.LogPath
		service := model.activityService
		state.readItems()
		return true, runService(func() app.Outcome {
			return service.WriteLog(level, filter, path)
		}, func(written app.Outcome) tea.Cmd {
			if model.settingsForm != state {
				return nil
			}
			state.Saved, state.Message = written.Done, written.Problem
			if written.Done {
				state.Message = written.Notice
			}
			state.readItems()
			return nil
		})
	case logEntryKey:
	default:
		return false, nil
	}
	state.readItems()
	return true, nil
}

// keepLogTick reads the app log again while the log page is on show, and arranges the next
// read.
func (model *Model) keepLogTick() tea.Cmd {
	state := model.settingsForm
	if model.screen != ScreenSettings || state == nil || state.SectionKey() != settingsLogSection {
		return nil
	}
	if !state.TypesIntoRow() && !state.IsSearching() {
		state.readItems()
	}
	return scheduleLogRefresh()
}

// listLogEntries returns the entries of the app log at or above a level that hold the text.
func (model *Model) listLogEntries(level, text string) []activity.LogEntryView {
	return model.activityService.ListLog(level, text)
}
