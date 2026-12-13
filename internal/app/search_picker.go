package app

import (
	"slices"
	"strings"

	"douyin/internal/hub"

	"github.com/egoist/mygo/ui"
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
		hidden = a.modes.hidden[hubSourceMode(p.selected)]
	}
	if p.local != local || hidden {
		*p = searchPicker{local: local, selected: local}
	}
	return &p.selected
}

func (a *app) searchSourceMenu(c *ui.Context, width float32, local hub.Source, q string) {
	selected := a.searchScope(local)
	if a.hubSourceSelect(c, "搜索来源", selected, width < 320) && strings.TrimSpace(q) != "" {
		if local != "" && local != hubVideos {
			a.submitChannelSearch(q)
		} else {
			a.openScopedSearch(q, *selected)
		}
	}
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
		panel.Width(184).Margin(6, 0, 0, 0).Padding(5).Radius(12).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 14, 34, -6, pal.cardShadow)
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
				item := sel.Item(src).Label(tl("选择" + title)).Height(34).PaddingX(9).Gap(8).AlignItems(ui.Center).Radius(7)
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
	switch a.mode {
	case modeHongguo:
		a.hgSearch(q)
	case modeBili:
		a.biliSearch(q)
	case modeYouTube:
		a.ytSearch(q)
	case modeRenren:
		a.rrSearch(q)
	case modeTVBox:
		a.tvSearch(q)
	case modeFanqie:
		a.fqSearch(q)
	default:
		a.search(q)
	}
}

func (a *app) channelSuggestions() bool {
	s := a.hubUI.picker.selected
	return s == "" || s == a.currentHubSource()
}

func (a *app) channelSearchInput(c *ui.Context, key string, box *ui.Handle, width float32, hint, label string, size float32) {
	local := a.currentHubSource()
	a.searchSourceMenu(c, width, local, a.query)
	ui.Box(c).Size(1, 16).Margin(0, 4).Background(pal.hairline)
	if a.hubUI.picker.selected != local {
		hint = "搜索…"
	}
	in := ui.TextInputBase(c.Key(key), &a.query).Bind(box).Grow(1).Shrink(1).MinWidth(0).
		Placeholder(tl(hint)).FontSize(size).Label(tl(label))
	if in.Submitted() && !in.Composing() {
		a.orbit.hotOpen = false
		if a.hg != nil {
			a.hg.orbit.hotOpen = false
		}
		a.submitChannelSearch(a.query)
	} else {
		a.searchHints(*box, in.Changed())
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
	case hub.Douyin:
		a.suggest()
	case hub.Bili:
		a.ensureBili()
		a.biliSuggest()
	case hub.YouTube:
		a.ensureYT()
		a.ytSuggest()
	case hub.Hongguo:
		a.ensureHG()
		a.hgSuggest()
	case hub.Renren:
		a.ensureRR()
		a.rrSuggest()
	}
}

// The channel's own dropdown draws its richer hot list in local scope.
// For a different provider, anchor its suggestions to the focused field.
func (a *app) scopedSuggestions(c *ui.Context) {
	p := &a.hubUI.picker
	if p.selected == "" || p.selected == hubVideos || p.selected == p.local || !c.Focused(p.input) {
		return
	}
	query := a.searchText()
	q := strings.TrimSpace(*query)
	var words []string
	switch p.selected {
	case hub.Douyin:
		if q == "" {
			for _, h := range a.hot {
				words = append(words, h.Word)
			}
		} else if q == a.sugFor {
			words = a.sugs
		}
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
	case hub.Hongguo:
		h := a.ensureHG()
		if q == "" {
			a.hgLoadHotSearch()
			words = append(words, h.hot.Guesses...)
			for _, board := range h.hot.Boards {
				for _, it := range board.Items {
					words = append(words, it.Word)
				}
			}
		} else if q == h.sugFor {
			words = h.sugs
		}
	case hub.Renren:
		r := a.ensureRR()
		if q == "" {
			a.rrLoadHotSearch()
			for _, h := range r.hotSearch {
				words = append(words, h.Title)
			}
		} else if q == r.sugFor {
			words = r.suggests
		}
	}
	if len(words) == 0 {
		return
	}
	b := c.Resolve(p.input).Bounds()
	w, _ := c.Size()
	width := min(w-16, max(b.W, 240))
	ui.Column(c.Key("source-hints")).Absolute().Top(b.Y+b.H+14).Left(min(b.X, w-width-8)).Width(width).
		Padding(6).Radius(10).Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).ZIndex(60).Children(func() {
		for i, word := range words[:min(6, len(words))] {
			row := ui.Row(c.Key(i)).Height(32).PaddingX(10).Gap(8).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(rawStr(word))
			if row.Hovered() {
				row.Background(pal.hover)
			}
			row.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputPointerDown || ev.Button != 0 {
					return false
				}
				*query = word
				a.openScopedSearch(word, p.selected)
				return true
			})
			row.Children(func() {
				ui.Icon(c, onOff(q == "", iconTrend, iconSearch)).Size(iconSM, iconSM).TextColor(pal.faint)
				rawText(c, word).FontSize(13).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			})
		}
	})
}
