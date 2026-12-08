package tui

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
)

func setWorkspaceProfiles(workspace *app.Workspace, profiles []cfg.Profile) {
	loaded := workspace.ReadConfig()
	loaded.Profiles = profiles
	workspace.SetConfig(loaded)
}

func setWorkspaceAiConfig(workspace *app.Workspace, config cfg.AiConfig) {
	loaded := workspace.ReadConfig()
	loaded.Ai = config
	workspace.SetConfig(loaded)
}
