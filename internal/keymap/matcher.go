package keymap

import "github.com/masumedb/masume/internal/cfg"

// A matcher returns the action a scope binds a chord to. A chord of several presses is held
// until the next press decides it.

// digitOf returns the digit a chord names, from 1 to 9, and whether it names one.
func digitOf(chord cfg.Chord) (int, bool) {
	if len(chord.Key) != 1 {
		return 0, false
	}
	digit := int(chord.Key[0] - '0')
	if digit < 1 || digit > 9 {
		return 0, false
	}
	return digit, true
}

// matchesChord is true where the press returns the bound chord. A bound `digit` matches any
// digit from 1 to 9.
func matchesChord(bound, pressed cfg.Chord) bool {
	if bound.Ctrl != pressed.Ctrl || bound.Meta != pressed.Meta {
		return false
	}
	// Shift matches only where a chord names it, because a capital letter already carries it.
	if bound.Shift != pressed.Shift {
		return false
	}
	if bound.Key == cfg.DigitKey {
		_, isDigit := digitOf(pressed)
		return isDigit
	}
	return bound.Key == pressed.Key
}

// Matcher holds the presses of a chord not yet finished, and returns the action a press runs.
type Matcher struct {
	registry *Registry
	// The presses of a sequence read so far, which the next press either finishes or drops.
	pending []cfg.Chord
}

// NewMatcher builds the matcher over a registry of bindings.
func NewMatcher(registry *Registry) *Matcher {
	return &Matcher{registry: registry}
}

// Pending is true while a chord of several presses is half read.
func (matcher *Matcher) Pending() bool {
	return len(matcher.pending) > 0
}

// Match returns the action this press runs in one of the scopes, in the order they are
// given. The first scope that binds the press wins.
//
// The digit a press named is answered too, because one binding covers the nine of them.
type Match struct {
	Action ActionID
	Scope  cfg.KeyScope
	Digit  int
	// The chord the press read as. One action can be bound to a chord and to its shifted
	// twin, so the handler reads which of the two ran.
	Chord cfg.Chord
	// True while the press opened a chord of several presses and the rest is awaited.
	Waiting bool
}

// Match reads one press against the bindings of these scopes.
func (matcher *Matcher) Match(pressed cfg.Chord, scopes ...cfg.KeyScope) (Match, bool) {
	return matcher.matchTaken(pressed, nil, nil, scopes)
}

// MatchOnly reads one press against the bindings of these scopes, and returns only an action
// the caller names. One scope binds a key to more than one action, such as `n` for both
// `answer-no` and `new-connection`, so the screen on show says which of them it takes.
func (matcher *Matcher) MatchOnly(
	pressed cfg.Chord, taken []ActionID, scopes ...cfg.KeyScope,
) (Match, bool) {
	return matcher.matchTaken(pressed, buildActionSet(taken), nil, scopes)
}

// MatchFirst reads one press against the bindings of these scopes, and returns an action the
// caller names before any other the same chord is bound to. A card that names the actions it
// returns therefore wins a chord the scope binds twice, and a chord it does not answer still
// reaches whatever else the scope binds it to.
func (matcher *Matcher) MatchFirst(
	pressed cfg.Chord, taken []ActionID, scopes ...cfg.KeyScope,
) (Match, bool) {
	return matcher.matchTaken(pressed, nil, buildActionSet(taken), scopes)
}

// MatchExcept reads one press against the bindings of these scopes, and returns every action
// but the ones the caller refuses.
func (matcher *Matcher) MatchExcept(
	pressed cfg.Chord, refused []ActionID, scopes ...cfg.KeyScope,
) (Match, bool) {
	if len(refused) == 0 {
		return matcher.matchTaken(pressed, nil, nil, scopes)
	}
	allowed := make(map[ActionID]bool, len(ActionCatalog))
	for _, action := range ActionCatalog {
		allowed[action.ID] = true
	}
	for _, action := range refused {
		delete(allowed, action)
	}
	return matcher.matchTaken(pressed, allowed, nil, scopes)
}

// buildActionSet returns the named actions as a set, or nothing where none are named.
func buildActionSet(actions []ActionID) map[ActionID]bool {
	if len(actions) == 0 {
		return nil
	}
	set := make(map[ActionID]bool, len(actions))
	for _, action := range actions {
		set[action] = true
	}
	return set
}

func (matcher *Matcher) matchTaken(
	pressed cfg.Chord, allowed, first map[ActionID]bool, scopes []cfg.KeyScope,
) (Match, bool) {
	sequence := append(append([]cfg.Chord{}, matcher.pending...), pressed)

	waiting := false
	for _, scope := range scopes {
		found, chosen := ActionID(""), ActionID("")
		for _, binding := range matcher.registry.ListActiveBindings() {
			if binding.Scope != scope {
				continue
			}
			action, known := FindActionID(binding.ID)
			if !known {
				continue
			}
			if allowed != nil && !allowed[action] {
				continue
			}
			if len(binding.Chords) < len(sequence) {
				continue
			}
			if !matchesSequence(binding.Chords[:len(sequence)], sequence) {
				continue
			}
			if len(binding.Chords) > len(sequence) {
				// A longer binding starts here, so the press is held for the rest of it.
				waiting = true
				continue
			}
			if found == "" {
				found = action
			}
			if first[action] && chosen == "" {
				chosen = action
			}
		}
		if chosen == "" {
			chosen = found
		}
		if chosen != "" {
			matcher.pending = nil
			digit, _ := digitOf(pressed)
			return Match{Action: chosen, Scope: scope, Digit: digit, Chord: pressed}, true
		}
	}

	if waiting {
		matcher.pending = sequence
		return Match{Waiting: true}, false
	}
	// A press the group has no command for is handed back and acts as itself.
	matcher.pending = nil
	return Match{}, false
}

// BindsKey is true where one press alone runs this action. It reads the bindings and changes
// nothing. A caller that owns the keyboard reads a key with it and keeps a sequence half
// read.
func (matcher *Matcher) BindsKey(pressed cfg.Chord, scope cfg.KeyScope, id ActionID) bool {
	for _, binding := range matcher.registry.ListActiveBindings() {
		if binding.Scope != scope || binding.ID != string(id) || len(binding.Chords) != 1 {
			continue
		}
		if matchesChord(binding.Chords[0], pressed) {
			return true
		}
	}
	return false
}

func matchesSequence(bound, pressed []cfg.Chord) bool {
	for at, chord := range pressed {
		if !matchesChord(bound[at], chord) {
			return false
		}
	}
	return true
}

// Reset drops a chord half read, which Escape does.
func (matcher *Matcher) Reset() {
	matcher.pending = nil
}
