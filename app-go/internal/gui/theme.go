package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Design tokens: neutral graphite surfaces so cover art dominates, crisp warm-white
// type, and a single restrained vermilion accent for primary actions and state.
var (
	cBG      = s.Hex("#111216") // main content canvas
	cPanelBG = s.Hex("#16171C") // elevated cards / panels
	cSurface = s.Hex("#1A1B21") // card fill
	cHover   = s.Hex("#23252D") // hover surface
	cField   = s.Hex("#15161B") // inputs / recessed controls
	cSidebar = s.Hex("#0D0E12") // sidebar rail

	cAccent    = s.Hex("#FF5D3A") // primary vermilion
	cAccentHov = s.Hex("#FF7152")
	cAccentTxt = s.Hex("#FF7A5C") // accent text on dark surfaces
	cAccentDim = s.Hex("#4A241C") // subtle accent border tint

	cOk   = s.Hex("#4CC38A")
	cBad  = s.Hex("#FF6464")
	cBusy = s.Hex("#E5B567")

	cText  = s.Hex("#F3F2EF") // primary type
	cBody  = s.Hex("#C8CAD2") // body type
	cMuted = s.Hex("#969AA6") // secondary type
	cFaint = s.Hex("#686C78") // tertiary / metadata type

	// Structural borders and surfaces (kept as named tokens for existing views).
	cBorder = s.Hex("#282A33")
	cLine   = s.Hex("#2E303A")
	cRule   = s.Hex("#20222A")

	// Active selection surfaces (replaces harsh cream pills).
	cSel      = s.Hex("#2A1D1A")
	cWASH     = s.Hex("#2B1D19")
	cOnSel    = s.Hex("#FF8B70")
	cOnAccent = s.Hex("#1A120E")
	cBar      = cAccent

	readerSepiaBG = s.Hex("#E7DFCF")
	readerLightBG = s.Hex("#F5F3EE")
)

const (
	BgThemeDark  = "dark"
	BgThemeBlack = "black"
	BgThemeSepia = "sepia"
	BgThemeLight = "light"
)

func nanoTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Dark = true
	t.Background = cBG
	t.Surface = cSurface
	t.SurfaceHover = cHover
	t.SurfacePressed = cRule
	t.Border = cBorder
	t.BorderStrong = cLine
	t.Text = cText
	t.TextMuted = cMuted
	t.Accent = cAccent
	t.AccentHover = cAccentHov
	t.AccentPressed = s.Hex("#E84B2B")
	t.AccentText = cOnAccent
	t.InactiveAccent = cFaint
	t.Danger = cBad
	t.Warning = cBusy
	t.Success = cOk
	t.Selection = s.RGBA(255, 93, 58, 0.3)
	t.Focus = s.RGBA(255, 93, 58, 0.55)
	t.Scrollbar = s.RGBA(200, 202, 210, 0.2)
	t.Radius = 8
	t.FontSize = 13
	t.Font = fontSans
	t.Spacing = 4
	return t
}

func readerCanvasColor(theme string) s.Color {
	switch theme {
	case BgThemeBlack:
		return s.Hex("#000000")
	case BgThemeSepia:
		return readerSepiaBG
	case BgThemeLight:
		return readerLightBG
	default:
		return s.Hex("#0D0E11")
	}
}
