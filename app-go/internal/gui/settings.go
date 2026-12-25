package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/backup"
	"github.com/tszlznl/nanoyomi-mygo/internal/repo"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
	ysync "github.com/tszlznl/nanoyomi-mygo/internal/sync"
)

func (a *App) extensionsView(c *ui.Context) {
	installedPkgs := ui.NewMemoFunc(func() map[string]bool {
		m := make(map[string]bool)
		for _, e := range a.Extensions.Get() {
			m[e.Package] = true
		}
		return m
	}, nil)

	availableList := ui.NewMemoFunc(func() []repoEntryWithRepo {
		q := strings.ToLower(strings.TrimSpace(a.ExtSearch.Get()))
		lang := strings.ToLower(a.ExtLang.Get())
		showNSFW := a.ExtShowNSFW.Get()
		inst := installedPkgs.Get()
		all := a.AllRepoEntries.Get()
		// Fall back to single fetched RepoEntries when AllRepoEntries is not populated yet.
		if len(all) == 0 && len(a.RepoEntries.Get()) > 0 {
			all = map[string][]repo.Entry{a.ActiveRepo.Peek(): a.RepoEntries.Peek()}
		}
		var out []repoEntryWithRepo
		seen := make(map[string]bool)
		for rURL, entries := range all {
			for _, e := range entries {
				if inst[e.Pkg] || seen[e.Pkg] {
					continue
				}
				if !showNSFW && e.NSFW > 0 {
					continue
				}
				if lang != "" && strings.ToLower(e.Lang) != lang {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(e.Name), q) && !strings.Contains(strings.ToLower(e.Pkg), q) {
					continue
				}
				seen[e.Pkg] = true
				out = append(out, repoEntryWithRepo{entry: e, repoURL: rURL})
			}
		}
		sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].entry.Name) < strings.ToLower(out[j].entry.Name) })
		return out
	}, nil)

	installedList := ui.NewMemoFunc(func() []store.ExtensionRecord {
		q := strings.ToLower(strings.TrimSpace(a.ExtSearch.Get()))
		lang := strings.ToLower(a.ExtLang.Get())
		var out []store.ExtensionRecord
		for _, e := range a.Extensions.Get() {
			if q != "" && !strings.Contains(strings.ToLower(e.Name), q) && !strings.Contains(strings.ToLower(e.Package), q) {
				continue
			}
			if lang != "" && !strings.Contains(strings.ToLower(e.Package), "."+lang+".") {
				continue
			}
			out = append(out, e)
		}
		sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
		return out
	}, nil)

	extIconTile := func(name string) {
		ui.Box().Style(
			s.Width(42), s.Height(42), s.Radius(8), s.Background(cSurface),
			s.BorderWidth(1), s.BorderColor(cBorder), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		).Children(func() {
			ui.Text(firstRuneString(name)).Style(s.Font(fontSans), s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(cAccentTxt))
		})
	}

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 36, 12, 36), s.Gap(14), s.Background(cBG))).Children(func() {
		// Header: EXTENSIONS + counts + search + [Extensions | Repos] switch
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
			headingText("Extensions")
			monoDynamic(func() string {
				availTotal := 0
				for _, list := range a.AllRepoEntries.Get() {
					availTotal += len(list)
				}
				if availTotal == 0 {
					availTotal = len(a.RepoEntries.Get())
				}
				return fmt.Sprintf("%d installed · %d in %d repos", len(a.Extensions.Get()), availTotal, len(a.Repos.Get()))
			}, 11.5, cFaint)
			ui.Spacer()
			ui.Box().Style(s.Width(300)).Children(func() {
				nanoTextInput(a.ExtSearch, "Search extensions...", nil).Style(s.Width(s.Fill))
			})
			smallPillLive("Extensions", func() bool { return a.ExtensionsTab.Get() == "extensions" }, func() { a.ExtensionsTab.Set("extensions") })
			smallPillLive("Repos", func() bool { return a.ExtensionsTab.Get() == "repos" }, func() { a.ExtensionsTab.Set("repos") })
		})

		ui.Show(func() bool { return a.ExtensionsTab.Get() == "extensions" }, func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(14))).Children(func() {
				// Language chips + 18+ toggle
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					langs := []string{"", "en", "ja", "es", "pt-BR", "tr", "id", "vi", "zh", "fr", "ar", "th", "ru"}
					for _, l := range langs {
						label := l
						if label == "" {
							label = "all languages"
						}
						code := l
						smallPillLive(label, func() bool { return strings.ToLower(a.ExtLang.Get()) == strings.ToLower(code) }, func() {
							a.ExtLang.Set(code)
						})
					}
					ui.Box().Style(s.Width(10))
					smallPillLive("show 18+", func() bool { return a.ExtShowNSFW.Get() }, func() {
						a.ExtShowNSFW.Update(func(v bool) bool { return !v })
					})
				})

				ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
					ui.Text(a.ErrorMsg).Style(errorTextStyle)
				}, nil)

				ui.ScrollView().Style(scrollFillStyle).Children(func() {
					ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(18), s.Padding(0, 0, 20, 0))).Children(func() {
						// INSTALLED collapsible header
						ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Cursor(s.CursorPointer)).OnClick(func() {
							a.ExtCollapseInst.Update(func(v bool) bool { return !v })
						}).Children(func() {
							ui.Text(func() string {
								if a.ExtCollapseInst.Get() {
									return "› INSTALLED · " + fmtInt(len(installedList.Get()))
								}
								return "⌄ INSTALLED · " + fmtInt(len(installedList.Get()))
							}).Style(s.Font(fontMono), s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cMuted), s.LetterSpacing(0.6))
						})

						ui.Show(func() bool { return !a.ExtCollapseInst.Get() }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
								ui.Show(func() bool { return len(installedList.Get()) == 0 }, func() {
									ui.Text("No installed extensions yet — install from AVAILABLE below or add a repo.").Style(subtitleStyle)
								}, func() {
									ui.For(installedList, func(e store.ExtensionRecord) string { return e.Package }, func(e store.ExtensionRecord) {
										ui.Column().Style(s.Width(s.Fill)).Children(func() {
											ui.Row().Style(s.Width(s.Fill), s.Padding(9, 4), s.Align(s.Center), s.Gap(14)).Children(func() {
												extIconTile(e.Name)
												ui.Column().Style(s.Grow(1), s.Gap(4), s.MinWidth(0)).Children(func() {
													ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
														ui.Text(e.Name).Style(s.Font(fontSans), s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(cText), s.SingleLine(true))
														monoLabel("v"+e.Version, 11, cMuted)
													})
												})
												pillButton(func() {
													// Open Browse and select this extension's source when loaded.
													name := strings.ToLower(e.Name)
													for _, src := range a.Sources.Peek() {
														if strings.Contains(name, strings.ToLower(src.Name)) || strings.Contains(strings.ToLower(src.Name), name) {
															a.SelectedSourceID.Set(src.ID)
															a.BrowseMode.Set("popular")
															a.BrowsePage.Set(1)
															a.fetchBrowseAsync(c)
															break
														}
													}
													a.Route.Set(RouteBrowse)
												}, func() { pillLabel("Sources", cBody) })
												pillButton(func() {
													a.uninstallExtension(c, e)
												}, func() { pillLabel("Remove", cBody) })
											})
											ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(cRule))
										})
									})
								})
							})
						}, nil)

						// AVAILABLE collapsible header
						ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(6, 0, 0, 0), s.Cursor(s.CursorPointer)).OnClick(func() {
							a.ExtCollapseAvl.Update(func(v bool) bool { return !v })
						}).Children(func() {
							ui.Text(func() string {
								if a.ExtCollapseAvl.Get() {
									return "› AVAILABLE · " + fmtInt(len(availableList.Get()))
								}
								return "⌄ AVAILABLE · " + fmtInt(len(availableList.Get()))
							}).Style(s.Font(fontMono), s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cMuted), s.LetterSpacing(0.6))
						})

						ui.Show(func() bool { return !a.ExtCollapseAvl.Get() }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
								ui.Show(func() bool { return len(availableList.Get()) == 0 }, func() {
									ui.Column().Style(s.Padding(12, 0), s.Gap(6)).Children(func() {
										ui.Text("No matching available extensions loaded.").Style(subtitleStyle)
										ui.Text("Add a repository on the Repos tab (e.g. Keiyoushi index.min.json) to populate 1700+ extensions.").Style(subtitleStyle)
									})
								}, func() {
									ui.Box().Style(
										s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))), s.GapX(14), s.GapY(14),
									).Children(func() {
										ui.For(availableList, func(it repoEntryWithRepo) string { return it.entry.Pkg }, func(it repoEntryWithRepo) {
											ui.Row().Style(
												s.Width(s.Fill), s.Padding(12), s.Radius(8),
												s.BorderWidth(1), s.BorderColor(cBorder), s.Background(cPanelBG),
												s.Align(s.Center), s.Gap(12),
											).Children(func() {
												extIconTile(it.entry.Name)
												ui.Column().Style(s.Grow(1), s.Gap(4), s.MinWidth(0)).Children(func() {
													ui.Text(it.entry.Name).Style(s.Font(fontSans), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cText), s.SingleLine(true))
													monoLabel(it.entry.Lang+" · v"+it.entry.Version, 10.5, cMuted).Style(s.SingleLine(true))
												})
												pillButton(func() {
													a.installRepoEntryAsync(c, it.repoURL, it.entry)
												}, func() { pillLabel("Install", cAccentTxt) })
											})
										})
									})
								})
							})
						}, nil)
					})
				})
			})
		}, func() {
			a.reposTabView(c)
		})
	})
}

type repoEntryWithRepo struct {
	entry   repo.Entry
	repoURL string
}

func (a *App) reposTabView(c *ui.Context) {
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(14))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Grow(1)).Children(func() {
				nanoTextInput(a.RepoURLInput, "Add extension repository URL (index.min.json)...", nil).Style(s.Width(s.Fill))
			})
			pillButtonStyled(false, true, func() {
				u := strings.TrimSpace(a.RepoURLInput.Peek())
				if u == "" {
					a.ErrorMsg.Set("Enter an index.min.json repository URL.")
					return
				}
				if err := a.DB.SaveRepo(store.RepoRecord{URL: u, Name: u}); err != nil {
					a.ErrorMsg.Set(err.Error())
					return
				}
				repos, _ := a.DB.ListRepos()
				a.Repos.Set(repos)
				a.RepoURLInput.Set("")
				a.fetchRepoIndexAsync(c, u)
				a.fetchAllReposAsync(c)
			}, func() { pillLabel("Add repo", cOnSel) })
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Grow(1)).Children(func() {
				nanoTextInput(a.JarInput, "Or enter a local extension .jar file path...", nil).Style(s.Width(s.Fill))
			})
			pillButton(func() {
				jarPath := strings.TrimSpace(a.JarInput.Peek())
				if jarPath == "" {
					a.ErrorMsg.Set("Enter a .jar file path.")
					return
				}
				a.installExtensionFileAsync(c, jarPath)
			}, func() { pillLabel("Load local JAR", cText) })
		})

		ui.Show(func() bool { return a.ErrorMsg.Get() != "" }, func() {
			ui.Text(a.ErrorMsg).Style(errorTextStyle)
		}, nil)

		ui.ScrollView().Style(scrollFillStyle).Children(func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
				ui.For(a.Repos, func(r store.RepoRecord) string { return r.URL }, func(r store.RepoRecord) {
					ui.Row().Style(s.Width(s.Fill), s.Padding(10, 4), s.Align(s.Center), s.Gap(12)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Gap(3), s.MinWidth(0)).Children(func() {
							ui.Text(r.URL).Style(s.Font(fontSans), s.FontSize(12.5), s.TextColor(cText), s.SingleLine(true))
							monoLabel(fmt.Sprintf("%s · key %s", r.Name, shortStr(r.SigningKey, 12)), 10.5, cFaint).Style(s.SingleLine(true))
						})
						pillButton(func() {
							a.fetchRepoIndexAsync(c, r.URL)
							a.fetchAllReposAsync(c)
						}, func() { pillLabel("Fetch", cText) })
						pillButton(func() {
							if err := a.DB.DeleteRepo(r.URL); err != nil {
								a.ErrorMsg.Set(err.Error())
								return
							}
							repos, _ := a.DB.ListRepos()
							a.Repos.Set(repos)
							a.fetchAllReposAsync(c)
						}, func() { pillLabel("Delete", cBad) })
					})
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(cRule))
				})
			})
		})
	})
}

func shortStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func (a *App) installRepoEntryAsync(c *ui.Context, repoURL string, e repo.Entry) {
	go func() {
		dst, err := repo.DownloadExtension(context.Background(), repoURL, e.APK, a.Paths.ExtDir)
		if err != nil {
			a.handleError(c, err)
			return
		}
		a.installExtensionFileAsync(c, dst)
	}()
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
			m := a.AllRepoEntries.Peek()
			next := make(map[string][]repo.Entry, len(m)+1)
			for k, v := range m {
				next[k] = v
			}
			next[repoURL] = entries
			a.AllRepoEntries.Set(next)
			c.Toast(fmt.Sprintf("Fetched %d extensions", len(entries)))
		})
	}()
}

func (a *App) fetchAllReposAsync(c *ui.Context) {
	go func() {
		repos, _ := a.DB.ListRepos()
		out := make(map[string][]repo.Entry, len(repos))
		for _, r := range repos {
			if entries, err := repo.FetchIndex(context.Background(), r.URL); err == nil {
				out[r.URL] = entries
			}
		}
		c.Post(func() {
			a.AllRepoEntries.Set(out)
			a.Repos.Set(repos)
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
	c.Toast("Uninstalled: " + e.Name)
}

func (a *App) installExtensionFileAsync(c *ui.Context, jarPath string) {
	if a.Host == nil {
		a.ErrorMsg.Set("Extension host is not connected.")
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
			c.Toast(fmt.Sprintf("Loaded %s (%d sources)", info.Name, len(srcs)))
		})
	}()
}

// Settings page: left vertical category rail + right card sections, matching original Nano Settings screenshot.
func (a *App) settingsView(c *ui.Context) {
	type settingItem struct {
		id, icon, label string
	}
	cats := []settingItem{
		{"reading", "book-open", "Reading"},
		{"appearance", "layout", "Appearance"},
		{"library", "library", "Library"},
		{"downloads", "download", "Downloads & storage"},
		{"sync", "refresh", "Accounts & sync"},
		{"advanced", "sliders", "Advanced"},
	}

	setBoolSetting := func(key string, sig *ui.Signal[bool], v bool) {
		sig.Set(v)
		sv := "false"
		if v {
			sv = "true"
		}
		_ = a.DB.SetSetting(key, sv)
	}

	choicePill := func(label string, activeFn func() bool, onClick func()) {
		smallPillLive(label, activeFn, onClick)
	}

	settingsCard := func(build func()) ui.Element {
		return ui.Column().Style(
			s.Of(s.Width(s.Fill), s.Padding(20, 22), s.Gap(18), s.Radius(11), s.Background(cPanelBG), s.BorderWidth(1), s.BorderColor(cBorder)),
		).Children(build)
	}
	rowWithChoices := func(title, desc string, buildChoices func()) ui.Element {
		return ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(18)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(5), s.MinWidth(0)).Children(func() {
				ui.Text(title).Style(s.Font(fontSans), s.FontSize(13.5), s.FontWeight(s.Bold), s.TextColor(cText))
				ui.Text(desc).Style(s.Font(fontSans), s.FontSize(12), s.TextColor(cMuted), s.LineHeight(1.4))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(buildChoices)
		})
	}
	groupLabel := func(t string) ui.Element {
		return ui.Text(t).Style(s.Font(fontSans), s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(cText)).Style(s.Padding(4, 0, 0, 0))
	}

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 36, 12, 36), s.Gap(20), s.Background(cBG))).Children(func() {
		headingText("Settings")

		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Start)).Children(func() {
			// Left category rail
			ui.Column().Style(s.Width(218), s.Gap(4), s.Padding(6, 10, 0, 0), s.NoShrink(true)).Children(func() {
				for _, cat := range cats {
					c := cat
					ui.Dynamic(func() {
						on := a.SettingsTab.Get() == c.id
						bg := s.Color(cPanelBG)
						txtC := cBody
						iconC := cMuted
						if on {
							bg = cSurface
							txtC = cText
							iconC = cAccentTxt
						}
						ui.Row().Style(
							s.Width(s.Fill), s.Height(36), s.Padding(0, 12), s.Radius(8),
							s.Align(s.Center), s.Gap(10), s.Background(bg),
							s.Cursor(s.CursorPointer), s.Hover(s.Background(cHover)),
						).OnClick(func() { a.SettingsTab.Set(c.id) }).Children(func() {
							iconEl(c.icon, 15, iconC)
							ui.Text(c.label).Style(s.Font(fontSans), s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(txtC), s.SingleLine(true))
						})
					})
				}
			})

			ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(cRule)).Style(s.NoShrink(true))

			// Right content column
			ui.ScrollView().Style(s.Grow(1), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(16), s.Padding(8, 28, 24, 28))).Children(func() {
					ui.DynamicOn(a.SettingsTab.Get, func(tab string) {
						switch tab {
						case "appearance":
							ui.Text("Appearance").Style(sectionTitleStyle)
							ui.Text("How backgrounds and pages look while you read.").Style(subtitleStyle)
							groupLabel("Reader canvas")
							settingsCard(func() {
								rowWithChoices("Background theme", "Canvas color behind pages. Sepia is warm; pure black suits OLED panels.", func() {
									for _, t := range []string{BgThemeDark, BgThemeBlack, BgThemeSepia, BgThemeLight} {
										theme := t
										choicePill(theme, func() bool { return a.ReaderBgTheme.Get() == theme }, func() {
											a.ReaderBgTheme.Set(theme)
											_ = a.DB.SetSetting("reader_bg_theme", theme)
										})
									}
								})
							})
							groupLabel("Fit mode")
							settingsCard(func() {
								rowWithChoices("Default image fit", "How pages fit into the viewport when opening a chapter.", func() {
									fits := []struct{ id, label string }{
										{FitScreen, "Screen"}, {FitWidth, "Width"}, {FitHeight, "Height"}, {FitOriginal, "Original"},
									}
									for _, f := range fits {
										fit := f
										choicePill(fit.label, func() bool { return a.ReaderFitMode.Get() == fit.id }, func() {
											a.ReaderFitMode.Set(fit.id)
											_ = a.DB.SetSetting("reader_fit_mode", fit.id)
										})
									}
								})
							})
						case "library":
							ui.Text("Library").Style(sectionTitleStyle)
							ui.Text("How chapters are grouped, counted, and backed up.").Style(subtitleStyle)
							groupLabel("Spreads")
							settingsCard(func() {
								rowWithChoices("Double-page spread", "Show two pages side-by-side in LTR and RTL modes.", func() {
									choicePill("Off", func() bool { return !a.ReaderDoublePage.Get() }, func() { setBoolSetting("reader_double_page", a.ReaderDoublePage, false) })
									choicePill("On", func() bool { return a.ReaderDoublePage.Get() }, func() { setBoolSetting("reader_double_page", a.ReaderDoublePage, true) })
								})
								rowWithChoices("Cover page offset", "Treat the first page (cover) as a single page so spreads align on the right.", func() {
									choicePill("Off", func() bool { return !a.ReaderCoverOffset.Get() }, func() { setBoolSetting("reader_cover_offset", a.ReaderCoverOffset, false) })
									choicePill("On", func() bool { return a.ReaderCoverOffset.Get() }, func() { setBoolSetting("reader_cover_offset", a.ReaderCoverOffset, true) })
								})
							})
						case "downloads":
							ui.Text("Downloads & storage").Style(sectionTitleStyle)
							ui.Text("Offline CBZ storage, extension folders, and app data directory.").Style(subtitleStyle)
							groupLabel("Locations (independent from original Nano)")
							settingsCard(func() {
								monoLabel("Downloads:  "+a.Paths.DownloadsDir, 11, cBody)
								monoLabel("Extensions: "+a.Paths.ExtDir, 11, cBody)
								monoLabel("Data dir:   "+a.Paths.DataDir, 11, cBody)
							})
							settingsCard(func() {
								ui.Text("All offline chapters are standard .cbz archives named <chapter>.cbz and can be opened anywhere.").Style(subtitleStyle)
								pillButton(func() { a.refreshSeriesMetaAsync(c) }, func() { pillLabel("Rescan downloads folder", cText) })
							})
						case "sync":
							ui.Text("Accounts & sync").Style(sectionTitleStyle)
							ui.Text("AniList progress tracking, SyncYomi cloud sync, and Mihon backups.").Style(subtitleStyle)
							groupLabel("AniList tracking")
							settingsCard(func() {
								ui.Text("Paste your AniList API token to link manga and push chapter progress.").Style(subtitleStyle)
								ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.Box().Style(s.Grow(1)).Children(func() {
										nanoTextInput(a.AniListTokenInput, "AniList access token...", nil).Style(s.Width(s.Fill))
									})
									pillButton(func() {
										_ = a.DB.SetSetting("anilist_token", strings.TrimSpace(a.AniListTokenInput.Peek()))
										c.Toast("Saved AniList token")
									}, func() { pillLabel("Save token", cText) })
								})
							})
							groupLabel("SyncYomi")
							settingsCard(func() {
								ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
									ui.Box().Style(s.Grow(1)).Children(func() {
										nanoTextInput(a.SyncURLInput, "SyncYomi server URL (https://sync.example.com)", nil).Style(s.Width(s.Fill))
									})
									ui.Box().Style(s.Width(220)).Children(func() {
										nanoTextInput(a.SyncKeyInput, "API token", nil).Style(s.Width(s.Fill))
									})
								})
								ui.Row().Style(s.Gap(8)).Children(func() {
									pillButton(func() {
										_ = a.DB.SetSetting("syncyomi_url", strings.TrimSpace(a.SyncURLInput.Peek()))
										_ = a.DB.SetSetting("syncyomi_key", strings.TrimSpace(a.SyncKeyInput.Peek()))
										c.Toast("Saved SyncYomi settings")
									}, func() { pillLabel("Save", cText) })
									pillButton(func() {
										sc := ysync.NewClient(strings.TrimSpace(a.SyncURLInput.Peek()), strings.TrimSpace(a.SyncKeyInput.Peek()))
										go func() {
											err := sc.Push(context.Background(), a.DB)
											c.Post(func() {
												if err != nil {
													a.ErrorMsg.Set(err.Error())
													return
												}
												a.SyncStatus.Set("Synced just now")
												c.Toast("Pushed library to SyncYomi")
											})
										}()
									}, func() { pillLabel("Push to cloud", cText) })
									pillButtonStyled(false, true, func() {
										sc := ysync.NewClient(strings.TrimSpace(a.SyncURLInput.Peek()), strings.TrimSpace(a.SyncKeyInput.Peek()))
										go func() {
											_, err := sc.Pull(context.Background(), a.DB)
											c.Post(func() {
												if err != nil {
													a.ErrorMsg.Set(err.Error())
													return
												}
												a.refreshLibraryAsync(c)
												c.Toast("Pulled library from SyncYomi")
											})
										}()
									}, func() { pillLabel("Pull from cloud", cOnSel) })
								})
							})
							groupLabel("Mihon / Tachiyomi .tachibk backup")
							settingsCard(func() {
								ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
									ui.Box().Style(s.Grow(1)).Children(func() {
										nanoTextInput(a.TachibkPathInput, "Path to .tachibk backup file to import...", nil).Style(s.Width(s.Fill))
									})
									pillButton(func() {
										p := strings.TrimSpace(a.TachibkPathInput.Peek())
										if p == "" {
											a.ErrorMsg.Set("Enter a .tachibk file path.")
											return
										}
										a.runBackupTask(c, "Importing .tachibk...", func() (string, error) {
											n, err := backup.ImportTachibk(a.DB, p)
											if err != nil {
												return "", err
											}
											a.refreshLibraryAsync(c)
											return fmt.Sprintf("Restored %d manga", n), nil
										})
									}, func() { pillLabel("Import", cText) })
									pillButtonStyled(false, true, func() {
										a.runBackupTask(c, "Exporting .tachibk...", func() (string, error) {
											dst := filepath.Join(a.Paths.DataDir, fmt.Sprintf("nanoyomi-%s.tachibk", time.Now().Format("20060102-150405")))
											if err := backup.ExportTachibk(a.DB, dst); err != nil {
												return "", err
											}
											return "Exported: " + filepath.Base(dst), nil
										})
									}, func() { pillLabel("Export .tachibk", cOnSel) })
								})
							})
						case "advanced":
							ui.Text("Advanced").Style(sectionTitleStyle)
							ui.Text("Extension host path, runtime diagnostics, and error details.").Style(subtitleStyle)
							settingsCard(func() {
								monoLabel("Host launcher: "+a.Paths.HostLauncher, 11, cBody)
								monoLabel("Host data dir: "+a.Paths.HostDataDir, 11, cBody)
								pillButton(func() { a.HostRestart(c) }, func() { pillLabel("Restart extension host", cText) })
							})
						default:
							// "reading"
							ui.Text("Reading").Style(sectionTitleStyle)
							ui.Text("How chapters open and look while you read.").Style(subtitleStyle)
							groupLabel("Pages")
							settingsCard(func() {
								rowWithChoices("Reading mode", "How chapters open. Press V in the reader to switch between paged and vertical.", func() {
									modes := []struct{ id, label string }{
										{ReadModeLTR, "Left to right"}, {ReadModeRTL, "Right to left"}, {ReadModeVertical, "Vertical"},
									}
									for _, m := range modes {
										mode := m
										choicePill(mode.label, func() bool { return a.ReaderMode.Get() == mode.id }, func() {
											a.ReaderMode.Set(mode.id)
											_ = a.DB.SetSetting("reader_mode", mode.id)
										})
									}
								})
								ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(cBorder))
								rowWithChoices("Page spacing", "Space between side-by-side pages in double mode and between pages in vertical mode. Press G in the reader to cycle.", func() {
									gaps := []struct{ id, label string }{
										{"0", "None"}, {"6", "Small"}, {"12", "Medium"}, {"20", "Large"},
									}
									for _, g := range gaps {
										gap := g
										choicePill(gap.label, func() bool { return a.ReaderPageGap.Get() == gap.id }, func() {
											a.ReaderPageGap.Set(gap.id)
											_ = a.DB.SetSetting("reader_page_gap", gap.id)
										})
									}
								})
							})
							groupLabel("Screen")
							settingsCard(func() {
								rowWithChoices("Fullscreen reader", "Go fullscreen when a chapter opens, and back when it closes. Press F in the reader to toggle it.", func() {
									choicePill("Off", func() bool { return !a.ReaderFullscreen.Get() }, func() {
										setBoolSetting("reader_fullscreen", a.ReaderFullscreen, false)
										if w := mygo.CurrentWindow(); w != nil {
											w.SetFullScreen(false)
										}
									})
									choicePill("On", func() bool { return a.ReaderFullscreen.Get() }, func() {
										setBoolSetting("reader_fullscreen", a.ReaderFullscreen, true)
										if a.Route.Peek() == RouteReader {
											if w := mygo.CurrentWindow(); w != nil {
												w.SetFullScreen(true)
											}
										}
									})
								})
							})
						}
					})
				})
			})
		})
	})
}
