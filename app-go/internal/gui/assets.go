package gui

import (
	"embed"
	"path"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	fontDisplay = "Big Shoulders Display"
	fontSans    = "IBM Plex Sans"
	fontMono    = "IBM Plex Mono"
)

//go:embed assets/fonts/*.ttf
var bundledFonts embed.FS

//go:embed assets/icons/*.svg
var bundledIcons embed.FS

var (
	iconOnce sync.Once
	iconMap  map[string]*ui.SVG
)

func init() {
	// Passing "" keeps each TTF's native family name and registers its real weight/stretch descriptors.
	for _, name := range []string{
		"BigShouldersDisplay-Black.ttf",
		"BigShouldersDisplay-ExtraBold.ttf",
		"IBMPlexSans-Regular.ttf",
		"IBMPlexSans-Medium.ttf",
		"IBMPlexSans-SemiBold.ttf",
		"IBMPlexMono-Regular.ttf",
		"IBMPlexMono-Medium.ttf",
	} {
		data, err := bundledFonts.ReadFile("assets/fonts/" + name)
		if err == nil {
			_ = ui.RegisterFont(data, "")
		}
	}
}

func iconSVG(name string) *ui.SVG {
	iconOnce.Do(func() {
		iconMap = make(map[string]*ui.SVG)
		entries, err := bundledIcons.ReadDir("assets/icons")
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			data, err := bundledIcons.ReadFile(path.Join("assets/icons", e.Name()))
			if err != nil {
				continue
			}
			if svg, err := ui.ParseSVG(data); err == nil {
				base := e.Name()
				base = base[:len(base)-len(".svg")]
				iconMap[base] = svg
			}
		}
	})
	return iconMap[name]
}

func iconEl(name string, size float32, color s.Color) ui.Element {
	svg := iconSVG(name)
	if svg == nil {
		return ui.Box()
	}
	return ui.Icon(svg).Style(
		s.Width(size),
		s.Height(size),
		s.TextColor(color),
		s.NoShrink(true),
	)
}
