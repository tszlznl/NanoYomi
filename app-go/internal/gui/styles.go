package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	BgThemeDark  = "dark"
	BgThemeBlack = "black"
	BgThemeSepia = "sepia"
	BgThemeLight = "light"
)

var (
	rootRowStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(cBG),
	)

	contentColStyle = s.Of(
		s.Grow(1),
		s.Height(s.Fill),
		s.Padding(20, 36, 16, 36),
		s.Gap(14),
		s.Background(cBG),
	)

	scrollFillStyle = s.Of(
		s.Grow(1),
		s.Width(s.Fill),
		s.MinHeight(0),
	)

	headerRowStyle = s.Of(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(10),
	)

	displayTitleStyle = s.Of(
		s.Font(fontDisplay),
		s.FontSize(36),
		s.FontWeight(s.Black),
		s.TextColor(cText),
		s.LetterSpacing(0.4),
		s.LineHeight(1.05),
		s.SingleLine(true),
	)

	sectionTitleStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(21),
		s.FontWeight(s.Bold),
		s.TextColor(cText),
	)

	subtitleStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(12),
		s.TextColor(cMuted),
		s.LineHeight(1.4),
	)

	titleStyle = displayTitleStyle

	errorTextStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(12),
		s.TextColor(cBad),
	)

	cardStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(12),
		s.Gap(8),
		s.Radius(10),
		s.Background(cSurface),
		s.BorderWidth(1),
		s.BorderColor(cBorder),
	)

	cardSelectedStyle = s.Of(
		cardStyle,
		s.Background(cWASH),
		s.BorderColor(cAccent),
	)
)

func monoLabel(txt string, size float32, color s.Color) ui.Element {
	return ui.Text(txt).Style(
		s.Font(fontMono),
		s.FontSize(size),
		s.TextColor(color),
		s.LetterSpacing(0.4),
	)
}

func monoDynamic(fn func() string, size float32, color s.Color) ui.Element {
	return ui.Text(fn).Style(
		s.Font(fontMono),
		s.FontSize(size),
		s.TextColor(color),
		s.LetterSpacing(0.4),
	)
}

func headingText(txt string) ui.Element {
	return ui.Text(txt).Style(displayTitleStyle)
}

// pillButton renders a Nano-style outlined pill; build emits its inner elements.
func pillButton(onClick func(), build func()) ui.Element {
	return pillButtonStyled(false, false, onClick, build)
}

func pillButtonStyled(accent, cream bool, onClick func(), build func()) ui.Element {
	return ui.Row().Style(pillButtonAttrs(accent, cream)).OnClick(onClick).Children(build)
}

func pillButtonAttrs(accent, cream bool) s.Attr {
	switch {
	case cream:
		return s.Of(
			s.Height(34), s.Padding(0, 15), s.Align(s.Center), s.Justify(s.Center), s.Gap(7),
			s.Radius(999), s.BorderWidth(1), s.BorderColor(cSel), s.Background(cSel),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#DCD4C6"))), s.NoShrink(true),
		)
	case accent:
		return s.Of(
			s.Height(34), s.Padding(0, 16), s.Align(s.Center), s.Justify(s.Center), s.Gap(7),
			s.Radius(999), s.BorderWidth(1), s.BorderColor(cAccent), s.Background(cAccent),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(cAccentHov)), s.NoShrink(true),
		)
	default:
		return s.Of(
			s.Height(34), s.Padding(0, 15), s.Align(s.Center), s.Justify(s.Center), s.Gap(7),
			s.Radius(999), s.BorderWidth(1), s.BorderColor(cLine), s.Background(cField),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
		)
	}
}

func pillLabel(txt string, color s.Color) ui.Element {
	return ui.Text(txt).Style(s.Font(fontSans), s.FontSize(12), s.TextColor(color), s.FontWeight(s.Medium), s.SingleLine(true))
}

func smallPill(label string, active bool, onClick func()) ui.Element {
	return smallPillLive(label, func() bool { return active }, onClick)
}

func smallPillLive[T ui.StringValue](label T, activeFn func() bool, onClick func()) ui.Element {
	return ui.Row().Style(
		s.Height(30), s.Padding(0, 13), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(999), s.BorderWidth(1),
		s.BorderColor(func() s.Color {
			if activeFn() {
				return cSel
			}
			return cLine
		}),
		s.Background(func() s.Color {
			if activeFn() {
				return cSel
			}
			return cField
		}),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
	).OnClick(onClick).Children(func() {
		ui.Text(label).Style(s.Font(fontSans), s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true), s.TextColor(func() s.Color {
			if activeFn() {
				return cOnSel
			}
			return cBody
		}))
	})
}

func smallPillAttrs(active bool) s.Attr {
	if active {
		return s.Of(
			s.Height(30), s.Padding(0, 13), s.Align(s.Center), s.Justify(s.Center),
			s.Radius(999), s.BorderWidth(1), s.BorderColor(cSel), s.Background(cSel),
			s.Cursor(s.CursorPointer), s.NoShrink(true),
		)
	}
	return s.Of(
		s.Height(30), s.Padding(0, 13), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(999), s.BorderWidth(1), s.BorderColor(cLine), s.Background(cField),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
	)
}

func iconSquareBtn(iconName string, tip string, onClick func()) ui.Element {
	return ui.Row().Style(
		s.Width(34), s.Height(34),
		s.Align(s.Center), s.Justify(s.Center),
		s.Radius(8),
		s.BorderWidth(1), s.BorderColor(cLine),
		s.Background(cField),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(cHover)),
		s.NoShrink(true),
	).OnClick(onClick).Tooltip(tip).Children(func() {
		iconEl(iconName, 15, cBody)
	})
}

func nanoTextInput(sig *ui.Signal[string], placeholder string, onSubmit func()) ui.Element {
	in := ui.TextInput(sig).Placeholder(placeholder)
	if onSubmit != nil {
		in = in.OnSubmit(onSubmit)
	}
	return in.Style(
		s.Font(fontSans),
		s.FontSize(12),
		s.TextColor(cText),
		s.PlaceholderColor(cFaint),
		s.Background(cField),
		s.BorderWidth(1),
		s.BorderColor(cLine),
		s.Radius(9),
		s.Height(34),
	)
}

func progressBarLine(frac float64) ui.Element {
	return ui.Box().Style(
		s.Width(s.Fill), s.Height(3), s.Radius(2), s.Background(cHover), s.Overflow(s.Clip),
	).Children(func() {
		ui.Box().Style(s.Width(s.Percent(float32(clamp01(frac)*100))), s.Height(s.Fill), s.Background(cBar))
	})
}

func clamp01(f float64) float64 {
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// Reader styles
var (
	readerZStackStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
	)

	readerBottomBarStyle = s.Of(
		s.Padding(5, 8),
		s.Gap(3),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(999),
		s.Background(s.RGBA(20, 18, 16, 0.96)),
		s.BorderWidth(1),
		s.BorderColor(cLine),
	)

	readerCornerLeftStyle = s.Of(
		s.Position(s.Absolute),
		s.Left(24),
		s.Bottom(84),
		s.ZIndex(25),
		s.Gap(3),
		s.MaxWidth(360),
	)

	readerCornerRightStyle = s.Of(
		s.Position(s.Absolute),
		s.Right(34),
		s.Bottom(82),
		s.ZIndex(25),
		s.Gap(4),
		s.Align(s.End),
	)

	readerHUDBottomStyle = readerBottomBarStyle

	readerHUDTitleStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(13),
		s.FontWeight(s.Medium),
		s.TextColor(cText),
	)

	readerHUDMutedStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(11),
		s.TextColor(cMuted),
	)

	readerPillStyle = s.Of(
		s.Position(s.Absolute),
		s.Right(24),
		s.Bottom(24),
		s.ZIndex(25),
		s.Padding(5, 11),
		s.Radius(999),
		s.Background(s.RGBA(17, 16, 14, 0.85)),
		s.BorderWidth(1),
		s.BorderColor(cLine),
	)

	readerDrawerStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(16),
		s.Bottom(78),
		s.Right(14),
		s.Width(370),
		s.ZIndex(40),
		s.Padding(14),
		s.Gap(10),
		s.Radius(12),
		s.Background(s.RGBA(17, 16, 14, 0.97)),
		s.BorderWidth(1),
		s.BorderColor(cLine),
	)

	readerDrawerHeadingStyle = s.Of(
		s.Font(fontMono),
		s.FontSize(11),
		s.TextColor(cFaint),
	)

	readerDrawerItemStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(9, 10),
		s.Gap(3),
		s.Radius(7),
		s.Background(cSurface),
	)

	readerDrawerItemActiveStyle = s.Of(
		readerDrawerItemStyle,
		s.Background(cWASH),
		s.BorderWidth(1),
		s.BorderColor(cAccent),
	)

	readerLoadingToastStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(18),
		s.Left(18),
		s.ZIndex(35),
		s.Padding(6, 12),
		s.Radius(8),
		s.Background(s.RGBA(17, 16, 14, 0.90)),
		s.BorderWidth(1),
		s.BorderColor(cLine),
	)
)
