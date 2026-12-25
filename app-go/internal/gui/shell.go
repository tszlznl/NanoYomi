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

func routeDisplayName(route string) string {
	switch route {
	case RouteLibrary:
		return "Library"
	case RouteUpdates:
		return "Updates"
	case RouteBrowse:
		return "Browse"
	case RouteHistory:
		return "History"
	case RouteSaved:
		return "Downloaded"
	case RouteDownloads:
		return "Offline files"
	case RouteExtensions:
		return "Extensions"
	case RouteSettings:
		return "Settings"
	case RouteMigrate:
		return "Migrate source"
	case RouteManga:
		return "Series details"
	default:
		return "Library"
	}
}

func (a *App) titlebarView() {
	ui.Row().Style(
		s.Width(s.Fill), s.Height(34),
		s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Background(cSidebar), s.NoShrink(true),
	).Children(func() {
		ui.Row().Style(
			s.Grow(1), s.Height(s.Fill), s.Align(s.Center), s.Padding(0, 14),
		).DragWindow().Children(func() {
			ui.Text(func() string { return "Nanoyomi  /  " + routeDisplayName(a.Route.Get()) }).Style(
				s.Font(fontSans), s.FontSize(11.5), s.TextColor(cMuted), s.SingleLine(true),
			)
		})

		ui.Row().Style(s.Height(s.Fill), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			wbtn := func(iconName string, fn func()) {
				ui.Row().Style(
					s.Width(44), s.Height(34), s.Align(s.Center), s.Justify(s.Center),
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
				s.Width(44), s.Height(34), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#E5484D"))),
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

	sideItem := func(route, iconName, label string, onClick func()) {
		ui.Dynamic(func() {
			on := a.Route.Get() == route
			isNarrow := narrow()
			iconCol := cMuted
			txtCol := cBody
			txtWeight := s.Medium
			if on {
				iconCol = cAccentTxt
				txtCol = cText
				txtWeight = s.Semibold
			}
			ui.Row().Style(
				s.Width(s.Fill), s.Height(36), s.Padding(0, 11),
				s.Align(s.Center), s.Justify(func() s.Alignment { return pickJustify(isNarrow) }), s.Gap(11),
				s.Radius(8),
				s.Background(pickCol(on, cSurface, s.Color(s.RGBA(0, 0, 0, 0)))),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(cHover)),
				s.NoShrink(true),
			).OnClick(onClick).Children(func() {
				iconEl(iconName, 16, iconCol)
				ui.Show(func() bool { return !narrow() }, func() {
					ui.Text(label).Style(s.Font(fontSans), s.FontSize(13), s.FontWeight(txtWeight), s.TextColor(txtCol), s.SingleLine(true))
				}, nil)
			})
		})
	}

	groupLabel := func(text string) {
		ui.Show(func() bool { return !narrow() }, func() {
			ui.Box().Style(s.Padding(10, 10, 0, 8), s.NoShrink(true)).Children(func() {
				ui.Text(text).Style(s.Font(fontSans), s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(cFaint), s.LetterSpacing(0.9))
			})
		}, nil)
	}

	ui.Dynamic(func() {
		w := float32(244)
		if narrow() {
			w = 68
		}
		ui.Column().Style(
			s.Width(w), s.Height(s.Fill), s.Gap(14), s.Padding(16, 12, 14, 12),
			s.Background(cSidebar), s.NoShrink(true), s.Overflow(s.Clip),
		).Children(func() {
			// Brand header: clean accent tile + wordmark + collapse toggle
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 2), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Row().Style(
						s.Width(30), s.Height(30), s.Radius(8), s.Background(cAccent),
						s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
					).Children(func() {
						iconEl("book-open", 17, cOnAccent)
					})
					ui.Show(func() bool { return !narrow() }, func() {
						ui.Text("Nanoyomi").Style(s.Font(fontSans), s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(cText), s.LetterSpacing(-0.2), s.SingleLine(true))
					}, nil)
				})
				ui.Row().Style(
					s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
				).OnClick(func() { a.SidebarOpen.Update(func(v bool) bool { return !v }) }).Tooltip("Toggle sidebar (Ctrl+\\)").Children(func() {
					iconEl("sidebar", 15, cFaint)
				})
			})

			// Search trigger -> opens Browse with autofocused search field
			ui.Row().Style(
				s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Radius(8),
				s.BorderWidth(1), s.BorderColor(cBorder), s.Background(cField),
				s.Align(s.Center), s.Justify(func() s.Alignment { return pickJustify(narrow()) }), s.Gap(9), s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)),
				s.NoShrink(true),
			).OnClick(func() {
				a.PrevRoute.Set(a.Route.Peek())
				a.Route.Set(RouteBrowse)
				a.SearchFocusNonce.Update(func(v int) int { return v + 1 })
				c.Post(func() {
					if a.searchInputEl != nil {
						a.searchInputEl.Focus()
					}
				})
			}).Tooltip("Search catalog (Ctrl+K)").Children(func() {
				iconEl("search", 14, cMuted)
				ui.Show(func() bool { return !narrow() }, func() {
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("Search catalog").Style(s.Font(fontSans), s.FontSize(12.5), s.TextColor(cMuted), s.SingleLine(true))
						ui.Row().Style(
							s.Height(20), s.Padding(0, 5), s.Radius(4), s.BorderWidth(1), s.BorderColor(cBorder),
							s.Align(s.Center), s.Justify(s.Center), s.Background(cSurface),
						).Children(func() {
							monoLabel("Ctrl K", 9.5, cFaint)
						})
					})
				}, nil)
			})

			// Main reading & discovery navigation
			ui.Column().Style(s.Width(s.Fill), s.Gap(3), s.NoShrink(true)).Children(func() {
				sideItem(RouteLibrary, "library", "Library", func() { a.Route.Set(RouteLibrary) })
				sideItem(RouteUpdates, "updates", "Updates", func() { a.Route.Set(RouteUpdates) })
				sideItem(RouteBrowse, "compass", "Browse", func() {
					a.PrevRoute.Set(a.Route.Peek())
					a.Route.Set(RouteBrowse)
					if a.SelectedSourceID.Peek() != 0 && len(a.BrowseResults.Peek()) == 0 {
						a.fetchBrowseAsync(c)
					}
				})
				sideItem(RouteHistory, "history", "History", func() { a.Route.Set(RouteHistory) })
			})

			// Sources list (fills middle)
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(2)).Children(func() {
				groupLabel("SOURCES")
				ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						ui.Show(func() bool { return !narrow() && len(a.Sources.Get()) == 0 }, func() {
							ui.Box().Style(s.Padding(4, 10)).Children(func() {
								ui.Text("No sources yet").Style(s.Font(fontSans), s.FontSize(12), s.TextColor(cFaint))
							})
						}, nil)
						ui.For(sidebarSources, func(src host.SourceInfo) int64 { return src.ID }, func(src host.SourceInfo) {
							isActiveSrc := func() bool { return a.SelectedSourceID.Get() == src.ID && a.Route.Get() == RouteBrowse }
							ui.Row().Style(
								s.Width(s.Fill), s.Height(34), s.Padding(0, 10),
								s.Align(s.Center), s.Justify(func() s.Alignment { return pickJustify(narrow()) }), s.Gap(10), s.Radius(8),
								s.Background(func() s.Color {
									if isActiveSrc() {
										return cSurface
									}
									return s.RGBA(0, 0, 0, 0)
								}),
								s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)), s.NoShrink(true),
							).OnClick(func() {
								a.SelectedSourceID.Set(src.ID)
								a.BrowseMode.Set("popular")
								a.BrowsePage.Set(1)
								a.PrevRoute.Set(a.Route.Peek())
								a.Route.Set(RouteBrowse)
								a.fetchBrowseAsync(c)
							}).Children(func() {
								ui.Row().Style(
									s.Width(22), s.Height(22), s.Radius(6), s.Background(cSurface),
									s.BorderWidth(1), s.BorderColor(cBorder),
									s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
								).Children(func() {
									ui.Text(firstRuneString(src.Name)).Style(s.Font(fontSans), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(cAccentTxt))
								})
								ui.Show(func() bool { return !narrow() }, func() {
									ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
										ui.Text(src.Name).Style(s.Font(fontSans), s.FontSize(12.5), s.FontWeight(s.Medium), s.SingleLine(true), s.TextColor(func() s.Color {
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

			// Bottom navigation
			ui.Column().Style(s.Width(s.Fill), s.Gap(3), s.NoShrink(true)).Children(func() {
				sideItem(RouteSaved, "bookmark", "Downloaded", func() {
					a.refreshSeriesMetaAsync(c)
					a.Route.Set(RouteSaved)
				})
				sideItem(RouteDownloads, "folder", "Offline files", func() {
					a.refreshSeriesMetaAsync(c)
					a.Route.Set(RouteDownloads)
				})
				sideItem(RouteExtensions, "layers", "Extensions", func() { a.Route.Set(RouteExtensions) })
				sideItem(RouteSettings, "sliders", "Settings", func() { a.Route.Set(RouteSettings) })
			})

			// Incognito toggle + connection footer
			ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Dynamic(func() {
					inc := a.Incognito.Get()
					ui.Row().Style(
						s.Height(32), s.Padding(0, 10), s.Align(s.Center), s.Justify(func() s.Alignment { return pickJustify(narrow()) }), s.Gap(10),
						s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)),
						s.Background(pickCol(inc, cWASH, s.Color(s.RGBA(0, 0, 0, 0)))),
					).OnClick(func() {
						v := !a.Incognito.Peek()
						a.Incognito.Set(v)
						_ = a.DB.SetSetting("incognito", fmt.Sprint(v))
					}).Tooltip("Incognito mode — pause reading history").Children(func() {
						ic := "eye"
						col := s.Color(cMuted)
						if inc {
							ic = "eye-off"
							col = cAccentTxt
						}
						iconEl(ic, 15, col)
						ui.Show(func() bool { return !narrow() }, func() {
							ui.Text("Incognito").Style(s.Font(fontSans), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(pickCol(inc, cAccentTxt, cMuted)))
						}, nil)
					})
				})
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(cRule))
				ui.Row().Style(s.Align(s.Center), s.Justify(func() s.Alignment { return pickJustify(narrow()) }), s.Gap(8), s.Padding(2, 10)).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(cOk), s.NoShrink(true))
					ui.Show(func() bool { return !narrow() }, func() {
						ui.Text(a.SyncStatus).Style(s.Font(fontMono), s.FontSize(11), s.TextColor(cFaint), s.SingleLine(true))
					}, nil)
				})
			})
		})
	})
}

func pickJustify(isNarrow bool) s.Alignment {
	if isNarrow {
		return s.Center
	}
	return s.Start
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

// coverBox renders a 2:3 (or caller-supplied width/height ratio) cover with unread badge and progress bar.
func (a *App) coverBox(sourceID int64, thumbURL string, ratio float32, unread int, frac float64, topRight func()) ui.Element {
	if ratio <= 0 {
		ratio = 2.0 / 3.0
	}
	return ui.Box().Style(
		s.Width(s.Fill), s.AspectRatio(ratio), s.Radius(9), s.Background(cSurface),
		s.BorderWidth(1), s.BorderColor(cBorder),
		s.Overflow(s.Clip), s.Cursor(s.CursorPointer),
	).Children(func() {
		ui.Dynamic(func() {
			bm := a.coverSignal(sourceID, thumbURL).Get()
			if bm != nil {
				ui.Image(bm).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			} else {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Background(cSurface)).Children(func() {
					iconEl("book-open", 32, cLine)
				})
			}
		})

		ui.Show(func() bool { return unread > 0 }, func() {
			ui.Row().Style(
				s.Position(s.Absolute), s.Top(8), s.Left(8),
				s.Height(21), s.Padding(0, 7), s.Radius(6),
				s.Background(cAccent),
				s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				ui.Text(fmt.Sprint(unread)).Style(s.Font(fontMono), s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cOnAccent))
			})
		}, nil)

		if topRight != nil {
			topRight()
		}

		if frac > 0.01 && frac < 0.995 {
			ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(3), s.Background(s.RGBA(0, 0, 0, 0.5))).Children(func() {
				ui.Box().Style(s.Width(s.Percent(float32(frac*100))), s.Height(s.Fill), s.Background(cBar))
			})
		}
	})
}

// coverCardCell renders a 2:3 cover + two-line title + subtitle + mono metadata line for cover grids.
func (a *App) coverCardCell(sourceID int64, thumbURL, title, subtitle, meta string, unread int, frac float64, topRight func(), onClick func()) ui.Element {
	return ui.Column().Style(s.Of(s.Width(s.Fill), s.MinWidth(0), s.Gap(5), s.Cursor(s.CursorPointer))).OnClick(onClick).Children(func() {
		a.coverBox(sourceID, thumbURL, 2.0/3.0, unread, frac, topRight)
		ui.Text(title).Style(
			s.Font(fontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cText),
			s.MaxLines(2), s.LineHeight(1.35), s.Height(35), s.Padding(2, 0, 0, 0),
		)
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
