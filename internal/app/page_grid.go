package app

import "github.com/egoist/mygo/ui"

// pageGrid sizes the cards within the available width.
// A short final row uses exactly the same columns as a full row.
type pageGrid struct {
	cols  int
	inset float32
	head  func() // optional first row, scrolling with the grid
	full  bool   // it fills the window, under what floats over it (home.go)
}

// A feed can repeat an ID in one row. Include the item as well as its
// position so a replacement at the same position gets fresh control state.
type gridCardKey struct {
	index int
	id    string
}

const gridGap = 16

// The same inset aligns section headings with their cards on wide displays.
func pageGridInset(width float32) float32 {
	return max(16, (width-2400)/2)
}

func newPageGrid(width, minCard float32, limit int) pageGrid {
	inset := pageGridInset(width)
	cols := int((width - 2*inset - barGutter + gridGap) / (minCard + gridGap))
	return pageGrid{cols: max(1, min(limit, cols)), inset: inset}
}

func videoPageGrid(width float32) pageGrid {
	return newPageGrid(width, 238, 7)
}

func (g pageGrid) row(c *ui.Context, start, count int, card func(int) ui.Element) {
	right, below := g.inset+barGutter, float32(gridGap)
	if g.full {
		right, below = g.inset, 22
	}
	ui.Row(c).Padding(0, right, below, g.inset).Gap(gridGap).
		AlignItems(ui.Start).Children(func() {
		for j := range g.cols {
			if i := start + j; i < count {
				card(i).Grow(1).Basis(0).MinWidth(0)
			} else {
				ui.Box(c).Grow(1).Basis(0).MinWidth(0)
			}
		}
	})
}

func (g pageGrid) rows(c *ui.Context, key string, count int, card func(int) ui.Element) {
	ui.Column(c.Key(key)).PaddingTop(8).Children(func() {
		for start := 0; start < count; start += g.cols {
			g.row(c, start, count, card)
		}
	})
}

func (g pageGrid) list(c *ui.Context, key string, state *ui.ListState, count int, card func(int) ui.Element, more, footer func()) {
	n := (count + g.cols - 1) / g.cols
	rows := n
	header := 0
	top := homeInset
	if g.head != nil {
		rows++
		header = 1
		top = watchRailGap
	}
	if footer != nil {
		rows++
	}
	state.KeepOffset = true
	state.Key = func(row int) any {
		row -= header
		if row < 0 {
			return "head"
		}
		if row == n {
			return "footer"
		}
		return [2]int{g.cols, row}
	}
	// The list builds speculative rows before measuring their heights. Use
	// the laid-out viewport, including when a short page needs filling.
	if more != nil {
		_, last := state.Visible()
		if n <= 2 || last >= header+n-2 {
			more()
		}
	}
	list := ui.List(c.Key(key), state, rows, func(row int) {
		row -= header
		if row < 0 {
			g.head()
			return
		}
		if row == n {
			ui.Column(c).Padding(12, g.inset, 28, g.inset).AlignItems(ui.Center).Children(footer)
			return
		}
		g.row(c, row*g.cols, count, card)
	})
	if g.full {
		homeList(list, top)
		return
	}
	list.Grow(1).MinHeight(0).Padding(8, 0, chatRoom, 0)
}

// Native feeds keep error actions (login, proxy, retry) with the source.
type gridFeed struct {
	loading, loaded, hasMore bool
	poster                   bool
	err, empty               string
	more, showError          func()
}

func (g pageGrid) feed(c *ui.Context, key string, state *ui.ListState, count int, f gridFeed, card func(int) ui.Element) {
	if count == 0 && (f.loading || f.loaded || f.err != "") {
		switch {
		case f.err != "":
			ui.Column(c.Key(key)).Grow(1).Center().Padding(0, 90).Children(f.showError)
		case f.loading:
			g.loading(c, onOff[float32](f.poster, 3.0/4.0, 16.0/9.0))
		default:
			homeEmpty(c, iconPlayNow, f.empty, "")
		}
		return
	}
	if !f.hasMore || f.loading || f.err != "" {
		f.more = nil
	}
	g.list(c, key, state, count, card, f.more, func() {
		var text string
		switch {
		case f.err != "":
			f.showError()
		case f.loading:
			text = "载入中…"
		case f.loaded && !f.hasMore:
			text = "没有更多了"
		}
		if text != "" {
			ui.Text(c, tl(text)).FontSize(12.5).TextColor(pal.faint)
		}
	})
}
