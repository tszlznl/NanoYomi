package gui

import (
	"context"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

// MigrationCandidate pairs a target source with a matched manga result.
type MigrationCandidate struct {
	Source host.SourceInfo
	Manga  host.Manga
}

func (a *App) openMigrate(c *ui.Context, rec store.SeriesRecord) {
	a.MigrateResults.Set(nil)
	a.MigrateLoading.Set(true)
	a.ErrorMsg.Set("")
	a.Route.Set(RouteMigrate)

	if a.Host == nil {
		a.MigrateLoading.Set(false)
		a.ErrorMsg.Set("扩展宿主未连接，无法搜索迁移目标源")
		return
	}

	sources := a.Sources.Peek()
	go func() {
		ctx := context.Background()
		var candidates []MigrationCandidate
		for _, src := range sources {
			if src.ID == rec.SourceID {
				continue
			}
			page, err := a.Host.Search(ctx, src.ID, 1, rec.Title, nil)
			if err != nil {
				continue
			}
			limit := len(page.Mangas)
			if limit > 3 {
				limit = 3
			}
			for i := 0; i < limit; i++ {
				candidates = append(candidates, MigrationCandidate{
					Source: src,
					Manga:  page.Mangas[i],
				})
			}
		}

		c.Post(func() {
			a.MigrateLoading.Set(false)
			a.MigrateResults.Set(candidates)
		})
	}()
}

func (a *App) migrateView() {
	c := ui.Current()

	ui.Column().Style(contentColStyle).Children(func() {
		ui.Row().Style(headerRowStyle).Children(func() {
			ui.Button("返回详情").OnClick(func() {
				a.Route.Set(RouteManga)
			})
			ui.Text(func() string {
				return "跨源迁移 — " + a.ActiveSeries.Get().Title
			}).Style(titleStyle)
			ui.Spacer()
		})

		ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
			ui.Text(a.ErrorMsg).Style(errorTextStyle)
		}, nil)

		ui.Show(func() bool { return a.MigrateLoading.Get() }, func() {
			ui.Text("正在其他已加载扩展源中搜索同名漫画...").Style(subtitleStyle)
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
				ui.Show(func() bool { return !a.MigrateLoading.Get() && len(a.MigrateResults.Get()) == 0 }, func() {
					ui.Text("未在其他扩展源找到匹配项，请先在“扩展”中加载更多源。").Style(subtitleStyle)
				}, func() {
					ui.For(a.MigrateResults, func(mc MigrationCandidate) string {
						return fmt.Sprintf("%d:%s", mc.Source.ID, mc.Manga.URL)
					}, func(mc MigrationCandidate) {
						ui.Row().Style(cardStyle).Children(func() {
							ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
								ui.Text(mc.Manga.Title).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
								ui.Text(fmt.Sprintf("目标源: %s (%s) · %s", mc.Source.Name, mc.Source.Lang, mc.Manga.URL)).Style(subtitleStyle)
							})
							ui.PrimaryButton("迁移到此源").OnClick(func() {
								a.executeMigrationAsync(c, a.ActiveSeries.Peek(), mc)
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) executeMigrationAsync(c *ui.Context, oldRec store.SeriesRecord, target MigrationCandidate) {
	if a.Host == nil {
		return
	}
	a.MigrateLoading.Set(true)
	a.ErrorMsg.Set("")

	go func() {
		ctx := context.Background()
		upd, err := a.Host.Update(ctx, target.Source.ID, target.Manga, nil, true, true)
		if err != nil {
			c.Post(func() { a.MigrateLoading.Set(false) })
			a.handleError(c, err)
			return
		}

		newManga := target.Manga
		if upd.Manga != nil {
			newManga = *upd.Manga
		}
		inLib := true
		newID, err := a.DB.UpsertSeries(target.Source.ID, newManga, upd.Chapters, &inLib)
		if err != nil {
			a.handleError(c, err)
			return
		}

		// Transfer completed status by matching chapter number where available.
		oldProg, _ := a.DB.GetProgress(oldRec.ID)
		completedNums := make(map[float64]bool)
		for _, ch := range oldRec.Chapters {
			if p, ok := oldProg[ch.URL]; ok && p.Completed && ch.ChapterNumber > 0 {
				completedNums[ch.ChapterNumber] = true
			}
		}
		for _, ch := range upd.Chapters {
			if ch.ChapterNumber > 0 && completedNums[ch.ChapterNumber] {
				_ = a.DB.SaveProgress(newID, ch.URL, 0, true)
			}
		}

		// Remove old series from library while retaining its record.
		outLib := false
		_, _ = a.DB.UpsertSeries(oldRec.SourceID, oldRec.Manga, nil, &outLib)

		migrated := store.SeriesRecord{
			ID:        newID,
			SourceID:  target.Source.ID,
			URL:       newManga.URL,
			Title:     newManga.Title,
			InLibrary: true,
			Manga:     newManga,
			Chapters:  upd.Chapters,
		}

		c.Post(func() {
			a.MigrateLoading.Set(false)
			a.refreshLibraryAsync(c)
			a.openSeries(c, migrated, RouteLibrary)
			c.Toast("已迁移至 " + target.Source.Name)
		})
	}()
}
