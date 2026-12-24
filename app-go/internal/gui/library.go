package gui

import (
	"fmt"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func (a *App) libraryView(c *ui.Context) {
	filtered := ui.NewMemoFunc(func() []store.SeriesRecord {
		q := strings.ToLower(strings.TrimSpace(a.LibraryQuery.Get()))
		f := a.LibFilter.Get()
		all := a.Library.Get()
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
		switch a.LibSort.Get() {
		case "title":
			sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
		case "unread":
			sort.Slice(out, func(i, j int) bool { return out[i].UnreadCount > out[j].UnreadCount })
		}
		return out
	}, nil)

	continueShelf := ui.NewMemoFunc(func() []store.HistoryEntry {
		hist := a.History.Get()
		seen := make(map[int64]bool)
		var out []store.HistoryEntry
		for _, h := range hist {
			if !seen[h.SeriesID] {
				seen[h.SeriesID] = true
				out = append(out, h)
				if len(out) >= 5 {
					break
				}
			}
		}
		return out
	}, nil)

	fracFor := func(rec store.SeriesRecord) float64 {
		if len(rec.Chapters) == 0 {
			return 0
		}
		done := len(rec.Chapters) - rec.UnreadCount
		return float64(done) / float64(len(rec.Chapters))
	}

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 36, 12, 36), s.Gap(14), s.Background(cBG))).Children(func() {
		// Header row: LIBRARY + count mono + check button / refresh on right
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
			headingText("LIBRARY")
			monoDynamic(func() string { return fmtInt(len(a.Library.Get())) + " series" }, 11.5, cFaint)
			ui.Spacer()
			ui.Box().Style(s.Width(280)).Children(func() {
				nanoTextInput(a.LibraryQuery, "Filter library...", nil).Style(s.Width(s.Fill))
			})
			pillButton(func() { a.refreshLibraryAsync(c) }, func() {
				iconEl("refresh", 13, cText)
				pillLabel("Refresh", cText)
			})
		})

		// Filter & sort toolbar
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("EVERYTHING").Style(s.Font(fontSans), s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(cText), s.LetterSpacing(1))
			ui.Box().Style(s.Width(12))
			smallPillLive("All", func() bool { return a.LibFilter.Get() == "all" }, func() { a.LibFilter.Set("all") })
			smallPillLive("New", func() bool { return a.LibFilter.Get() == "new" }, func() { a.LibFilter.Set("new") })
			smallPillLive("Done", func() bool { return a.LibFilter.Get() == "done" }, func() { a.LibFilter.Set("done") })
			ui.Spacer()
			monoLabel("Sort:", 11, cFaint)
			smallPillLive("Recent", func() bool { return a.LibSort.Get() == "last" }, func() { a.LibSort.Set("last") })
			smallPillLive("Title", func() bool { return a.LibSort.Get() == "title" }, func() { a.LibSort.Set("title") })
			smallPillLive("Unread", func() bool { return a.LibSort.Get() == "unread" }, func() { a.LibSort.Set("unread") })
		})

		ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
			ui.Text(a.ErrorMsg).Style(errorTextStyle)
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(20), s.Padding(0, 0, 20, 0))).Children(func() {
				// CONTINUE READING shelf (matches original library.rs section)
				ui.Show(func() bool {
					return len(continueShelf.Get()) > 0 && a.LibFilter.Get() == "all" && a.LibraryQuery.Get() == ""
				}, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						ui.Text("CONTINUE READING").Style(s.Font(fontSans), s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(cMuted), s.LetterSpacing(1.2))
						ui.Row().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
							ui.For(continueShelf, func(h store.HistoryEntry) string { return fmt.Sprintf("%d:%s", h.SeriesID, h.ChapterURL) }, func(h store.HistoryEntry) {
								ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
									title := h.Title
									if m, ok := a.SeriesMeta.Peek()[h.SeriesID]; ok && m.Title != "" {
										title = m.Title
									}
									chName := chapterDisplayName(a.SeriesMeta.Peek()[h.SeriesID], h.ChapterURL)
									sub := chName
									a.coverCardCell(h.SourceID, seriesThumb(a.SeriesMeta.Peek()[h.SeriesID], h.Title), title, sub, "p."+fmtInt(h.PageIndex+1)+" · "+relativeAgo(h.ReadAt), 0, 0, nil, func() {
										a.openHistoryEntry(c, h)
									})
								})
							})
						})
					})
				}, nil)

				ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
					ui.Column().Style(s.Padding(40, 0), s.Gap(8)).Children(func() {
						ui.Text("Your library is empty.").Style(sectionTitleStyle)
						ui.Text("Pick a source in the sidebar or press Ctrl K to browse and add manga to your library.").Style(subtitleStyle)
					})
				}, func() {
					ui.Box().Style(
						s.Width(s.Fill),
						s.Columns(s.Repeat(5, s.Fr(1))),
						s.GapX(18), s.GapY(22),
					).Children(func() {
						ui.For(filtered, func(r store.SeriesRecord) int64 { return r.ID }, func(rec store.SeriesRecord) {
							frac := fracFor(rec)
							recCopy := rec
							a.coverCardCell(rec.SourceID, rec.Manga.ThumbnailURL, rec.Title, chapterProgressLabel(rec), "", rec.UnreadCount, frac, nil, func() {
								a.openSeries(c, recCopy, RouteLibrary)
							})
						})
					})
				})
			})
		})
	})
}

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func seriesThumb(rec store.SeriesRecord, _ string) string {
	return rec.Manga.ThumbnailURL
}

func chapterDisplayName(rec store.SeriesRecord, chURL string) string {
	for _, ch := range rec.Chapters {
		if ch.URL == chURL {
			return ch.Name
		}
	}
	return chURL
}

func chapterProgressLabel(rec store.SeriesRecord) string {
	if len(rec.Chapters) == 0 {
		return "No chapters yet"
	}
	return rec.Chapters[0].Name
}
