package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/config"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/repo"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

const (
	RouteLibrary    = "library"
	RouteUpdates    = "updates"
	RouteBrowse     = "browse"
	RouteHistory    = "history"
	RouteSaved      = "saved"
	RouteDownloads  = "downloads"
	RouteExtensions = "extensions"
	RouteSettings   = "settings"
	RouteManga      = "manga"
	RouteReader     = "reader"
	RouteMigrate    = "migrate"
)

const (
	ReadModeLTR      = "LTR"
	ReadModeRTL      = "RTL"
	ReadModeVertical = "Vertical"
)

const (
	FitScreen   = "fit_screen"
	FitWidth    = "fit_width"
	FitHeight   = "fit_height"
	FitOriginal = "original"
)

const (
	DrawerNone     = ""
	DrawerChapters = "chapters"
	DrawerSettings = "settings"
)

// App holds shared reactive signals and service dependencies for the MyGo UI.
type App struct {
	Paths   config.Paths
	DB      *store.DB
	Host    *host.Client
	WebView *WebViewBridge

	// Navigation
	Route     *ui.Signal[string]
	PrevRoute *ui.Signal[string]
	StatusMsg *ui.Signal[string]
	ErrorMsg  *ui.Signal[string]

	// Shell, filter, and secondary page state
	SidebarOpen      *ui.Signal[bool]
	SettingsTab      *ui.Signal[string]
	ExtensionsTab    *ui.Signal[string]
	ExtSearch        *ui.Signal[string]
	ExtLang          *ui.Signal[string]
	ExtShowNSFW      *ui.Signal[bool]
	ExtCollapseInst  *ui.Signal[bool]
	ExtCollapseAvl   *ui.Signal[bool]
	SearchFocusNonce *ui.Signal[int]
	searchInputEl    *ui.Element
	LibFilter        *ui.Signal[string]
	LibSort          *ui.Signal[string]
	Incognito        *ui.Signal[bool]
	SyncStatus       *ui.Signal[string]
	SeriesMeta       *ui.Signal[map[int64]store.SeriesRecord]
	AllRepoEntries   *ui.Signal[map[string][]repo.Entry]
	DownloadedCBZs   *ui.Signal[map[string]int64] // key "seriesID|chapterURL" -> file size bytes
	DetailSortAsc    *ui.Signal[bool]
	DetailUnreadOnly *ui.Signal[bool]
	webBridge        *WebViewBridge
	covers           *coverCache

	// Library & History
	Library      *ui.Signal[[]store.SeriesRecord]
	LibraryQuery *ui.Signal[string]
	History      *ui.Signal[[]store.HistoryEntry]

	// Extensions, Repos & Sources
	Extensions   *ui.Signal[[]store.ExtensionRecord]
	Repos        *ui.Signal[[]store.RepoRecord]
	RepoURLInput *ui.Signal[string]
	RepoEntries  *ui.Signal[[]repo.Entry]
	ActiveRepo   *ui.Signal[string]
	Sources      *ui.Signal[[]host.SourceInfo]
	JarInput     *ui.Signal[string]

	// Browse
	SelectedSourceID *ui.Signal[int64]
	BrowseMode       *ui.Signal[string] // "popular", "latest", "search"
	BrowseQuery      *ui.Signal[string]
	BrowsePage       *ui.Signal[int]
	BrowseResults    *ui.Signal[[]host.Manga]
	BrowseHasNext    *ui.Signal[bool]
	BrowseLoading    *ui.Signal[bool]

	// Series detail & Migration
	ActiveSeries     *ui.Signal[store.SeriesRecord]
	ActiveProgress   *ui.Signal[map[string]store.ProgressRecord]
	HiddenScanlators *ui.Signal[map[string]bool]
	SeriesLoading    *ui.Signal[bool]
	DownloadMsg      *ui.Signal[string]
	MigrateResults   *ui.Signal[[]MigrationCandidate]
	MigrateLoading   *ui.Signal[bool]

	// Backup, SyncYomi & Tracking inputs
	TachibkPathInput  *ui.Signal[string]
	SyncURLInput      *ui.Signal[string]
	SyncKeyInput      *ui.Signal[string]
	AniListTokenInput *ui.Signal[string]

	// Commercial Reader state
	ReaderChapter     *ui.Signal[host.Chapter]
	ReaderPages       *ui.Signal[[]host.Page]
	ReaderPageIdx     *ui.Signal[int]
	ReaderSlider      *ui.Signal[float64]
	ReaderMode        *ui.Signal[string]
	ReaderDoublePage  *ui.Signal[bool]
	ReaderCoverOffset *ui.Signal[bool]
	ReaderFitMode     *ui.Signal[string]
	ReaderZoom        *ui.Signal[float64]
	ReaderBgTheme     *ui.Signal[string]
	ReaderFullscreen  *ui.Signal[bool]
	ReaderPageGap     *ui.Signal[string]
	ReaderWebtoonW    *ui.Signal[string]
	ReaderHUDVisible  *ui.Signal[bool]
	ReaderDrawer      *ui.Signal[string]
	ReaderShowBadge   *ui.Signal[bool]
	ReaderLoading     *ui.Signal[bool]
	ReaderBitmap      *ui.Signal[*ui.Bitmap]
	ReaderBitmap2     *ui.Signal[*ui.Bitmap]
	ReaderBitmaps     *ui.Signal[[]*ui.Bitmap]
	ReaderDownloadP   *ui.Signal[int]

	// Bitmap & downloaded page path cache (LRU-bounded by maxCachedBitmaps).
	bmMu      sync.Mutex
	bitmaps   map[string]*ui.Bitmap
	pageFiles map[string]string
	bmLRU     []string

	// Per-extension loaded sources, keyed by extension package so uninstall/reload never duplicates sources.
	srcMu      sync.Mutex
	extSources map[string][]host.SourceInfo

	// backupBusy serializes long-running backup/export/database maintenance tasks off the UI thread.
	backupBusy atomic.Bool

	// readerGen guards async page loads against out-of-order completion.
	readerGen       atomic.Uint64
	readerMu        sync.Mutex
	readerCancel    context.CancelFunc
	webtoonScrollEl *ui.Element
	// webtoonScrollOffset accumulates vertical-mode scroll deltas to estimate current page.
	webtoonScrollOffset float64
	webtoonLastSavedIdx int
}

// maxCachedBitmaps caps decoded page bitmaps retained in memory so a full vertical chapter stays warm.
const maxCachedBitmaps = 64

// NewApp initializes reactive state and wires host WebView notifications.
func NewApp(paths config.Paths, db *store.DB, h *host.Client) *App {
	if paths.CacheDir == "" && paths.DataDir != "" {
		paths.CacheDir = filepath.Join(paths.DataDir, "cache")
	}
	if paths.DownloadsDir == "" && paths.DataDir != "" {
		paths.DownloadsDir = filepath.Join(paths.DataDir, "downloads")
	}
	if paths.ExtDir == "" && paths.DataDir != "" {
		paths.ExtDir = filepath.Join(paths.DataDir, "extensions")
	}
	defaultMode := db.GetSetting("reader_mode", ReadModeRTL)
	doublePage := db.GetSetting("reader_double_page", "false") == "true"
	coverOffset := db.GetSetting("reader_cover_offset", "true") != "false"
	fitMode := db.GetSetting("reader_fit_mode", FitScreen)
	bgTheme := db.GetSetting("reader_bg_theme", BgThemeDark)
	pageGap := db.GetSetting("reader_page_gap", "6")
	webtoonW := db.GetSetting("reader_webtoon_width", "860")
	showBadge := db.GetSetting("reader_show_badge", "true") != "false"
	zoom := 1.0
	if z, err := strconv.ParseFloat(db.GetSetting("reader_zoom", "1.0"), 64); err == nil && z >= 0.5 && z <= 2.0 {
		zoom = z
	}

	syncURL := db.GetSetting("syncyomi_url", "")
	syncKey := db.GetSetting("syncyomi_key", "")
	aniToken := db.GetSetting("anilist_token", "")
	bridge := NewWebViewBridge(h)

	a := &App{
		Paths:             paths,
		DB:                db,
		Host:              h,
		WebView:           bridge,
		Route:             ui.NewSignal(RouteLibrary),
		PrevRoute:         ui.NewSignal(RouteLibrary),
		StatusMsg:         ui.NewSignal("Ready"),
		ErrorMsg:          ui.NewSignal(""),
		Library:           ui.NewSignalFunc([]store.SeriesRecord(nil), nil),
		LibraryQuery:      ui.NewSignal(""),
		History:           ui.NewSignalFunc([]store.HistoryEntry(nil), nil),
		SidebarOpen:       ui.NewSignal(true),
		SearchFocusNonce:  ui.NewSignal(0),
		SettingsTab:       ui.NewSignal("reading"),
		ExtensionsTab:     ui.NewSignal("extensions"),
		ExtSearch:         ui.NewSignal(""),
		ExtLang:           ui.NewSignal(""),
		ExtShowNSFW:       ui.NewSignal(false),
		ExtCollapseInst:   ui.NewSignal(false),
		ExtCollapseAvl:    ui.NewSignal(false),
		LibFilter:         ui.NewSignal("all"),
		LibSort:           ui.NewSignal("last"),
		Incognito:         ui.NewSignal(db.GetSetting("incognito", "false") == "true"),
		SyncStatus:        ui.NewSignal("Ready"),
		SeriesMeta:        ui.NewSignalFunc(map[int64]store.SeriesRecord{}, nil),
		AllRepoEntries:    ui.NewSignalFunc(map[string][]repo.Entry{}, nil),
		DownloadedCBZs:    ui.NewSignalFunc(map[string]int64{}, nil),
		DetailSortAsc:     ui.NewSignal(false),
		DetailUnreadOnly:  ui.NewSignal(false),
		Extensions:        ui.NewSignalFunc([]store.ExtensionRecord(nil), nil),
		Repos:             ui.NewSignalFunc([]store.RepoRecord(nil), nil),
		RepoURLInput:      ui.NewSignal(""),
		RepoEntries:       ui.NewSignalFunc([]repo.Entry(nil), nil),
		ActiveRepo:        ui.NewSignal(""),
		Sources:           ui.NewSignalFunc([]host.SourceInfo(nil), nil),
		JarInput:          ui.NewSignal(""),
		SelectedSourceID:  ui.NewSignal[int64](0),
		BrowseMode:        ui.NewSignal("popular"),
		BrowseQuery:       ui.NewSignal(""),
		BrowsePage:        ui.NewSignal(1),
		BrowseResults:     ui.NewSignalFunc([]host.Manga(nil), nil),
		BrowseHasNext:     ui.NewSignal(false),
		BrowseLoading:     ui.NewSignal(false),
		ActiveSeries:      ui.NewSignalFunc(store.SeriesRecord{}, nil),
		ActiveProgress:    ui.NewSignalFunc(map[string]store.ProgressRecord{}, nil),
		HiddenScanlators:  ui.NewSignalFunc(map[string]bool{}, nil),
		SeriesLoading:     ui.NewSignal(false),
		DownloadMsg:       ui.NewSignal(""),
		MigrateResults:    ui.NewSignalFunc([]MigrationCandidate(nil), nil),
		MigrateLoading:    ui.NewSignal(false),
		TachibkPathInput:  ui.NewSignal(""),
		SyncURLInput:      ui.NewSignal(syncURL),
		SyncKeyInput:      ui.NewSignal(syncKey),
		AniListTokenInput: ui.NewSignal(aniToken),
		ReaderChapter:     ui.NewSignalFunc(host.Chapter{}, nil),
		ReaderPages:       ui.NewSignalFunc([]host.Page(nil), nil),
		ReaderPageIdx:     ui.NewSignal(0),
		ReaderSlider:      ui.NewSignal(1.0),
		ReaderMode:        ui.NewSignal(defaultMode),
		ReaderDoublePage:  ui.NewSignal(doublePage),
		ReaderCoverOffset: ui.NewSignal(coverOffset),
		ReaderFitMode:     ui.NewSignal(fitMode),
		ReaderZoom:        ui.NewSignal(zoom),
		ReaderBgTheme:     ui.NewSignal(bgTheme),
		ReaderFullscreen:  ui.NewSignal(db.GetSetting("reader_fullscreen", "false") == "true"),
		ReaderPageGap:     ui.NewSignal(pageGap),
		ReaderWebtoonW:    ui.NewSignal(webtoonW),
		ReaderHUDVisible:  ui.NewSignal(true),
		ReaderDrawer:      ui.NewSignal(DrawerNone),
		ReaderShowBadge:   ui.NewSignal(showBadge),
		ReaderLoading:     ui.NewSignal(false),
		ReaderBitmap:      ui.NewSignalFunc[*ui.Bitmap](nil, nil),
		ReaderBitmap2:     ui.NewSignalFunc[*ui.Bitmap](nil, nil),
		ReaderBitmaps:     ui.NewSignalFunc([]*ui.Bitmap(nil), nil),
		ReaderDownloadP:   ui.NewSignal(0),
		bitmaps:           make(map[string]*ui.Bitmap),
		pageFiles:         make(map[string]string),
	}

	a.webBridge = bridge
	a.initCoverCache()
	if h != nil {
		h.OnWebView(bridge.HandleCommand)
	}
	return a
}

// View builds the root MyGo 1.0 signal-driven UI tree once when the window opens.
func (a *App) View() {
	c := ui.Current()
	c.SetTheme(nanoTheme())
	if a.covers != nil {
		a.covers.post = c.Post
	}
	a.bootstrapAsync(c)

	// Commercial reader keyboard shortcuts
	turnLeft := func() {
		if a.Route.Peek() != RouteReader || a.ReaderMode.Peek() == ReadModeVertical {
			return
		}
		if a.ReaderMode.Peek() == ReadModeRTL {
			a.nextPage(c)
		} else {
			a.prevPage(c)
		}
	}
	turnRight := func() {
		if a.Route.Peek() != RouteReader || a.ReaderMode.Peek() == ReadModeVertical {
			return
		}
		if a.ReaderMode.Peek() == ReadModeRTL {
			a.prevPage(c)
		} else {
			a.nextPage(c)
		}
	}

	ui.Shortcut(0, ui.KeyLeft, turnLeft)
	ui.Shortcut(0, ui.KeyA, turnLeft)
	ui.Shortcut(0, ui.KeyRight, turnRight)
	ui.Shortcut(0, ui.KeyD, turnRight)
	ui.Shortcut(0, ui.KeySpace, func() {
		if a.Route.Peek() != RouteReader {
			return
		}
		if a.ReaderMode.Peek() == ReadModeVertical {
			a.toggleReaderHUD()
		} else {
			a.nextPage(c)
		}
	})
	ui.Shortcut(0, ui.KeyH, func() {
		if a.Route.Peek() == RouteReader {
			a.toggleReaderHUD()
		}
	})
	ui.Shortcut(0, ui.KeyC, func() {
		if a.Route.Peek() == RouteReader {
			a.toggleReaderDrawer(DrawerChapters)
		}
	})
	ui.Shortcut(0, ui.KeyS, func() {
		if a.Route.Peek() == RouteReader {
			a.toggleReaderDrawer(DrawerSettings)
		}
	})
	ui.Shortcut(0, ui.KeyF, func() {
		if a.Route.Peek() == RouteReader {
			if w := mygo.CurrentWindow(); w != nil {
				w.ToggleFullScreen()
			}
		}
	})
	ui.Shortcut(0, ui.KeyF11, func() {
		if a.Route.Peek() == RouteReader {
			if w := mygo.CurrentWindow(); w != nil {
				w.ToggleFullScreen()
			}
		}
	})
	ui.Shortcut(0, ui.KeyEqual, func() {
		if a.Route.Peek() == RouteReader {
			a.adjustZoom(0.1)
		}
	})
	ui.Shortcut(0, ui.KeyMinus, func() {
		if a.Route.Peek() == RouteReader {
			a.adjustZoom(-0.1)
		}
	})
	ui.Shortcut(0, ui.Key0, func() {
		if a.Route.Peek() == RouteReader {
			a.setZoom(1.0)
		}
	})
	ui.Shortcut(0, ui.KeyBracketLeft, func() {
		if a.Route.Peek() == RouteReader {
			a.switchAdjacentChapter(c, 1)
		}
	})
	ui.Shortcut(0, ui.KeyBracketRight, func() {
		if a.Route.Peek() == RouteReader {
			a.switchAdjacentChapter(c, -1)
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.Route.Peek() != RouteReader {
			return
		}
		if a.ReaderDrawer.Peek() != DrawerNone {
			a.ReaderDrawer.Set(DrawerNone)
			return
		}
		a.closeReader()
	})
	ui.Shortcut(0, ui.KeyV, func() {
		if a.Route.Peek() != RouteReader {
			return
		}
		next := ReadModeVertical
		if a.ReaderMode.Peek() == ReadModeVertical {
			next = ReadModeRTL
		}
		a.ReaderMode.Set(next)
		_ = a.DB.SetSetting("reader_mode", next)
		if next == ReadModeVertical {
			a.loadVerticalPagesAsync(c, a.ActiveSeries.Peek().SourceID, a.ReaderPages.Peek())
		} else {
			a.loadPagedAsync(c, a.ActiveSeries.Peek().SourceID, a.ReaderPages.Peek(), a.ReaderPageIdx.Peek())
		}
	})
	ui.Shortcut(0, ui.KeyG, func() {
		if a.Route.Peek() != RouteReader {
			return
		}
		a.cyclePageGap()
	})
	ui.Shortcut(ui.Ctrl, ui.KeyK, func() {
		if a.Route.Peek() == RouteReader {
			return
		}
		a.PrevRoute.Set(a.Route.Peek())
		a.Route.Set(RouteBrowse)
		a.SearchFocusNonce.Update(func(v int) int { return v + 1 })
		c.Post(func() {
			if a.searchInputEl != nil {
				a.searchInputEl.Focus()
			}
		})
	})
	ui.Shortcut(ui.Ctrl, ui.KeyBackslash, func() {
		if a.Route.Peek() != RouteReader {
			a.SidebarOpen.Update(func(v bool) bool { return !v })
		}
	})

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(cBG))).Children(func() {
		ui.Show(func() bool { return a.Route.Get() != RouteReader }, func() {
			a.titlebarView()
		}, nil)

		ui.Row().Style(s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0))).Children(func() {
			ui.Show(func() bool { return a.Route.Get() != RouteReader }, func() {
				a.sidebarView(c)
			}, nil)

			ui.Column().Style(s.Of(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Background(cBG))).Children(func() {
				ui.DynamicOn(a.Route.Get, func(route string) {
					switch route {
					case RouteLibrary:
						a.libraryView(c)
					case RouteUpdates:
						a.updatesView(c)
					case RouteBrowse:
						a.browseView(c)
					case RouteHistory:
						a.historyView(c)
					case RouteSaved:
						a.savedView(c)
					case RouteDownloads:
						a.downloadsView(c)
					case RouteExtensions:
						a.extensionsView(c)
					case RouteSettings:
						a.settingsView(c)
					case RouteManga:
						a.mangaView(c)
					case RouteReader:
						a.readerView()
					case RouteMigrate:
						a.migrateView()
					default:
						a.libraryView(c)
					}
				})
			})
		})
	})
}

func (a *App) bootstrapAsync(c *ui.Context) {
	go func() {
		lib, _ := a.DB.ListLibrary()
		hist, _ := a.DB.ListHistory(300)
		exts, _ := a.DB.ListExtensions()
		repos, _ := a.DB.ListRepos()
		allSeries, _ := a.DB.ListAllSeries()
		meta := make(map[int64]store.SeriesRecord, len(allSeries))
		for _, rec := range allSeries {
			meta[rec.ID] = rec
		}

		// Also pick up extension JARs placed directly in the extensions directory.
		if jars, err := filepath.Glob(filepath.Join(a.Paths.ExtDir, "*.jar")); err == nil {
			sort.Strings(jars)
			knownJar := make(map[string]bool, len(exts))
			for _, ext := range exts {
				knownJar[ext.JarPath] = true
			}
			for _, jp := range jars {
				if knownJar[jp] {
					continue
				}
				abs, err := filepath.Abs(jp)
				if err != nil || a.Host == nil {
					continue
				}
				info, err := a.Host.Inspect(context.Background(), abs)
				if err != nil || info.Package == "" {
					continue
				}
				rec := store.ExtensionRecord{Package: info.Package, Name: info.Name, JarPath: abs, SigningKey: info.SigningKey}
				_ = a.DB.SaveExtension(rec)
				exts = append(exts, rec)
			}
		}

		loadedByExt := make(map[string][]host.SourceInfo, len(exts))
		if a.Host != nil {
			for _, ext := range exts {
				srcs, err := a.Host.Load(context.Background(), ext.JarPath, ext.SigningKey)
				if err == nil {
					loadedByExt[ext.Package] = srcs
				}
			}
		}
		loadedSources := a.setAllExtensionSources(loadedByExt)
		cbzs := a.scanDownloadedCBZMap(allSeries)

		// Publish DB state and loaded sources immediately; never block UI on remote repo index fetches.
		c.Post(func() {
			a.Library.Set(lib)
			a.History.Set(hist)
			a.Extensions.Set(exts)
			a.Repos.Set(repos)
			a.SeriesMeta.Set(meta)
			a.DownloadedCBZs.Set(cbzs)
			a.Sources.Set(loadedSources)
			if len(loadedSources) > 0 && a.SelectedSourceID.Peek() == 0 {
				a.SelectedSourceID.Set(loadedSources[0].ID)
			}
			if a.Route.Peek() == RouteBrowse && len(a.BrowseResults.Peek()) == 0 {
				a.fetchBrowseAsync(c)
			}
		})

		// Fetch configured extension repository indexes concurrently after initial UI data is visible.
		repoMap := make(map[string][]repo.Entry, len(repos))
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, r := range repos {
			wg.Add(1)
			go func(url string) {
				defer wg.Done()
				if entries, err := repo.FetchIndex(context.Background(), url); err == nil {
					mu.Lock()
					repoMap[url] = entries
					mu.Unlock()
				}
			}(r.URL)
		}
		wg.Wait()
		c.Post(func() {
			a.AllRepoEntries.Set(repoMap)
			if len(repoMap) > 0 {
				a.SyncStatus.Set("Synced just now")
			}
		})
	}()
}

// refreshSeriesMetaAsync reloads the all-series metadata map (for History, Downloaded, Saved cards).
func (a *App) refreshSeriesMetaAsync(c *ui.Context) {
	go func() {
		allSeries, err := a.DB.ListAllSeries()
		if err != nil {
			return
		}
		meta := make(map[int64]store.SeriesRecord, len(allSeries))
		for _, rec := range allSeries {
			meta[rec.ID] = rec
		}
		cbzs := a.scanDownloadedCBZMap(allSeries)
		c.Post(func() {
			a.SeriesMeta.Set(meta)
			a.DownloadedCBZs.Set(cbzs)
		})
	}()
}

// setAllExtensionSources replaces the whole tracked extension->sources map and rebuilds deduplicated Sources.
func (a *App) setAllExtensionSources(byPkg map[string][]host.SourceInfo) []host.SourceInfo {
	a.srcMu.Lock()
	defer a.srcMu.Unlock()
	a.extSources = make(map[string][]host.SourceInfo, len(byPkg))
	for pkg, srcs := range byPkg {
		a.extSources[pkg] = append([]host.SourceInfo(nil), srcs...)
	}
	return a.buildDedupedSourcesLocked()
}

// mergeExtensionSources updates sources belonging to one extension package and returns the deduplicated list.
func (a *App) mergeExtensionSources(pkg string, srcs []host.SourceInfo) []host.SourceInfo {
	a.srcMu.Lock()
	defer a.srcMu.Unlock()
	if a.extSources == nil {
		a.extSources = make(map[string][]host.SourceInfo)
	}
	a.extSources[pkg] = append([]host.SourceInfo(nil), srcs...)
	return a.buildDedupedSourcesLocked()
}

// removeExtensionSources removes an uninstalled extension's sources and returns the remaining deduplicated list.
func (a *App) removeExtensionSources(pkg string) []host.SourceInfo {
	a.srcMu.Lock()
	defer a.srcMu.Unlock()
	delete(a.extSources, pkg)
	return a.buildDedupedSourcesLocked()
}

func (a *App) buildDedupedSourcesLocked() []host.SourceInfo {
	pkgs := make([]string, 0, len(a.extSources))
	for pkg := range a.extSources {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)

	seen := make(map[int64]bool)
	out := make([]host.SourceInfo, 0)
	for _, pkg := range pkgs {
		for _, s := range a.extSources[pkg] {
			if seen[s.ID] {
				continue
			}
			seen[s.ID] = true
			out = append(out, s)
		}
	}
	return out
}

func sourceInList(list []host.SourceInfo, id int64) bool {
	for _, s := range list {
		if s.ID == id {
			return true
		}
	}
	return false
}

// cyclePageGap advances vertical/spread spacing through None -> Small -> Medium -> Large -> None.
func (a *App) cyclePageGap() {
	order := []string{"0", "6", "12", "20"}
	cur := a.ReaderPageGap.Peek()
	next := "0"
	for i, v := range order {
		if v == cur {
			next = order[(i+1)%len(order)]
			break
		}
	}
	a.ReaderPageGap.Set(next)
	_ = a.DB.SetSetting("reader_page_gap", next)
}

// HostRestart restarts the external JVM extension host process and reloads installed extensions.
func (a *App) HostRestart(c *ui.Context) {
	go func() {
		if a.Host != nil {
			a.Host.Close()
		}
		h, err := host.Start(a.Paths.HostLauncher, a.Paths.HostDataDir)
		c.Post(func() {
			if err != nil {
				a.ErrorMsg.Set("Host restart failed: " + err.Error())
				return
			}
			a.Host = h
			if a.webBridge != nil {
				h.OnWebView(a.webBridge.HandleCommand)
			}
			a.bootstrapAsync(c)
			c.Toast("Extension host restarted")
		})
	}()
}

// runBackupTask runs fn in a background goroutine with a single-flight guard so UI threads never block.
func (a *App) runBackupTask(c *ui.Context, busyLabel string, fn func() (string, error)) {
	if !a.backupBusy.CompareAndSwap(false, true) {
		a.ErrorMsg.Set("A backup, import, or sync task is already running. Please wait.")
		return
	}
	a.ErrorMsg.Set("")
	if busyLabel != "" {
		a.StatusMsg.Set(busyLabel)
	}
	go func() {
		defer a.backupBusy.Store(false)
		msg, err := fn()
		c.Post(func() {
			a.StatusMsg.Set("")
			if err != nil {
				a.ErrorMsg.Set(err.Error())
				return
			}
			a.ErrorMsg.Set("")
			if msg != "" {
				c.Toast(msg)
			}
		})
	}()
}

func (a *App) refreshLibraryAsync(c *ui.Context) {
	go func() {
		lib, err := a.DB.ListLibrary()
		hist, _ := a.DB.ListHistory(300)
		c.Post(func() {
			if err != nil {
				a.ErrorMsg.Set(err.Error())
				return
			}
			a.Library.Set(lib)
			a.History.Set(hist)
		})
	}()
}

func (a *App) handleError(c *ui.Context, err error) {
	if err == nil {
		return
	}
	var cfErr *host.CloudflareChallengeError
	if errors.As(err, &cfErr) {
		c.Post(func() {
			a.ErrorMsg.Set("Cloudflare verification required. Complete it in the WebView window, then close it to sync cookies.")
			a.WebView.OpenChallenge(cfErr.Challenge, func(count int, syncErr error) {
				c.Post(func() {
					if syncErr != nil {
						a.ErrorMsg.Set("Cookie sync failed: " + syncErr.Error())
						return
					}
					a.ErrorMsg.Set("")
					c.Toast(fmt.Sprintf("Synced %d cookies to extension host. Please retry.", count))
				})
			})
		})
		return
	}
	c.Post(func() {
		a.ErrorMsg.Set(err.Error())
	})
}

func (a *App) loadBitmapFromFile(path string) (*ui.Bitmap, error) {
	a.bmMu.Lock()
	if bm, ok := a.bitmaps[path]; ok {
		a.touchBitmapLocked(path)
		a.bmMu.Unlock()
		return bm, nil
	}
	a.bmMu.Unlock()

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	bm, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil, err
	}

	a.bmMu.Lock()
	if existing, ok := a.bitmaps[path]; ok {
		// Another goroutine decoded it while we were reading from disk; keep the cached instance.
		bm = existing
	} else {
		a.bitmaps[path] = bm
	}
	a.touchBitmapLocked(path)
	a.evictBitmapsLocked()
	a.bmMu.Unlock()
	return bm, nil
}

func (a *App) touchBitmapLocked(path string) {
	for i, p := range a.bmLRU {
		if p == path {
			copy(a.bmLRU[i:], a.bmLRU[i+1:])
			a.bmLRU[len(a.bmLRU)-1] = path
			return
		}
	}
	a.bmLRU = append(a.bmLRU, path)
}

func (a *App) evictBitmapsLocked() {
	for len(a.bitmaps) > maxCachedBitmaps && len(a.bmLRU) > 0 {
		victim := a.bmLRU[0]
		a.bmLRU = a.bmLRU[1:]
		delete(a.bitmaps, victim)
		// Keep pageFiles (tiny string paths to already-downloaded files) so cache hits
		// reload from local disk instead of re-fetching from the host.
	}
}
