package gui

import (
	"context"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func (a *App) browseView(c *ui.Context) {
	browseSources := ui.NewMemoFunc(func() []host.SourceInfo {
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
	ui.Column().Style(contentColStyle).Children(func() {
		ui.Row().Style(headerRowStyle).Children(func() {
			headingText("Browse")
			ui.Text(func() string {
				id := a.SelectedSourceID.Get()
				for _, s := range a.Sources.Get() {
					if s.ID == id {
						return s.Name
					}
				}
				return "Select a source"
			}).Style(s.Font(fontSans), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cMuted))
			ui.Spacer()
			smallPillLive("Popular", func() bool { return a.BrowseMode.Get() == "popular" }, func() {
				a.BrowseMode.Set("popular")
				a.BrowsePage.Set(1)
				a.fetchBrowseAsync(c)
			})
			smallPillLive("Latest", func() bool { return a.BrowseMode.Get() == "latest" }, func() {
				if !a.browseSourceSupportsLatest() {
					a.ErrorMsg.Set("This source does not support latest updates.")
					return
				}
				a.BrowseMode.Set("latest")
				a.BrowsePage.Set(1)
				a.fetchBrowseAsync(c)
			})
			iconSquareBtn("refresh", "Reload catalog", func() { a.fetchBrowseAsync(c) })
		})

		// Source selector pills row
		ui.ScrollView().Style(s.Of(s.Width(s.Fill), s.Height(38), s.NoShrink(true))).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Height(s.Fill)).Children(func() {
				ui.Show(func() bool { return len(a.Sources.Get()) == 0 }, func() {
					ui.Text("No extension sources loaded yet — open Extensions to install .jar packages.").Style(subtitleStyle)
				}, func() {
					ui.For(browseSources, func(src host.SourceInfo) int64 { return src.ID }, func(src host.SourceInfo) {
						smallPillLive(src.Name, func() bool { return a.SelectedSourceID.Get() == src.ID }, func() {
							a.SelectedSourceID.Set(src.ID)
							a.BrowsePage.Set(1)
							a.fetchBrowseAsync(c)
						})
					})
				})
			})
		})

		// Search input row
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center))).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.DynamicOn(func() int { return a.SearchFocusNonce.Get() }, func(_ int) {
					el := nanoTextInput(a.BrowseQuery, "Search titles in this source... (Enter to search)", func() {
						a.BrowseMode.Set("search")
						a.BrowsePage.Set(1)
						a.fetchBrowseAsync(c)
					}).Style(s.Width(s.Fill))
					a.searchInputEl = &el
				})
			})
			pillButtonStyled(true, false, func() {
				a.BrowseMode.Set("search")
				a.BrowsePage.Set(1)
				a.fetchBrowseAsync(c)
			}, func() {
				iconEl("search", 13, cOnAccent)
				pillLabel("Search", cOnAccent)
			})
		})

		ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
			ui.Text(a.ErrorMsg).Style(errorTextStyle)
		}, nil)
		ui.Show(func() bool { return a.BrowseLoading.Get() }, func() {
			ui.Text("Fetching catalog from source...").Style(subtitleStyle)
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(18), s.Padding(0, 0, 16, 0))).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.RepeatAutoFit(s.Fr(1).Min(158).Max(186))), s.GapX(16), s.GapY(24)).Children(func() {
					ui.For(a.BrowseResults, func(m host.Manga) string { return m.URL }, func(m host.Manga) {
						mCopy := m
						ui.DynamicOn(a.SelectedSourceID.Get, func(srcID int64) {
							a.coverCardCell(srcID, mCopy.ThumbnailURL, mCopy.Title, mCopy.Author, "", 0, 0, nil, func() {
								a.openBrowseManga(c, srcID, mCopy)
							})
						})
					})
				})

				ui.Show(func() bool { return len(a.BrowseResults.Get()) == 0 && !a.BrowseLoading.Get() }, func() {
					ui.Column().Style(s.Padding(36, 0), s.Gap(8)).Children(func() {
						ui.Text("Select a source above or search to browse titles.").Style(sectionTitleStyle)
						ui.Text("Clicking any cover opens its detail page and chapter list.").Style(subtitleStyle)
					})
				}, nil)
			})
		})

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(0, 0, 4, 0))).Children(func() {
			pillButton(func() {
				a.BrowsePage.Update(func(p int) int {
					if p > 1 {
						return p - 1
					}
					return 1
				})
				a.fetchBrowseAsync(c)
			}, func() {
				iconEl("chevron-left", 13, cBody)
				pillLabel("Previous", cBody)
			})
			ui.Row().Style(
				s.Height(34), s.Padding(0, 14), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
				s.Background(cSurface), s.BorderWidth(1), s.BorderColor(cBorder),
			).Children(func() {
				monoDynamic(func() string { return fmt.Sprintf("Page %d", a.BrowsePage.Get()) }, 11.5, cMuted)
			})
			pillButton(func() {
				if a.BrowseHasNext.Peek() {
					a.BrowsePage.Update(func(p int) int { return p + 1 })
					a.fetchBrowseAsync(c)
				}
			}, func() {
				pillLabel("Next", cBody)
				iconEl("chevron-right", 13, cBody)
			})
		})
	})
}

func (a *App) browseSourceSupportsLatest() bool {
	id := a.SelectedSourceID.Peek()
	for _, s := range a.Sources.Peek() {
		if s.ID == id {
			return s.SupportsLatest
		}
	}
	return false
}

// openBrowseManga opens a Manga from Browse, preserving InLibrary and existing chapters if already known.
func (a *App) openBrowseManga(c *ui.Context, srcID int64, m host.Manga) {
	rec, found := a.DB.GetSeriesBySourceAndURL(srcID, m.URL)
	if !found {
		id, _ := a.DB.UpsertSeries(srcID, m, nil, nil)
		rec = store.SeriesRecord{
			ID:        id,
			SourceID:  srcID,
			URL:       m.URL,
			Title:     m.Title,
			InLibrary: false,
			Manga:     m,
		}
	} else {
		// Refresh non-empty fields from the fresh browse result without dropping chapters.
		if rec.Manga.ThumbnailURL == "" && m.ThumbnailURL != "" {
			rec.Manga.ThumbnailURL = m.ThumbnailURL
		}
	}
	a.openSeries(c, rec, RouteBrowse)
}

func (a *App) fetchBrowseAsync(c *ui.Context) {
	if a.Host == nil {
		a.ErrorMsg.Set("Extension host is not connected. Build host with ./gradlew installDist or set NANO_HOST.")
		return
	}
	srcID := a.SelectedSourceID.Peek()
	if srcID == 0 {
		a.ErrorMsg.Set("Select a source first.")
		return
	}
	mode := a.BrowseMode.Peek()
	page := a.BrowsePage.Peek()
	query := a.BrowseQuery.Peek()

	a.ErrorMsg.Set("")
	a.BrowseLoading.Set(true)

	go func() {
		ctx := context.Background()
		var res host.MangaPage
		var err error
		switch mode {
		case "latest":
			res, err = a.Host.Latest(ctx, srcID, page)
		case "search":
			res, err = a.Host.Search(ctx, srcID, page, query, nil)
		default:
			res, err = a.Host.Popular(ctx, srcID, page)
		}

		c.Post(func() {
			a.BrowseLoading.Set(false)
			if err != nil {
				a.handleError(c, err)
				return
			}
			a.BrowseResults.Set(res.Mangas)
			a.BrowseHasNext.Set(res.HasNextPage)
		})
	}()
}
