package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/companion"
	"github.com/jxu-dev-c/Bijou/internal/profile"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// 客厅伴侣服务: the desktop serves paired Bijou TVs on the LAN (package
// companion): its config and sign-ins, the watch history, its YouTube
// signer. Off by default.
type companionSvc struct {
	on      bool // the setting
	srv     *companion.Server
	err     string
	code    string
	codeExp time.Time
	fw      companionFirewall
}

// companionFirewall is whether Windows Firewall lets TVs reach the
// service (#336): unknown until checked, and where the check failed.
type companionFirewall int

const (
	fwUnknown companionFirewall = iota
	fwAllowed
	fwBlocked
	fwAsking // the UAC prompt to allow it is up
)

// setCompanion turns the service on or off, now and in the settings. byUser
// is a turn of the switch: one Windows Firewall blocks then asks to allow
// it, with Windows' UAC prompt, where a start with the app only checks.
func (a *app) setCompanion(on, byUser bool) {
	a.comp.on = on
	if !on {
		a.stopCompanion()
		return
	}
	if a.comp.srv != nil {
		return
	}
	dir := ""
	if a.settingsFile != "" {
		dir = filepath.Dir(a.settingsFile)
	}
	name, _ := os.Hostname()
	srv := companion.NewServer(companion.ServerConfig{StateDir: dir, Name: name}, a.companionHandlers())
	if err := srv.Start(); err != nil {
		a.comp.err = "客厅伴侣服务没能启动：" + err.Error()
		return
	}
	a.comp.srv, a.comp.err = srv, ""
	a.checkCompanionFirewall(byUser)
}

// checkCompanionFirewall learns whether Windows Firewall lets TVs reach the
// service and, with allow, has it let them, which asks for administrator
// rights.
func (a *app) checkCompanionFirewall(allow bool) {
	if allow {
		a.comp.fw = fwAsking
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		ok, err := companion.FirewallAllowed(ctx)
		var allowErr error
		if err == nil && !ok && allow {
			if allowErr = companion.AllowFirewall(ctx); allowErr == nil {
				ok, err = companion.FirewallAllowed(ctx)
			}
		}
		a.post(func() {
			switch {
			case err != nil:
				log.Printf("companion: firewall: %v", err)
				a.comp.fw = fwUnknown
			case ok:
				a.comp.fw = fwAllowed
			default:
				a.comp.fw = fwBlocked
			}
			if allowErr != nil {
				log.Printf("companion: allow through the firewall: %v", allowErr)
				a.toast = "没有放行 Windows 防火墙：" + allowErr.Error()
			}
		})
	}()
}

func (a *app) stopCompanion() {
	if a.comp.srv != nil {
		a.comp.srv.Close()
		a.comp.srv = nil
	}
	a.comp.code = ""
}

func (a *app) companionHandlers() companion.Handlers {
	return companion.Handlers{
		Export:    companionExport,
		History:   a.hub,
		YTPrepare: a.companionYT,
	}
}

func companionExport(_ context.Context, parts []string) (companion.Export, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return companion.Export{}, err
	}
	var out companion.Export
	for _, part := range parts {
		for _, rel := range companion.ProfileFiles(part) {
			b, err := os.ReadFile(filepath.Join(profile.Dir(root), rel))
			if err != nil {
				continue // not signed in there, or never set up
			}
			if part == companion.PartConfig {
				// Only send what the TV imports. The desktop file can also
				// contain private AI keys and settings for obsolete channels.
				var shared companion.DesktopSettings
				if err := json.Unmarshal(b, &shared); err != nil {
					return companion.Export{}, err
				}
				b, err = json.Marshal(shared)
				if err != nil {
					return companion.Export{}, err
				}
			}
			out.Files = append(out.Files, companion.File{Path: rel, Data: b})
		}
	}
	return out, nil
}

// companionYT signs a TV's YouTube stream with this machine's signer.
func (a *app) companionYT(ctx context.Context, req companion.YTPrepareRequest) (companion.YTPrepareResult, error) {
	var svc yt.Service
	a.call(func() {
		if y := a.ensureYT(); y != nil {
			svc = y.svc
		}
	})
	if svc == nil {
		return companion.YTPrepareResult{}, errors.New("电脑上的 YouTube 没有就绪")
	}
	switch {
	case req.ServerABRURL != "":
		u, tok, err := a.ytWeb.PrepareSABR(ctx, svc, &yt.WatchSession{VideoID: req.VideoID, ServerABRURL: req.ServerABRURL, PlayerJSURL: req.PlayerJSURL})
		return companion.YTPrepareResult{SolvedURL: u, PoToken: tok}, err
	case req.OrigN != "":
		n, err := a.ytWeb.SolveN(ctx, svc, req.PlayerJSURL, req.OrigN)
		return companion.YTPrepareResult{SolvedN: n}, err
	case req.VideoID != "":
		tok, err := a.ytWeb.MintPoToken(ctx, svc, req.VideoID)
		return companion.YTPrepareResult{PoToken: tok}, err
	}
	return companion.YTPrepareResult{}, errors.New("缺少要签名的视频")
}

// companionRows are the settings' rows of 客厅伴侣服务.
func (a *app) companionRows(c *ui.Context, row func(label, note string, control func())) {
	row("客厅伴侣服务", "让同一局域网的 Bijou 电视版同步这台电脑的设置、登录和观看记录，并代算 YouTube 签名", func() {
		on := a.comp.on
		if ui.Switch(c.Key("companion"), &on).Label(tl("客厅伴侣服务开关")).Changed() {
			a.setCompanion(on, true)
		}
	})
	if a.comp.err != "" {
		row(a.comp.err, "", nil)
	}
	srv := a.comp.srv
	if srv == nil {
		return
	}
	switch a.comp.fw {
	case fwAsking:
		row("正在请求放行 Windows 防火墙", "在弹出的「用户账户控制」窗口里点「是」", nil)
	case fwBlocked:
		row("Windows 防火墙没有放行客厅伴侣", "电视会找不到这台电脑；点「放行」，再在弹出的窗口里点「是」", func() {
			if ui.Button(c.Key("companion-firewall"), tl("放行")).Clicked() {
				a.checkCompanionFirewall(true)
			}
		})
	}
	note := "在电视侧边栏的「桌面伴侣」里输入，5 分钟内有效"
	code := a.comp.code
	if code == "" || time.Now().After(a.comp.codeExp) {
		code, note = "——", "点「生成」得到配对码"
	}
	row("配对码 "+code, note, func() {
		if ui.Button(c.Key("companion-code"), tl("生成")).Clicked() {
			a.comp.code, a.comp.codeExp = srv.NewCode()
		}
	})
	devs := srv.Devices()
	label := fmt.Sprintf("已配对 %d 台电视，在线 %d 台", len(devs), srv.Online())
	row(label, fmt.Sprintf("端口 %d", srv.Port()), nil)
	for _, d := range devs {
		row(d.Name, "配对于 "+d.PairedAt.Format("2006-01-02 15:04"), func() {
			if ui.Button(c.Key("companion-forget:"+d.ID), tl("解除配对")).Clicked() {
				if err := srv.Forget(d.ID); err != nil {
					a.toast = "解除配对失败：" + err.Error()
				} else {
					a.toast = "已解除「" + d.Name + "」的配对"
				}
			}
		})
	}
}
