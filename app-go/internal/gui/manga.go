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

	go func() {
		prog, _ := a.DB.GetProgress(rec.ID)
		hidden, _ := a.DB.ListHiddenScanlators(rec.ID)
		c.Post(func() {
			a.ActiveProgress.Set(prog)
			a.HiddenScanlators.Set(hidden)
		})
	}()

	if len(rec.Chapters) == 0 {
		a.refreshSeriesAsync(c, rec)
	}
}

func (a *App) refreshSeriesAsync(c *ui.Context, rec store.SeriesRecord) {
	if a.Host == nil {
		a.ErrorMsg.Set("扩展宿主未连接，无法拉取漫画详情与章节")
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

		c.Post(func() {
			a.SeriesLoading.Set(false)
			a.ActiveSeries.Set(merged)
			a.refreshLibraryAsync(c)
		})
	}()
}

func (a *App) mangaView() {
	c := ui.Current()

	// Unique scanlator groups in current series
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

	// Chapters filtered by per-series hidden scanlators
	visibleChapters := ui.NewMemoFunc(func() []host.Chapter {
		return filterVisibleChapters(a.ActiveSeries.Get().Chapters, a.HiddenScanlators.Get())
	}, nil)

	ui.Column().Style(contentColStyle).Children(func() {
		ui.Row().Style(headerRowStyle).Children(func() {
			ui.Button("返回").OnClick(func() {
				a.Route.Set(a.PrevRoute.Peek())
			})
			ui.Text(func() string {
				return a.ActiveSeries.Get().Title
			}).Style(titleStyle)
			ui.Spacer()
			ui.Button("跨源迁移").OnClick(func() {
				a.openMigrate(c, a.ActiveSeries.Peek())
			})
			ui.Button("浏览器打开").OnClick(func() {
				if a.Host == nil {
					return
				}
				rec := a.ActiveSeries.Peek()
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
			})
			ui.Button("全部已读").OnClick(func() {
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
					c.Toast("已全部标记为已读")
				}
			})
			ui.Button("同步到 AniList").OnClick(func() {
				a.syncAniListManual(c)
			})
			ui.Button("刷新章节").OnClick(func() {
				a.refreshSeriesAsync(c, a.ActiveSeries.Peek())
			})
			ui.PrimaryButton(func() string {
				if a.ActiveSeries.Get().InLibrary {
					return "移出书库"
				}
				return "加入书库"
			}).OnClick(func() {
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
			})
		})

		ui.Column().Style(cardStyle).Children(func() {
			ui.Text(func() string {
				m := a.ActiveSeries.Get().Manga
				if m.Author == "" && m.Artist == "" {
					return fmt.Sprintf("源 ID: %d · URL: %s", a.ActiveSeries.Get().SourceID, m.URL)
				}
				return fmt.Sprintf("作者: %s · 画师: %s", m.Author, m.Artist)
			}).Style(subtitleStyle)
			ui.Text(func() string {
				desc := a.ActiveSeries.Get().Manga.Description
				if desc == "" {
					return "暂无简介"
				}
				return desc
			})
		})

		// Per-series scanlator filter bar
		ui.Show(func() bool { return len(scanlators.Get()) > 1 }, func() {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center))).Children(func() {
				ui.Text("汉化组筛选:").Style(subtitleStyle)
				ui.For(scanlators, func(name string) string { return name }, func(name string) {
					ui.Button(func() string {
						if a.HiddenScanlators.Get()[name] {
							return "[已隐藏] " + name
						}
						return name
					}).OnClick(func() {
						rec := a.ActiveSeries.Peek()
						cur := a.HiddenScanlators.Peek()
						nextHidden := !cur[name]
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

		ui.Show(func() bool { return a.DownloadMsg.Get() != "" }, func() {
			ui.Text(a.DownloadMsg).Style(subtitleStyle)
		}, nil)

		ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
			ui.Text(a.ErrorMsg).Style(errorTextStyle)
		}, nil)

		ui.Show(func() bool { return a.SeriesLoading.Get() }, func() {
			ui.Text("正在同步漫画详情与章节列表...").Style(subtitleStyle)
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
				ui.For(visibleChapters, func(ch host.Chapter) string { return ch.URL }, func(ch host.Chapter) {
					ui.Row().Style(cardStyle).Children(func() {
						ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
							ui.Text(ch.Name).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
							ui.Text(func() string {
								prog := a.ActiveProgress.Get()[ch.URL]
								status := "未读"
								if prog.Completed {
									status = "已读"
								} else if prog.PageIndex > 0 {
									status = fmt.Sprintf("读至第 %d 页", prog.PageIndex+1)
								}
								if ch.Scanlator != "" {
									return fmt.Sprintf("%s · %s", ch.Scanlator, status)
								}
								return status
							}).Style(subtitleStyle)
						})
						ui.Button("下载 CBZ").OnClick(func() {
							a.downloadChapterAsync(c, a.ActiveSeries.Peek(), ch)
						})
						ui.Button("阅读").OnClick(func() {
							a.openChapter(c, a.ActiveSeries.Peek(), ch)
						})
					})
				})
			})
		})
	})
}

func (a *App) downloadChapterAsync(c *ui.Context, rec store.SeriesRecord, ch host.Chapter) {
	if a.Host == nil {
		a.ErrorMsg.Set("扩展宿主未连接，无法下载章节")
		return
	}
	a.ErrorMsg.Set("")
	a.DownloadMsg.Set(fmt.Sprintf("开始下载 %s...", ch.Name))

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
					a.DownloadMsg.Set(fmt.Sprintf("正在下载 %s (%d/%d)...", ch.Name, done, total))
				})
			},
		)
		if err != nil {
			a.handleError(c, err)
			return
		}
		c.Post(func() {
			a.DownloadMsg.Set("已保存离线 CBZ: " + filepath.Base(outPath))
			c.Toast("下载完成: " + filepath.Base(outPath))
		})
	}()
}
