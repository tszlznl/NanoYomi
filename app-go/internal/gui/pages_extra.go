package gui

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/downloads"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func (a *App) historyView(c *ui.Context) {
	// Deduplicate history entries by series (first occurrence is most recently read, DB returns read_at DESC).
	cards := ui.NewMemoFunc(func() []store.HistoryEntry {
		hist := a.History.Get()
		seen := make(map[int64]bool, len(hist))
		out := make([]store.HistoryEntry, 0, len(hist))
		for _, h := range hist {
			if seen[h.SeriesID] {
				continue
			}
			seen[h.SeriesID] = true
			out = append(out, h)
		}
		return out
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 36, 12, 36), s.Gap(14), s.Background(cBG))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
			headingText("History")
			monoDynamic(func() string { return fmtInt(len(cards.Get())) + " series" }, 11.5, cFaint)
			ui.Spacer()
			pillButton(func() {
				if err := a.DB.ClearHistory(); err != nil {
					a.ErrorMsg.Set(err.Error())
					return
				}
				hist, _ := a.DB.ListHistory(300)
				a.History.Set(hist)
				c.Toast("History cleared")
			}, func() { pillLabel("Clear all", cText) })
		})

		ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
			ui.Text(a.ErrorMsg).Style(errorTextStyle)
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(16), s.Padding(0, 0, 20, 0))).Children(func() {
				ui.Show(func() bool { return len(cards.Get()) == 0 }, func() {
					ui.Column().Style(s.Padding(48, 0), s.Gap(8)).Children(func() {
						ui.Text("No reading history yet.").Style(sectionTitleStyle)
						ui.Text("Chapters you read will appear here so you can jump right back in.").Style(subtitleStyle)
					})
				}, func() {
					ui.Box().Style(
						s.Width(s.Fill), s.Columns(s.RepeatAutoFit(s.Fr(1).Min(158).Max(186))), s.GapX(16), s.GapY(24),
					).Children(func() {
						ui.For(cards, func(h store.HistoryEntry) string { return fmt.Sprintf("%d:%s", h.SeriesID, h.ChapterURL) }, func(h store.HistoryEntry) {
							meta := a.SeriesMeta.Peek()[h.SeriesID]
							title := meta.Title
							if title == "" {
								title = h.Title
							}
							sub := chapterDisplayName(meta, h.ChapterURL)
							if sub == "" {
								sub = h.ChapterURL
							}
							metaLine := "p." + fmtInt(h.PageIndex+1) + " · " + relativeAgo(h.ReadAt)
							hCopy := h
							a.coverCardCell(h.SourceID, meta.Manga.ThumbnailURL, title, sub, metaLine, 0, 0, func() {
								ui.Box().Style(
									s.Position(s.Absolute), s.Top(7), s.Right(7),
									s.Width(24), s.Height(24), s.Radius(12),
									s.Background(s.RGBA(24, 22, 20, 0.85)),
									s.Align(s.Center), s.Justify(s.Center),
									s.Cursor(s.CursorPointer),
								).OnClick(func() {
									if err := a.DB.DeleteHistoryEntry(h.SeriesID, h.ChapterURL); err != nil {
										a.ErrorMsg.Set(err.Error())
										return
									}
									// Remove from local history list immediately.
									cur := a.History.Peek()
									next := make([]store.HistoryEntry, 0, len(cur))
									for _, e := range cur {
										if !(e.SeriesID == h.SeriesID && e.ChapterURL == h.ChapterURL) {
											next = append(next, e)
										}
									}
									a.History.Set(next)
								}).Children(func() {
									ui.Text("×").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(cText))
								})
							}, func() {
								a.openHistoryEntry(c, hCopy)
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) openHistoryEntry(c *ui.Context, h store.HistoryEntry) {
	a.PrevRoute.Set(RouteHistory)
	a.ErrorMsg.Set("")
	go func() {
		rec, err := a.DB.GetSeries(h.SeriesID)
		if err != nil {
			// Fallback to SeriesMeta map if DB row not found.
			if m, ok := a.SeriesMeta.Peek()[h.SeriesID]; ok {
				rec, err = m, nil
			} else {
				a.handleError(c, fmt.Errorf("open history series %d: %w", h.SeriesID, err))
				return
			}
		}
		prog, _ := a.DB.GetProgress(rec.ID)
		hidden, _ := a.DB.ListHiddenScanlators(rec.ID)

		target := hostChapterForURL(rec.Chapters, h.ChapterURL)

		c.Post(func() {
			a.ActiveSeries.Set(rec)
			a.ActiveProgress.Set(prog)
			a.HiddenScanlators.Set(hidden)
			a.openChapter(c, rec, target)
		})
	}()
}

func hostChapterForURL(chs []host.Chapter, url string) (ch host.Chapter) {
	for _, c := range chs {
		if c.URL == url {
			return c
		}
	}
	return host.Chapter{URL: url, Name: url}
}

func (a *App) updatesView(c *ui.Context) {
	shelf := ui.NewMemoFunc(func() []store.HistoryEntry {
		hist := a.History.Get()
		seen := make(map[int64]bool)
		var out []store.HistoryEntry
		for _, h := range hist {
			if !seen[h.SeriesID] {
				seen[h.SeriesID] = true
				out = append(out, h)
				if len(out) >= 10 {
					break
				}
			}
		}
		return out
	}, nil)

	filtered := ui.NewMemoFunc(func() []store.SeriesRecord {
		q := strings.ToLower(strings.TrimSpace(a.LibraryQuery.Get()))
		f := a.LibFilter.Get()
		all := append([]store.SeriesRecord(nil), a.Library.Get()...)
		sort.SliceStable(all, func(i, j int) bool { return all[i].UpdatedAt > all[j].UpdatedAt })
		out := make([]store.SeriesRecord, 0, len(all))
		for _, rec := range all {
			if q != "" && !strings.Contains(strings.ToLower(rec.Title), q) {
				continue
			}
			switch f {
			case "new":
				if rec.UnreadCount == 0 {
					continue
				}
			case "done":
				if len(rec.Chapters) == 0 || rec.UnreadCount > 0 {
					continue
				}
			}
			out = append(out, rec)
		}
		return out
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 36, 12, 36), s.Gap(14), s.Background(cBG))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
			headingText("Updates")
			monoDynamic(func() string { return fmtInt(len(filtered.Get())) + " series" }, 11.5, cFaint)
			ui.Spacer()
			pillButton(func() { a.checkLibraryUpdatesAsync(c) }, func() {
				iconEl("refresh", 13, cText)
				pillLabel("Check for new chapters", cText)
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			smallPillLive("All", func() bool { return a.LibFilter.Get() == "all" }, func() { a.LibFilter.Set("all") })
			smallPillLive("Unread", func() bool { return a.LibFilter.Get() == "new" }, func() { a.LibFilter.Set("new") })
			smallPillLive("Completed", func() bool { return a.LibFilter.Get() == "done" }, func() { a.LibFilter.Set("done") })
			ui.Spacer()
			ui.Box().Style(s.Width(260)).Children(func() {
				nanoTextInput(a.LibraryQuery, "Filter library...", nil).Style(s.Width(s.Fill))
			})
		})

		ui.Show(func() bool { return a.SeriesLoading.Get() }, func() {
			ui.Text("Checking library sources for new chapters...").Style(subtitleStyle)
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(24), s.Padding(0, 0, 20, 0))).Children(func() {
				ui.Show(func() bool { return len(shelf.Get()) > 0 }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						ui.Text("Continue reading").Style(sectionTitleStyle)
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(16)).Children(func() {
							ui.For(shelf, func(h store.HistoryEntry) string { return fmt.Sprintf("%d:%s", h.SeriesID, h.ChapterURL) }, func(h store.HistoryEntry) {
								ui.Box().Style(s.Width(164), s.NoShrink(true)).Children(func() {
									meta := a.SeriesMeta.Get()[h.SeriesID]
									title := meta.Title
									if title == "" {
										title = h.Title
									}
									a.coverCardCell(h.SourceID, meta.Manga.ThumbnailURL, title, chapterDisplayName(meta, h.ChapterURL), "p."+fmtInt(h.PageIndex+1)+" · "+relativeAgo(h.ReadAt), 0, 0, nil, func() {
										a.openHistoryEntry(c, h)
									})
								})
							})
						})
					})
				}, nil)

				ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					ui.Text("Library series").Style(sectionTitleStyle)
					ui.Box().Style(s.Width(s.Fill), s.Columns(s.RepeatAutoFit(s.Fr(1).Min(158).Max(186))), s.GapX(16), s.GapY(24)).Children(func() {
						ui.For(filtered, func(r store.SeriesRecord) int64 { return r.ID }, func(rec store.SeriesRecord) {
							frac := 0.0
							if len(rec.Chapters) > 0 {
								frac = float64(len(rec.Chapters)-rec.UnreadCount) / float64(len(rec.Chapters))
							}
							recCopy := rec
							a.coverCardCell(rec.SourceID, rec.Manga.ThumbnailURL, rec.Title, chapterProgressLabel(rec), "Updated "+relativeAgo(rec.UpdatedAt), rec.UnreadCount, frac, nil, func() {
								a.openSeries(c, recCopy, RouteUpdates)
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) checkLibraryUpdatesAsync(c *ui.Context) {
	if a.Host == nil {
		a.ErrorMsg.Set("Extension host is not connected.")
		return
	}
	if a.SeriesLoading.Peek() {
		return
	}
	a.SeriesLoading.Set(true)
	go func() {
		lib := a.Library.Peek()
		changed := 0
		for _, rec := range lib {
			if len(rec.Chapters) == 0 {
				continue
			}
			upd, err := a.Host.Update(context.Background(), rec.SourceID, rec.Manga, rec.Chapters, true, true)
			if err != nil || upd.Chapters == nil {
				continue
			}
			inLib := rec.InLibrary
			_, dbErr := a.DB.UpsertSeries(rec.SourceID, rec.Manga, upd.Chapters, &inLib)
			if dbErr == nil {
				changed++
			}
		}
		lib2, _ := a.DB.ListLibrary()
		c.Post(func() {
			a.SeriesLoading.Set(false)
			a.Library.Set(lib2)
			a.refreshSeriesMetaAsync(c)
			c.Toast(fmt.Sprintf("Checked %d series", len(lib)))
		})
		_ = changed
	}()
}

func (a *App) savedView(c *ui.Context) {
	downloadedRecs := ui.NewMemoFunc(func() []store.SeriesRecord {
		cbzs := a.DownloadedCBZs.Get()
		seen := make(map[int64]bool)
		var out []store.SeriesRecord
		// Prefer library order, then metadata.
		for _, rec := range a.Library.Get() {
			for _, ch := range rec.Chapters {
				if cbzs[cbzKey(rec.ID, ch.URL)] > 0 {
					out = append(out, rec)
					seen[rec.ID] = true
					break
				}
			}
		}
		if len(out) < len(cbzs) {
			// Include non-library series that have downloaded CBZs.
			for k := range cbzs {
				var sid int64
				_, _ = fmt.Sscanf(k, "%d|", &sid)
				if sid != 0 && !seen[sid] {
					if rec, ok := a.SeriesMeta.Get()[sid]; ok {
						seen[sid] = true
						out = append(out, rec)
					}
				}
			}
		}
		return out
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 36, 12, 36), s.Gap(14), s.Background(cBG))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
			headingText("Downloaded")
			monoDynamic(func() string { return fmtInt(len(downloadedRecs.Get())) + " series" }, 11.5, cFaint)
			ui.Spacer()
			pillButton(func() { a.refreshSeriesMetaAsync(c) }, func() {
				iconEl("refresh", 13, cText)
				pillLabel("Refresh", cText)
			})
		})
		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 0, 20, 0))).Children(func() {
				ui.Show(func() bool { return len(downloadedRecs.Get()) == 0 }, func() {
					ui.Column().Style(s.Padding(48, 0), s.Gap(8)).Children(func() {
						ui.Text("No downloaded chapters on this device.").Style(sectionTitleStyle)
						ui.Text("Open a manga's chapter list and press the download button to save an offline .cbz.").Style(subtitleStyle)
					})
				}, func() {
					ui.Box().Style(s.Width(s.Fill), s.Columns(s.RepeatAutoFit(s.Fr(1).Min(158).Max(186))), s.GapX(16), s.GapY(24)).Children(func() {
						ui.For(downloadedRecs, func(r store.SeriesRecord) int64 { return r.ID }, func(rec store.SeriesRecord) {
							n := 0
							for _, ch := range rec.Chapters {
								if a.DownloadedCBZs.Get()[cbzKey(rec.ID, ch.URL)] > 0 {
									n++
								}
							}
							recCopy := rec
							a.coverCardCell(rec.SourceID, rec.Manga.ThumbnailURL, rec.Title, chapterProgressLabel(rec), fmt.Sprintf("%d chapters offline", n), 0, 0, nil, func() {
								a.openSeries(c, recCopy, RouteSaved)
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) downloadsView(c *ui.Context) {
	type cbzRow struct {
		rec  store.SeriesRecord
		ch   host.Chapter
		path string
		size int64
	}
	rowsMemo := ui.NewMemoFunc(func() []cbzRow {
		cbzs := a.DownloadedCBZs.Get()
		meta := a.SeriesMeta.Get()
		var rows []cbzRow
		for _, rec := range meta {
			for _, ch := range rec.Chapters {
				key := cbzKey(rec.ID, ch.URL)
				sz, ok := cbzs[key]
				if !ok {
					continue
				}
				rows = append(rows, cbzRow{
					rec:  rec,
					ch:   ch,
					path: downloads.CBZPath(a.Paths.DownloadsDir, rec.Title, ch),
					size: sz,
				})
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].rec.Title < rows[j].rec.Title })
		return rows
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 36, 12, 36), s.Gap(14), s.Background(cBG))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
			headingText("Offline files")
			monoDynamic(func() string {
				var total int64
				for _, r := range rowsMemo.Get() {
					total += r.size
				}
				return fmt.Sprintf("%d chapters · %.1f MB on disk", len(rowsMemo.Get()), float64(total)/(1024*1024))
			}, 11.5, cFaint)
			ui.Spacer()
			pillButton(func() { a.refreshSeriesMetaAsync(c) }, func() {
				iconEl("refresh", 13, cText)
				pillLabel("Refresh", cText)
			})
		})
		monoLabel(a.Paths.DownloadsDir, 10.5, cFaint)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(2), s.Padding(0, 0, 20, 0))).Children(func() {
				ui.Show(func() bool { return len(rowsMemo.Get()) == 0 }, func() {
					ui.Column().Style(s.Padding(48, 0), s.Gap(8)).Children(func() {
						ui.Text("No offline CBZ files yet.").Style(sectionTitleStyle)
						ui.Text("Downloaded chapters are stored here as standard .cbz archives and open offline.").Style(subtitleStyle)
					})
				}, func() {
					ui.For(rowsMemo, func(r cbzRow) string { return r.path }, func(row cbzRow) {
						ui.Row().Style(s.Width(s.Fill), s.Height(58), s.Padding(0, 12), s.Radius(8), s.Align(s.Center), s.Gap(14), s.Hover(s.Background(cHover))).Children(func() {
							ui.Box().Style(s.Width(32), s.Height(32), s.Radius(7), s.Background(cSurface), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
								iconEl("archive", 16, cAccentTxt)
							})
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
								ui.Text(row.rec.Title+"  —  "+row.ch.Name).Style(s.Font(fontSans), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cText), s.SingleLine(true))
								monoLabel(fmt.Sprintf("%.1f MB  ·  %s", float64(row.size)/(1024*1024), row.path), 10.5, cFaint).Style(s.SingleLine(true))
							})
							pillButton(func() {
								a.openChapter(c, row.rec, row.ch)
							}, func() { pillLabel("Read", cText) })
							pillButton(func() {
								_ = os.Remove(row.path)
								a.refreshSeriesMetaAsync(c)
								c.Toast("Deleted offline chapter")
							}, func() { pillLabel("Delete", cBad) })
						})
					})
				})
			})
		})
	})
}
