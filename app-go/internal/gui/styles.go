package gui

import (
	s "github.com/egoist/mygo/style"
)

const (
	BgThemeDark  = "dark"
	BgThemeBlack = "black"
	BgThemeSepia = "sepia"
	BgThemeLight = "light"
)

func readerCanvasColor(theme string) s.Color {
	switch theme {
	case BgThemeBlack:
		return s.Hex("#000000")
	case BgThemeSepia:
		return s.Hex("#F3EBD8")
	case BgThemeLight:
		return s.Hex("#FAFAFA")
	default:
		return s.Hex("#0D0E12")
	}
}

var (
	rootRowStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
	)

	sidebarStyle = s.Of(
		s.Width(210),
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
	)

	contentColStyle = s.Of(
		s.Grow(1),
		s.Height(s.Fill),
		s.Padding(16),
		s.Gap(12),
	)

	headerRowStyle = s.Of(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(10),
	)

	titleStyle = s.Of(
		s.FontSize(20),
		s.FontWeight(s.Bold),
	)

	subtitleStyle = s.Of(
		s.FontSize(13),
		s.TextColor(s.Palette.TextMuted),
	)

	errorTextStyle = s.Of(
		s.FontSize(13),
		s.TextColor(s.Palette.Danger),
	)

	cardStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(12),
		s.Gap(6),
		s.Radius(10),
		s.Background(s.Palette.Surface),
	)

	cardSelectedStyle = s.Of(
		cardStyle,
		s.Background(s.Palette.Accent.Alpha(0.18)),
	)

	scrollFillStyle = s.Of(
		s.Grow(1),
		s.Width(s.Fill),
	)

	// Commercial-grade reader styles
	readerZStackStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
	)

	readerHUDTopStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(0),
		s.Left(0),
		s.Right(0),
		s.ZIndex(30),
		s.Align(s.Center),
		s.Gap(10),
		s.Padding(10, 16),
		s.Background(s.RGBA(14, 15, 20, 0.90)),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.RGBA(255, 255, 255, 0.10)),
	)

	readerHUDBottomStyle = s.Of(
		s.Position(s.Absolute),
		s.Bottom(0),
		s.Left(0),
		s.Right(0),
		s.ZIndex(30),
		s.Gap(8),
		s.Padding(10, 18, 12, 18),
		s.Background(s.RGBA(14, 15, 20, 0.90)),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.RGBA(255, 255, 255, 0.10)),
	)

	readerHUDTitleStyle = s.Of(
		s.FontSize(14),
		s.FontWeight(s.Bold),
		s.TextColor(s.Hex("#F4F4F5")),
	)

	readerHUDMutedStyle = s.Of(
		s.FontSize(12),
		s.TextColor(s.Hex("#A1A1AA")),
	)

	readerPillStyle = s.Of(
		s.Position(s.Absolute),
		s.Right(16),
		s.Bottom(14),
		s.ZIndex(25),
		s.Padding(5, 11),
		s.Radius(999),
		s.Background(s.RGBA(14, 15, 20, 0.76)),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, 0.12)),
	)

	readerDrawerStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(56),
		s.Bottom(92),
		s.Right(12),
		s.Width(340),
		s.ZIndex(40),
		s.Padding(14),
		s.Gap(10),
		s.Radius(12),
		s.Background(s.RGBA(18, 19, 25, 0.96)),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, 0.12)),
	)

	readerDrawerHeadingStyle = s.Of(
		s.FontSize(12),
		s.FontWeight(s.Bold),
		s.TextColor(s.Hex("#A1A1AA")),
	)

	readerDrawerItemStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(9, 10),
		s.Gap(2),
		s.Radius(8),
		s.Background(s.RGBA(255, 255, 255, 0.04)),
	)

	readerDrawerItemActiveStyle = s.Of(
		readerDrawerItemStyle,
		s.Background(s.Palette.Accent.Alpha(0.24)),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Accent.Alpha(0.55)),
	)

	readerLoadingToastStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(68),
		s.Left(16),
		s.ZIndex(35),
		s.Padding(6, 12),
		s.Radius(8),
		s.Background(s.RGBA(14, 15, 20, 0.85)),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, 0.12)),
	)
)
