package app

import (
	"context"
	"net/url"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/jxu-dev-c/Bijou/internal/yt"
)

const ytDefaultPollInterval = 5 * time.Second

// openExternalBrowser opens rawURL in the user's default browser. On macOS it
// invokes /usr/bin/open so LaunchServices launch errors (such as a disabled
// default Safari in a sandboxed session) are detected and automatically fall
// back to installed Chromium/Firefox browsers instead of failing silently.
func openExternalBrowser(rawURL string) error {
	if runtime.GOOS != "darwin" {
		return mygo.Shell.OpenExternal(rawURL)
	}
	if _, err := exec.Command("/usr/bin/open", rawURL).CombinedOutput(); err == nil {
		return nil
	}
	for _, appName := range []string{"Google Chrome", "Arc", "Microsoft Edge", "Brave Browser", "Firefox", "ego lite"} {
		if _, err := exec.Command("/usr/bin/open", "-a", appName, rawURL).CombinedOutput(); err == nil {
			return nil
		}
	}
	return mygo.Shell.OpenExternal(rawURL)
}

// ytOpenLogin requests a fresh device code for browser or QR login.
func (a *app) ytOpenLogin() {
	y := a.ensureYT()
	if y == nil || y.svc == nil {
		return
	}
	a.dropPage(pageYTAccount)
	a.pushPage(pageYTLogin)
	y.authScroll = ui.ScrollState{}
	a.ytStartDeviceAuth()
}

func (a *app) ytCloseLogin() {
	a.dropPage(pageYTLogin)
	y := a.yt
	if y == nil {
		return
	}
	y.authGen++
	if y.authCancel != nil {
		y.authCancel()
		y.authCancel = nil
	}
	y.authLoading = false
}

func (a *app) ytStartDeviceAuth() {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	if y.authCancel != nil {
		y.authCancel()
		y.authCancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	y.authCancel = cancel
	y.authGen++
	gen := y.authGen
	y.authLoading = true
	y.authErr = ""
	y.authDeviceCode = ""
	y.authUserCode = ""
	y.authActivateURL = ""
	y.authQRBmp = nil
	y.authStatus = yt.DeviceAuthWaiting
	y.authMsg = "正在向 Google 请求安全登录授权…"
	y.authBrowserOpened = false
	svc := y.svc
	overrideInterval := y.authPollInterval

	go func() {
		gctx, gcancel := context.WithTimeout(ctx, ytRequestTimeout)
		code, err := svc.StartDeviceLogin(gctx)
		gcancel()
		var bmp *ui.Bitmap
		if err == nil && code.ActivateURL != "" {
			if pngBytes, perr := qrcode.Encode(code.ActivateURL, qrcode.Medium, 256); perr == nil {
				if decoded, derr := ui.DecodeBitmap(pngBytes); derr == nil {
					bmp = decoded
				}
			}
		}
		a.post(func() {
			if a.yt != y || y.authGen != gen || !a.hasPage(pageYTLogin) {
				return
			}
			y.authLoading = false
			if err != nil {
				y.authErr = err.Error()
				y.authMsg = ""
				return
			}
			y.authDeviceCode = code.DeviceCode
			y.authUserCode = code.UserCode
			y.authActivateURL = code.ActivateURL
			y.authQRBmp = bmp
			y.authStatus = yt.DeviceAuthWaiting
			y.authMsg = "点击上方按钮在浏览器一键确认，或用手机扫码授权"
		})
		if err != nil {
			return
		}

		interval := time.Duration(code.Interval) * time.Second
		if interval <= 0 {
			interval = ytDefaultPollInterval
		}
		if overrideInterval > 0 {
			interval = overrideInterval
		}
		a.ytPollDeviceAuth(ctx, y, gen, code.DeviceCode, interval)
	}()
}

func (a *app) ytPollDeviceAuth(ctx context.Context, y *ytApp, gen int, deviceCode string, interval time.Duration) {
	svc := y.svc
	if svc == nil {
		return
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		pctx, pcancel := context.WithTimeout(ctx, 15*time.Second)
		res, err := svc.PollDeviceLogin(pctx, deviceCode)
		pcancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			// Transient network glitch: keep polling until user cancels or expires.
			timer.Reset(interval)
			continue
		}

		a.post(func() {
			if a.yt != y || y.authGen != gen || !a.hasPage(pageYTLogin) {
				return
			}
			y.authStatus = res.Status
			switch res.Status {
			case yt.DeviceAuthWaiting, yt.DeviceAuthSlowDown:
				if y.authBrowserOpened {
					y.authMsg = "已在浏览器打开授权页，点击「继续 → 允许」后自动登录…"
				} else if res.Message != "" {
					y.authMsg = res.Message
				}
			case yt.DeviceAuthExpired, yt.DeviceAuthDenied:
				y.authMsg = res.Message
			case yt.DeviceAuthSuccess:
				y.prefetch.close() // discard streams fetched as a visitor
				y.signedIn = true
				y.account = res.Account
				a.ytCloseLogin()
				a.toast = "YouTube 已登录：" + ytFirstNonEmpty(res.Account.Name, "已就绪")
				a.ytLoadHome(true)
				if y.root == ytRootSubs {
					a.ytLoadSubs(true)
				} else if y.root == ytRootMine {
					a.ytLoadMine(y.mineTab, true)
				}
			}
		})
		if res.Status == yt.DeviceAuthSuccess || res.Status == yt.DeviceAuthExpired || res.Status == yt.DeviceAuthDenied {
			return
		}
		if res.Status == yt.DeviceAuthSlowDown {
			interval += 5 * time.Second
		}
		timer.Reset(interval)
	}
}

// The verification WebView needs its own area below the window controls.
func (a *app) ytAuthPage(c *ui.Context, key, title string, width float32, body func(ui.Element)) {
	w, _ := c.Size()
	homeWindow(c)
	ui.Column(c.Key(key)).Fill().Background(pal.bg).AlignItems(ui.Center).Children(func() {
		back := false
		top := (windowBarHeight(c, 2*watchRailGap+panelBarH) - panelBarH) / 2
		ui.Row(c.Key("top")).FillWidth().Padding(top, windowTitleBarRight(c)+watchRailGap, 8, homeLeft(c)).
			Gap(12).AlignItems(ui.Center).DragWindow().Children(func() {
			back = roundGlass(c.Key("back"), iconBack, "返回").Clicked()
			ui.Text(c, tl(title)).FontSize(17).FontWeight(700).TextColor(pal.strong).SingleLine()
		})
		if back {
			a.backPage()
			return
		}
		panel := ui.Column(c.Key("body")).Width(min(w, width)).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
		panel.Children(func() { body(panel) })
	})
}

func (a *app) ytLoginPage(c *ui.Context) {
	y := a.yt
	if y == nil {
		return
	}
	a.ytAuthPage(c, "yt-login", "登录 YouTube", 480, func(panel ui.Element) {
		formScroll(c).TrackScroll(&y.authScroll).AlignItems(ui.Center).Children(func() {
			brandBadge(c, youtubeLogo, badgeXL)
			ui.Text(c, tl("登录后自动同步个性化首页、频道订阅、观看历史与点赞互动")).
				FontSize(12).TextColor(pal.muted).TextAlign(ui.Center)

			// Primary one-click browser login button (opens pre-filled youtube.com/activate)
			ready := !y.authLoading && y.authErr == "" && y.authActivateURL != "" &&
				y.authStatus != yt.DeviceAuthExpired && y.authStatus != yt.DeviceAuthDenied
			openBtn := ui.ButtonBase(c.Key("yt-auth-open-browser")).FillWidth().Height(40).Radius(20).
				Center().Gap(8).FocusRing(true).Disabled(!ready).Label(tl("一键前往浏览器登录"))
			floatGlass(c, openBtn)
			openBtn.Children(func() {
				ui.Icon(c, iconGlobe).Size(iconMD, iconMD).TextColor(onOff(ready, pal.strong, pal.faint))
				ui.Text(c, tl(onOff(y.authBrowserOpened, "再次打开浏览器授权页", "一键前往浏览器登录"))).
					FontSize(13.5).FontWeight(600).TextColor(onOff(ready, pal.strong, pal.faint))
			})
			if openBtn.Clicked() && ready {
				urlToOpen := y.authActivateURL
				userCode := y.authUserCode
				if userCode != "" && a.win != nil {
					mygo.Clipboard.WriteText(userCode)
				}
				y.authBrowserOpened = true
				y.authMsg = "正在打开系统浏览器，请在页面中点击「继续 → 允许」…"
				openFn := a.openExternalURL
				if openFn == nil {
					openFn = openExternalBrowser
				}
				go func() {
					err := openFn(urlToOpen)
					a.post(func() {
						if a.yt != y || !a.hasPage(pageYTLogin) {
							return
						}
						if err != nil {
							if a.win != nil {
								mygo.Clipboard.WriteText(urlToOpen)
							}
							y.authBrowserOpened = false
							y.authMsg = "未能自动拉起浏览器，已复制授权链接到剪贴板，请直接粘贴到浏览器打开或手机扫码"
							a.toast = "已复制授权链接到剪贴板"
							return
						}
						y.authMsg = "已在浏览器打开授权页，点击「继续 → 允许」后自动登录…"
					})
				}()
			}

			// Crisp QR code with pure white quiet zone (scans straight to pre-filled activation URL)
			ui.Box(c.Key("yt-qr-frame")).Size(196, 196).Padding(12).Radius(14).
				Background(white).Center().Children(func() {
				switch {
				case y.authLoading:
					ui.Text(c, tl("正在生成授权码…")).FontSize(12.5).TextColor(ui.Hex("#555a66"))
				case y.authErr != "":
					ui.Column(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tl(y.authErr)).FontSize(12).TextColor(youtubeAccent).TextAlign(ui.Center).MaxLines(3)
						if panelPill(c.Key("yt-auth-retry"), "重新获取", false).Clicked() {
							a.ytStartDeviceAuth()
						}
					})
				case y.authQRBmp != nil:
					ui.Image(c, y.authQRBmp).Size(172, 172).Fit(ui.Contain)
					if y.authStatus == yt.DeviceAuthExpired || y.authStatus == yt.DeviceAuthDenied {
						ui.Column(c.Key("yt-qr-expired")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
							Background(ui.RGBA(0, 0, 0, 0.76)).Center().Gap(10).Children(func() {
							lbl := onOff(y.authStatus == yt.DeviceAuthDenied, "授权已取消", "授权码已过期")
							ui.Text(c, tl(lbl)).FontSize(13).FontWeight(600).TextColor(white)
							if panelPill(c.Key("yt-qr-refresh"), "点击刷新", false).Clicked() {
								a.ytStartDeviceAuth()
							}
						})
					}
				default:
					ui.Text(c, tl("授权码准备中…")).FontSize(12.5).TextColor(ui.Hex("#555a66"))
				}
			})

			// Clean verification code badge with one-click copy (auto-filled by link, shown for reassurance)
			if y.authUserCode != "" && y.authErr == "" {
				floatGlass(c, ui.Row(c.Key("yt-code-pill")).Padding(6, 12).Gap(10).Radius(22).AlignItems(ui.Center)).Children(func() {
					ui.Text(c, tl("授权码")).FontSize(11.5).TextColor(pal.faint)
					ui.Text(c, tl(strings.TrimSpace(y.authUserCode))).FontSize(14).FontWeight(700).TextColor(pal.strong)
					if iconButton(c.Key("yt-code-copy"), iconCopy, iconSM, pal.muted, "复制授权码").Clicked() {
						if a.win != nil {
							mygo.Clipboard.WriteText(y.authUserCode)
						}
						a.toast = "已复制授权码 " + y.authUserCode
					}
				})
			}

			if y.authMsg != "" {
				col := pal.muted
				weight := 500
				if y.authBrowserOpened {
					col = pal.accent
					weight = 600
				} else if y.authStatus == yt.DeviceAuthExpired || y.authStatus == yt.DeviceAuthDenied {
					col = ui.Hex("#ff9f43")
				}
				ui.Text(c, tl(y.authMsg)).FontSize(12.5).FontWeight(weight).TextColor(col).TextAlign(ui.Center)
			}

			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if panelPill(c.Key("yt-auth-reload"), "刷新授权码", true).Disabled(y.authLoading).Clicked() {
					a.ytStartDeviceAuth()
				}
				if panelPill(c.Key("yt-auth-proxy"), "代理设置", true).Clicked() {
					if a.hasPage(pageSettings) {
						a.ytCloseLogin()
					}
					a.openSettings(settingsGeneral)
				}
				if panelPill(c.Key("yt-auth-cancel"), "取消", true).Clicked() {
					a.ytCloseLogin()
				}
			})
		})
	})
}

func (a *app) ytAccountDialog(c *ui.Context) {
	y := a.yt
	if y == nil {
		return
	}
	acc := y.account
	a.actionDialog(c, "yt-acc", "YouTube 账号", 374, func() {
		dialogScroll(c).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				a.ytAvatar(c, y, acc.Avatar, acc.Name, 48)
				ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tl(ytFirstNonEmpty(acc.Name, "YouTube 账号"))).FontSize(15.5).FontWeight(700).TextColor(pal.strong).SingleLine()
					if acc.Handle != "" {
						ui.Text(c, tl(acc.Handle)).FontSize(12).TextColor(pal.muted).SingleLine()
					}
				})
			})

			ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				if panelPill(c.Key("yt-acc-proxy"), "海外代理设置", false).Clicked() {
					a.openSettings(settingsGeneral)
				}
				if panelPill(c.Key("yt-acc-logout"), onOff(y.logoutBusy, "退出中…", "退出登录"), false).Disabled(y.logoutBusy).Clicked() {
					a.ytLogout()
				}
			})
		})
	})
}

// ytWebSignIn is the Cookie header of the YouTube sign-in made in the verify
// page, "" without one. The TV login cannot pass YouTube's bot check of a
// flagged proxy exit: its token is refused by the web player (2026-11-30).
func ytWebSignIn() string {
	cs, err := siteCookies("youtube.com")
	if err != nil || !slices.ContainsFunc(cs, func(k mygo.Cookie) bool {
		return k.Name == "SAPISID" || k.Name == "__Secure-3PSID"
	}) {
		return ""
	}
	parts := make([]string, len(cs))
	for i, k := range cs {
		parts[i] = k.Name + "=" + k.Value
	}
	return strings.Join(parts, "; ")
}

// ytOpenVerify shows Google's sign-in for YouTube in a WebView,
// and plays yp again once the page is back on YouTube signed in.
func (a *app) ytOpenVerify(yp *ytPlayer) {
	y := a.yt
	if y == nil || yp == nil || y.verify != nil || a.win == nil {
		return
	}
	watch := "https://www.youtube.com/watch?v=" + yp.video.ID
	pageOpts := mygo.PageOptions{}
	if runtime.GOOS == "darwin" {
		pageOpts.UserAgentSuffix = safariUA
	}
	v, err := a.win.NewWebView(mygo.WebViewOptions{
		URL:  "https://accounts.google.com/ServiceLogin?service=youtube&hl=zh-CN&continue=" + url.QueryEscape(watch),
		Page: pageOpts,
	})
	if err != nil {
		a.toast = "验证页打不开：" + err.Error()
		return
	}
	v.Page().SetAudioMuted(true)
	y.verify = v
	a.pushPage(pageYTVerify)
	go func() {
		for {
			time.Sleep(1500 * time.Millisecond)
			var open bool
			var at string
			a.call(func() {
				open = a.yt == y && y.verify == v
				if open {
					at = v.Page().URL()
				}
			})
			if !open {
				return
			}
			if !strings.HasPrefix(at, "https://www.youtube.com/") || ytWebSignIn() == "" {
				continue
			}
			a.post(func() {
				if a.yt != y || y.verify != v {
					return
				}
				a.ytCloseVerify()
				y.prefetch.close()
				a.toast = "已登录 YouTube，正在重新载入"
				if y.player == yp {
					a.ytLoadWatchAndPlay(yp, yp.resume)
				}
			})
			return
		}
	}()
}

func (a *app) ytCloseVerify() {
	a.dropPage(pageYTVerify)
	if y := a.yt; y != nil && y.verify != nil {
		y.verify.Destroy()
		y.verify = nil
	}
}

func (a *app) ytVerifyPage(c *ui.Context) {
	y := a.yt
	if y == nil || y.verify == nil {
		return
	}
	a.ytAuthPage(c, "yt-verify", "登录 YouTube 完成验证", 880, func(panel ui.Element) {
		panel.Padding(0, 16, 16, 16)
		ui.Row(c).Height(52).PaddingX(18).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("登录 YouTube 账号完成验证，登录后自动继续播放")).FontSize(14).FontWeight(600).TextColor(pal.strong).Grow(1)
			if panelPill(c.Key("yt-verify-close"), "以后再说", true).Clicked() {
				a.ytCloseVerify()
			}
		})
		if y.verify != nil {
			ui.WebView(c, y.verify).Grow(1)
		}
	})
}
