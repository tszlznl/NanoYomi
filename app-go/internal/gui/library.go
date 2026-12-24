package gui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func (a *App) libraryView() {
	c := ui.Current()

	filtered := ui.NewMemoFunc(func() []store.SeriesRecord {
		q := strings.ToLower(strings.TrimSpace(a.LibraryQuery.Get()))
		all := a.Library.Get()
		if q == "" {
			return all
		}
		var out []store.SeriesRecord
		for _, rec := range all {
			if strings.Contains(strings.ToLower(rec.Title), q) {
				out = append(out, rec)
			}
		}
		return out
	}, nil)

	ui.Column().Style(contentColStyle).Children(func() {
		ui.Row().Style(headerRowStyle).Children(func() {
			ui.Text("书库").Style(titleStyle)
			ui.Spacer()
			ui.TextInput(a.LibraryQuery).Placeholder("筛选书库...").Style(s.Width(240))
			ui.Button("刷新").OnClick(func() {
				a.refreshLibraryAsync(c)
			})
		})

		ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
			ui.Text(a.ErrorMsg).Style(errorTextStyle)
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
				ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
					ui.Text("书库为空。请先在“扩展”中加载本地 .jar 扩展，再到“浏览”添加漫画。").Style(subtitleStyle)
				}, func() {
					ui.For(filtered, func(r store.SeriesRecord) int64 { return r.ID }, func(rec store.SeriesRecord) {
						ui.Row().Style(cardStyle).Children(func() {
							ui.Column().Style(s.Of(s.Grow(1), s.Gap(4))).Children(func() {
								ui.Text(rec.Title).Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold)))
								ui.Text(fmt.Sprintf("源 ID: %d · 章节: %d · 未读: %d", rec.SourceID, len(rec.Chapters), rec.UnreadCount)).Style(subtitleStyle)
							})
							ui.PrimaryButton("查看").OnClick(func() {
								a.openSeries(c, rec, RouteLibrary)
							})
						})
					})
				})
			})
		})
	})
}
