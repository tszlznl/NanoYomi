package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/downloads"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func (a *App) titlebarView() {
	ui.Row().Style(
		s.Width(s.Fill), s.Height(32),
		s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Background(cBG), s.NoShrink(true),
	).Children(func() {
		// Left drag strip + Nano label (original Linux client titlebar).
		ui.Row().Style(
			s.Grow(1), s.Height(s.Fill), s.Align(s.Center), s.Padding(0, 12),
		).DragWindow().Children(func() {
			ui.Text("Nano").Style(s.Font(fontSans), s.FontSize(12), s.TextColor(cMuted))
		})

		ui.Row().Style(s.Height(s.Fill), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			wbtn := func(iconName string, fn func()) {
				ui.Row().Style(
					s.Width(46), s.Height(32), s.Align(s.Center), s.Justify(s.Center),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)),
				).OnClick(fn).Children(func() {
					iconEl(iconName, 12, cMuted)
				})
			}
			wbtn("win-min", func() {
				if w := mygo.CurrentWindow(); w != nil {
					w.Minimize()
				}
			})
			wbtn("win-max", func() {
				if w := mygo.CurrentWindow(); w != nil {
					w.ToggleMaximize()
				}
			})
			ui.Row().Style(
				s.Width(46), s.Height(32), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(cAccent)),
			).OnClick(func() {
				if w := mygo.CurrentWindow(); w != nil {
					w.Close()
				}
			}).Children(func() {
				iconEl("win-close", 12, cMuted)
			})
		})
	})
}

func (a *App) sidebarView(c *ui.Context) {
	narrow := func() bool { return !a.SidebarOpen.Get() }
	sidebarSources := ui.NewMemoFunc(func() []host.SourceInfo {
		return dedupeSourcesByName(a.Sources.Get())
	}, func(x, y []host.SourceInfo) bool {
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if x[i].ID != y[i].ID {
				return false
			}
		}
		return true
	})

	sideItem := func(route, kanji, label string, onClick func()) {
		ui.Dynamic(func() {
			on := a.Route.Get() == route
			isNarrow := narrow()
			bg := cBG
			txtCol := cBody
			jaCol := cFaint
			if on {
				bg = cSurface
				txtCol = cText
				jaCol = cText
			}
			w := s.Grow(1)
			if isNarrow {
				w = s.Width(s.Fill)
			}
			_ = w
			_ = bg
			ui.Row().Style(
				s.Width(s.Fill), s.Height(32), s.Padding(0, 10),
				s.Align(s.Center), s.Gap(10),
				s.Radius(7),
				s.Background(bg),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(cHover)),
				s.NoShrink(true),
			).OnClick(onClick).Children(func() {
				ui.Box().Style(s.Width(24), s.NoShrink(true), s.Justify(s.Center)).Children(func() {
					ui.Text(kanji).Style(s.FontSize(11), s.TextColor(jaCol), s.SingleLine(true))
				})
				ui.Show(func() bool { return !narrow() }, func() {
					ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(label).Style(s.Font(fontSans), s.FontSize(13), s.TextColor(txtCol), s.SingleLine(true))
					})
				}, nil)
			})
		})
	}

	groupLabel := func(text string) {
		ui.Show(func() bool { return !narrow() }, func() {
			ui.Box().Style(s.Padding(12, 0, 4, 10), s.NoShrink(true)).Children(func() {
				monoLabel(text, 10.5, cFaint)
			})
		}, nil)
	}

	// Render real sidebar with reactive width inside Dynamic so open/close re-lays-out cleanly.
	ui.Dynamic(func() {
		w := float32(232)
		if narrow() {
			w = 64
		}
		ui.Column().Style(
			s.Width(w), s.Height(s.Fill), s.Gap(18), s.Padding(18, 12, 14, 12),
			s.Background(cBG), s.NoShrink(true), s.Overflow(s.Clip),
		).Children(func() {
			// Brand
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
					ui.Text("読").Style(s.FontSize(22), s.FontWeight(s.Black), s.TextColor(cBar), s.SingleLine(true))
					ui.Show(func() bool { return !narrow() }, func() {
						ui.Text("NANO").Style(s.Font(fontDisplay), s.FontSize(24), s.FontWeight(s.Black), s.TextColor(cText), s.SingleLine(true))
					}, nil)
				})
				ui.Box().Style(
					s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
				).OnClick(func() { a.SidebarOpen.Update(func(v bool) bool { return !v }) }).Children(func() {
					iconEl("sidebar", 16, cFaint)
				})
			})

			// Search button box (matches original palette trigger)
			ui.Row().Style(
				s.Width(s.Fill), s.Height(34), s.Padding(0, 10), s.Radius(8),
				s.BorderWidth(1), s.BorderColor(cLine), s.Background(cField),
				s.Align(s.Center), s.Gap(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)),
				s.NoShrink(true),
			).OnClick(func() {
				a.Route.Set(RouteBrowse)
			}).Children(func() {
				iconEl("search", 14, cMuted)
				ui.Show(func() bool { return !narrow() }, func() {
					ui.Box().Style(s.Grow(1)).Children(func() {
						ui.Text("Search").Style(s.Font(fontSans), s.FontSize(12), s.TextColor(cMuted))
					})
					ui.Row().Style(
						s.Height(20), s.Padding(0, 5), s.Radius(4), s.BorderWidth(1), s.BorderColor(cLine),
						s.Align(s.Center), s.Justify(s.Center),
					).Children(func() {
						monoLabel("Ctrl K", 10, cFaint)
					})
				}, nil)
			})

			// READING group
			ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.NoShrink(true)).Children(func() {
				groupLabel("READING")
				sideItem(RouteLibrary, "書庫", "Library", func() { a.Route.Set(RouteLibrary) })
				sideItem(RouteUpdates, "新着", "Updates", func() { a.Route.Set(RouteUpdates) })
				sideItem(RouteHistory, "履歴", "History", func() { a.Route.Set(RouteHistory) })
				sideItem(RouteSaved, "取得", "Downloaded", func() {
					a.refreshSeriesMetaAsync(c)
					a.Route.Set(RouteSaved)
				})
			})

			// SOURCES list (fills middle)
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(2)).Children(func() {
				groupLabel("SOURCES")
				ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						ui.For(sidebarSources, func(src host.SourceInfo) int64 { return src.ID }, func(src host.SourceInfo) {
							isActiveSrc := func() bool { return a.SelectedSourceID.Get() == src.ID && a.Route.Get() == RouteBrowse }
							ui.Row().Style(
								s.Width(s.Fill), s.Height(32), s.Padding(0, 10),
								s.Align(s.Center), s.Gap(9), s.Radius(7),
								s.Background(func() s.Color {
									if isActiveSrc() {
										return cSurface
									}
									return cBG
								}),
								s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
							).OnClick(func() {
								a.SelectedSourceID.Set(src.ID)
								a.BrowseMode.Set("popular")
								a.BrowsePage.Set(1)
								a.Route.Set(RouteBrowse)
								a.fetchBrowseAsync(c)
							}).Children(func() {
								// Source monogram tile (16x16)
								ui.Row().Style(
									s.Width(18), s.Height(18), s.Radius(4), s.Background(cSurface),
									s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
								).Children(func() {
									ui.Text(firstRuneString(src.Name)).Style(s.Font(fontMono), s.FontSize(10), s.TextColor(cAccentTxt))
								})
								ui.Show(func() bool { return !narrow() }, func() {
									ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
										ui.Text(src.Name).Style(s.Font(fontSans), s.FontSize(12.5), s.SingleLine(true), s.TextColor(func() s.Color {
											if isActiveSrc() {
												return cText
											}
											return cBody
										}))
									})
								}, nil)
							})
						})
					})
				})
			})

			// Bottom nav items
			ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.NoShrink(true)).Children(func() {
				sideItem(RouteDownloads, "保存", "Downloads", func() {
					a.refreshSeriesMetaAsync(c)
					a.Route.Set(RouteDownloads)
				})
				sideItem(RouteExtensions, "拡張", "Extensions", func() { a.Route.Set(RouteExtensions) })
				sideItem(RouteSettings, "設定", "Settings", func() { a.Route.Set(RouteSettings) })
			})

			// Incognito toggle + sync status footer
			ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Row().Style(
					s.Height(30), s.Padding(0, 10), s.Align(s.Center), s.Gap(10),
					s.Radius(7), s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)),
				).OnClick(func() {
					v := !a.Incognito.Peek()
					a.Incognito.Set(v)
					_ = a.DB.SetSetting("incognito", fmt.Sprint(v))
				}).Children(func() {
					ui.Dynamic(func() {
						ic := "eye"
						if a.Incognito.Get() {
							ic = "eye-off"
						}
						iconEl(ic, 15, cFaint)
					})
					ui.Show(func() bool { return !narrow() }, func() {
						ui.Text("Incognito").Style(s.Font(fontSans), s.FontSize(12), s.TextColor(cMuted))
					}, nil)
				})
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(cRule))
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(0, 10)).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(cOk)).Style(s.NoShrink(true))
					ui.Show(func() bool { return !narrow() }, func() {
						ui.Text(a.SyncStatus).Style(s.Font(fontMono), s.FontSize(11), s.TextColor(cFaint), s.SingleLine(true))
					}, nil)
				})
			})
		})
	})
}

func firstRuneString(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "?"
	}
	r, _ := utf8.DecodeRuneInString(s)
	return strings.ToUpper(string(r))
}

// dedupeSourcesByName collapses multi-language sources of one extension (e.g. 13 GlobalComix
// language variants sharing one Name) into a single entry, preferring the English variant.
func dedupeSourcesByName(list []host.SourceInfo) []host.SourceInfo {
	seen := make(map[string]int, len(list))
	out := make([]host.SourceInfo, 0, len(list))
	for _, src := range list {
		if idx, ok := seen[src.Name]; ok {
			if src.Lang == "en" && out[idx].Lang != "en" {
				out[idx] = src
			}
			continue
		}
		seen[src.Name] = len(out)
		out = append(out, src)
	}
	return out
}

func relativeAgo(unixSec int64) string {
	if unixSec <= 0 {
		return "—"
	}
	// Mihon stores chapter dateUpload in epoch milliseconds; imported backups may use seconds.
	if unixSec > 1e11 {
		unixSec /= 1000
	}
	d := time.Since(time.Unix(unixSec, 0))
	if d < time.Minute {
		return "just now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	if d < 7*24*time.Hour {
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	}
	return time.Unix(unixSec, 0).Format("2006-01-02")
}

// coverBox renders a 3:4 cover with optional unread badge, progress bar, and top-right overlay.
func (a *App) coverBox(sourceID int64, thumbURL string, height float32, unread int, frac float64, topRight func()) ui.Element {
	return ui.Box().Style(
		s.Width(s.Fill), s.Height(height), s.Radius(5), s.Background(cSurface),
		s.Overflow(s.Clip), s.Cursor(s.CursorPointer),
	).Children(func() {
		ui.Dynamic(func() {
			bm := a.coverSignal(sourceID, thumbURL).Get()
			if bm != nil {
				ui.Image(bm).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			} else {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					iconEl("archive", 28, cLine)
				})
			}
		})

		ui.Show(func() bool { return unread > 0 }, func() {
			ui.Row().Style(
				s.Position(s.Absolute), s.Top(7), s.Left(7),
				s.Height(20), s.Padding(0, 6), s.Radius(4),
				s.Background(s.RGBA(13, 12, 11, 0.88)),
				s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				ui.Text(fmt.Sprint(unread)).Style(s.Font(fontMono), s.FontSize(10.5), s.TextColor(cText))
			})
		}, nil)

		if topRight != nil {
			topRight()
		}

		if frac > 0.01 && frac < 0.995 {
			ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(3), s.Background(s.RGBA(13, 12, 11, 0.6))).Children(func() {
				ui.Box().Style(s.Width(s.Percent(float32(frac*100))), s.Height(s.Fill), s.Background(cBar))
			})
		}
	})
}

// coverCardCell renders a cover + bold title + subtitle + optional mono meta line for 5-col grids.
func (a *App) coverCardCell(sourceID int64, thumbURL, title, subtitle, meta string, unread int, frac float64, topRight func(), onClick func()) ui.Element {
	return ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Cursor(s.CursorPointer))).OnClick(onClick).Children(func() {
		a.coverBox(sourceID, thumbURL, 226, unread, frac, topRight).OnClick(onClick)
		ui.Text(title).Style(s.Font(fontSans), s.FontSize(12.5), s.FontWeight(s.Bold), s.TextColor(cText), s.SingleLine(true))
		if subtitle != "" {
			ui.Text(subtitle).Style(s.Font(fontSans), s.FontSize(12), s.TextColor(cMuted), s.SingleLine(true))
		}
		if meta != "" {
			monoLabel(meta, 10.5, cFaint).Style(s.SingleLine(true))
		}
	})
}

func cbzKey(seriesID int64, chURL string) string {
	return fmt.Sprintf("%d|%s", seriesID, chURL)
}

func (a *App) scanDownloadedCBZMap(allSeries []store.SeriesRecord) map[string]int64 {
	out := make(map[string]int64)
	for _, rec := range allSeries {
		if len(rec.Chapters) == 0 {
			continue
		}
		for _, ch := range rec.Chapters {
			p := downloads.CBZPath(a.Paths.DownloadsDir, rec.Title, ch)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				out[cbzKey(rec.ID, ch.URL)] = st.Size()
			}
		}
	}
	// Also discover CBZ folders that belong to series on disk (in case chapters list was never refreshed).
	entries, _ := os.ReadDir(a.Paths.DownloadsDir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub, _ := os.ReadDir(filepath.Join(a.Paths.DownloadsDir, e.Name()))
		for _, f := range sub {
			if !f.IsDir() && strings.HasSuffix(strings.ToLower(f.Name()), ".cbz") {
				_ = f
			}
		}
	}
	return out
}
