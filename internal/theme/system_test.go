package theme

import "testing"

func TestRankHueSkipsGrey(t *testing.T) {
	registry := NewRegistry()
	colors := TerminalColors{}
	// Solarized puts a slate grey where the bright green belongs, so the plain slot wins.
	colors.Palette[2], colors.HasPalette[2] = rgb(0x85, 0x99, 0x00), true
	colors.Palette[10], colors.HasPalette[10] = rgb(0x58, 0x6e, 0x75), true
	registry.KeepTerminalColors(colors)

	first, second := registry.rankHue("green", rgb(0xfd, 0xf6, 0xe3))
	if WriteHex(first) != "#859900" {
		t.Errorf("the first green is %s, wanted #859900", WriteHex(first))
	}
	if WriteHex(second) != "#586e75" {
		t.Errorf("the second green is %s, wanted #586e75", WriteHex(second))
	}
}

func TestBuildSystemColorsReadsThePalette(t *testing.T) {
	registry := NewRegistry()
	colors := TerminalColors{
		Background: rgb(0x1f, 0x1f, 0x1f), HasBackground: true,
		Foreground: rgb(0xff, 0xff, 0xff), HasForeground: true,
	}
	// A terminal whose blue is a plain slot with a strong hue.
	colors.Palette[4], colors.HasPalette[4] = rgb(0x3a, 0x3a, 0xff), true
	colors.Palette[12], colors.HasPalette[12] = rgb(0x3a, 0x3a, 0xff), true
	registry.KeepTerminalColors(colors)

	built := registry.buildSystemColors()
	if WriteHex(built.Background) != "#1f1f1f" {
		t.Errorf("the ground is %s, wanted #1f1f1f", WriteHex(built.Background))
	}
	// The accent keeps the hue of the terminal, and is raised until it can be read.
	if angle := CalculateHueAngle(built.Accent); angle < 220 || angle > 260 {
		t.Errorf("the accent sits at %.0f degrees, wanted a blue", angle)
	}
	if contrast := CalculateContrastRatio(built.Accent, built.Background); contrast < MarkContrastFloor {
		t.Errorf("the accent reads at %.2f, wanted %.1f at least", contrast, MarkContrastFloor)
	}
	// The two quieter steps stay between the ground and the ink, in order.
	inkContrast := CalculateContrastRatio(built.Text, built.Background)
	mutedContrast := CalculateContrastRatio(built.Muted, built.Background)
	faintContrast := CalculateContrastRatio(built.Faint, built.Background)
	if !(faintContrast < mutedContrast && mutedContrast < inkContrast) {
		t.Errorf("the steps are %.2f, %.2f and %.2f, wanted them in order",
			faintContrast, mutedContrast, inkContrast)
	}
}
