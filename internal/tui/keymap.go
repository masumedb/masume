package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/keymap"
)

// keyNames name the key each special code is written as in a chord.
var keyNames = map[rune]string{
	tea.KeyUp: "up", tea.KeyDown: "down", tea.KeyLeft: "left", tea.KeyRight: "right",
	tea.KeyHome: "home", tea.KeyEnd: "end",
	tea.KeyPgUp: "pageup", tea.KeyPgDown: "pagedown",
	tea.KeyInsert: "insert", tea.KeyDelete: "delete", tea.KeyBackspace: "backspace",
	tea.KeyTab: "tab", tea.KeyEnter: "return", tea.KeyEscape: "escape", tea.KeySpace: "space",
	tea.KeyF1: "f1", tea.KeyF2: "f2", tea.KeyF3: "f3", tea.KeyF4: "f4",
	tea.KeyF5: "f5", tea.KeyF6: "f6", tea.KeyF7: "f7", tea.KeyF8: "f8",
	tea.KeyF9: "f9", tea.KeyF10: "f10", tea.KeyF11: "f11", tea.KeyF12: "f12",
}

// ReadChord reads a key press as a chord, the way the config file writes one.
func ReadChord(key tea.Key) cfg.Chord {
	chord := cfg.Chord{
		Ctrl: key.Mod.Contains(uv.ModCtrl),
		Meta: key.Mod.Contains(uv.ModAlt),
	}

	if named, known := keyNames[key.Code]; known {
		chord.Key = named
		// A named key carries its Shift, because the terminal sends the modifier with it.
		chord.Shift = key.Mod.Contains(uv.ModShift)
		return chord
	}

	// A printable character is read as itself. A capital letter carries its own Shift, so
	// `S` and `shift+s` are one chord.
	written := string(key.Code)
	if key.Text != "" {
		written = key.Text
	}
	lowered := strings.ToLower(written)
	chord.Key = lowered
	if written != lowered {
		chord.Shift = true
	}
	// With Ctrl or Alt, CSI u / modifyOtherKeys terminals deliver lowercase key.Code with
	// uv.ModShift in key.Mod (e.g., Ctrl+Shift+Z, Alt+Shift+W).
	if (chord.Ctrl || chord.Meta) && key.Mod.Contains(uv.ModShift) {
		chord.Shift = true
	}
	// With Ctrl the terminal reports no text, so the code carries the letter.
	if chord.Ctrl && key.Text == "" {
		chord.Key = strings.ToLower(string(key.Code))
	}
	return chord
}

// Keymap reads a key press as a chord for the matcher of the registry.
type Keymap struct {
	matcher *keymap.Matcher
}

// NewKeymap builds the keymap over a registry of bindings.
func NewKeymap(registry *keymap.Registry) *Keymap {
	return &Keymap{matcher: keymap.NewMatcher(registry)}
}

// Pending is true while a chord of several presses is half read.
func (keys *Keymap) Pending() bool {
	return keys.matcher.Pending()
}

// Match reads one press against the bindings of these scopes.
func (keys *Keymap) Match(key tea.Key, scopes ...cfg.KeyScope) (keymap.Match, bool) {
	return keys.matcher.Match(ReadChord(key), scopes...)
}

// MatchOnly reads one press and returns only an action the caller names.
func (keys *Keymap) MatchOnly(
	key tea.Key, taken []keymap.ActionID, scopes ...cfg.KeyScope,
) (keymap.Match, bool) {
	return keys.matcher.MatchOnly(ReadChord(key), taken, scopes...)
}

// MatchFirst reads one press and returns an action the caller names before any other.
func (keys *Keymap) MatchFirst(
	key tea.Key, taken []keymap.ActionID, scopes ...cfg.KeyScope,
) (keymap.Match, bool) {
	return keys.matcher.MatchFirst(ReadChord(key), taken, scopes...)
}

// MatchExcept reads one press and returns every action but the ones the caller refuses.
func (keys *Keymap) MatchExcept(
	key tea.Key, refused []keymap.ActionID, scopes ...cfg.KeyScope,
) (keymap.Match, bool) {
	return keys.matcher.MatchExcept(ReadChord(key), refused, scopes...)
}

// BindsKey is true where one press alone runs this action.
func (keys *Keymap) BindsKey(key tea.Key, scope cfg.KeyScope, id keymap.ActionID) bool {
	return keys.matcher.BindsKey(ReadChord(key), scope, id)
}

// Reset drops a chord half read, which Escape does.
func (keys *Keymap) Reset() {
	keys.matcher.Reset()
}
