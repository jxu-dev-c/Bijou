package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func biliFavorite(v bili.Video) hub.Item {
	it := hub.Item{Source: hub.Bili, ID: v.BVID, Ref: v.CID, Title: v.Title,
		Author: v.Owner.Name, Cover: v.Cover, Duration: v.Duration}
	if v.Owner.MID > 0 {
		it.UID = strconv.FormatInt(v.Owner.MID, 10)
	}
	return it
}

func (a *app) setFavorite(it hub.Item, on bool) {
	if err := a.favorites.Set(it, on); err != nil {
		a.toast = "无法更新收藏"
		return
	}
	a.hubUI.favorites.indices = nil
	a.toast = onOff(on, "已收藏", "已取消收藏")
}

func (a *app) watchFavorite(c *ui.Context, it hub.Item) {
	saved := a.favorites.Has(it.Source, it.ID)
	icon := onOff(saved, iconBookmarkFill, iconBookmark)
	if watchAction(c, "watch-save", icon, onOff(saved, "取消收藏", "收藏"), "收藏", saved, it.ID == "").Clicked() {
		a.setFavorite(it, !saved)
	}
}

func favoritesTitle() string {
	return onOff(uiEnglish.Load(), "Favorites", "收藏")
}

type favoritesView struct {
	open    bool
	filter  hub.Source
	query   string               // narrows this list, apart from the site searches
	indexed string               // the query indices were built for
	indices map[hub.Source][]int // rebuilt only when the table or query changes
	list    ui.ListState
}

func (a *app) openFavorites() {
	if a.favoritesOpen() {
		a.leaveLibraryPage()
		return
	}
	a.openBijouHome()
	a.hubUI.favorites = favoritesView{open: true}
}

func (a *app) favoritesOpen() bool {
	return a.bijouHomeOpen && a.hubUI.favorites.open
}

// match finds the rows that the query and the chosen source leave.
func (v *favoritesView) match(rows []hub.Favorite) []int {
	query := strings.TrimSpace(v.query)
	if v.indexed != query {
		v.indexed, v.indices, v.list = query, nil, ui.ListState{}
	}
	if v.indices == nil {
		v.indices = map[hub.Source][]int{}
		terms := strings.Fields(strings.ToLower(query))
		for i := range rows {
			if !hubItemMatches(rows[i].Item, terms) {
				continue
			}
			src := rows[i].Source
			v.indices[""] = append(v.indices[""], i)
			v.indices[src] = append(v.indices[src], i)
		}
		if query == "" && len(v.indices[v.filter]) == 0 {
			v.filter, v.list = "", ui.ListState{}
		}
	}
	// A search covers every favorite; the source chips are for browsing.
	return v.indices[onOff(query == "", v.filter, "")]
}

func (v *favoritesView) chips(c *ui.Context) {
	for _, src := range append([]hub.Source{""}, hub.Sources()...) {
		if v.indexed != "" || len(v.indices[src]) == 0 {
			continue
		}
		hubFilterChip(c, string(src), onOff(src == "", "全部", src.Label()), v.filter == src, len(v.indices[src]), func() {
			v.filter, v.list = src, ui.ListState{}
		})
	}
	ui.Spacer(c)
	ui.Text(c, tl("最近收藏")).FontSize(12).TextColor(pal.muted).SingleLine()
}

func (a *app) favoritesBody(c *ui.Context, w float32) {
	ui.Column(c.Key("favorites")).Grow(1).MinHeight(0).PaddingStart(a.pageLeft()).Children(func() {
		rows, err := a.favorites.List()
		if len(rows) == 0 {
			ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
				ui.Icon(c, iconBookmark).Size(iconDisplay, iconDisplay).TextColor(pal.faint)
				ui.Text(c, tl(onOff(err != nil, "无法读取收藏", "暂无收藏"))).FontSize(17).FontWeight(600).TextColor(pal.strong)
				if err == nil {
					ui.Text(c, tl("点击视频下方的「收藏」，就能在这里找到它。")).FontSize(13).TextColor(pal.muted)
				}
			})
			return
		}
		v := &a.hubUI.favorites
		indices := v.match(rows)
		ui.Row(c.Key("favorites-filters")).Height(56).PaddingX(pageGridInset(w)).Gap(6).AlignItems(ui.Center).Children(func() {
			v.chips(c)
		})
		if len(indices) == 0 {
			ui.Text(c, tl("没有匹配的收藏")).FontSize(14).FontWeight(600).TextColor(pal.muted).Padding(20, pageGridInset(w))
			return
		}
		videoPageGrid(w).list(c, "favorites-grid", &v.list, len(indices), func(i int) ui.Element {
			it := rows[indices[i]].Item
			a.hubEnsure(it.Source)
			return ui.Row(c.Key(it.Key())).AlignItems(ui.Start).Children(func() {
				a.videoCard(c.Key("card"), it)
				remove := iconButton(c.Key("remove"), iconClose, iconSM, white, "取消收藏").
					Absolute().Top(8).Right(8).Radius(16).Tooltip(tl("取消收藏"))
				remove.Background(onOff(remove.Hovered(), pal.accent, ui.RGBA(0, 0, 0, 0.64)))
				if remove.Clicked() {
					a.setFavorite(it, false)
				}
			})
		}, nil, nil)
	})
}
