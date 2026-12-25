package gui

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/downloads"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func (a *App) openSeries(c *ui.Context, rec store.SeriesRecord, fromRoute string) {
	a.PrevRoute.Set(fromRoute)
	a.ActiveSeries.Set(rec)
	a.DownloadMsg.Set("")
	a.Route.Set(RouteManga)
	a.DetailSortAsc.Set(false)

	go func() {
		prog, _ := a.DB.GetProgress(rec.ID)
		hidden, _ := a.DB.ListHiddenScanlators(rec.ID)
		c.Post(func() {
			a.ActiveProgress.Set(prog)
			a.HiddenScanlators.Set(hidden)
		})
	}()

	if len(rec.Chapters) == 0 || !rec.Manga.Initialized {
		a.refreshSeriesAsync(c, rec)
	}
}

func (a *App) refreshSeriesAsync(c *ui.Context, rec store.SeriesRecord) {
	if a.Host == nil {
		a.ErrorMsg.Set("Extension host is not connected; cannot fetch chapters.")
		return
	}
	a.ErrorMsg.Set("")
	a.SeriesLoading.Set(true)

	go func() {
		upd, err := a.Host.Update(context.Background(), rec.SourceID, rec.Manga, rec.Chapters, true, true)
		if err != nil {
			c.Post(func() {
				a.SeriesLoading.Set(false)
			})
			a.handleError(c, err)
			return
		}

		merged := rec
		if upd.Manga != nil {
			merged.Manga = *upd.Manga
			if merged.Manga.Title != "" {
				merged.Title = merged.Manga.Title
			}
		}
		if upd.Chapters != nil {
			merged.Chapters = upd.Chapters
		}

		id, dbErr := a.DB.UpsertSeries(merged.SourceID, merged.Manga, merged.Chapters, nil)
		if dbErr == nil && id > 0 {
			merged.ID = id
		}
		if fresh, ok := a.DB.GetSeriesBySourceAndURL(merged.SourceID, merged.URL); ok {
			merged.InLibrary = fresh.InLibrary
			merged.UnreadCount = fresh.UnreadCount
		}

		c.Post(func() {
			a.SeriesLoading.Set(false)
			if a.ActiveSeries.Peek().ID == rec.ID || a.ActiveSeries.Peek().URL == merged.URL {
				a.ActiveSeries.Set(merged)
			}
			a.refreshLibraryAsync(c)
			a.refreshSeriesMetaAsync(c)
		})
	}()
}

func (a *App) mangaView(c *ui.Context) {
	scanlators := ui.NewMemoFunc(func() []string {
		seen := make(map[string]struct{})
		for _, ch := range a.ActiveSeries.Get().Chapters {
			if ch.Scanlator != "" {
				seen[ch.Scanlator] = struct{}{}
			}
		}
		out := make([]string, 0, len(seen))
		for k := range seen {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}, nil)

	visibleChapters := ui.NewMemoFunc(func() []host.Chapter {
		out := filterVisibleChapters(a.ActiveSeries.Get().Chapters, a.HiddenScanlators.Get())
		if a.DetailUnreadOnly.Get() {
			prog := a.ActiveProgress.Get()
			unread := make([]host.Chapter, 0, len(out))
			for _, ch := range out {
				if !prog[ch.URL].Completed {
					unread = append(unread, ch)
				}
			}
			out = unread
		}
		if a.DetailSortAsc.Get() {
			// Default host order is newest-first; ascending puts oldest first.
			cp := append([]host.Chapter(nil), out...)
			for i, j := 0, len(cp)-1; i < j; i, j = i+1, j-1 {
				cp[i], cp[j] = cp[j], cp[i]
			}
			return cp
		}
		return out
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 32, 12, 32), s.Gap(18), s.Background(cBG))).Children(func() {
		// Top action bar
		ui.Row().Style(headerRowStyle).Children(func() {
			pillButton(func() {
				r := a.PrevRoute.Peek()
				if r == RouteManga || r == "" {
					r = RouteLibrary
				}
				a.Route.Set(r)
			}, func() {
				iconEl("arrow-left", 14, cBody)
				pillLabel("Back", cText)
			})
			ui.Spacer()
			ui.Show(func() bool { return a.ActiveSeries.Get().InLibrary }, func() {
				pillButton(func() {
					a.openMigrate(c, a.ActiveSeries.Peek())
				}, func() { pillLabel("Migrate", cBody) })
			}, nil)
			pillButton(func() { a.syncAniListManual(c) }, func() {
				iconEl("tracker-anilist", 14, cAccentTxt)
				pillLabel("AniList", cBody)
			})
			pillButton(func() { a.refreshSeriesAsync(c, a.ActiveSeries.Peek()) }, func() {
				iconEl("refresh", 13, cBody)
				pillLabel("Refresh", cBody)
			})
			pillButton(func() {
				rec := a.ActiveSeries.Peek()
				if a.Host == nil {
					return
				}
				go func() {
					u, err := a.Host.MangaURL(context.Background(), rec.SourceID, rec.Manga)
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
			}, func() {
				iconEl("external", 13, cBody)
				pillLabel("Open source", cBody)
			})
			ui.Dynamic(func() {
				inLib := a.ActiveSeries.Get().InLibrary
				lbl := "Add to library"
				if inLib {
					lbl = "In library"
				}
				pillButtonStyled(!inLib, inLib, func() {
					rec := a.ActiveSeries.Peek()
					next := !rec.InLibrary
					id, err := a.DB.UpsertSeries(rec.SourceID, rec.Manga, rec.Chapters, &next)
					if err != nil {
						a.ErrorMsg.Set(err.Error())
						return
					}
					rec.ID = id
					rec.InLibrary = next
					a.ActiveSeries.Set(rec)
					a.refreshLibraryAsync(c)
				}, func() {
					ic := "plus"
					col := cOnAccent
					if inLib {
						ic = "check"
						col = cAccentTxt
					}
					iconEl(ic, 13, col)
					pillLabel(lbl, pickCol(inLib, cAccentTxt, cOnAccent))
				})
			})
		})

		// Hero section: cover + metadata
		ui.Row().Style(s.Width(s.Fill), s.Gap(24), s.Align(s.Start)).Children(func() {
			ui.Box().Style(
				s.Width(168), s.AspectRatio(2.0/3.0), s.Radius(10), s.Overflow(s.Clip),
				s.Background(cSurface), s.BorderWidth(1), s.BorderColor(cBorder), s.NoShrink(true),
			).Children(func() {
				ui.Dynamic(func() {
					rec := a.ActiveSeries.Get()
					bm := a.coverSignal(rec.SourceID, rec.Manga.ThumbnailURL).Get()
					if bm != nil {
						ui.Image(bm).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
					} else {
						ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							iconEl("book-open", 32, cLine)
						})
					}
				})
			})

			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(9), s.Padding(2, 0, 0, 0)).Children(func() {
				ui.Text(func() string { return a.ActiveSeries.Get().Title }).Style(
					s.Font(fontSans), s.FontSize(21), s.FontWeight(s.Bold), s.TextColor(cText), s.MaxLines(2), s.LineHeight(1.28),
				)
				ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Wrap(true)).Children(func() {
					ui.Text(func() string {
						m := a.ActiveSeries.Get().Manga
						author := m.Author
						if author == "" {
							author = m.Artist
						}
						if author == "" {
							return "Unknown author"
						}
						return author
					}).Style(s.Font(fontSans), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cMuted), s.SingleLine(true))
					ui.Dynamic(func() {
						st := map[int]string{1: "Ongoing", 2: "Completed"}[a.ActiveSeries.Get().Manga.Status]
						if st == "" {
							return
						}
						col := cOk
						if st != "Completed" {
							col = cAccentTxt
						}
						ui.Row().Style(
							s.Height(22), s.Padding(0, 9), s.Radius(6),
							s.Background(pickCol(st == "Completed", s.Color(s.RGBA(76, 195, 138, 0.10)), cWASH)),
							s.Align(s.Center), s.Justify(s.Center),
						).Children(func() {
							ui.Text(st).Style(s.Font(fontSans), s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(col))
						})
					})
				})
				ui.Text(func() string {
					d := a.ActiveSeries.Get().Manga.Description
					if d == "" {
						return "No description available for this title."
					}
					return d
				}).Style(s.Font(fontSans), s.FontSize(13), s.TextColor(cBody), s.LineHeight(1.5), s.MaxLines(3))

				// Genre chips
				ui.Dynamic(func() {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						genres := a.ActiveSeries.Get().Manga.Genre
						if len(genres) > 14 {
							genres = genres[:14]
						}
						for _, g := range genres {
							ui.Row().Style(
								s.Height(24), s.Padding(0, 10), s.Radius(6), s.BorderWidth(1), s.BorderColor(cBorder),
								s.Background(cField), s.Align(s.Center), s.NoShrink(true),
							).Children(func() {
								ui.Text(g).Style(s.Font(fontSans), s.FontSize(11), s.TextColor(cMuted), s.SingleLine(true))
							})
						}
					})
				})

				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(4, 0, 0, 0)).Children(func() {
					pillButtonStyled(true, false, func() {
						rec := a.ActiveSeries.Peek()
						ch, ok := firstUnreadChapter(rec.Chapters, a.ActiveProgress.Get())
						if !ok && len(rec.Chapters) > 0 {
							ch = rec.Chapters[len(rec.Chapters)-1]
							ok = true
						}
						if ok {
							a.openChapter(c, rec, ch)
						}
					}, func() {
						iconEl("play", 12, cOnAccent)
						pillLabel("Read now", cOnAccent)
					})

					pillButton(func() {
						rec := a.ActiveSeries.Peek()
						urls := make([]string, 0, len(rec.Chapters))
						for _, ch := range rec.Chapters {
							urls = append(urls, ch.URL)
						}
						if rec.ID > 0 && len(urls) > 0 {
							_ = a.DB.MarkChaptersRead(rec.ID, urls, true)
							prog, _ := a.DB.GetProgress(rec.ID)
							a.ActiveProgress.Set(prog)
							a.refreshLibraryAsync(c)
							c.Toast("Marked all chapters read")
						}
					}, func() { pillLabel("Mark all read", cBody) })
				})
			})
		})

		// Status / messages strip
		ui.Show(func() bool { return a.SeriesLoading.Get() || a.DownloadMsg.Get() != "" || a.ErrorMsg.Get() != "" }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Show(func() bool { return a.SeriesLoading.Get() }, func() {
					ui.Text("Syncing manga details and chapters...").Style(subtitleStyle)
				}, nil)
				ui.Show(func() bool { return a.DownloadMsg.Get() != "" }, func() {
					ui.Text(a.DownloadMsg).Style(subtitleStyle)
				}, nil)
				ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
					ui.Text(a.ErrorMsg).Style(errorTextStyle)
				}, nil)
			})
		}, nil)

		// Chapter header & controls
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text("Chapters").Style(sectionTitleStyle)
			monoDynamic(func() string { return fmtInt(len(visibleChapters.Get())) }, 11.5, cFaint)
			ui.Spacer()
			smallPillLive(func() string {
				if a.DetailSortAsc.Get() {
					return "Oldest first"
				}
				return "Newest first"
			}, func() bool { return a.DetailSortAsc.Get() }, func() {
				a.DetailSortAsc.Update(func(v bool) bool { return !v })
			})
			smallPillLive("Unread only", func() bool { return a.DetailUnreadOnly.Get() }, func() {
				a.DetailUnreadOnly.Update(func(v bool) bool { return !v })
			})
		})

		// Scanlator filter bar
		ui.Show(func() bool { return len(scanlators.Get()) > 1 }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				monoLabel("Groups:", 11, cFaint)
				ui.For(scanlators, func(name string) string { return name }, func(name string) {
					smallPillLive(name, func() bool { return !a.HiddenScanlators.Get()[name] }, func() {
						rec := a.ActiveSeries.Peek()
						cur := a.HiddenScanlators.Peek()
						nextHidden := cur[name]
						if rec.ID > 0 {
							_ = a.DB.SetScanlatorHidden(rec.ID, name, nextHidden)
						}
						updated := make(map[string]bool, len(cur)+1)
						for k, v := range cur {
							updated[k] = v
						}
						if nextHidden {
							updated[name] = true
						} else {
							delete(updated, name)
						}
						a.HiddenScanlators.Set(updated)
					})
				})
			})
		}, nil)

		// Chapter list
		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(2), s.Padding(0, 0, 20, 0))).Children(func() {
				ui.For(visibleChapters, func(ch host.Chapter) string { return ch.URL }, func(ch host.Chapter) {
					ui.Row().Style(
						s.Width(s.Fill), s.Height(56), s.Padding(0, 12), s.Radius(8), s.Align(s.Center), s.Gap(12),
						s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)),
					).OnClick(func() {
						a.openChapter(c, a.ActiveSeries.Peek(), ch)
					}).Children(func() {
						ui.Box().Style(
							s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true),
							s.Background(func() s.Color {
								if a.ActiveProgress.Get()[ch.URL].Completed {
									return s.RGBA(0, 0, 0, 0)
								}
								return cAccent
							}),
						)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Text(ch.Name).Style(
								s.Font(fontSans), s.FontSize(13.5), s.FontWeight(s.Medium), s.SingleLine(true),
								s.TextColor(func() s.Color {
									if a.ActiveProgress.Get()[ch.URL].Completed {
										return cMuted
									}
									return cText
								}),
							)
							ui.Text(func() string {
								parts := make([]string, 0, 3)
								if ch.Scanlator != "" {
									parts = append(parts, ch.Scanlator)
								}
								if ch.DateUpload > 0 {
									parts = append(parts, relativeAgo(ch.DateUpload))
								}
								prog := a.ActiveProgress.Get()[ch.URL]
								if prog.Completed {
									parts = append(parts, "Read")
								} else if prog.PageIndex > 0 {
									parts = append(parts, fmt.Sprintf("Page %d", prog.PageIndex+1))
								}
								return joinNonEmpty(parts, "  ·  ")
							}).Style(s.Font(fontMono), s.FontSize(10.5), s.TextColor(cFaint), s.SingleLine(true))
						})

						ui.Dynamic(func() {
							rec := a.ActiveSeries.Get()
							downloaded := a.DownloadedCBZs.Get()[cbzKey(rec.ID, ch.URL)] > 0
							if downloaded {
								ui.Row().Style(
									s.Height(32), s.Padding(0, 10), s.Radius(7), s.Gap(6), s.Align(s.Center),
									s.Background(s.RGBA(76, 195, 138, 0.10)), s.Cursor(s.CursorPointer), s.NoShrink(true),
								).Tooltip("Saved offline · click to read").Children(func() {
									iconEl("check", 13, cOk)
									ui.Text("Offline").Style(s.Font(fontSans), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cOk))
								})
							} else {
								iconSquareBtn("download", "Download chapter as CBZ", func() {
									a.downloadChapterAsync(c, a.ActiveSeries.Peek(), ch)
								})
							}
						})

						iconEl("chevron-right", 15, cFaint)
					})
				})
			})
		})
	})
}

func joinNonEmpty(parts []string, sep string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out != "" {
			out += sep
		}
		out += p
	}
	return out
}

func firstUnreadChapter(chs []host.Chapter, prog map[string]store.ProgressRecord) (host.Chapter, bool) {
	// chs is newest-first; read from oldest unread towards newest.
	for i := len(chs) - 1; i >= 0; i-- {
		if !prog[chs[i].URL].Completed {
			return chs[i], true
		}
	}
	return host.Chapter{}, false
}

func (a *App) downloadChapterAsync(c *ui.Context, rec store.SeriesRecord, ch host.Chapter) {
	if a.Host == nil {
		a.ErrorMsg.Set("Extension host is not connected; cannot download chapters.")
		return
	}
	a.ErrorMsg.Set("")
	a.DownloadMsg.Set(fmt.Sprintf("Downloading %s...", ch.Name))

	go func() {
		outPath, err := downloads.DownloadChapterCBZ(
			context.Background(),
			a.Host,
			rec.SourceID,
			rec.Title,
			ch,
			a.Paths.DownloadsDir,
			func(done, total int) {
				c.Post(func() {
					a.DownloadMsg.Set(fmt.Sprintf("Downloading %s (%d/%d)...", ch.Name, done, total))
				})
			},
		)
		if err != nil {
			a.handleError(c, err)
			return
		}
		c.Post(func() {
			a.DownloadMsg.Set("Saved offline CBZ: " + filepath.Base(outPath))
			a.refreshSeriesMetaAsync(c)
			c.Toast("Downloaded: " + filepath.Base(outPath))
		})
	}()
}
