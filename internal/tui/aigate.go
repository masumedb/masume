package tui

// With `[ai] enabled = false` in the config file, masume carries no AI feature at all. The
// actions of `keymap.IsAiAction` and the rows of `palette.IsAiRow` are the whole surface: no
// chord reaches any of these actions, no hint or help line names them, and the palette does not
// offer them.

// offersAi reports whether the AI features are on.
func (model *Model) offersAi() bool { return model.workspace.ReadAiConfig().Enabled }
