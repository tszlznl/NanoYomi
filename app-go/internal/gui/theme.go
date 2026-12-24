package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Nano's default dark "nano" theme tokens (replicated from original app/src/theme.rs).
var (
	cBG        = s.Hex("#0D0C0B")
	cPanelBG   = s.Hex("#11100E")
	cSurface   = s.Hex("#1A1816")
	cInset     = s.Hex("#1A1816")
	cHover     = s.Hex("#24211D")
	cBorder    = s.Hex("#24211D")
	cRule      = s.Hex("#1E1B18")
	cLine      = s.Hex("#3A352F")
	cText      = s.Hex("#EDE6D8")
	cBody      = s.Hex("#C9C1B3")
	cMuted     = s.Hex("#A39C90")
	cFaint     = s.Hex("#857E73")
	cAccent    = s.Hex("#FF4A2B")
	cAccentHov = s.Hex("#FF6A4D")
	cAccentTxt = s.Hex("#FF6A4D")
	cOnAccent  = s.Hex("#0D0C0B")
	cWASH      = s.Hex("#2B1611")
	cSel       = s.Hex("#EDE6D8")
	cOnSel     = s.Hex("#0D0C0B")
	cField     = s.Hex("#141210")
	cFieldFoc  = s.Hex("#5A544B")
	cTile      = s.Hex("#B5AD9F")
	cBar       = s.Hex("#FF4A2B")
	cPart      = s.Hex("#FF6A4D")
	cBad       = s.Hex("#FF6A4D")
	cOk        = s.Hex("#6FBF73")
	cBusy      = s.Hex("#C9A24B")
	cShade     = s.Hex("#0D0C0B")
	cOnShade   = s.Hex("#EDE6D8")
)

func nanoTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Background = cBG
	t.Surface = cSurface
	t.SurfaceHover = cHover
	t.SurfacePressed = cRule
	t.Border = cLine
	t.BorderStrong = cLine
	t.Text = cText
	t.TextMuted = cMuted
	t.Accent = cAccent
	t.AccentHover = cAccentHov
	t.AccentPressed = s.Hex("#D9381B")
	t.AccentText = cOnAccent
	t.InactiveAccent = cFaint
	t.Danger = cBad
	t.Warning = cBusy
	t.Success = cOk
	t.Selection = s.RGBA(255, 74, 43, 0.32)
	t.Focus = s.RGBA(255, 74, 43, 0.55)
	t.Scrollbar = s.RGBA(237, 230, 216, 0.22)
	t.Radius = 7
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
		return s.Hex("#F3EBD8")
	case BgThemeLight:
		return s.Hex("#FAFAFA")
	default:
		return cBG
	}
}
