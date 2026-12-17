// The source badges of the platforms are their official app icons, which are
// their owners' trademarks and not under this project's license; see
// docs/brand-icons.md.

package app

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// logo.png is the Bijou app icon's rounded square alone, without the room
// Apple's grid leaves around it, drawn from resources/icon.svg at 128 pixels.
//
//go:embed logo.png
var logoPNG []byte

// logo is the Bijou app icon, shown in the sidebar header and About surfaces.
var logo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(logoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// bili_logo.png is 哔哩哔哩's official app icon as a 128-pixel badge,
// rendered by scripts/brand-icons.py.
//
//go:embed bili_logo.png
var biliLogoPNG []byte

// biliLogo is the MyBili mode icon, shown in the top-left brand switcher and
// brand menu.
var biliLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(biliLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// youtube_logo.png is YouTube's official app icon as a 128-pixel badge,
// rendered by scripts/brand-icons.py.
//
//go:embed youtube_logo.png
var youtubeLogoPNG []byte

// youtubeLogo is the MyYouTube mode icon, shown in the top-left brand switcher
// and brand menu.
var youtubeLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(youtubeLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()
