package gui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/config"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func TestAppViewHeadlessNavigation(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	app := NewApp(config.Paths{
		DataDir:      dir,
		HostLauncher: "/nonexistent/host",
	}, db, nil)

	tt := ui.NewTester(app.View, 1200, 800)

	if !tt.HasText("Library") || !tt.HasText("Sort") {
		t.Fatalf("expected initial library view with sort toolbar, texts=%v", tt.Texts())
	}

	for _, tab := range []string{"History", "Extensions", "Settings"} {
		if err := tt.Click(tab); err != nil {
			t.Fatalf("click %s: %v", tab, err)
		}
	}

	if !tt.HasText("Reading mode") || !tt.HasText("Page spacing") {
		t.Fatalf("expected settings reading view after clicking Settings, texts=%v", tt.Texts())
	}
}

func TestCommercialReaderControlsAndDrawers(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "reader.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	app := NewApp(config.Paths{
		DataDir:      dir,
		HostLauncher: "/nonexistent/host",
	}, db, nil)

	// Verify cover-offset double-page spread math
	app.ReaderDoublePage.Set(true)
	app.ReaderCoverOffset.Set(true)
	if app.isSpreadAt(0, 10) {
		t.Fatalf("expected cover page (index 0) to stay single when cover offset is enabled")
	}
	if !app.isSpreadAt(1, 10) {
		t.Fatalf("expected index 1 to pair with index 2 in double-page spread")
	}
	if app.isSpreadAt(9, 10) {
		t.Fatalf("expected last page not to spread past end")
	}

	// Verify zoom clamping & SQLite persistence
	app.setZoom(3.5)
	if got := app.ReaderZoom.Peek(); got != 2.0 {
		t.Fatalf("expected zoom clamped to 2.0, got %.2f", got)
	}
	app.setZoom(0.1)
	if got := app.ReaderZoom.Peek(); got != 0.5 {
		t.Fatalf("expected zoom clamped to 0.5, got %.2f", got)
	}
	app.setZoom(1.2)
	if got := db.GetSetting("reader_zoom", ""); got != "1.20" {
		t.Fatalf("expected persisted zoom 1.20, got %q", got)
	}

	// Seed series + chapters + pages and enter reader view headlessly
	ch1 := host.Chapter{URL: "/ch/1", Name: "第 1 话"}
	ch2 := host.Chapter{URL: "/ch/2", Name: "第 2 话"}
	app.ActiveSeries.Set(store.SeriesRecord{
		ID:       1,
		SourceID: 100,
		Title:    "测试漫画",
		Chapters: []host.Chapter{ch2, ch1},
	})
	app.ReaderChapter.Set(ch1)
	app.ReaderPages.Set([]host.Page{{Index: 0}, {Index: 1}, {Index: 2}, {Index: 3}})
	app.ReaderPageIdx.Set(1)
	app.ReaderHUDVisible.Set(true)
	app.ReaderDrawer.Set(DrawerNone)
	app.Route.Set(RouteReader)

	tt := ui.NewTester(app.View, 1280, 800)

	if !tt.HasText("Chapters") || !tt.HasText("Webtoon") {
		t.Fatalf("expected reader bottom bar controls, texts=%v", tt.Texts())
	}

	if err := tt.Click("Chapters"); err != nil {
		t.Fatalf("click Chapters: %v", err)
	}
	if app.ReaderDrawer.Peek() != DrawerChapters {
		t.Fatalf("expected chapter drawer opened via Chapters button")
	}
	app.ReaderDrawer.Set(DrawerNone)

	app.toggleReaderDrawer(DrawerSettings)
	if app.ReaderDrawer.Peek() != DrawerSettings {
		t.Fatalf("expected settings drawer toggle")
	}
	app.ReaderDrawer.Set(DrawerNone)

	app.toggleReaderHUD()
	if app.ReaderHUDVisible.Peek() {
		t.Fatalf("expected HUD hidden after toggling")
	}
}
