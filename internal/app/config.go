package app

import (
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/cfg"
)

// SetConfig keeps the config files the client read. Its profiles are the profiles of the
// picker, and its AI settings the settings of the chat.
func (workspace *Workspace) SetConfig(loaded cfg.LoadedConfig) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	loaded.Profiles = slices.Clone(loaded.Profiles)
	workspace.config = loaded
	workspace.followAiDefaults()
}

// ReloadConfig reads the config file of the user and the nearest project file again. The
// profiles that no file holds stay in front of the profiles of the files.
func (workspace *Workspace) ReloadConfig() cfg.LoadedConfig {
	loaded := cfg.LoadConfigForWorkingDirectory(cfg.ResolveConfigPath())
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	profiles := []cfg.Profile{}
	for _, held := range workspace.config.Profiles {
		if !held.IsInAFile() && !slices.ContainsFunc(loaded.Profiles, func(read cfg.Profile) bool {
			return read.Name == held.Name
		}) {
			profiles = append(profiles, held)
		}
	}
	loaded.Profiles = append(profiles, loaded.Profiles...)
	workspace.config = loaded
	workspace.followAiDefaults()
	loaded.Profiles = slices.Clone(loaded.Profiles)
	return loaded
}

// ReadConfig returns the config files the client read, with the profiles of the picker.
func (workspace *Workspace) ReadConfig() cfg.LoadedConfig {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	loaded := workspace.config
	loaded.Profiles = slices.Clone(loaded.Profiles)
	return loaded
}

// ListProfiles returns the profiles of the picker.
func (workspace *Workspace) ListProfiles() []cfg.Profile {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	return slices.Clone(workspace.config.Profiles)
}

// FindProfile returns the profile of the picker with a name.
func (workspace *Workspace) FindProfile(name string) (cfg.Profile, bool) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	at := slices.IndexFunc(workspace.config.Profiles, func(held cfg.Profile) bool { return held.Name == name })
	if at < 0 {
		return cfg.Profile{}, false
	}
	return workspace.config.Profiles[at], true
}

// KeepProfile puts a profile in place of the profiles of a name and of its own name, and
// sorts the profiles by name.
func (workspace *Workspace) KeepProfile(replacing string, profile cfg.Profile) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	held := workspace.config.Profiles
	kept := make([]cfg.Profile, 0, len(held)+1)
	written := false
	for _, listed := range held {
		if listed.Name == replacing || listed.Name == profile.Name {
			if !written {
				kept = append(kept, profile)
				written = true
			}
			continue
		}
		kept = append(kept, listed)
	}
	if !written {
		kept = append(kept, profile)
	}
	slices.SortStableFunc(kept, func(left, right cfg.Profile) int {
		return strings.Compare(left.Name, right.Name)
	})
	workspace.config.Profiles = kept
}

// DropProfile removes the profile of a name from the picker.
func (workspace *Workspace) DropProfile(name string) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	workspace.config.Profiles = slices.DeleteFunc(slices.Clone(workspace.config.Profiles),
		func(held cfg.Profile) bool { return held.Name == name })
}

// KeepSettings sets the settings of the settings pages and the MCP access of the profiles,
// puts the default AI source and the key preset of the config file back, and sets the time
// zone of the settings.
func (workspace *Workspace) KeepSettings(settings cfg.SettingsSources) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	workspace.config.Settings, workspace.config.Keys, workspace.config.Ai = settings.UI, settings.Keys, settings.Ai
	workspace.config.Mcp, workspace.config.Notebooks = settings.Mcp, settings.Notebooks
	profiles := slices.Clone(workspace.config.Profiles)
	for at, held := range profiles {
		index := slices.IndexFunc(settings.Profiles, func(set cfg.Profile) bool { return set.Name == held.Name })
		if index >= 0 {
			profiles[at].McpAccess = settings.Profiles[index].McpAccess
		}
	}
	workspace.config.Profiles = profiles
	workspace.ai = aiSource{provider: settings.Ai.DefaultProvider, agent: settings.Ai.DefaultAgent}
	workspace.keyPreset = ""
	workspace.zone = settings.UI.TimeZone.ResolveLocation()
}

// ChooseKeyPreset makes a key preset the preset in use without a change to the config file.
// An empty preset puts the keys of the config file back.
func (workspace *Workspace) ChooseKeyPreset(preset cfg.PresetID) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	workspace.keyPreset = preset
}

// ResolveKeySettings returns the key settings in use: the chosen preset, else the preset and
// the chords of the config file.
func (workspace *Workspace) ResolveKeySettings() cfg.KeySettings {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	if workspace.keyPreset != "" {
		return cfg.KeySettings{Preset: workspace.keyPreset}
	}
	return workspace.config.Keys
}
