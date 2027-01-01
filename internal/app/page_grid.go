package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// pageGrid sizes the cards within the available width.
// A short final row uses exactly the same columns as a full row.
type pageGrid struct {
	cols          int
	inset         float32
	skeletonRatio float32 // cover shape for the next page, zero at the end
	head          func()  // optional first row, scrolling with the grid
	full          bool    // it fills the window, under what floats over it (home.go)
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
			i := start + j
			var cell ui.Element
			switch {
			case i < count:
				cell = card(i)
			case g.skeletonRatio > 0:
				cell = gridSkeleton(c.Key(i), g.skeletonRatio)
				if i == count {
					cell.Role(ui.RoleStatus).Label(tl("正在载入…"))
				}
			default:
				cell = ui.Box(c)
			}
			cell.Grow(1).Basis(0).MinWidth(0)
		}
	})
}

// Paint only visible placeholders. The gentle pulse needs no layout passes.
func gridSkeleton(c *ui.Context, ratio float32) ui.Element {
	base, ink := pal.well, pal.strong
	fill := func(p *ui.Painter, r ui.Rect) {
		tint := float32(0.04)
		if !p.Preferences().ReduceMotion {
			const period = 1600 * time.Millisecond
			phase := float64(p.Now().UnixNano()%int64(period)) / float64(period)
			tint += 0.035 * float32(math.Sin(2*math.Pi*phase))
			p.AnimationFrameRate(24)
		}
		p.Fill(r, base.Mix(ink, tint), min(12, r.H/2))
	}
	return ui.Column(c).AlignItems(ui.Stretch).Gap(9).Children(func() {
		ui.Box(c).AspectRatio(ratio).Draw(fill)
		ui.Column(c).Height(39).Gap(11).PaddingTop(4).Children(func() {
			ui.Box(c).WidthPercent(86).Height(10).Draw(fill)
			ui.Box(c).WidthPercent(48).Height(8).Draw(fill)
		})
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
	header := 0
	top := homeBarHeight(c)
	if g.head != nil {
		header = 1
		top = watchRailGap
	}
	// Check real, laid-out rows before reserving space for the next page.
	// Speculative rows built by the list shouldn't trigger a request.
	if more != nil {
		_, last := state.Visible()
		if n <= 2 || last >= header+n-2 {
			more()
		} else {
			g.skeletonRatio = 0
		}
	}
	if g.skeletonRatio > 0 {
		// Fill the last row (if partial) and one more row.
		n = count/g.cols + 2
	}
	rows := header + n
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
	ratio := onOff[float32](f.poster, 3.0/4.0, 16.0/9.0)
	if count == 0 && (f.loading || f.loaded || f.err != "") {
		switch {
		case f.err != "":
			ui.Column(c.Key(key)).Grow(1).Center().Padding(0, 90).Children(f.showError)
		case f.loading:
			g.loading(c, ratio)
		default:
			homeEmpty(c, iconPlayNow, f.empty, "")
		}
		return
	}
	if !f.hasMore || f.loading || f.err != "" {
		f.more = nil
	}
	var footer func()
	switch {
	case f.err != "":
		footer = f.showError
	case f.loading || f.more != nil:
		g.skeletonRatio = ratio
	case f.loaded && !f.hasMore:
		footer = func() { gridEnd(c) }
	}
	g.list(c, key, state, count, card, f.more, footer)
}

func gridEnd(c *ui.Context) {
	ui.Text(c, tl("没有更多了")).Role(ui.RoleStatus).FontSize(12.5).TextColor(pal.faint)
}
