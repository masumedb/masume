package settings

import (
	"slices"

	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/help"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/palette"
	"github.com/masumedb/masume/internal/query/syntax"
	"github.com/masumedb/masume/internal/theme"
)

// UIView is the [ui], [keys] and [ai] state of the config file that a front end applies.
type UIView struct {
	Theme string              `json:"theme"`
	Icons string              `json:"icons"`
	Keys  map[string][]string `json:"keys"`
	// KeyNames is the name of each chord of Keys, as a front end draws it.
	KeyNames          map[string][]string `json:"keyNames"`
	Problems          []string            `json:"problems"`
	TimeZone          string              `json:"timeZone"`
	HideSystemSchemas bool                `json:"hideSystemSchemas"`
	WrapLines         bool                `json:"wrapLines"`
	Ai                AiView              `json:"ai"`
	Presets           []PresetView        `json:"presets"`
	// Null is the text of a null cell.
	Null string `json:"null"`
}

// PresetView is one key preset, for the palette rows that switch to it.
type PresetView struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Describe string `json:"describe"`
}

// AiView is the AI state of a front end: the switch, and what the chat sends to.
type AiView struct {
	Enabled   bool             `json:"enabled"`
	Provider  string           `json:"provider"`
	Agent     string           `json:"agent"`
	Source    string           `json:"source"`
	Model     string           `json:"model"`
	Providers []AiProviderView `json:"providers"`
	Agents    []AiProviderView `json:"agents"`
}

// AiProviderView is one provider or agent for the palette rows that switch to it.
type AiProviderView struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// ApplyUI reads the config files again, sets the time zone of the workspace, writes the config
// problems to the app log, and returns the settings a front end applies, with the chords of every
// action resolved from the preset and the [keys] tables.
func (service *Service) ApplyUI() UIView {
	loaded := service.workspace.ReloadConfig()
	keys := service.workspace.ResolveKeySettings()
	registry, problems := buildKeyRegistry(keys, loaded.Ai.Enabled)
	keyChords, keyNames := describeChords(registry)
	view := UIView{
		Theme: loaded.Settings.Theme, Icons: string(loaded.Settings.IconSet), Keys: keyChords, KeyNames: keyNames,
		Problems:          slices.Concat(loaded.Settings.Problems, loaded.ThemeProblems, loaded.Keys.Problems, prefixKeyProblems(problems)),
		TimeZone:          string(loaded.Settings.TimeZone),
		HideSystemSchemas: loaded.Settings.HideSystemSchemas, WrapLines: loaded.Settings.WrapLines,
		Ai: service.buildAiView(), Presets: []PresetView{}, Null: format.NullDisplay,
	}
	applog.RecordConfigProblems(view.Problems)
	for _, preset := range keymap.ListPresets() {
		view.Presets = append(view.Presets, PresetView{ID: string(preset.ID), Title: preset.Title, Describe: preset.Describe})
	}
	service.workspace.SetTimeZone(loaded.Settings.TimeZone.ResolveLocation())
	return view
}

func prefixKeyProblems(problems []string) []string {
	written := make([]string, 0, len(problems))
	for _, problem := range problems {
		written = append(written, keyProblemPrefix+problem)
	}
	return written
}

// keyProblemPrefix starts every problem of the chords of the [keys] tables.
const keyProblemPrefix = "keys: "

// buildAiView returns the source of the chat and the rows of the palette that switch it.
func (service *Service) buildAiView() AiView {
	source := service.workspace.BuildAiSource()
	config := source.Config
	view := AiView{
		Enabled: config.Enabled, Provider: string(source.Provider), Agent: source.Agent,
		Providers: []AiProviderView{}, Agents: []AiProviderView{},
	}
	if settings, held := source.FindAgent(); held {
		view.Source, view.Model = settings.Name+" agent", settings.Model
	} else {
		view.Source, view.Model = string(source.Provider), config.Providers[source.Provider].Model
	}
	for _, id := range cfg.AiProviderIDs {
		detail := config.Providers[id].Model
		if detail == "" {
			detail = "not configured"
		}
		view.Providers = append(view.Providers, AiProviderView{ID: string(id), Label: palette.DescribeProvider(id), Detail: detail})
	}
	for _, name := range config.ListAgentNames() {
		view.Agents = append(view.Agents, AiProviderView{ID: name, Label: name, Detail: config.Agents[name].DescribeCommand()})
	}
	return view
}

// ChooseAiSource makes the chat send to a provider (kind "provider") or an agent (kind
// "agent") without a change to the config file.
func (service *Service) ChooseAiSource(kind, id string) AiView {
	switch kind {
	case "provider":
		service.workspace.ChooseAiProvider(cfg.AiProviderID(id))
	case "agent":
		service.workspace.ChooseAiAgent(id)
	}
	return service.buildAiView()
}

// ChooseKeyPreset applies a key preset without a change to the config file.
func (service *Service) ChooseKeyPreset(id string) UIView {
	if preset, known := cfg.FindPresetID(id); known {
		service.workspace.ChooseKeyPreset(preset)
	}
	return service.ApplyUI()
}

// SharedView is what a front end reads once: the themes, the icon sets, the actions and the
// palette groups.
type SharedView struct {
	Themes     []ThemeView                  `json:"themes"`
	Icons      map[string]map[string]string `json:"icons"`
	Actions    []ActionView                 `json:"actions"`
	GroupOrder []string                     `json:"groupOrder"`
	// Cards holds the dialog actions of every card, by the card names of keymap.ListDialogNames.
	Cards map[string][]string `json:"cards"`
}

// ThemeView is one resolved theme. Colors is keyed by the name a theme file writes, such as
// "border_focus".
type ThemeView struct {
	Name       string               `json:"name"`
	Title      string               `json:"title"`
	Appearance string               `json:"appearance"`
	Colors     map[string]string    `json:"colors"`
	Syntax     map[string]StyleView `json:"syntax"`
}

// StyleView is one highlight. An empty colour leaves the colour of the text.
type StyleView struct {
	Foreground string `json:"fg,omitempty"`
	Background string `json:"bg,omitempty"`
	Bold       bool   `json:"bold,omitempty"`
	Italic     bool   `json:"italic,omitempty"`
	Underline  bool   `json:"underline,omitempty"`
}

// ActionView is one action, with the card that owns it and what it does.
type ActionView struct {
	Scope  string `json:"scope"`
	ID     string `json:"id"`
	Label  string `json:"label"`
	Owner  string `json:"owner,omitempty"`
	Detail string `json:"detail,omitempty"`
	Needs  string `json:"needs,omitempty"`
	Ai     bool   `json:"ai,omitempty"`
}

// highlightKinds are the highlights an editor draws.
var highlightKinds = []theme.HighlightKind{
	theme.HighlightKind(syntax.TokenKeyword), theme.HighlightKind(syntax.TokenType),
	theme.HighlightKind(syntax.TokenString), theme.HighlightKind(syntax.TokenComment),
	theme.HighlightKind(syntax.TokenNumber), theme.HighlightKind(syntax.TokenIdentifier),
	theme.HighlightKind(syntax.TokenQuoted), theme.HighlightKind(syntax.TokenOperator),
	theme.HighlightKind(syntax.TokenParameter), theme.BracketStyle,
}

// ReadShared returns the themes of the config file and the ones masume ships, the icon sets
// with the glyphs of `[ui.icon_glyphs]`, every action and the palette groups.
func (service *Service) ReadShared() SharedView {
	loaded := service.workspace.ReloadConfig()
	view := SharedView{
		Themes: buildThemeViews(buildThemeRegistry(loaded)), Icons: map[string]map[string]string{},
		Actions: buildActionViews(), GroupOrder: palette.GroupOrder, Cards: map[string][]string{},
	}
	for _, name := range keymap.ListDialogNames() {
		ids := []string{}
		for _, action := range keymap.FindDialogActions(name) {
			ids = append(ids, string(action))
		}
		view.Cards[name] = ids
	}
	for _, name := range []cfg.IconSetName{cfg.IconsPlain, cfg.IconsASCII, cfg.IconsNerd} {
		glyphs := map[string]string{}
		for kind, glyph := range theme.BuildIconSet(name, loaded.Settings.IconGlyphs) {
			glyphs[string(kind)] = glyph
		}
		view.Icons[string(name)] = glyphs
	}
	return view
}

// ThemeReloadView is the themes after the theme files are read again, with the readout of
// the reload.
type ThemeReloadView struct {
	Themes []ThemeView `json:"themes"`
	Text   string      `json:"text"`
	Fault  bool        `json:"fault"`
}

// ReloadThemes reads the theme files again and resolves the theme of that name with the
// colours of `[ui]`.
func (service *Service) ReloadThemes(name string) ThemeReloadView {
	loaded := service.workspace.ReloadConfig()
	registry, files, found := ReadThemeFiles()
	registry.ApplyOverrides(loaded.Settings.Colors)
	resolved, known := registry.FindResolvedTheme(name)
	if !known {
		return ThemeReloadView{Themes: buildThemeViews(registry), Text: format.DescribeUnknownTheme(name), Fault: true}
	}
	found = append(found, resolved.Problems...)
	text, fault := format.DescribeThemeReload(files, found)
	return ThemeReloadView{Themes: buildThemeViews(registry), Text: text, Fault: fault}
}

// ReadThemeFiles reads the theme files of the config directory into a new registry. It
// returns the registry, the count of theme files, and the problems of the built-in themes
// and of the files.
func ReadThemeFiles() (*theme.Registry, int, []string) {
	documents, problems := cfg.ReadThemeDocuments(cfg.ResolveThemesPath(cfg.ResolveConfigPath()))
	registry := theme.NewRegistry()
	found := slices.Concat(registry.ListBuiltInProblems(), problems, registry.RegisterDocuments(documents))
	return registry, len(documents), found
}

func buildThemeViews(registry *theme.Registry) []ThemeView {
	views := []ThemeView{}
	for _, choice := range registry.ListThemeChoices() {
		if choice.Name == theme.SystemName {
			continue
		}
		if resolved, found := registry.FindResolvedTheme(choice.Name); found {
			views = append(views, buildThemeView(choice, resolved.Theme))
		}
	}
	return views
}

// buildThemeRegistry returns the themes masume ships, the themes of the config directory, and
// the colours of `[ui]` laid over every one.
func buildThemeRegistry(loaded cfg.LoadedConfig) *theme.Registry {
	registry := theme.NewRegistry()
	registry.RegisterDocuments(loaded.Themes)
	registry.ApplyOverrides(loaded.Settings.Colors)
	return registry
}

func buildThemeView(choice theme.Choice, held theme.Theme) ThemeView {
	view := ThemeView{
		Name: choice.Name, Title: choice.Title, Appearance: string(choice.Appearance),
		Colors: held.ListHexColors(), Syntax: map[string]StyleView{},
	}
	for _, kind := range highlightKinds {
		style, found := held.Syntax[kind]
		if !found {
			continue
		}
		written := StyleView{Bold: style.Bold, Italic: style.Italic, Underline: style.Underline}
		if style.HasForeground {
			written.Foreground = theme.WriteHex(style.Foreground)
		}
		if style.HasBackground {
			written.Background = theme.WriteHex(style.Background)
		}
		view.Syntax[string(kind)] = written
	}
	return view
}

// buildActionViews returns every action a chord can be bound to, AI actions included.
func buildActionViews() []ActionView {
	views := []ActionView{}
	for _, action := range help.BuildKeyActions(keymap.NewRegistry(), true) {
		id := keymap.ActionID(action.ID)
		definition, _ := keymap.FindAction(action.Scope, id)
		views = append(views, ActionView{
			Scope: string(action.Scope), ID: action.ID, Label: definition.Label,
			Owner: action.Owner, Detail: action.Detail,
			Needs: string(definition.Needs), Ai: keymap.IsAiAction(id),
		})
	}
	return views
}

// buildKeyRegistry returns the bindings of the preset and the [keys] tables, and what those
// chords clash with.
func buildKeyRegistry(keys cfg.KeySettings, offersAi bool) (*keymap.Registry, []string) {
	registry := keymap.NewRegistry()
	problems := registry.ApplyKeySettings(keymap.FindPreset(keys.Preset), keys.Choices, offersAi)
	return registry, problems
}

// describeChords writes the chords of every bound action in the spelling of the config file,
// and the name of each chord, keyed by "scope:action".
func describeChords(registry *keymap.Registry) (map[string][]string, map[string][]string) {
	written, names := map[string][]string{}, map[string][]string{}
	for _, binding := range registry.ListActiveBindings() {
		actionKey := cfg.BuildActionKey(binding.Scope, binding.ID)
		written[actionKey] = append(written[actionKey], cfg.DescribeSequence(binding.Chords))
		names[actionKey] = append(names[actionKey], keymap.FormatChordName(binding.Chords))
	}
	return written, names
}
