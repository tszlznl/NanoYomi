package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/backup"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/repo"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
	ysync "github.com/tszlznl/nanoyomi-mygo/internal/sync"
)

func (a *App) historyView() {
	c := ui.Current()

	ui.Column().Style(contentColStyle).Children(func() {
		ui.Row().Style(headerRowStyle).Children(func() {
			ui.Text("阅读历史").Style(titleStyle)
			ui.Spacer()
			ui.Button("刷新").OnClick(func() {
				a.refreshLibraryAsync(c)
			})
		})

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
				ui.Show(func() bool { return len(a.History.Get()) == 0 }, func() {
					ui.Text("暂无阅读记录。").Style(subtitleStyle)
				}, func() {
					ui.For(a.History, func(h store.HistoryEntry) string {
						return fmt.Sprintf("%d:%s", h.SeriesID, h.ChapterURL)
					}, func(h store.HistoryEntry) {
						ui.Column().Style(cardStyle).OnClick(func() {
							a.openHistoryEntry(c, h)
						}).Children(func() {
							ui.Text(h.Title).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
							ts := time.Unix(h.ReadAt, 0).Format("2006-01-02 15:04")
							ui.Text(fmt.Sprintf("第 %d 页 · %s · 点击继续阅读 · %s", h.PageIndex+1, ts, h.ChapterURL)).Style(subtitleStyle)
						})
					})
				})
			})
		})
	})
}

// openHistoryEntry opens the series/chapter from a history card and starts reading at its saved position.
// It loads DB.GetSeries (which includes non-library series) and works offline when the chapter is cached.
func (a *App) openHistoryEntry(c *ui.Context, h store.HistoryEntry) {
	a.PrevRoute.Set(RouteHistory)
	a.ErrorMsg.Set("")
	go func() {
		rec, err := a.DB.GetSeries(h.SeriesID)
		if err != nil {
			a.handleError(c, fmt.Errorf("未找到历史记录对应的漫画 (id=%d): %w", h.SeriesID, err))
			return
		}
		prog, _ := a.DB.GetProgress(rec.ID)
		hidden, _ := a.DB.ListHiddenScanlators(rec.ID)

		var target host.Chapter
		found := false
		for _, ch := range rec.Chapters {
			if ch.URL == h.ChapterURL {
				target = ch
				found = true
				break
			}
		}
		if !found {
			target = host.Chapter{
				URL:  h.ChapterURL,
				Name: h.ChapterURL,
			}
		}

		c.Post(func() {
			a.ActiveSeries.Set(rec)
			a.ActiveProgress.Set(prog)
			a.HiddenScanlators.Set(hidden)
			a.openChapter(c, rec, target)
		})
	}()
}

func (a *App) extensionsView() {
	c := ui.Current()

	ui.Column().Style(contentColStyle).Children(func() {
		ui.Row().Style(headerRowStyle).Children(func() {
			ui.Text("扩展与仓库管理").Style(titleStyle)
			ui.Spacer()
		})

		// Add extension repository (index.min.json)
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			ui.TextInput(a.RepoURLInput).Placeholder("添加 Mihon/Tachiyomi 扩展仓库 URL (index.min.json)...").Style(s.Grow(1))
			ui.Button("添加并拉取仓库").OnClick(func() {
				u := strings.TrimSpace(a.RepoURLInput.Peek())
				if u == "" {
					a.ErrorMsg.Set("请输入扩展仓库 index.min.json 地址")
					return
				}
				a.ErrorMsg.Set("")
				_ = a.DB.SaveRepo(store.RepoRecord{URL: u, Name: u})
				repos, _ := a.DB.ListRepos()
				a.Repos.Set(repos)
				a.RepoURLInput.Set("")
				a.fetchRepoIndexAsync(c, u)
			})
		})

		// Manual local .jar install
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			ui.TextInput(a.JarInput).Placeholder("或输入本地扩展 .jar 绝对路径直接校验加载...").Style(s.Grow(1))
			ui.PrimaryButton("加载本地 JAR").OnClick(func() {
				jarPath := strings.TrimSpace(a.JarInput.Peek())
				if jarPath == "" {
					a.ErrorMsg.Set("请输入扩展 .jar 文件路径")
					return
				}
				a.installExtensionFileAsync(c, jarPath)
			})
		})

		ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
			ui.Text(a.ErrorMsg).Style(errorTextStyle)
		}, nil)

		// Saved repositories list with per-repo delete button.
		ui.Show(func() bool { return len(a.Repos.Get()) > 0 }, func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4))).Children(func() {
				ui.Text("已添加仓库:").Style(subtitleStyle)
				ui.For(a.Repos, func(r store.RepoRecord) string { return r.URL }, func(r store.RepoRecord) {
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))).Children(func() {
						ui.Button(filepath.Base(filepath.Dir(r.URL)) + " — 拉取扩展列表").OnClick(func() {
							a.fetchRepoIndexAsync(c, r.URL)
						})
						ui.Button("删除仓库").OnClick(func() {
							if err := a.DB.DeleteRepo(r.URL); err != nil {
								a.ErrorMsg.Set(err.Error())
								return
							}
							repos, _ := a.DB.ListRepos()
							a.Repos.Set(repos)
							if a.ActiveRepo.Peek() == r.URL {
								a.ActiveRepo.Set("")
								a.RepoEntries.Set(nil)
							}
							c.Toast("已删除仓库: " + r.URL)
						})
					})
				})
			})
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
				ui.Text("已安装扩展").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold)))
				ui.Show(func() bool { return len(a.Extensions.Get()) == 0 }, func() {
					ui.Text("尚未安装任何扩展。").Style(subtitleStyle)
				}, func() {
					ui.For(a.Extensions, func(e store.ExtensionRecord) string { return e.Package }, func(e store.ExtensionRecord) {
						ui.Row().Style(cardStyle).Children(func() {
							ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
								ui.Text(fmt.Sprintf("%s (v%s)", e.Name, e.Version)).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
								ui.Text(fmt.Sprintf("包名: %s · 签名: %s", e.Package, e.SigningKey)).Style(subtitleStyle)
								ui.Text(e.JarPath).Style(subtitleStyle)
							})
							ui.Button("卸载扩展").OnClick(func() {
								a.uninstallExtension(c, e)
							})
						})
					})
				})

				ui.Show(func() bool { return len(a.RepoEntries.Get()) > 0 }, func() {
					ui.Text("仓库可用扩展").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold)))
					ui.For(a.RepoEntries, func(e repo.Entry) string { return e.Pkg }, func(e repo.Entry) {
						ui.Row().Style(cardStyle).Children(func() {
							ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
								ui.Text(fmt.Sprintf("%s (%s · v%s)", e.Name, e.Lang, e.Version)).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
								ui.Text(e.Pkg).Style(subtitleStyle)
							})
							ui.Button("下载并安装").OnClick(func() {
								repoURL := a.ActiveRepo.Peek()
								go func() {
									dst, err := repo.DownloadExtension(context.Background(), repoURL, e.APK, a.Paths.ExtDir)
									if err != nil {
										a.handleError(c, err)
										return
									}
									a.installExtensionFileAsync(c, dst)
								}()
							})
						})
					})
				}, nil)
			})
		})
	})
}

func (a *App) fetchRepoIndexAsync(c *ui.Context, repoURL string) {
	a.ActiveRepo.Set(repoURL)
	a.ErrorMsg.Set("")
	go func() {
		entries, err := repo.FetchIndex(context.Background(), repoURL)
		c.Post(func() {
			if err != nil {
				a.ErrorMsg.Set(err.Error())
				return
			}
			a.RepoEntries.Set(entries)
			c.Toast(fmt.Sprintf("已拉取 %d 个扩展条目", len(entries)))
		})
	}()
}

// pathInsideDir reports whether target is inside dir (used so uninstall only deletes managed JARs).
func pathInsideDir(dir, target string) bool {
	absDir, err1 := filepath.Abs(dir)
	absTarget, err2 := filepath.Abs(target)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absDir, absTarget)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (a *App) uninstallExtension(c *ui.Context, e store.ExtensionRecord) {
	if err := a.DB.DeleteExtension(e.Package); err != nil {
		a.ErrorMsg.Set(err.Error())
		return
	}
	// Only remove files managed by this app's extension directory; never delete user's arbitrary local JAR paths.
	if a.Paths.ExtDir != "" && e.JarPath != "" && pathInsideDir(a.Paths.ExtDir, e.JarPath) {
		_ = os.Remove(e.JarPath)
		_ = os.Remove(e.JarPath + ".key")
	}
	exts, _ := a.DB.ListExtensions()
	merged := a.removeExtensionSources(e.Package)
	a.Extensions.Set(exts)
	a.Sources.Set(merged)
	if !sourceInList(merged, a.SelectedSourceID.Peek()) {
		if len(merged) > 0 {
			a.SelectedSourceID.Set(merged[0].ID)
		} else {
			a.SelectedSourceID.Set(0)
		}
	}
	c.Toast("已卸载扩展: " + e.Name)
}

func (a *App) installExtensionFileAsync(c *ui.Context, jarPath string) {
	if a.Host == nil {
		a.ErrorMsg.Set("扩展宿主未连接")
		return
	}
	a.ErrorMsg.Set("")
	go func() {
		ctx := context.Background()
		info, err := a.Host.Inspect(ctx, jarPath)
		if err != nil {
			a.handleError(c, err)
			return
		}
		srcs, err := a.Host.Load(ctx, jarPath, info.SigningKey)
		if err != nil {
			a.handleError(c, err)
			return
		}
		_ = a.DB.SaveExtension(store.ExtensionRecord{
			Package:    info.Package,
			Name:       info.Name,
			Version:    info.Version,
			JarPath:    jarPath,
			SigningKey: info.SigningKey,
		})
		exts, _ := a.DB.ListExtensions()
		mergedSources := a.mergeExtensionSources(info.Package, srcs)
		c.Post(func() {
			a.Extensions.Set(exts)
			a.Sources.Set(mergedSources)
			if len(srcs) > 0 && a.SelectedSourceID.Peek() == 0 {
				a.SelectedSourceID.Set(srcs[0].ID)
			}
			a.JarInput.Set("")
			c.Toast(fmt.Sprintf("已加载扩展 %s (%d 个源)", info.Name, len(srcs)))
		})
	}()
}

func (a *App) settingsView() {
	c := ui.Current()

	ui.Column().Style(contentColStyle).Children(func() {
		ui.Text("设置").Style(titleStyle)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12))).Children(func() {
				// Reader settings
				ui.Column().Style(cardStyle).Children(func() {
					ui.Text("默认阅读方向").Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
					ui.Select(a.ReaderMode, []string{ReadModeRTL, ReadModeLTR, ReadModeVertical}).OnChange(func() {
						_ = a.DB.SetSetting("reader_mode", a.ReaderMode.Peek())
						c.Toast("已保存默认阅读方向")
					})
					ui.Checkbox(a.ReaderDoublePage, "默认开启双页并排").OnChange(func() {
						v := "false"
						if a.ReaderDoublePage.Peek() {
							v = "true"
						}
						_ = a.DB.SetSetting("reader_double_page", v)
						c.Toast("已保存双页阅读设置")
					})
				})

				// Mihon .tachibk backup & restore
				ui.Column().Style(cardStyle).Children(func() {
					ui.Text("Mihon .tachibk 备份与恢复").Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
						ui.TextInput(a.TachibkPathInput).Placeholder("输入要导入的 .tachibk 文件路径...").Style(s.Grow(1))
						ui.Button("导入 .tachibk").OnClick(func() {
							p := strings.TrimSpace(a.TachibkPathInput.Peek())
							if p == "" {
								a.ErrorMsg.Set("请输入 .tachibk 文件路径")
								return
							}
							a.runBackupTask(c, "正在导入 .tachibk…", func() (string, error) {
								n, err := backup.ImportTachibk(a.DB, p)
								if err != nil {
									return "", err
								}
								a.refreshLibraryAsync(c)
								return fmt.Sprintf("已恢复 %d 部漫画", n), nil
							})
						})
						ui.PrimaryButton("导出 .tachibk").OnClick(func() {
							a.runBackupTask(c, "正在导出 .tachibk…", func() (string, error) {
								dst := filepath.Join(a.Paths.DataDir, fmt.Sprintf("nanoyomi-%s.tachibk", time.Now().Format("20060102-150405")))
								if err := backup.ExportTachibk(a.DB, dst); err != nil {
									return "", err
								}
								return "已导出: " + filepath.Base(dst), nil
							})
						})
					})
				})

				// SyncYomi
				ui.Column().Style(cardStyle).Children(func() {
					ui.Text("SyncYomi 云同步").Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
						ui.TextInput(a.SyncURLInput).Placeholder("SyncYomi 服务地址 (例如 https://sync.example.com)").Style(s.Grow(1))
						ui.TextInput(a.SyncKeyInput).Placeholder("API Key").Style(s.Width(200))
					})
					ui.Row().Style(s.Of(s.Gap(8))).Children(func() {
						ui.Button("保存配置").OnClick(func() {
							_ = a.DB.SetSetting("syncyomi_url", strings.TrimSpace(a.SyncURLInput.Peek()))
							_ = a.DB.SetSetting("syncyomi_key", strings.TrimSpace(a.SyncKeyInput.Peek()))
							c.Toast("已保存 SyncYomi 配置")
						})
						ui.Button("推送到云端").OnClick(func() {
							sc := ysync.NewClient(a.SyncURLInput.Peek(), a.SyncKeyInput.Peek())
							go func() {
								err := sc.Push(context.Background(), a.DB)
								c.Post(func() {
									if err != nil {
										a.ErrorMsg.Set(err.Error())
										return
									}
									a.ErrorMsg.Set("")
									c.Toast("SyncYomi 推送完成")
								})
							}()
						})
						ui.PrimaryButton("从云端拉取").OnClick(func() {
							sc := ysync.NewClient(a.SyncURLInput.Peek(), a.SyncKeyInput.Peek())
							go func() {
								n, err := sc.Pull(context.Background(), a.DB)
								c.Post(func() {
									if err != nil {
										a.ErrorMsg.Set(err.Error())
										return
									}
									a.ErrorMsg.Set("")
									a.refreshLibraryAsync(c)
									c.Toast(fmt.Sprintf("SyncYomi 拉取完成，合并 %d 部漫画", n))
								})
							}()
						})
					})
				})

				// AniList tracking token
				ui.Column().Style(cardStyle).Children(func() {
					ui.Text("进度追踪 (AniList)").Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
						ui.TextInput(a.AniListTokenInput).Placeholder("AniList OAuth Access Token").Style(s.Grow(1))
						ui.Button("保存 Token").OnClick(func() {
							_ = a.DB.SetSetting("anilist_token", strings.TrimSpace(a.AniListTokenInput.Peek()))
							c.Toast("已保存 AniList Token")
						})
					})
				})

				// Runtime paths & SQLite VACUUM INTO backup
				ui.Column().Style(cardStyle).Children(func() {
					ui.Text("运行环境与路径").Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
					ui.Text(fmt.Sprintf("数据目录 (NANOMYGO_DATA，独立于原版): %s", a.Paths.DataDir)).Style(subtitleStyle)
					ui.Text(fmt.Sprintf("离线下载目录: %s", a.Paths.DownloadsDir)).Style(subtitleStyle)
					ui.Text(fmt.Sprintf("宿主路径 (NANO_HOST): %s", a.Paths.HostLauncher)).Style(subtitleStyle)
					ui.Text(fmt.Sprintf("便携模式 (portable-mygo.txt): %v", a.Paths.Portable)).Style(subtitleStyle)
					ui.Button("备份 SQLite 数据库 (VACUUM INTO)").OnClick(func() {
						a.runBackupTask(c, "正在备份 SQLite 数据库…", func() (string, error) {
							dst := filepath.Join(a.Paths.DataDir, fmt.Sprintf("library-backup-%s.db", time.Now().Format("20060102-150405")))
							if err := a.DB.Backup(dst); err != nil {
								return "", err
							}
							return "数据库备份完成: " + filepath.Base(dst), nil
						})
					})
				})

				ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
					ui.Text(a.ErrorMsg).Style(errorTextStyle)
				}, nil)
			})
		})
	})
}
