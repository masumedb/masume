package tui

import (
	"image/color"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/theme"
)

func TestReadPaletteAnswer(t *testing.T) {
	cases := []struct {
		written string
		slot    int
		hex     string
		answers bool
	}{
		{"\x1b]4;3;rgb:cdcd/cdcd/0000\a", 3, "#cdcd00", true},
		{"\x1b]4;12;rgb:5c5c/5c5c/ffff\x1b\\", 12, "#5c5cff", true},
		{"\x1b]4;0;#102030\a", 0, "#102030", true},
		{"\x1b]11;rgb:0000/0000/0000\a", 0, "", false},
		{"\x1b]4;99;rgb:0000/0000/0000\a", 0, "", false},
		{"\x1b]4;3\a", 0, "", false},
	}
	for _, held := range cases {
		slot, answered, found := readPaletteAnswer(uv.UnknownOscEvent(held.written))
		if found != held.answers {
			t.Errorf("%q answered %v, wanted %v", held.written, found, held.answers)
			continue
		}
		if !found {
			continue
		}
		if slot != held.slot || theme.WriteHex(answered) != held.hex {
			t.Errorf("%q gave slot %d and %s, wanted slot %d and %s",
				held.written, slot, theme.WriteHex(answered), held.slot, held.hex)
		}
	}
}

// loadedConfigForTest answers a config that names one theme, with the AI settings of the
// file the first run writes. The providers and the agents are tables of that file, so the
// client under test carries what a fresh install carries.
func loadedConfigForTest(theme string) cfg.LoadedConfig {
	loaded := cfg.LoadedConfig{
		Ai: readStarterAiConfig(), Mcp: cfg.DefaultMcpConfig(),
		Keys: cfg.DefaultKeySettings(),
	}
	loaded.Settings.Theme = theme
	return loaded
}

// readStarterAiConfig returns the AI settings of the file the first run writes.
func readStarterAiConfig() cfg.AiConfig {
	document, err := cfg.DecodeDocument(string(cfg.StarterConfig()))
	if err != nil {
		panic("the starter config does not read: " + err.Error())
	}
	return cfg.ParseAiConfig(document)
}

// answerEveryTerminalColor gives the model an answer for the ground, the ink and every slot.
func answerEveryTerminalColor(model *Model) {
	model.terminal.keepGround(rgb(0x2e, 0x34, 0x40))
	model.terminal.keepInk(rgb(0xd8, 0xde, 0xe9))
	for slot := range theme.PaletteSlots {
		model.terminal.keepSlot(slot, rgb(0x81, 0xa1, 0xc1))
	}
}

func TestFirstFrameWaitsForTheTerminal(t *testing.T) {
	model := &Model{
		terminal: terminalColorState{waiting: true}, styles: NewStyles(theme.NewRegistry()),
		workspace: app.NewWorkspace(),
	}
	if drawn := model.View().Content; drawn != "" {
		t.Errorf("the first frame drew %q, wanted nothing while the terminal is unanswered",
			drawn)
	}
	answerEveryTerminalColor(model)
	model.applyTerminalColors()
	if model.terminal.waiting {
		t.Error("the frame still waits after every colour arrived")
	}
}

func TestTheTerminalIsAskedAgainWithADoublingWait(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("system")}, nil)
	if !model.styles.FollowsTerminal() {
		t.Fatal("the system theme is not the applied one")
	}

	// The first ask comes one second in, and each wait after it is twice the last.
	start := time.Unix(0, 0)
	asked := []int{}
	for second := 1; second <= 40; second++ {
		if model.askTerminalAgain(start) != nil {
			asked = append(asked, second)
		}
	}
	wanted := []int{1, 3, 7, 15, 31}
	if len(asked) != len(wanted) {
		t.Fatalf("the terminal was asked at %v, wanted %v", asked, wanted)
	}
	for at, second := range wanted {
		if asked[at] != second {
			t.Errorf("the terminal was asked at %v, wanted %v", asked, wanted)
			break
		}
	}

	// Once every colour has arrived the terminal is read again on a slow beat, because it
	// reports nothing when a slot of its palette is edited.
	answerEveryTerminalColor(model)
	model.terminal.askAgainIn = 1
	model.terminal.watchedAt = start
	if model.askTerminalAgain(start) != nil {
		t.Error("the terminal was read again before the beat came round")
	}
	if model.askTerminalAgain(start.Add(watchTerminalWait)) == nil {
		t.Error("the terminal was not read again once the beat came round")
	}
	if model.askTerminalAgain(start.Add(watchTerminalWait)) != nil {
		t.Error("the terminal was read again twice on one beat")
	}
}

func TestAnExplicitThemeIsNotAskedFor(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("nord")}, nil)
	model.terminal.askAgainIn = 1
	if model.askTerminalAgain(time.Unix(0, 0)) != nil {
		t.Error("a theme that does not follow the terminal asked it for its colours")
	}
	answerEveryTerminalColor(model)
	if model.askTerminalAgain(time.Unix(0, 0).Add(time.Hour)) != nil {
		t.Error("a theme that does not follow the terminal was read again on the beat")
	}
}

func rgb(red, green, blue uint8) color.Color {
	return color.RGBA{R: red, G: green, B: blue, A: 0xff}
}
