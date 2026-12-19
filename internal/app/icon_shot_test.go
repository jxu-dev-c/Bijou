package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestIconShot renders the icon catalog, the source badges in the sidebar and
// the shared player controls to PNGs for a look by eye. It runs only with
// BIJOU_ICON_SHOT=dir.
func TestIconShot(t *testing.T) {
	dir := os.Getenv("BIJOU_ICON_SHOT")
	if dir == "" {
		t.Skip("no BIJOU_ICON_SHOT")
	}

	for _, dark := range []bool{false, true} {
		name := onOff(dark, "icons-dark.png", "icons-light.png")
		fg, bg := onOff(dark, ui.RGB(236, 236, 240), ui.RGB(28, 28, 30)), onOff(dark, ui.RGB(24, 24, 27), ui.RGB(250, 250, 252))
		cols := 8
		rows := (len(iconCatalog) + cols - 1) / cols
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Grow(1).Padding(20).Gap(4).Background(bg).Children(func() {
				for r := range rows {
					ui.Row(c.Key(r)).Gap(4).Children(func() {
						for i := r * cols; i < min(len(iconCatalog), (r+1)*cols); i++ {
							ic := iconCatalog[i]
							ui.Column(c.Key(ic.name)).Width(116).Height(68).Gap(6).Center().Radius(10).
								Background(onOff(dark, ui.RGBA(255, 255, 255, 0.05), ui.RGBA(0, 0, 0, 0.035))).Children(func() {
								ui.Icon(c, ic.svg).Size(iconLG, iconLG).TextColor(fg)
								ui.Text(c, ic.name).FontSize(10).TextColor(onOff(dark, ui.RGBA(255, 255, 255, 0.5), ui.RGBA(0, 0, 0, 0.5))).SingleLine()
							})
						}
					})
				}
			})
		}, 20*2+cols*120, 20*2+rows*72)
		tt.SetDark(dark)
		tt.Frame()
		shoot(t, tt, filepath.Join(dir, name))
	}

	a, tt := allModesApp(t)
	tt.SetSize(1280, 820)
	tt.Frame()
	tt.Move(640, 600) // over the picture, so the controls show
	tt.Frame()
	shoot(t, tt, filepath.Join(dir, "feed.png"))
	a.openBijouHome()
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()
	shoot(t, tt, filepath.Join(dir, "sidebar.png"))
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	shoot(t, tt, filepath.Join(dir, "brand-menu.png"))
	a.brandMenuOpen = false
	a.bijouHomeOpen = false
	a.switchMode(modeBili)
	tt.Frame()
	tt.Frame()
	shoot(t, tt, filepath.Join(dir, "library.png"))

	_, pt := newBiliPlayingApp(t, &stubBiliService{})
	pt.SetSize(1280, 820)
	pt.Frame()
	pt.Move(420, 360) // over the picture, so the controls show
	pt.Frame()
	pt.Frame()
	shoot(t, pt, filepath.Join(dir, "player.png"))
}
