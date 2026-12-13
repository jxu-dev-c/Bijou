package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

type collectFolderChoice struct {
	folder  dy.CollectFolder
	checked bool
}

type collectFolderMenu struct {
	slot                   *slot
	hoverUntil, leaveUntil time.Time
	hoverUsed, hint        bool
	loading, saving        bool
	choices                []collectFolderChoice
	loadErr                error
	saveError              string
	scroll                 ui.ScrollState
	creating               bool
	name                   string
	public                 bool
	createError            string
}

func (a *app) collectFolderPicker(c *ui.Context, anchor ui.Element, s *slot, active bool) {
	if a.hasPage(pageCollectFolders) {
		return
	}
	if !active || a.onPage(pageShare) || a.moreOpen || a.onPage(pageLogin) {
		a.collectFolders = nil
		return
	}
	onAnchor := anchor.Hovered()
	m := a.collectFolders
	if m == nil {
		if !onAnchor || s.saving {
			return
		}
		m = &collectFolderMenu{slot: s}
		a.collectFolders = m
	}
	now := c.Now()
	if !onAnchor {
		m.hoverUntil, m.hoverUsed = time.Time{}, false
	} else if !m.hint && !m.hoverUsed && !m.saving && !m.creating && !s.saving {
		if m.hoverUntil.IsZero() {
			m.hoverUntil = now.Add(600 * time.Millisecond)
		}
		if wait := m.hoverUntil.Sub(now); wait > 0 {
			c.After(wait)
		} else {
			m.hint, m.hoverUsed = true, true
		}
	}

	// Hover offers the chooser without navigating away from the video.
	// A click on the star itself still toggles the favorite directly.
	hint := ui.PopoverBase(c.Key("collect-folders-hint"), anchor, &m.hint, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorCenter, ui.AnchorRight).Margin(0, 12, 0, 0).
			Padding(4).Radius(10).Background(vid.popover).Border(1, vid.hairline)
		if menuItem(c, iconFolder, "选择收藏夹").Clicked() {
			a.collectFolders = &collectFolderMenu{slot: s, hoverUsed: true}
			a.pushPage(pageCollectFolders)
		}
	})
	if !m.hint || onAnchor || hint.Hovered() {
		m.leaveUntil = time.Time{}
	} else if m.leaveUntil.IsZero() {
		m.leaveUntil = now.Add(240 * time.Millisecond)
		c.After(m.leaveUntil.Sub(now))
	} else if wait := m.leaveUntil.Sub(now); wait > 0 {
		c.After(wait)
	} else {
		m.hint = false
		c.Invalidate()
	}
}

func (a *app) loadCollectFolders(m *collectFolderMenu) {
	m.loading = true
	client := a.c
	go func() {
		folders, err := client.CollectFolders()
		a.post(func() {
			m.loading, m.loadErr = false, err
			m.choices = make([]collectFolderChoice, len(folders))
			for i, folder := range folders {
				m.choices[i].folder = folder
			}
		})
	}()
}

func (a *app) collectFoldersDialog(c *ui.Context) {
	m := a.collectFolders
	if a.onPage(pageNewCollectFolder) {
		a.actionDialog(c, "new-collect-folder", "新建收藏夹", 360, func() {
			a.collectFolderCreateForm(c, m)
		})
		return
	}
	s := m.slot
	if a.signedIn && !m.loading && m.choices == nil {
		a.loadCollectFolders(m)
	}
	a.actionDialog(c, "collect-folders", "选择收藏夹", 360, func() {
		if !a.signedIn || errors.Is(m.loadErr, dy.ErrNeedLogin) {
			if ui.Button(c.Key("login"), tl("登录抖音后选择收藏夹")).Clicked() {
				m.choices, m.loadErr = nil, nil
				if a.signedIn {
					a.recheckLogin("读取收藏夹")
				} else {
					a.openActiveLogin()
				}
			}
			return
		}
		switch {
		case m.loading:
			ui.Text(c, tl("正在读取收藏夹…")).FontSize(13).TextColor(pal.muted)
		case m.loadErr != nil:
			ui.Text(c, tl("读取收藏夹失败")).FontSize(13).TextColor(pal.muted)
			if ui.Button(c.Key("retry"), tl("重试")).Clicked() {
				a.loadCollectFolders(m)
			}
			return
		case len(m.choices) == 0:
			ui.Text(c, tl("还没有自建收藏夹")).FontSize(13).TextColor(pal.muted)
		default:
			ui.Scroll(c.Key("folders")).TrackScroll(&m.scroll).MaxHeight(260).Shrink(1).MinHeight(0).Gap(4).FocusGroup(ui.Vertical).Children(func() {
				for i := range m.choices {
					a.collectFolderRow(c, &m.choices[i], m.saving || s.saving)
				}
			})
		}
		if m.saveError != "" {
			ui.Text(c, tl(m.saveError)).FontSize(12).TextColor(pal.text).MaxLines(2)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			busy := m.loading || m.saving || m.creating
			if ui.Button(c.Key("new"), tl("新建")).Height(36).Disabled(busy).Clicked() {
				m.name, m.public, m.createError = "", true, ""
				a.pushPage(pageNewCollectFolder)
			}
			ui.Column(c).Grow(1).Children(func() {
				selected := m.selected()
				if collectFolderSubmit(c.Key("save"), onOff(m.saving, "保存中…", "保存"),
					busy || s.saving || len(selected) == 0 && s.v.Saved) {
					a.collectInto(m, selected)
				}
			})
		})
	})
}

func (a *app) collectFolderRow(c *ui.Context, choice *collectFolderChoice, disabled bool) {
	f := choice.folder
	row := ui.CheckboxBase(c.Key(f.ID), &choice.checked).Label(tl(f.Name)).Disabled(disabled).
		Height(40).PaddingX(8).Gap(8).Radius(7).AlignItems(ui.Center)
	row.Background(onOff(row.Hovered() || row.FocusVisible(), pal.press, pal.raised)).Children(func() {
		ui.Box(c).Size(26, 26).Radius(5).Clip().Background(pal.hover).Center().Children(func() {
			if len(f.Cover.URLs) != 0 {
				if cover := a.img.getSized(f.Cover.URLs[0], thumbEdge); cover != nil {
					ui.Image(c, cover).Fill().Fit(ui.Cover)
					return
				}
			}
			ui.Icon(c, iconFolder).Size(iconMD, iconMD).TextColor(pal.muted)
		})
		ui.Text(c, tl(f.Name)).FontSize(13).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		ink := onOff(choice.checked, pal.accent, pal.muted)
		ui.Box(c).Size(17, 17).Radius(4).Center().Border(1, ink).Background(onOff(choice.checked, ink, ui.Transparent)).Children(func() {
			if choice.checked {
				ui.Icon(c, iconCheck).Size(iconXS, iconXS).TextColor(white)
			}
		})
	})
}

func (m *collectFolderMenu) selected() []dy.CollectFolder {
	var folders []dy.CollectFolder
	for _, choice := range m.choices {
		if choice.checked {
			folders = append(folders, choice.folder)
		}
	}
	return folders
}

func collectFolderSubmit(c *ui.Context, label string, disabled bool) bool {
	b := ui.ButtonBase(c).Label(tl(label)).Disabled(disabled).Height(36).Radius(8).Center().
		Background(onOff(disabled, pal.raised, pal.accent))
	b.Children(func() {
		ui.Text(c, tl(label)).FontSize(13).FontWeight(600).TextColor(onOff(disabled, pal.muted, white))
	})
	return b.Clicked()
}

func (a *app) collectFolderCreateForm(c *ui.Context, m *collectFolderMenu) {
	ui.TextInputBase(c.Key("folder-name"), &m.name).AutoFocus().Disabled(m.creating).
		Label(tl("收藏夹名称")).Placeholder(tl("输入收藏夹名称（最多 15 个字）")).MaxLength(15).
		Height(36).PaddingX(8).Radius(7).Background(pal.raised).TextColor(pal.text).PlaceholderColor(pal.muted)
	ui.Row(c).Height(32).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("设置为公开")).Grow(1).FontSize(13).TextColor(pal.text)
		ui.Switch(c.Key("folder-public"), &m.public).Label(tl("公开收藏夹开关")).Disabled(m.creating)
	})
	if m.createError != "" {
		ui.Text(c, tl(m.createError)).FontSize(12).TextColor(pal.text).MaxLines(2)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Button(c.Key("cancel"), tl("取消")).Disabled(m.creating).Clicked() {
			a.dropPage(pageNewCollectFolder)
		}
		ui.Column(c).Grow(1).Children(func() {
			name := strings.TrimSpace(m.name)
			if !collectFolderSubmit(c.Key("create"), onOff(m.creating, "创建中…", "确认新建"), name == "" || m.creating) {
				return
			}
			m.creating, m.createError = true, ""
			client, public := a.c, m.public
			go func() {
				folder, err := client.CreateCollectFolder(name, public)
				a.post(func() {
					m.creating = false
					if err != nil {
						m.createError = "创建失败，请返回收藏夹列表确认后再试"
						if errors.Is(err, dy.ErrNeedLogin) {
							a.recheckLogin("新建收藏夹")
						}
						a.verifyPassport(err, func([]byte) {
							a.toast = "收藏夹已更新"
							if a.collectFolders == m {
								a.dropPage(pageNewCollectFolder)
								a.loadCollectFolders(m)
							}
						})
						return
					}
					m.choices = append([]collectFolderChoice{{folder: folder, checked: true}}, m.choices...)
					m.loadErr = nil
					if a.collectFolders == m {
						a.dropPage(pageNewCollectFolder)
					}
				})
			}()
		})
	})
}

// collectJob is a save of a post into folders: the full selection ids sent
// with each, the first folder not tried yet, and what came of those tried.
type collectJob struct {
	folders []dy.CollectFolder
	ids     []string
	next    int
	added   int
	failed  []string
}

func (a *app) collectInto(m *collectFolderMenu, folders []dy.CollectFolder) {
	ids := make([]string, len(folders))
	for i, folder := range folders {
		ids[i] = folder.ID
	}
	a.collectRun(m, collectJob{folders: folders, ids: ids})
}

// collectRun saves m's post, when not saved yet, and puts it in job's folders
// from job.next on. A write Douyin holds for identity verification stops
// it; once verified, that write lands and collectRun goes on from the next.
func (a *app) collectRun(m *collectFolderMenu, job collectJob) {
	s := m.slot
	if s.saving {
		return
	}
	s.saving, m.saving, m.saveError = true, true, ""
	client, v := a.c, s.v
	go func() {
		saved := v.Saved
		var saveErr, folderErr error
		if !saved {
			saveErr = client.SetSaved(v.ID, v.AwemeType, true)
			saved = saveErr == nil
		}
		if saved {
			for ; job.next < len(job.folders); job.next++ {
				folder := job.folders[job.next]
				if !errors.Is(folderErr, dy.ErrNeedLogin) {
					folderErr = client.PutInCollectFolder(v.ID, folder, job.ids)
				}
				if errors.Is(folderErr, dy.ErrVerifyPassport) {
					break
				}
				if folderErr != nil {
					job.failed = append(job.failed, folder.Name)
				} else {
					job.added++
				}
			}
		}
		folders, added, failed := job.folders, job.added, job.failed
		held := saveErr
		if held == nil {
			held = folderErr
		}
		a.post(func() {
			s.saving, m.saving = false, false
			if saved && !v.Saved {
				s.v.Saved = true
				s.v.Collects++
			}
			switch {
			case errors.Is(saveErr, dy.ErrNeedLogin) || errors.Is(folderErr, dy.ErrNeedLogin):
				a.recheckLogin("保存收藏夹")
			case a.verifyPassport(held, func([]byte) {
				if saveErr != nil { // the save landed
					s.v.Saved = true
					s.v.Collects++
				} else { // folders[job.next] landed
					job.next, job.added = job.next+1, job.added+1
				}
				a.collectRun(m, job)
			}):
				m.saveError = held.Error()
			case saveErr != nil:
				m.saveError = "收藏没成功，可以重试"
			case len(failed) > 0:
				m.saveError = "作品已收藏，未能加入「" + strings.Join(failed, "、") + "」"
				if added > 0 {
					m.saveError = fmt.Sprintf("已加入 %d 个收藏夹，未能加入「%s」", added, strings.Join(failed, "、"))
				}
			default:
				if a.collectFolders == m {
					a.dropPage(pageCollectFolders)
				}
				switch len(folders) {
				case 0:
					a.toast = "已收藏"
				case 1:
					a.toast = "已收藏到「" + folders[0].Name + "」"
				default:
					a.toast = fmt.Sprintf("已收藏到 %d 个收藏夹", added)
				}
			}
			if (!a.onPage(pageCollectFolders) || a.collectFolders != m) && m.saveError != "" {
				a.toast = m.saveError
			}
		})
	}()
}
