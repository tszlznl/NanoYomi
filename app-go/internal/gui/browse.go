package gui

import (
	"context"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func (a *App) browseView() {
	c := ui.Current()

	ui.Column().Style(contentColStyle).Children(func() {
		ui.Row().Style(headerRowStyle).Children(func() {
			ui.Text("浏览扩展源").Style(titleStyle)
			ui.Spacer()
			ui.Button("热门").OnClick(func() {
				a.BrowseMode.Set("popular")
				a.BrowsePage.Set(1)
				a.fetchBrowseAsync(c)
			})
			ui.Button("最新").OnClick(func() {
				a.BrowseMode.Set("latest")
				a.BrowsePage.Set(1)
				a.fetchBrowseAsync(c)
			})
		})

		// Source selector bar
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))).Children(func() {
			ui.Show(func() bool { return len(a.Sources.Get()) == 0 }, func() {
				ui.Text("尚未加载任何扩展源，请先前往“扩展”页面加载 .jar").Style(subtitleStyle)
			}, func() {
				ui.For(a.Sources, func(src host.SourceInfo) int64 { return src.ID }, func(src host.SourceInfo) {
					ui.Button(fmt.Sprintf("%s (%s)", src.Name, src.Lang)).OnClick(func() {
						a.SelectedSourceID.Set(src.ID)
						a.BrowsePage.Set(1)
						a.fetchBrowseAsync(c)
					})
				})
			})
		})

		// Search input row
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			ui.TextInput(a.BrowseQuery).Placeholder("输入漫画关键词搜索...").OnSubmit(func() {
				a.BrowseMode.Set("search")
				a.BrowsePage.Set(1)
				a.fetchBrowseAsync(c)
			}).Style(s.Grow(1))
			ui.PrimaryButton("搜索").OnClick(func() {
				a.BrowseMode.Set("search")
				a.BrowsePage.Set(1)
				a.fetchBrowseAsync(c)
			})
		})

		ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
			ui.Text(a.ErrorMsg).Style(errorTextStyle)
		}, nil)

		ui.Show(func() bool { return a.BrowseLoading.Get() }, func() {
			ui.Text("正在通过 JVM 宿主拉取列表...").Style(subtitleStyle)
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
				ui.For(a.BrowseResults, func(m host.Manga) string { return m.URL }, func(m host.Manga) {
					ui.Row().Style(cardStyle).Children(func() {
						ui.Column().Style(s.Of(s.Grow(1), s.Gap(4))).Children(func() {
							ui.Text(m.Title).Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold)))
							ui.Text(m.URL).Style(subtitleStyle)
						})
						ui.Button("详情").OnClick(func() {
							srcID := a.SelectedSourceID.Peek()
							id, _ := a.DB.UpsertSeries(srcID, m, nil, nil)
							a.openSeries(c, store.SeriesRecord{
								ID:       id,
								SourceID: srcID,
								URL:      m.URL,
								Title:    m.Title,
								Manga:    m,
							}, RouteBrowse)
						})
					})
				})
			})
		})

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Button("上一页").Disabled(func() bool { return a.BrowsePage.Get() <= 1 }).OnClick(func() {
				a.BrowsePage.Update(func(p int) int {
					if p > 1 {
						return p - 1
					}
					return 1
				})
				a.fetchBrowseAsync(c)
			})
			ui.Textf("第 %d 页", a.BrowsePage).Style(subtitleStyle)
			ui.Button("下一页").Disabled(func() bool { return !a.BrowseHasNext.Get() }).OnClick(func() {
				a.BrowsePage.Update(func(p int) int { return p + 1 })
				a.fetchBrowseAsync(c)
			})
		})
	})
}

func (a *App) fetchBrowseAsync(c *ui.Context) {
	if a.Host == nil {
		a.ErrorMsg.Set("扩展宿主未连接，请检查 NANO_HOST 路径并先运行 ./gradlew installDist")
		return
	}
	srcID := a.SelectedSourceID.Peek()
	if srcID == 0 {
		a.ErrorMsg.Set("请先选择一个扩展源")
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
