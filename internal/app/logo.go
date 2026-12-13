// The source badges of the platforms are their official app icons, which are
// their owners' trademarks and not under this project's license; see
// docs/brand-icons.md. 人人视频 and MyTV keep this project's drawings.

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

// douyin_logo.png is 抖音's official app icon as a 128-pixel badge, rendered
// by scripts/brand-icons.py.
//
//go:embed douyin_logo.png
var douyinLogoPNG []byte

// douyinLogo is the Douyin channel icon shown in the sidebar and source switcher.
var douyinLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(douyinLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// hongguo_logo.png is 红果短剧's official app icon as a 128-pixel badge,
// rendered by scripts/brand-icons.py.
//
//go:embed hongguo_logo.png
var hongguoLogoPNG []byte

// hongguoLogo is the MyHongguo mode icon, shown in the top-left brand switcher
// and MyHongguo views.
var hongguoLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(hongguoLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// tiktok_logo.png is TikTok's official app icon as a 128-pixel badge,
// rendered by scripts/brand-icons.py.
//
//go:embed tiktok_logo.png
var tiktokLogoPNG []byte

// tiktokLogo is the MyTikTok mode icon, shown in the top-left brand switcher
// and brand menu.
var tiktokLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(tiktokLogoPNG)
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

// renren_logo.png is the MyRenren rounded-square badge at 128 pixels, drawn
// from resources/renren-icon.svg.
//
//go:embed renren_logo.png
var renrenLogoPNG []byte

// renrenLogo is the MyRenren mode icon, shown in the top-left brand switcher
// and brand menu.
var renrenLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(renrenLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// tvbox_logo.png is the MyTV rounded-square badge at 128 pixels, drawn from
// resources/tvbox-icon.svg.
//
//go:embed tvbox_logo.png
var tvboxLogoPNG []byte

// tvboxLogo is the MyTV mode icon, shown in the top-left brand switcher and
// brand menu.
var tvboxLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(tvboxLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// fanqie_logo.png is 番茄小说's official app icon as a 128-pixel badge,
// rendered by scripts/brand-icons.py.
//
//go:embed fanqie_logo.png
var fanqieLogoPNG []byte

// fanqieLogo is the MyFanqie mode icon, shown in the top-left brand switcher
// and brand menu.
var fanqieLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(fanqieLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()
