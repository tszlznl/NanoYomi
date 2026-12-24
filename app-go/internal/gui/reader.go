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

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/downloads"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func (a *App) openChapter(c *ui.Context, rec store.SeriesRecord, ch host.Chapter) {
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
				a.ErrorMsg.Set("该章节未返回任何图片页")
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
		a.ErrorMsg.Set("离线 CBZ 不存在且扩展宿主未连接，无法加载章节页面")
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
		return nil, errors.New("扩展宿主未连接，无法下载页面图片")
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

	go func() {
		ctx := context.Background()
		bm1, err := a.fetchPageBitmap(ctx, sourceID, pages[idx], func(pct int) {
			c.Post(func() {
				if a.readerGen.Load() == gen {
					a.ReaderDownloadP.Set(pct)
				}
			})
		})
		if err != nil {
			c.Post(func() {
				if a.readerGen.Load() == gen {
					a.ReaderLoading.Set(false)
				}
			})
			if a.readerGen.Load() == gen {
				a.handleError(c, err)
			}
			return
		}

		var bm2 *ui.Bitmap
		if spread && idx+1 < len(pages) {
			bm2, _ = a.fetchPageBitmap(ctx, sourceID, pages[idx+1], nil)
		}

		// A newer page turn superseded this load: never overwrite its bitmaps or saved progress.
		if a.readerGen.Load() != gen {
			return
		}

		// Background preload next 3 pages so consecutive page turns feel instant.
		go func() {
			base := idx
			if spread {
				base = idx + 1
			}
			for _, off := range []int{1, 2, 3} {
				target := base + off
				if target >= 0 && target < len(pages) {
					_, _ = a.fetchPageBitmap(context.Background(), sourceID, pages[target], nil)
				}
			}
		}()

		rec := a.ActiveSeries.Peek()
		ch := a.ReaderChapter.Peek()
		endIdx := idx
		if spread && idx+1 < len(pages) {
			endIdx = idx + 1
		}
		completed := endIdx >= len(pages)-1
		if rec.ID > 0 {
			_ = a.DB.SaveProgress(rec.ID, ch.URL, idx, completed)
		}

		c.Post(func() {
			if a.readerGen.Load() != gen {
				return
			}
			a.ReaderLoading.Set(false)
			a.ReaderBitmap.Set(bm1)
			a.ReaderBitmap2.Set(bm2)
			if rec.ID > 0 {
				if prog, err := a.DB.GetProgress(rec.ID); err == nil {
					a.ActiveProgress.Set(prog)
				}
			}
		})

		if completed && rec.ID > 0 {
			go a.maybeAutoTrackAniList(rec)
		}
	}()
}

func (a *App) loadVerticalPagesAsync(c *ui.Context, sourceID int64, pages []host.Page) {
	gen := a.readerGen.Add(1)
	a.ReaderLoading.Set(true)

	go func() {
		bitmaps := make([]*ui.Bitmap, 0, len(pages))
		for i := range pages {
			if a.readerGen.Load() != gen {
				return
			}
			bm, err := a.fetchPageBitmap(context.Background(), sourceID, pages[i], nil)
			if err != nil {
				if a.readerGen.Load() == gen {
					a.handleError(c, err)
				}
				break
			}
			bitmaps = append(bitmaps, bm)
			snapshot := append([]*ui.Bitmap(nil), bitmaps...)
			c.Post(func() {
				if a.readerGen.Load() == gen {
					a.ReaderBitmaps.Set(snapshot)
				}
			})
		}

		c.Post(func() {
			if a.readerGen.Load() == gen {
				a.ReaderLoading.Set(false)
			}
		})
	}()
}

// trackVerticalScroll updates estimated page index as the user scrolls in vertical mode
// and saves progress only when the estimated page changes (never auto-completing on open).
func (a *App) trackVerticalScroll(deltaY float64) {
	pages := a.ReaderPages.Peek()
	if len(pages) == 0 {
		return
	}
	a.webtoonScrollOffset += deltaY
	if a.webtoonScrollOffset < 0 {
		a.webtoonScrollOffset = 0
	}
	estPageHeight := 1100.0 * a.ReaderZoom.Peek()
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
			_ = a.DB.SaveProgress(rec.ID, ch.URL, idx, completed)
			if completed {
				go a.maybeAutoTrackAniList(rec)
			}
		}
	}
}

func (a *App) prevPage(c *ui.Context) {
	pages := a.ReaderPages.Peek()
	idx := a.ReaderPageIdx.Peek()
	if len(pages) == 0 {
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
		c.Toast("已到达章节边界")
		return
	}
	c.Toast("切换至: " + nextCh.Name)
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
	if v, err := strconv.ParseFloat(a.ReaderPageGap.Get(), 32); err == nil && v >= 0 {
		return float32(v)
	}
	return 6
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

func (a *App) readerView() {
	c := ui.Current()

	ui.ZStack().Style(
		readerZStackStyle,
		s.Background(func() s.Color { return readerCanvasColor(a.ReaderBgTheme.Get()) }),
	).Children(func() {
		// Layer 0: Full-bleed manga reading canvas
		ui.Dynamic(func() {
			mode := a.ReaderMode.Get()
			gap := a.pageGapFloat()

			if mode == ReadModeVertical {
				maxW := a.ReaderWebtoonW.Get()
				colAttrs := []s.Attr{s.Width(s.Fill), s.Align(s.Center), s.Gap(gap)}
				switch maxW {
				case "860":
					colAttrs = append(colAttrs, s.MaxWidth(860))
				case "1080":
					colAttrs = append(colAttrs, s.MaxWidth(1080))
				}

				ui.ScrollView().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).OnClick(func() {
					a.toggleReaderHUD()
				}).OnScroll(func(ev ui.ScrollEvent) bool {
					a.trackVerticalScroll(float64(ev.DY))
					// Return false so ScrollView's default scrolling still runs.
					return false
				}).Children(func() {
					ui.Column().Style(s.Of(s.Width(s.Fill), s.Align(s.Center))).Children(func() {
						ui.Column().Style(colAttrs...).Children(func() {
							for _, bm := range a.ReaderBitmaps.Get() {
								if bm != nil {
									a.renderMangaImage(bm, false)
								}
							}
						})
					})
				})
				return
			}

			bm1 := a.ReaderBitmap.Get()
			bm2 := a.ReaderBitmap2.Get()
			isSpread := bm1 != nil && bm2 != nil

			ui.Box().Style(s.Of(
				s.Width(s.Fill), s.Height(s.Fill), s.Padding(24, 16),
				s.Align(s.Center), s.Justify(s.Center),
			)).Children(func() {
				ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Height(s.Fill),
					s.Align(s.Center), s.Justify(s.Center), s.Gap(gap),
				)).Children(func() {
					if mode == ReadModeRTL && bm2 != nil {
						a.renderMangaImage(bm2, isSpread)
						a.renderMangaImage(bm1, isSpread)
						return
					}
					a.renderMangaImage(bm1, isSpread)
					a.renderMangaImage(bm2, isSpread)
				})
			})
		})

		// Layer 1: Commercial 3-zone tap/click navigation overlay (paged modes)
		ui.Show(func() bool { return a.ReaderMode.Get() != ReadModeVertical }, func() {
			ui.Row().Style(s.Of(
				s.Position(s.Absolute),
				s.Top(0), s.Bottom(0), s.Left(0), s.Right(0),
				s.ZIndex(10),
			)).Children(func() {
				// Left 30% zone
				ui.Box().Style(s.Of(s.Width(s.Percent(30)), s.Height(s.Fill), s.Cursor(s.CursorPointer))).OnClick(func() {
					if a.ReaderMode.Peek() == ReadModeRTL {
						a.nextPage(c)
					} else {
						a.prevPage(c)
					}
				})
				// Center 40% zone: toggle immersive HUD
				ui.Box().Style(s.Of(s.Width(s.Percent(40)), s.Height(s.Fill))).OnClick(func() {
					a.toggleReaderHUD()
				})
				// Right 30% zone
				ui.Box().Style(s.Of(s.Width(s.Percent(30)), s.Height(s.Fill), s.Cursor(s.CursorPointer))).OnClick(func() {
					if a.ReaderMode.Peek() == ReadModeRTL {
						a.prevPage(c)
					} else {
						a.nextPage(c)
					}
				})
			})
		}, nil)

		// Layer 2: Loading / error floating indicator
		ui.Show(func() bool { return a.ReaderLoading.Get() || a.ErrorMsg.Get() != "" }, func() {
			ui.Row().Style(readerLoadingToastStyle).Children(func() {
				ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
					ui.Text(a.ErrorMsg).Style(errorTextStyle)
				}, func() {
					ui.Textf("正在加载图片... %d%%", a.ReaderDownloadP).Style(readerHUDMutedStyle)
				})
			})
		}, nil)

		// Layer 3: Subtle floating page badge when HUD is hidden
		ui.Show(func() bool { return !a.ReaderHUDVisible.Get() && a.ReaderShowBadge.Get() }, func() {
			ui.Row().Style(readerPillStyle).OnClick(func() {
				a.ReaderHUDVisible.Set(true)
			}).Children(func() {
				ui.Text(func() string {
					return fmt.Sprintf("%s · %s", a.ReaderChapter.Get().Name, a.pageLabel())
				}).Style(readerHUDMutedStyle)
			})
		}, nil)

		// Layer 4: Original Nano bottom floating pill toolbar + left page caption + right shortcut legend
		ui.Show(a.ReaderHUDVisible, func() {
			// Centered bottom floating bar wrapper
			ui.Row().Style(s.Of(
				s.Position(s.Absolute), s.Bottom(20), s.Left(0), s.Right(0),
				s.Justify(s.Center), s.ZIndex(30),
			)).Children(func() {
				ui.Row().Style(readerBottomBarStyle).Children(func() {
					barText := func(label string, onClick func()) {
						ui.Box().Style(
							s.Height(34), s.Padding(0, 11), s.Radius(999),
							s.Align(s.Center), s.Justify(s.Center),
							s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
						).OnClick(onClick).Children(func() {
							ui.Text(label).Style(s.Font(fontSans), s.FontSize(12), s.TextColor(cBody), s.SingleLine(true))
						})
					}
					barSep := func() {
						ui.Box().Style(s.Width(1), s.Height(18), s.Background(cLine), s.NoShrink(true))
					}
					modePill := func(label, modeID string) {
						ui.Row().Style(
							s.Height(32), s.Padding(0, 12), s.Radius(999),
							s.Align(s.Center), s.Justify(s.Center),
							s.Background(func() s.Color {
								if a.ReaderMode.Get() == modeID {
									return cSel
								}
								return s.RGBA(0, 0, 0, 0)
							}),
							s.Cursor(s.CursorPointer), s.NoShrink(true),
						).OnClick(func() {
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

					barText("‹", func() { a.switchAdjacentChapter(c, 1) })
					barText("Chapters", func() { a.toggleReaderDrawer(DrawerChapters) })
					barText("›", func() { a.switchAdjacentChapter(c, -1) })
					barSep()

					modePill("Left to right", ReadModeLTR)
					modePill("Right to left", ReadModeRTL)
					modePill("Vertical", ReadModeVertical)
					barSep()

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

					barText("Close", func() {
						a.ReaderDrawer.Set(DrawerNone)
						if w := mygo.CurrentWindow(); w != nil {
							w.SetFullScreen(false)
						}
						a.Route.Set(RouteManga)
					})
				})
			})

			// Bottom-left page indicator & chapter title
			ui.Column().Style(readerCornerLeftStyle).Children(func() {
				ui.Row().Style(s.Padding(5, 10), s.Radius(7), s.Background(s.RGBA(13, 12, 11, 0.78))).Children(func() {
					ui.Text(func() string {
						total := len(a.ReaderPages.Get())
						return fmt.Sprintf("p.%d / %d", a.ReaderPageIdx.Get()+1, total)
					}).Style(s.Font(fontMono), s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(cText))
				})
				ui.Text(func() string { return a.ReaderChapter.Get().Name }).Style(s.Font(fontSans), s.FontSize(11.5), s.TextColor(cMuted), s.SingleLine(true))
			})

			// Bottom-right shortcut legend
			ui.Column().Style(readerCornerRightStyle).Children(func() {
				ui.Column().Style(s.Padding(7, 11), s.Radius(8), s.Gap(3), s.Background(s.RGBA(13, 12, 11, 0.78))).Children(func() {
					monoLabel("↑ ↓ scroll · ← → chapter · + − zoom ·", 10, cMuted)
					monoLabel("G gap · V mode · F fullscreen ·", 10, cMuted)
					monoLabel("B browser · H hide · esc close", 10, cMuted)
				})
			})
		}, nil)

		// Layer 5A: Slide-over Chapter Drawer
		ui.Show(func() bool { return a.ReaderDrawer.Get() == DrawerChapters }, func() {
			a.readerChapterDrawer(c)
		}, nil)

		// Layer 5B: Slide-over Reader Settings Drawer
		ui.Show(func() bool { return a.ReaderDrawer.Get() == DrawerSettings }, func() {
			a.readerSettingsDrawer(c)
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
					isCurrent := a.ReaderChapter.Get().URL == ch.URL
					itemStyle := readerDrawerItemStyle
					if isCurrent {
						itemStyle = readerDrawerItemActiveStyle
					}
					ui.Column().Style(itemStyle).OnClick(func() {
						a.openChapter(c, a.ActiveSeries.Peek(), ch)
					}).Children(func() {
						ui.Text(ch.Name).Style(readerHUDTitleStyle)
						ui.Text(func() string {
							prog := a.ActiveProgress.Get()[ch.URL]
							if a.ReaderChapter.Get().URL == ch.URL {
								return "正在阅读"
							}
							if prog.Completed {
								return "已读"
							}
							if prog.PageIndex > 0 {
								return fmt.Sprintf("读至第 %d 页", prog.PageIndex+1)
							}
							return "未读"
						}).Style(readerHUDMutedStyle)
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
				ui.Text("版面与双页").Style(readerDrawerHeadingStyle)
				ui.Switch(a.ReaderDoublePage, "双页跨页模式").OnChange(func() {
					v := "false"
					if a.ReaderDoublePage.Peek() {
						v = "true"
					}
					_ = a.DB.SetSetting("reader_double_page", v)
					if a.ReaderMode.Peek() != ReadModeVertical {
						a.loadPagedAsync(c, a.ActiveSeries.Peek().SourceID, a.ReaderPages.Peek(), a.ReaderPageIdx.Peek())
					}
				})
				ui.Switch(a.ReaderCoverOffset, "封面单页偏移（首张单独显示）").OnChange(func() {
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
					ui.Text("页面间距").Style(readerHUDMutedStyle)
					ui.Spacer()
					ui.SelectNamed(a.ReaderPageGap, []string{"0", "6", "16"}, func(v string) string {
						switch v {
						case "0":
							return "无缝 (0px)"
						case "16":
							return "宽松 (16px)"
						default:
							return "紧凑 (6px)"
						}
					}).OnChange(func() {
						_ = a.DB.SetSetting("reader_page_gap", a.ReaderPageGap.Peek())
					})
				})

				ui.Row().Style(headerRowStyle).Children(func() {
					ui.Text("条漫最大宽度").Style(readerHUDMutedStyle)
					ui.Spacer()
					ui.SelectNamed(a.ReaderWebtoonW, []string{"860", "1080", "full"}, func(v string) string {
						switch v {
						case "1080":
							return "宽屏 (1080px)"
						case "full":
							return "满屏"
						default:
							return "标准 (860px)"
						}
					}).OnChange(func() {
						_ = a.DB.SetSetting("reader_webtoon_width", a.ReaderWebtoonW.Peek())
					})
				})

				ui.Divider()

				// Section 2: Appearance
				ui.Text("视觉与背景主题").Style(readerDrawerHeadingStyle)
				ui.SelectNamed(a.ReaderBgTheme, []string{BgThemeDark, BgThemeBlack, BgThemeSepia, BgThemeLight}, func(v string) string {
					switch v {
					case BgThemeBlack:
						return "纯黑 OLED"
					case BgThemeSepia:
						return "护眼暖色"
					case BgThemeLight:
						return "纸白"
					default:
						return "深灰暗黑"
					}
				}).OnChange(func() {
					_ = a.DB.SetSetting("reader_bg_theme", a.ReaderBgTheme.Peek())
				})

				ui.Switch(a.ReaderShowBadge, "隐藏工具栏时显示右下角页码").OnChange(func() {
					v := "false"
					if a.ReaderShowBadge.Peek() {
						v = "true"
					}
					_ = a.DB.SetSetting("reader_show_badge", v)
				})

				ui.Divider()

				// Section 3: Chapter actions
				ui.Text("当前章节操作").Style(readerDrawerHeadingStyle)
				ui.Row().Style(headerRowStyle).Children(func() {
					ui.Button("浏览器打开").OnClick(func() {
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
					})
					ui.Button("下载本话 CBZ").OnClick(func() {
						a.downloadChapterAsync(c, a.ActiveSeries.Peek(), a.ReaderChapter.Peek())
					})
				})

				ui.Divider()

				// Section 4: Shortcuts cheat-sheet
				ui.Text("快捷键").Style(readerDrawerHeadingStyle)
				ui.Text("←/→ 或 A/D 翻页 · Space 下一页\nH 隐藏/显示界面 · C 目录 · S 设置\nF 全屏 · +/-/0 缩放 · [/] 切换章节").Style(readerHUDMutedStyle)
			})
		})
	})
}
