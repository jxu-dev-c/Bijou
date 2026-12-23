package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// Only the picker and results page use this group. Requests and the history
// log always use real provider IDs.
const hubVideos hub.Source = "videos"

type searchPicker struct {
	local, selected hub.Source
	input           ui.Handle
}

// A new field starts in its own scope. Changing scope in an empty field sets
// the destination for the next submission without starting a search.
func (a *app) searchScope(local hub.Source) *hub.Source {
	p := &a.hubUI.picker
	hidden := false
	switch p.selected {
	case "":
	case hubVideos:
		hidden = !slices.ContainsFunc(a.modes.shown(), longVideoMode)
	default:
		hidden = !p.selected.Supported() || a.modes.hidden[hubSourceMode(p.selected)]
	}
	if p.local != local || hidden {
		*p = searchPicker{local: local, selected: local}
	}
	return &p.selected
}

func floatingSearch(c *ui.Context) ui.Element {
	return floatGlass(c, ui.Row(c).Shrink(0).Height(panelBarH).Radius(panelBarH/2).PaddingX(8))
}

// The split library's inset fields use a focus border instead of glass.
func insetSearch(row, in ui.Element, pad float32) {
	focused := in.Focused()
	row.Height(panelBarH).Radius(8).PaddingX(pad).
		Background(onOff(focused, pal.searchFocus, pal.searchTint)).
		Border(1, onOff(focused, pal.focusBorder, pal.searchBorder))
}

// The search field owns the controls. Its caller owns the query and decides
// whether to open channel results, a video link or the shared results page.
func (a *app) scopedSearchField(c *ui.Context, row ui.Element, width float32, query *string, src *hub.Source, pickerLabel string) (in ui.Element, submitted, sourceChanged bool) {
	placeholder, label := "搜索全部来源…", "在全部来源中搜索"
	if *src == hubVideos {
		placeholder, label = "搜索长视频", "搜索长视频"
	} else if *src != "" {
		placeholder, label = "搜索…", "在 "+hubSearchName(*src)+" 里搜索"
	}
	row.Gap(4).AlignItems(ui.Center).Children(func() {
		goBtn := iconButton(c.Key("search-go"), iconSearch, iconSM, pal.muted, "搜索按钮")
		in = ui.TextInputBase(c.Key("search-in"), query).Grow(1).Shrink(1).MinWidth(0).
			Placeholder(tl(placeholder)).FontSize(13).Label(tl(label))
		submitted = (goBtn.Clicked() || in.Submitted()) && !in.Composing()
		if *query != "" && iconButton(c.Key("search-clear"), iconClose, iconXS, pal.muted, "清空搜索").Clicked() {
			*query = ""
		}
		ui.Box(c).Size(1, 16).Background(pal.hairline)
		sourceChanged = a.hubSourceSelect(c, pickerLabel, src, width < 320)
	})
	return in, submitted, sourceChanged
}

func hubSearchName(src hub.Source) string {
	if src == hubVideos {
		return "长视频"
	}
	if src == "" {
		return "全局"
	}
	return sourceLabel(hubSourceMode(src))
}

func (a *app) hubSourceSelect(c *ui.Context, label string, selected *hub.Source, compact bool) bool {
	icon := func(src hub.Source) {
		if src == "" || src == hubVideos {
			ui.Icon(c, onOff(src == hubVideos, iconPlayNow, iconGlobe)).Size(badgeSM, badgeSM).TextColor(pal.accent)
		} else {
			brandBadge(c, modeLogo(hubSourceMode(src)), badgeSM)
		}
	}
	sel := ui.SelectBase(c.Key(label), selected)
	name := hubSearchName(*selected)
	b := sel.Trigger.Label(tl(label)).Value(tl(name)).Row().Height(26).PaddingX(6).Gap(4).Radius(6).AlignItems(ui.Center)
	if compact {
		b.PaddingX(2).Gap(2)
	}
	if sel.Open() || b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		if compact {
			icon(*selected)
		} else {
			ui.Text(c, tl(name)).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
		}
		ui.Icon(c, iconChevronDown).Size(iconXS, iconXS).TextColor(pal.muted)
	})
	sel.Popup(func(panel ui.Element) {
		floatGlass(c, panel.Width(184).Margin(6, 0, 0, 0).Padding(6).Radius(20))
		ui.Scroll(c).MaxHeight(320).Children(func() {
			sources := []hub.Source{""}
			shown := a.modes.shown()
			if slices.ContainsFunc(shown, longVideoMode) {
				sources = append(sources, hubVideos)
			}
			for _, m := range shown {
				sources = append(sources, modeHubSource(m))
			}
			for _, src := range sources {
				title := hubSearchName(src)
				item := sel.Item(src).Label(tl("选择" + title)).Height(34).PaddingX(9).Gap(8).AlignItems(ui.Center).Radius(14)
				if item.Highlighted() {
					item.Background(pal.popoverHover)
				}
				item.Children(func() {
					icon(src)
					ui.Text(c, tl(title)).Grow(1).FontSize(13).TextColor(pal.text).SingleLine()
					if src == *selected {
						ui.Icon(c, iconCheck).Size(iconSM, iconSM).TextColor(pal.accent)
					}
				})
			}
		})
	})
	return b.Changed()
}

// Keep the native channel's link handling, filters and tabs for a local
// submission. All other choices use the same results page as the home field.
func (a *app) submitChannelSearch(q string) {
	local := a.currentHubSource()
	if src := *a.searchScope(local); src != local {
		a.openScopedSearch(q, src)
		return
	}
	if strings.TrimSpace(q) == "" {
		return
	}
	a.home.search = homeNone
	switch a.mode {
	case modeBili:
		a.biliSearch(q)
	case modeYouTube:
		a.ytSearch(q)
	}
}

// The folded field shows the search that produced the current list, even
// after editing a different query on another page.
func (a *app) channelQuery() string {
	if a.mode == modeBili {
		if p := a.bili.top(); p != nil && p.kind == biliPageSearch {
			return p.query
		}
	} else if p := a.yt.top(); p != nil && p.kind == ytPageSearch {
		return p.query
	}
	return ""
}

func (a *app) channelSearchField(c *ui.Context, row ui.Element, width float32) {
	local := a.currentHubSource()
	src := a.searchScope(local)
	previous := a.query
	in, submitted, changed := a.scopedSearchField(c, row, width, &a.query, src, "搜索来源")
	in.Bind(&a.videos.search)
	if *src == local {
		switch local {
		case hub.Bili:
			in.Placeholder(tl("搜索视频、番剧、UP主或粘贴 BV 号")).Label(tl("搜索"))
		case hub.YouTube:
			in.Placeholder(tl("搜索 YouTube 视频、频道或粘贴链接/ID")).Label(tl("搜索 YouTube"))
		}
	}
	if submitted || changed && strings.TrimSpace(a.query) != "" {
		a.submitChannelSearch(a.query)
	} else {
		a.searchHints(a.videos.search, in.Changed() || a.query != previous)
	}
}

// The home field has its own text. Other main-pane fields share one query.
func (a *app) searchText() *string {
	if a.hubUI.picker.local == "" {
		return &a.bijouHomeQuery
	}
	return &a.query
}

// Use the channel's existing debounce and cache even when selected from
// another field. Global searches retain that field's usual suggestions.
func (a *app) searchHints(input ui.Handle, changed bool) {
	p := &a.hubUI.picker
	p.input = input
	if !changed {
		return
	}
	src := p.selected
	if src == "" {
		src = p.local
	}
	switch src {
	case hub.Bili:
		a.ensureBili()
		a.biliSuggest()
	case hub.YouTube:
		a.ensureYT()
		a.ytSuggest()
	}
}

// All fields share the same anchored popup. A site's own field also
// includes recent searches, its hot list and the cross-site shortcut.
func (a *app) scopedSuggestions(c *ui.Context) {
	p := &a.hubUI.picker
	if !c.Focused(p.input) || p.selected == hubVideos {
		return
	}
	local := p.local.Supported() && (p.selected == p.local || p.selected == "")
	src := p.selected
	if local {
		if a.home.search != homeChannel {
			return
		}
		src = p.local
	}
	query := a.searchText()
	q := strings.TrimSpace(*query)
	var words []string
	switch src {
	case hub.Bili:
		b := a.ensureBili()
		if q == "" {
			a.biliLoadHotSearch()
			for _, h := range b.hot {
				words = append(words, h.Keyword)
			}
		} else if q == b.sugFor {
			words = b.sugs
		}
	case hub.YouTube:
		y := a.ensureYT()
		if q != "" && q == y.sugFor {
			words = y.sugs
		}
	}
	if len(words) == 0 && !(local && a.hub != nil && (q != "" || len(a.hub.Searches(1)) != 0)) {
		return
	}
	b := c.Resolve(p.input).Bounds()
	w, h := c.Size()
	width := min(w-16, max(b.W, 240))
	left, top := min(b.X, w-width-8), b.Y+b.H+14
	if a.homeTab() == homeChannel {
		anchor := c.Resolve(a.home.searchBox).Bounds()
		if anchor.W < 180 {
			return // the field is still unfolding
		}
		left, top, width = anchor.X, anchor.Y+anchor.H+6, anchor.W
	}
	pick := func(word string) {
		*query = word
		if local {
			a.submitChannelSearch(word)
		} else {
			a.openScopedSearch(word, src)
		}
	}
	panel := ui.Column(c.Key("source-hints")).Absolute().Top(top).Left(left).Width(width).Padding(7).Radius(20).ZIndex(60)
	floatGlass(c, panel).Children(func() {
		ui.Scroll(c).MaxHeight(h - top - 30).Children(func() {
			if local && q == "" {
				a.hubRecentRows(c, pick)
				if len(words) != 0 {
					ui.Text(c, tl("bilibili 热搜")).FontSize(12).FontWeight(600).TextColor(pal.muted).Margin(6, 8, 4, 8)
				}
			}
			for i, word := range words[:min(10, len(words))] {
				name := word
				if local && q == "" {
					name = biliFirstNonEmpty(a.bili.hot[i].ShowName, word)
				}
				row := ui.Row(c.Key(i)).Height(34).PaddingX(10).Gap(8).Radius(14).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(rawStr(name))
				if row.Hovered() {
					row.Background(pal.press)
				}
				row.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind != ui.InputPointerDown || ev.Button != 0 {
						return false
					}
					pick(word)
					return true
				})
				row.Children(func() {
					if q == "" {
						rawText(c, fmt.Sprint(i+1)).FontSize(12).FontWeight(700).TextColor(onOff(i < 3, pal.accent, pal.muted)).Width(16)
					} else {
						ui.Icon(c, iconSearch).Size(iconSM, iconSM).TextColor(pal.muted)
					}
					rawText(c, name).FontSize(13).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				})
			}
			if local {
				a.hubEverywhereRow(c, q)
			}
		})
	})
}
