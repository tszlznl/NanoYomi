package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	contentColStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(24, 32, 16, 32),
		s.Gap(16),
		s.Background(cBG),
	)

	headerRowStyle = s.Of(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(10),
		s.NoShrink(true),
	)

	headingTextStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(22),
		s.FontWeight(s.Bold),
		s.TextColor(cText),
		s.LetterSpacing(-0.3),
		s.SingleLine(true),
	)

	titleStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(20),
		s.FontWeight(s.Semibold),
		s.TextColor(cText),
		s.SingleLine(true),
	)

	sectionTitleStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(15),
		s.FontWeight(s.Semibold),
		s.TextColor(cText),
	)

	subtitleStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(13),
		s.TextColor(cMuted),
		s.LineHeight(1.45),
	)

	cardStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(16, 18),
		s.Radius(10),
		s.BorderWidth(1),
		s.BorderColor(cBorder),
		s.Background(cPanelBG),
		s.Gap(12),
		s.Align(s.Center),
	)

	scrollFillStyle = s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.Height(s.Fill),
		s.MinHeight(0),
	)

	errorTextStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(12.5),
		s.TextColor(cBad),
		s.Padding(8, 12),
		s.Radius(7),
		s.Background(s.RGBA(255, 100, 100, 0.08)),
	)
)

func headingText(t string) ui.Element {
	return ui.Text(t).Style(headingTextStyle)
}

func monoLabel(t string, size float32, col s.Color) ui.Element {
	return ui.Text(t).Style(s.Font(fontMono), s.FontSize(size), s.TextColor(col))
}

func monoDynamic(fn func() string, size float32, col s.Color) ui.Element {
	return ui.Text(fn).Style(s.Font(fontMono), s.FontSize(size), s.TextColor(col))
}

func pillButtonStyled(accent, cream bool, onClick func(), content func()) ui.Element {
	bg := s.Color(cPanelBG)
	border := s.Color(cBorder)
	hoverBg := s.Color(cHover)
	if accent {
		bg = cAccent
		border = cAccent
		hoverBg = cAccentHov
	} else if cream {
		bg = cWASH
		border = cAccentDim
		hoverBg = s.RGBA(255, 93, 58, 0.16)
	}
	return ui.Row().Style(
		s.Height(34), s.Padding(0, 13), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(8), s.Gap(6),
		s.BorderWidth(1), s.BorderColor(border), s.Background(bg),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(hoverBg)), s.NoShrink(true),
	).OnClick(onClick).Children(content)
}

func pillButton(onClick func(), content func()) ui.Element {
	return pillButtonStyled(false, false, onClick, content)
}

func pillLabel(text string, col s.Color) ui.Element {
	return ui.Text(text).Style(s.Font(fontSans), s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(col), s.SingleLine(true))
}

func pickCol(cond bool, a, b s.Color) s.Color {
	if cond {
		return a
	}
	return b
}

func smallPill(text string, active bool, onClick func()) ui.Element {
	return ui.Row().Style(smallPillAttrs(active)).OnClick(onClick).Children(func() {
		ui.Text(text).Style(s.Font(fontSans), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(pickCol(active, cAccentTxt, cBody)), s.SingleLine(true))
	})
}

func smallPillLive(label any, activeFn func() bool, onClick func()) ui.Element {
	return smallPillLiveNamed(label, activeFn, onClick)
}

func smallPillLiveNamed(label any, activeFn func() bool, onClick func()) ui.Element {
	return ui.Row().Style(
		s.Height(30), s.Padding(0, 12), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(7),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color {
			if activeFn() {
				return cAccentDim
			}
			return cBorder
		}),
		s.Background(func() s.Color {
			if activeFn() {
				return cWASH
			}
			return cPanelBG
		}),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(cHover)),
		s.NoShrink(true),
	).OnClick(onClick).Children(func() {
		styleFn := func() s.Attr {
			return s.TextColor(func() s.Color {
				if activeFn() {
					return cAccentTxt
				}
				return cBody
			})
		}
		colAttrs := []s.Attr{s.Font(fontSans), s.FontSize(12), s.FontWeight(s.Medium), styleFn(), s.SingleLine(true)}
		switch v := label.(type) {
		case func() string:
			ui.Text(v).Style(colAttrs...)
		case string:
			ui.Text(v).Style(colAttrs...)
		default:
			ui.Text("").Style(colAttrs...)
		}
	})
}

func smallPillAttrs(active bool) s.Attr {
	if active {
		return s.Of(
			s.Height(30), s.Padding(0, 12), s.Align(s.Center), s.Justify(s.Center),
			s.Radius(7), s.BorderWidth(1), s.BorderColor(cAccentDim), s.Background(cWASH),
			s.Cursor(s.CursorPointer), s.NoShrink(true),
		)
	}
	return s.Of(
		s.Height(30), s.Padding(0, 12), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(7), s.BorderWidth(1), s.BorderColor(cBorder), s.Background(cPanelBG),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
	)
}

func iconSquareBtn(iconName string, tip string, onClick func()) ui.Element {
	return ui.Row().Style(
		s.Width(34), s.Height(34),
		s.Align(s.Center), s.Justify(s.Center),
		s.Radius(8),
		s.BorderWidth(1), s.BorderColor(cBorder),
		s.Background(cPanelBG),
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
		s.FontSize(13),
		s.TextColor(cText),
		s.PlaceholderColor(cFaint),
		s.Background(cField),
		s.BorderWidth(1),
		s.BorderColor(cBorder),
		s.Radius(8),
		s.Height(36),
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

// Reader styles — floating dark-glass dock and clean panels over the reading canvas.
var (
	readerBottomBarStyle = s.Of(
		s.Padding(6, 10),
		s.Gap(4),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(12),
		s.Background(s.RGBA(18, 19, 23, 0.94)),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, 0.09)),
	)

	readerCornerLeftStyle = s.Of(
		s.Position(s.Absolute),
		s.Left(24),
		s.Bottom(84),
		s.Gap(4),
		s.MaxWidth(360),
	)

	readerCornerRightStyle = s.Of(
		s.Position(s.Absolute),
		s.Right(24),
		s.Bottom(84),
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
		s.FontSize(11.5),
		s.TextColor(cMuted),
	)

	readerPillStyle = s.Of(
		s.Position(s.Absolute),
		s.Right(24),
		s.Bottom(24),
		s.ZIndex(25),
		s.Padding(6, 12),
		s.Radius(8),
		s.Background(s.RGBA(18, 19, 23, 0.88)),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, 0.10)),
		s.Cursor(s.CursorPointer),
	)

	readerDrawerStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(16),
		s.Bottom(16),
		s.Right(16),
		s.Width(380),
		s.Padding(16, 18),
		s.Gap(12),
		s.Radius(12),
		s.Background(s.RGBA(21, 22, 27, 0.98)),
		s.BorderWidth(1),
		s.BorderColor(cBorder),
	)

	readerDrawerHeadingStyle = s.Of(
		s.Font(fontSans),
		s.FontSize(11.5),
		s.FontWeight(s.Semibold),
		s.TextColor(cMuted),
		s.LetterSpacing(0.3),
	)

	readerDrawerItemStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Gap(3),
		s.Radius(8),
		s.Background(cSurface),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(0, 0, 0, 0)),
		s.Cursor(s.CursorPointer),
	)

	readerDrawerItemActiveStyle = s.Of(
		readerDrawerItemStyle,
		s.Background(cWASH),
		s.BorderColor(cAccentDim),
	)

	readerLoadingToastStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(18),
		s.Left(18),
		s.Padding(7, 12),
		s.Radius(8),
		s.Background(s.RGBA(18, 19, 23, 0.90)),
		s.BorderWidth(1),
		s.BorderColor(cBorder),
		s.Align(s.Center),
		s.Gap(8),
	)
)
