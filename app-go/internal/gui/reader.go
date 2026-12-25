package gui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/downloads"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func (a *App) cancelReaderLoads() {
	a.readerMu.Lock()
	defer a.readerMu.Unlock()
	if a.readerCancel != nil {
		a.readerCancel()
		a.readerCancel = nil
	}
}

func (a *App) newReaderLoadContext() context.Context {
	a.readerMu.Lock()
	defer a.readerMu.Unlock()
	if a.readerCancel != nil {
		a.readerCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.readerCancel = cancel
	return ctx
}

func (a *App) openChapter(c *ui.Context, rec store.SeriesRecord, ch host.Chapter) {
	a.cancelReaderLoads()
	gen := a.readerGen.Add(1)
	a.ReaderChapter.Set(ch)
	a.ReaderPages.Set(nil)
	a.ReaderBitmap.Set(nil)
	a.ReaderBitmap2.Set(nil)
	a.ReaderBitmaps.Set(nil)
	a.ReaderDrawer.Set(DrawerNone)
	a.ReaderHUDVisible.Set(true)
	a.ReaderLoading.Set(true)
	a.ErrorMsg.Set("")
	a.Route.Set(RouteReader)
	if a.ReaderFullscreen.Peek() {
		if w := mygo.CurrentWindow(); w != nil {
			w.SetFullScreen(true)
		}
	}
	a.webtoonScrollOffset = 0
	a.webtoonLastSavedIdx = -1

	startIdx := 0
	if prog, ok := a.ActiveProgress.Peek()[ch.URL]; ok && !prog.Completed && prog.PageIndex >= 0 {
		startIdx = prog.PageIndex
	}
	a.ReaderPageIdx.Set(startIdx)
	a.ReaderSlider.Set(float64(startIdx + 1))

	presentPages := func(pages []host.Page) {
		c.Post(func() {
			if a.readerGen.Load() != gen {
				return
			}
			a.ReaderPages.Set(pages)
			if len(pages) == 0 {
				a.ReaderLoading.Set(false)
				a.ErrorMsg.Set("This chapter returned no pages.")
				return
			}
			idx := startIdx
			if idx >= len(pages) {
				idx = 0
			}
			a.ReaderPageIdx.Set(idx)
			a.ReaderSlider.Set(float64(idx + 1))
			if a.ReaderMode.Peek() == ReadModeVertical {
				a.loadVerticalPagesAsync(c, rec.SourceID, pages)
			} else {
				a.loadPagedAsync(c, rec.SourceID, pages, idx)
			}
		})
	}

	// Prefer an already downloaded offline CBZ when present so reading works without the host or network.
	cbzFile := downloads.CBZPath(a.Paths.DownloadsDir, rec.Title, ch)
	if st, err := os.Stat(cbzFile); err == nil && !st.IsDir() {
		go func() {
			sum := sha256.Sum256([]byte(ch.URL))
			destDir := filepath.Join(a.Paths.CacheDir, "cbz", fmt.Sprintf("%d-%s", rec.ID, hex.EncodeToString(sum[:6])))
			files, err := downloads.ExtractCBZ(cbzFile, destDir)
			if err != nil {
				c.Post(func() { a.ReaderLoading.Set(false) })
				a.handleError(c, err)
				return
			}
			pages := make([]host.Page, 0, len(files))
			for i, f := range files {
				pages = append(pages, host.Page{Index: i, URL: "file://" + f, ImageURL: f})
			}
			presentPages(pages)
		}()
		return
	}

	if a.Host == nil {
		a.ReaderLoading.Set(false)
		a.ErrorMsg.Set("No offline CBZ found and the extension host is not running.")
		return
	}

	go func() {
		pages, err := a.Host.Pages(context.Background(), rec.SourceID, ch)
		if err != nil {
			c.Post(func() {
				if a.readerGen.Load() == gen {
					a.ReaderLoading.Set(false)
				}
			})
			a.handleError(c, err)
			return
		}
		presentPages(pages)
	}()
}

// isSpreadAt returns whether page idx should pair with idx+1 under current double-page & cover-offset settings.
func (a *App) isSpreadAt(idx, total int) bool {
	if !a.ReaderDoublePage.Peek() || idx+1 >= total {
		return false
	}
	if a.ReaderCoverOffset.Peek() && idx == 0 {
		return false
	}
	return true
}

func (a *App) toggleReaderHUD() {
	if a.ReaderDrawer.Peek() != DrawerNone {
		a.ReaderDrawer.Set(DrawerNone)
		return
	}
	a.ReaderHUDVisible.Set(!a.ReaderHUDVisible.Peek())
}

func (a *App) toggleReaderDrawer(target string) {
	if a.ReaderDrawer.Peek() == target {
		a.ReaderDrawer.Set(DrawerNone)
		return
	}
	a.ReaderHUDVisible.Set(true)
	a.ReaderDrawer.Set(target)
}

func (a *App) setZoom(v float64) {
	clamped := math.Round(math.Max(0.5, math.Min(2.0, v))*100) / 100
	a.ReaderZoom.Set(clamped)
	_ = a.DB.SetSetting("reader_zoom", fmt.Sprintf("%.2f", clamped))
}

func (a *App) adjustZoom(delta float64) {
	a.setZoom(a.ReaderZoom.Peek() + delta)
}

func (a *App) fetchPageBitmap(ctx context.Context, sourceID int64, page host.Page, onProgress func(pct int)) (*ui.Bitmap, error) {
	cacheKey := fmt.Sprintf("%d:%d:%s:%s", sourceID, page.Index, page.URL, page.ImageURL)

	a.bmMu.Lock()
	cachedPath, ok := a.pageFiles[cacheKey]
	a.bmMu.Unlock()

	if ok && cachedPath != "" {
		if bm, err := a.loadBitmapFromFile(cachedPath); err == nil {
			return bm, nil
		}
	}

	// Local offline CBZ pages carry a file:// URL in page.URL and bypass the host downloader.
	if strings.HasPrefix(page.URL, "file://") {
		localPath := strings.TrimPrefix(page.URL, "file://")
		bm, err := a.loadBitmapFromFile(localPath)
		if err != nil {
			return nil, err
		}
		a.bmMu.Lock()
		a.pageFiles[cacheKey] = localPath
		a.bmMu.Unlock()
		return bm, nil
	}
	if a.Host == nil {
		return nil, errors.New("extension host is not running; cannot download page images")
	}

	filePath, err := a.Host.Download(ctx, sourceID, &page, "", onProgress)
	if err != nil {
		return nil, err
	}

	a.bmMu.Lock()
	a.pageFiles[cacheKey] = filePath
	a.bmMu.Unlock()

	return a.loadBitmapFromFile(filePath)
}

func (a *App) loadPagedAsync(c *ui.Context, sourceID int64, pages []host.Page, idx int) {
	if idx < 0 || idx >= len(pages) {
		return
	}
	gen := a.readerGen.Add(1)
	spread := a.isSpreadAt(idx, len(pages))
	a.ReaderLoading.Set(true)
	a.ReaderDownloadP.Set(0)

	ctx := a.newReaderLoadContext()
	rec := a.ActiveSeries.Peek()
	ch := a.ReaderChapter.Peek()

	go func() {
		bm1, err := a.fetchPageBitmap(ctx, sourceID, pages[idx], func(pct int) {
			c.Post(func() {
				if a.readerGen.Load() == gen && ctx.Err() == nil {
					a.ReaderDownloadP.Set(pct)
				}
			})
		})
		if err != nil {
			c.Post(func() {
				if a.readerGen.Load() == gen && ctx.Err() == nil {
					a.ReaderLoading.Set(false)
					a.handleError(c, err)
				}
			})
			return
		}

		var bm2 *ui.Bitmap
		if spread && idx+1 < len(pages) {
			bm2, _ = a.fetchPageBitmap(ctx, sourceID, pages[idx+1], nil)
		}
		if ctx.Err() != nil || a.readerGen.Load() != gen {
			return
		}

		go func() {
			base := idx
			if spread {
				base = idx + 1
			}
			for _, off := range []int{1, 2, 3} {
				if ctx.Err() != nil {
					return
				}
				target := base + off
				if target >= 0 && target < len(pages) {
					_, _ = a.fetchPageBitmap(ctx, sourceID, pages[target], nil)
				}
			}
		}()

		endIdx := idx
		if spread && idx+1 < len(pages) {
			endIdx = idx + 1
		}
		completed := endIdx >= len(pages)-1
		var progMap map[string]store.ProgressRecord
		if rec.ID > 0 {
			_ = a.DB.SaveProgress(rec.ID, ch.URL, idx, completed)
			progMap, _ = a.DB.GetProgress(rec.ID)
		}
		if ctx.Err() != nil || a.readerGen.Load() != gen {
			return
		}

		c.Post(func() {
			if a.readerGen.Load() != gen || ctx.Err() != nil {
				return
			}
			a.ReaderLoading.Set(false)
			a.ReaderBitmap.Set(bm1)
			a.ReaderBitmap2.Set(bm2)
			if rec.ID > 0 {
				if progMap != nil {
					a.ActiveProgress.Set(progMap)
				}
				a.refreshLibraryAsync(c)
			}
		})

		if completed && rec.ID > 0 {
			a.maybeAutoTrackAniList(rec)
		}
	}()
}

func (a *App) loadVerticalPagesAsync(c *ui.Context, sourceID int64, pages []host.Page) {
	if len(pages) == 0 {
		a.ReaderLoading.Set(false)
		return
	}
	gen := a.readerGen.Add(1)
	ctx := a.newReaderLoadContext()
	a.ReaderLoading.Set(true)
	a.ReaderDownloadP.Set(0)
	a.ReaderBitmaps.Set(make([]*ui.Bitmap, len(pages)))
	a.webtoonScrollOffset = 0
	a.webtoonLastSavedIdx = -1

	go func() {
		jobs := make(chan int, len(pages))
		for i := range pages {
			jobs <- i
		}
		close(jobs)

		var mu sync.Mutex
		var wg sync.WaitGroup
		bitmaps := make([]*ui.Bitmap, len(pages))
		done := 0
		var firstErr error

		workers := 6
		if len(pages) < workers {
			workers = len(pages)
		}
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					if ctx.Err() != nil {
						return
					}
					bm, err := a.fetchPageBitmap(ctx, sourceID, pages[i], nil)
					mu.Lock()
					if err != nil {
						if firstErr == nil {
							firstErr = err
						}
					} else {
						bitmaps[i] = bm
					}
					done++
					doneSnap := done
					snapshot := append([]*ui.Bitmap(nil), bitmaps...)
					mu.Unlock()

					c.Post(func() {
						if a.readerGen.Load() == gen && ctx.Err() == nil {
							a.ReaderBitmaps.Set(snapshot)
							a.ReaderDownloadP.Set(doneSnap)
						}
					})
				}
			}()
		}
		wg.Wait()

		mu.Lock()
		err := firstErr
		mu.Unlock()
		c.Post(func() {
			if a.readerGen.Load() != gen || ctx.Err() != nil {
				return
			}
			a.ReaderLoading.Set(false)
			if err != nil {
				a.ErrorMsg.Set(err.Error())
			}
		})
	}()
}

// trackVerticalScroll updates estimated page index as the user scrolls in vertical mode
// and saves progress only when the estimated page changes (never auto-completing on open).
func (a *App) trackVerticalScroll(c *ui.Context, deltaY float64) {
	pages := a.ReaderPages.Peek()
	if len(pages) == 0 {
		return
	}
	a.webtoonScrollOffset += deltaY
	if a.webtoonScrollOffset < 0 {
		a.webtoonScrollOffset = 0
	}
	estPageHeight := a.webtoonEstPageHeight() + float64(a.pageGapFloat())
	idx := int(a.webtoonScrollOffset / estPageHeight)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(pages) {
		idx = len(pages) - 1
	}
	if idx == a.ReaderPageIdx.Peek() && idx == a.webtoonLastSavedIdx {
		return
	}
	a.ReaderPageIdx.Set(idx)
	a.ReaderSlider.Set(float64(idx + 1))
	if idx != a.webtoonLastSavedIdx {
		a.webtoonLastSavedIdx = idx
		rec := a.ActiveSeries.Peek()
		ch := a.ReaderChapter.Peek()
		if rec.ID > 0 {
			completed := idx >= len(pages)-1
			progMap := make(map[string]store.ProgressRecord, len(a.ActiveProgress.Peek())+1)
			for k, v := range a.ActiveProgress.Peek() {
				progMap[k] = v
			}
			progMap[ch.URL] = store.ProgressRecord{PageIndex: idx, Completed: completed}
			a.ActiveProgress.Set(progMap)
			go func() {
				_ = a.DB.SaveProgress(rec.ID, ch.URL, idx, completed)
				if completed {
					a.maybeAutoTrackAniList(rec)
				}
			}()
		}
	}
}

func (a *App) webtoonTargetWidth() float32 {
	switch a.ReaderWebtoonW.Peek() {
	case "1080":
		return 1080
	case "full":
		return 0
	default:
		return 860
	}
}

func (a *App) webtoonEstPageHeight() float64 {
	tw := float64(a.webtoonTargetWidth())
	if tw <= 0 {
		tw = 1000
	}
	bms := a.ReaderBitmaps.Peek()
	var sumRatio float64
	n := 0
	for _, bm := range bms {
		if bm == nil {
			continue
		}
		bw, bh := bm.Size()
		if bw > 0 && bh > 0 {
			sumRatio += float64(bh) / float64(bw)
			n++
		}
	}
	if n == 0 {
		sumRatio = 1.45
		n = 1
	}
	return sumRatio / float64(n) * tw * a.ReaderZoom.Peek()
}

func (a *App) scrollVerticalPages(c *ui.Context, deltaPages int) {
	pages := a.ReaderPages.Peek()
	if len(pages) == 0 {
		return
	}
	nextIdx := a.ReaderPageIdx.Peek() + deltaPages
	if nextIdx < 0 {
		nextIdx = 0
	}
	if nextIdx >= len(pages) {
		nextIdx = len(pages) - 1
	}
	stepH := a.webtoonEstPageHeight() + float64(a.pageGapFloat())
	targetY := float32(float64(nextIdx) * stepH)
	a.webtoonScrollOffset = float64(targetY)
	if a.webtoonScrollEl != nil {
		a.webtoonScrollEl.ScrollTo(0, targetY, ui.Smooth)
	}
	a.ReaderPageIdx.Set(nextIdx)
	a.ReaderSlider.Set(float64(nextIdx + 1))
}

func (a *App) saveCurrentVerticalPage(c *ui.Context) {
	pages := a.ReaderPages.Peek()
	if len(pages) == 0 {
		return
	}
	rec := a.ActiveSeries.Peek()
	ch := a.ReaderChapter.Peek()
	if rec.ID > 0 {
		idx := a.ReaderPageIdx.Peek()
		completed := idx >= len(pages)-1
		go func() { _ = a.DB.SaveProgress(rec.ID, ch.URL, idx, completed) }()
	}
}

func (a *App) prevPage(c *ui.Context) {
	pages := a.ReaderPages.Peek()
	idx := a.ReaderPageIdx.Peek()
	if len(pages) == 0 {
		return
	}
	if a.ReaderMode.Peek() == ReadModeVertical {
		a.scrollVerticalPages(c, -1)
		return
	}
	if idx <= 0 {
		a.switchAdjacentChapter(c, 1)
		return
	}
	step := 1
	if a.ReaderDoublePage.Peek() {
		if a.ReaderCoverOffset.Peek() && idx == 1 {
			step = 1
		} else {
			step = 2
		}
	}
	next := idx - step
	if next < 0 {
		next = 0
	}
	a.ReaderPageIdx.Set(next)
	a.ReaderSlider.Set(float64(next + 1))
	a.loadPagedAsync(c, a.ActiveSeries.Peek().SourceID, pages, next)
}

func (a *App) nextPage(c *ui.Context) {
	pages := a.ReaderPages.Peek()
	idx := a.ReaderPageIdx.Peek()
	if len(pages) == 0 {
		return
	}
	if a.ReaderMode.Peek() == ReadModeVertical {
		a.scrollVerticalPages(c, 1)
		return
	}
	step := 1
	if a.isSpreadAt(idx, len(pages)) {
		step = 2
	}
	next := idx + step
	if next >= len(pages) {
		a.switchAdjacentChapter(c, -1)
		return
	}
	a.ReaderPageIdx.Set(next)
	a.ReaderSlider.Set(float64(next + 1))
	a.loadPagedAsync(c, a.ActiveSeries.Peek().SourceID, pages, next)
}

func filterVisibleChapters(chapters []host.Chapter, hidden map[string]bool) []host.Chapter {
	if len(hidden) == 0 {
		return chapters
	}
	out := make([]host.Chapter, 0, len(chapters))
	for _, ch := range chapters {
		if ch.Scanlator != "" && hidden[ch.Scanlator] {
			continue
		}
		out = append(out, ch)
	}
	return out
}

// adjacentChapter finds the next (delta<0, newer-first list) or previous (delta>0, older) readable chapter,
// skipping chapters from scanlators hidden by the user.
func adjacentChapter(chapters []host.Chapter, curURL string, delta int, hidden map[string]bool) (host.Chapter, bool) {
	visible := filterVisibleChapters(chapters, hidden)
	for i, ch := range visible {
		if ch.URL == curURL {
			target := i + delta
			if target >= 0 && target < len(visible) {
				return visible[target], true
			}
			return host.Chapter{}, false
		}
	}
	return host.Chapter{}, false
}

func (a *App) switchAdjacentChapter(c *ui.Context, delta int) {
	rec := a.ActiveSeries.Peek()
	cur := a.ReaderChapter.Peek()
	nextCh, ok := adjacentChapter(rec.Chapters, cur.URL, delta, a.HiddenScanlators.Peek())
	if !ok {
		c.Toast("No more chapters in this direction")
		return
	}
	c.Toast("Switched to " + nextCh.Name)
	a.openChapter(c, rec, nextCh)
}

func (a *App) pageLabel() string {
	total := len(a.ReaderPages.Get())
	if total == 0 {
		return "0 / 0"
	}
	idx := a.ReaderPageIdx.Get()
	pct := int(math.Round(float64(idx+1) / float64(total) * 100))
	if a.ReaderMode.Get() != ReadModeVertical && a.ReaderDoublePage.Get() && idx+1 < total && !(a.ReaderCoverOffset.Get() && idx == 0) {
		return fmt.Sprintf("%d-%d / %d · %d%%", idx+1, idx+2, total, pct)
	}
	return fmt.Sprintf("%d / %d · %d%%", idx+1, total, pct)
}

func (a *App) pageGapFloat() float32 {
	if v, err := strconv.ParseFloat(a.ReaderPageGap.Peek(), 32); err == nil && v >= 0 {
		return float32(v)
	}
	return 6
}

func (a *App) closeReader() {
	if a.ReaderMode.Peek() == ReadModeVertical {
		a.saveCurrentVerticalPage(nil)
	}
	a.cancelReaderLoads()
	a.ReaderDrawer.Set(DrawerNone)
	if w := mygo.CurrentWindow(); w != nil {
		w.SetFullScreen(false)
	}
	a.Route.Set(RouteManga)
}

func (a *App) renderMangaImage(bm *ui.Bitmap, isSpread bool) {
	if bm == nil {
		return
	}
	fitMode := a.ReaderFitMode.Get()
	zoom := float32(a.ReaderZoom.Get())

	img := ui.Image(bm)
	switch fitMode {
	case FitOriginal:
		img.Fit(ui.NaturalSize)
	default:
		img.Fit(ui.Contain)
	}

	var attrs []s.Attr
	switch fitMode {
	case FitScreen:
		if isSpread {
			attrs = append(attrs, s.Height(s.Fill), s.MaxWidth(s.Percent(50)))
		} else {
			attrs = append(attrs, s.Width(s.Fill), s.Height(s.Fill))
		}
	case FitWidth:
		if isSpread {
			attrs = append(attrs, s.Width(s.Percent(50)))
		} else {
			attrs = append(attrs, s.Width(s.Fill))
		}
	case FitHeight:
		attrs = append(attrs, s.Height(s.Fill))
	}
	if zoom != 1.0 {
		attrs = append(attrs, s.Scale(zoom))
	}
	if len(attrs) > 0 {
		img.Style(attrs...)
	}
}

type webtoonSlotKey struct {
	bm   *ui.Bitmap
	w    float32
	zoom float32
}

func (a *App) readerView() {
	c := ui.Current()

	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Background(func() s.Color { return readerCanvasColor(a.ReaderBgTheme.Get()) }),
	).Children(func() {
		// Full-bleed canvas in normal document flow (no ZStack/ZIndex compositing).
		ui.Dynamic(func() {
			mode := a.ReaderMode.Get()
			if mode == ReadModeVertical {
				sv := ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).OnClick(func() {
					a.toggleReaderHUD()
				}).OnScroll(func(ev ui.ScrollEvent) bool {
					a.trackVerticalScroll(c, float64(ev.DY))
					return false
				})
				svEl := sv
				a.webtoonScrollEl = &svEl
				sv.Children(func() {
					ui.Column().Style(
						s.Width(s.Fill), s.Align(s.Center), s.Padding(12, 0, 96, 0),
						s.Gap(func() float32 {
							v, err := strconv.ParseFloat(a.ReaderPageGap.Get(), 32)
							if err == nil && v >= 0 {
								return float32(v)
							}
							return 6
						}),
					).Children(func() {
						ui.Dynamic(func() {
							pages := a.ReaderPages.Get()
							for i := range pages {
								idx := i
								ui.DynamicOn(func() webtoonSlotKey {
									bms := a.ReaderBitmaps.Get()
									var bm *ui.Bitmap
									if idx < len(bms) {
										bm = bms[idx]
									}
									w, _ := strconv.ParseFloat(a.ReaderWebtoonW.Get(), 32)
									return webtoonSlotKey{bm: bm, w: float32(w), zoom: float32(a.ReaderZoom.Get())}
								}, func(key webtoonSlotKey) {
									zoom := key.zoom
									if zoom <= 0 {
										zoom = 1
									}
									tw := key.w
									drawW := tw * zoom
									if tw <= 0 {
										drawW = 0 // full width
									}

									ratio := float32(1.45)
									if key.bm != nil {
										if bw, bh := key.bm.Size(); bw > 0 && bh > 0 {
											ratio = float32(bh) / float32(bw)
										}
									}
									h := float32(1200) * zoom * ratio / 1.45
									if drawW > 0 {
										h = drawW * ratio
									}
									widthAttr := s.Width(s.Fill)
									if drawW > 0 {
										widthAttr = s.Width(drawW)
									}

									if key.bm == nil {
										ui.Box().Style(widthAttr, s.Height(h), s.Radius(4), s.Background(cSurface), s.NoShrink(true))
										return
									}
									img := ui.Image(key.bm).Fit(ui.Contain)
									if drawW > 0 {
										img.Style(widthAttr, s.Height(h), s.NoShrink(true))
									} else {
										img.Style(widthAttr, s.AspectRatio(1.0/ratio), s.NoShrink(true))
									}
								})
							}
						})
					})
				})
				return
			}

			// Paged mode: 3-zone row (left turn, center canvas, right turn).
			ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				ui.Box().Style(s.Width(s.Percent(28)), s.Height(s.Fill), s.Cursor(s.CursorPointer)).OnClick(func() {
					if a.ReaderMode.Peek() == ReadModeRTL {
						a.nextPage(c)
					} else {
						a.prevPage(c)
					}
				})
				ui.Box().Style(
					s.Grow(1), s.Height(s.Fill), s.Padding(24, 12, 96, 12),
					s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				).OnClick(func() {
					a.toggleReaderHUD()
				}).Children(func() {
					bm1 := a.ReaderBitmap.Get()
					bm2 := a.ReaderBitmap2.Get()
					isSpread := bm1 != nil && bm2 != nil
					ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(a.pageGapFloat())).Children(func() {
						if mode == ReadModeRTL && bm2 != nil {
							a.renderMangaImage(bm2, isSpread)
							a.renderMangaImage(bm1, isSpread)
							return
						}
						a.renderMangaImage(bm1, isSpread)
						a.renderMangaImage(bm2, isSpread)
					})
				})
				ui.Box().Style(s.Width(s.Percent(28)), s.Height(s.Fill), s.Cursor(s.CursorPointer)).OnClick(func() {
					if a.ReaderMode.Peek() == ReadModeRTL {
						a.prevPage(c)
					} else {
						a.nextPage(c)
					}
				})
			})
		})

		// Floating layers via MyGo's window Overlay system.
		ui.Show(func() bool { return a.ReaderLoading.Get() || a.ErrorMsg.Get() != "" }, func() {
			ui.Overlay(func() {
				ui.Row().Style(readerLoadingToastStyle).Children(func() {
					ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
						ui.Text(a.ErrorMsg).Style(errorTextStyle)
					}, func() {
						ui.Show(func() bool { return a.ReaderMode.Get() == ReadModeVertical }, func() {
							ui.Text(func() string {
								return fmt.Sprintf("Loading pages... %d / %d", a.ReaderDownloadP.Get(), len(a.ReaderPages.Get()))
							}).Style(readerHUDMutedStyle)
						}, func() {
							ui.Textf("Loading page... %d%%", a.ReaderDownloadP).Style(readerHUDMutedStyle)
						})
					})
				})
			})
		}, nil)

		ui.Show(func() bool { return !a.ReaderHUDVisible.Get() && a.ReaderShowBadge.Get() }, func() {
			ui.Overlay(func() {
				ui.Row().Style(readerPillStyle).Style(s.Position(s.Absolute), s.Right(24), s.Bottom(24)).OnClick(func() {
					a.ReaderHUDVisible.Set(true)
				}).Children(func() {
					ui.Text(func() string {
						return fmt.Sprintf("%s · %s", a.ReaderChapter.Get().Name, a.pageLabel())
					}).Style(readerHUDMutedStyle)
				})
			})
		}, nil)

		ui.Show(a.ReaderHUDVisible, func() {
			// Centered bottom floating bar
			ui.Overlay(func() {
				ui.Row().Style(
					s.Position(s.Absolute), s.Bottom(20), s.Left(0), s.Right(0), s.Justify(s.Center),
				).Children(func() {
					ui.Row().Style(readerBottomBarStyle).Children(func() {
						barText := func(label string, onClick func()) {
							ui.Box().Style(
								s.Height(34), s.Padding(0, 11), s.Radius(8),
								s.Align(s.Center), s.Justify(s.Center),
								s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
							).OnClick(onClick).Children(func() {
								ui.Text(label).Style(s.Font(fontSans), s.FontSize(12), s.TextColor(cBody), s.SingleLine(true))
							})
						}
						barSep := func() {
							ui.Box().Style(s.Width(1), s.Height(18), s.Background(cBorder), s.NoShrink(true))
						}
						modePill := func(label, modeID string) {
							ui.Row().Style(
								s.Height(32), s.Padding(0, 11), s.Radius(7),
								s.Align(s.Center), s.Justify(s.Center),
								s.Background(func() s.Color {
									if a.ReaderMode.Get() == modeID {
										return cSel
									}
									return s.RGBA(0, 0, 0, 0)
								}),
								s.Cursor(s.CursorPointer), s.NoShrink(true),
							).OnClick(func() {
								if a.ReaderMode.Peek() == modeID {
									return
								}
								a.ReaderMode.Set(modeID)
								_ = a.DB.SetSetting("reader_mode", modeID)
								pages := a.ReaderPages.Peek()
								srcID := a.ActiveSeries.Peek().SourceID
								if modeID == ReadModeVertical {
									a.loadVerticalPagesAsync(c, srcID, pages)
								} else {
									a.loadPagedAsync(c, srcID, pages, a.ReaderPageIdx.Peek())
								}
							}).Children(func() {
								ui.Text(label).Style(s.Font(fontSans), s.FontSize(12), s.TextColor(func() s.Color {
									if a.ReaderMode.Get() == modeID {
										return cOnSel
									}
									return cBody
								}), s.FontWeight(s.Medium), s.SingleLine(true))
							})
						}

						barIcon := func(iconName string, onClick func()) {
							ui.Box().Style(
								s.Width(34), s.Height(34), s.Radius(8),
								s.Align(s.Center), s.Justify(s.Center),
								s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
							).OnClick(onClick).Children(func() {
								iconEl(iconName, 15, cBody)
							})
						}
						barIcon("chevron-left", func() { a.switchAdjacentChapter(c, 1) })
						barText("Chapters", func() { a.toggleReaderDrawer(DrawerChapters) })
						barIcon("chevron-right", func() { a.switchAdjacentChapter(c, -1) })
						barSep()

						modePill("LTR", ReadModeLTR)
						modePill("RTL", ReadModeRTL)
						modePill("Webtoon", ReadModeVertical)
						barSep()

						barIcon("sliders", func() { a.toggleReaderDrawer(DrawerSettings) })
						barText("Gap", func() { a.cyclePageGap() })
						barText("−", func() { a.adjustZoom(-0.1) })
						ui.Box().Style(
							s.Height(32), s.Padding(0, 9), s.Align(s.Center), s.Justify(s.Center),
							s.Cursor(s.CursorPointer), s.NoShrink(true),
						).OnClick(func() { a.setZoom(1.0) }).Children(func() {
							ui.Text(func() string {
								return fmt.Sprintf("%d%%", int(math.Round(a.ReaderZoom.Get()*100)))
							}).Style(s.Font(fontMono), s.FontSize(11.5), s.TextColor(cBody))
						})
						barText("+", func() { a.adjustZoom(0.1) })
						barSep()
						barIcon("x", a.closeReader)
					})
				})
			})

			// Bottom-left page indicator & chapter title
			ui.Overlay(func() {
				ui.Column().Style(readerCornerLeftStyle).Children(func() {
					ui.Row().Style(s.Padding(5, 10), s.Radius(7), s.Background(s.RGBA(13, 12, 11, 0.78))).Children(func() {
						ui.Text(func() string {
							total := len(a.ReaderPages.Get())
							return fmt.Sprintf("p.%d / %d", a.ReaderPageIdx.Get()+1, total)
						}).Style(s.Font(fontMono), s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(cText))
					})
					ui.Text(func() string { return a.ReaderChapter.Get().Name }).Style(s.Font(fontSans), s.FontSize(11.5), s.TextColor(cMuted), s.SingleLine(true))
				})
			})

			// Bottom-right shortcut legend
			ui.Overlay(func() {
				ui.Column().Style(readerCornerRightStyle).Children(func() {
					ui.Column().Style(s.Padding(7, 11), s.Radius(8), s.Gap(3), s.Background(s.RGBA(13, 12, 11, 0.78))).Children(func() {
						monoLabel("← → / Space pages · C chapters · S settings", 10, cMuted)
						monoLabel("H hide HUD · V mode · F fullscreen", 10, cMuted)
						monoLabel("[ ] chapter · +/- zoom · Esc back", 10, cMuted)
					})
				})
			})
		}, nil)

		ui.Show(func() bool { return a.ReaderDrawer.Get() == DrawerChapters }, func() {
			ui.Overlay(func() { a.readerChapterDrawer(c) })
		}, nil)

		ui.Show(func() bool { return a.ReaderDrawer.Get() == DrawerSettings }, func() {
			ui.Overlay(func() { a.readerSettingsDrawer(c) })
		}, nil)
	})
}

func (a *App) readerChapterDrawer(c *ui.Context) {
	ui.Column().Style(readerDrawerStyle).Children(func() {
		ui.Row().Style(headerRowStyle).Children(func() {
			ui.Text("Chapters").Style(readerHUDTitleStyle)
			ui.Spacer()
			pillButton(func() { a.ReaderDrawer.Set(DrawerNone) }, func() { pillLabel("Close", cBody) })
		})
		ui.Divider()
		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
				chaptersMemo := ui.NewMemoFunc(func() []host.Chapter {
					return filterVisibleChapters(a.ActiveSeries.Get().Chapters, a.HiddenScanlators.Get())
				}, nil)
				ui.For(chaptersMemo, func(ch host.Chapter) string { return ch.URL }, func(ch host.Chapter) {
					ui.DynamicOn(func() string { return a.ReaderChapter.Get().URL }, func(curURL string) {
						isCurrent := curURL == ch.URL
						itemStyle := readerDrawerItemStyle
						if isCurrent {
							itemStyle = readerDrawerItemActiveStyle
						}
						ui.Column().Style(itemStyle).OnClick(func() {
							a.ReaderDrawer.Set(DrawerNone)
							a.openChapter(c, a.ActiveSeries.Peek(), ch)
						}).Children(func() {
							ui.Text(ch.Name).Style(readerHUDTitleStyle).Style(s.MaxLines(1))
							ui.Text(func() string {
								prog := a.ActiveProgress.Get()[ch.URL]
								if isCurrent {
									return "Reading now"
								}
								if prog.Completed {
									return "Read"
								}
								if prog.PageIndex > 0 {
									return fmt.Sprintf("Page %d", prog.PageIndex+1)
								}
								return "Unread"
							}).Style(readerHUDMutedStyle)
						})
					})
				})
			})
		})
	})
}

func (a *App) readerSettingsDrawer(c *ui.Context) {
	ui.Column().Style(readerDrawerStyle).Children(func() {
		ui.Row().Style(headerRowStyle).Children(func() {
			ui.Text("Reader settings").Style(readerHUDTitleStyle)
			ui.Spacer()
			pillButton(func() { a.ReaderDrawer.Set(DrawerNone) }, func() { pillLabel("Close", cBody) })
		})
		ui.Divider()
		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12))).Children(func() {
				// Section 1: Layout & Spread
				ui.Text("Layout & spreads").Style(readerDrawerHeadingStyle)
				ui.Switch(a.ReaderDoublePage, "Double-page spreads").OnChange(func() {
					v := "false"
					if a.ReaderDoublePage.Peek() {
						v = "true"
					}
					_ = a.DB.SetSetting("reader_double_page", v)
					if a.ReaderMode.Peek() != ReadModeVertical {
						a.loadPagedAsync(c, a.ActiveSeries.Peek().SourceID, a.ReaderPages.Peek(), a.ReaderPageIdx.Peek())
					}
				})
				ui.Switch(a.ReaderCoverOffset, "Treat cover as single page (offset)").OnChange(func() {
					v := "false"
					if a.ReaderCoverOffset.Peek() {
						v = "true"
					}
					_ = a.DB.SetSetting("reader_cover_offset", v)
					if a.ReaderMode.Peek() != ReadModeVertical {
						a.loadPagedAsync(c, a.ActiveSeries.Peek().SourceID, a.ReaderPages.Peek(), a.ReaderPageIdx.Peek())
					}
				})

				ui.Row().Style(headerRowStyle).Children(func() {
					ui.Text("Page spacing").Style(readerHUDMutedStyle)
					ui.Spacer()
					ui.SelectNamed(a.ReaderPageGap, []string{"0", "6", "16"}, func(v string) string {
						switch v {
						case "0":
							return "Seamless (0px)"
						case "16":
							return "Wide (16px)"
						default:
							return "Compact (6px)"
						}
					}).OnChange(func() {
						_ = a.DB.SetSetting("reader_page_gap", a.ReaderPageGap.Peek())
					})
				})

				ui.Row().Style(headerRowStyle).Children(func() {
					ui.Text("Webtoon max width").Style(readerHUDMutedStyle)
					ui.Spacer()
					ui.SelectNamed(a.ReaderWebtoonW, []string{"860", "1080", "full"}, func(v string) string {
						switch v {
						case "1080":
							return "Wide (1080px)"
						case "full":
							return "Full width"
						default:
							return "Standard (860px)"
						}
					}).OnChange(func() {
						_ = a.DB.SetSetting("reader_webtoon_width", a.ReaderWebtoonW.Peek())
					})
				})

				ui.Divider()

				// Section 2: Appearance
				ui.Text("Canvas theme").Style(readerDrawerHeadingStyle)
				ui.SelectNamed(a.ReaderBgTheme, []string{BgThemeDark, BgThemeBlack, BgThemeSepia, BgThemeLight}, func(v string) string {
					switch v {
					case BgThemeBlack:
						return "Pure black (OLED)"
					case BgThemeSepia:
						return "Warm sepia"
					case BgThemeLight:
						return "Paper white"
					default:
						return "Dark slate"
					}
				}).OnChange(func() {
					_ = a.DB.SetSetting("reader_bg_theme", a.ReaderBgTheme.Peek())
				})

				ui.Switch(a.ReaderShowBadge, "Show page badge when HUD is hidden").OnChange(func() {
					v := "false"
					if a.ReaderShowBadge.Peek() {
						v = "true"
					}
					_ = a.DB.SetSetting("reader_show_badge", v)
				})

				ui.Divider()

				// Section 3: Chapter actions
				ui.Text("Current chapter").Style(readerDrawerHeadingStyle)
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					pillButton(func() {
						if a.Host == nil {
							return
						}
						rec := a.ActiveSeries.Peek()
						ch := a.ReaderChapter.Peek()
						go func() {
							u, err := a.Host.ChapterURL(context.Background(), rec.SourceID, ch)
							if err != nil {
								a.handleError(c, err)
								return
							}
							c.Post(func() {
								if u != "" {
									c.OpenURL(u)
								}
							})
						}()
					}, func() { pillLabel("Open in browser", cBody) })
					pillButton(func() {
						a.downloadChapterAsync(c, a.ActiveSeries.Peek(), a.ReaderChapter.Peek())
					}, func() { pillLabel("Download CBZ", cBody) })
				})

				ui.Divider()

				// Section 4: Shortcuts cheat-sheet
				ui.Text("Shortcuts").Style(readerDrawerHeadingStyle)
				ui.Text("←/→ or A/D turn page · Space next page\nH toggle HUD · C chapters · S settings\nF fullscreen · +/-/0 zoom · [ / ] chapter").Style(readerHUDMutedStyle)
			})
		})
	})
}
