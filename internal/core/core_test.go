package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/jxu-dev-c/Bijou/internal/companion"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func startCore(t *testing.T, cfg Config) *Core {
	t.Helper()
	c, err := Start(t.TempDir(), t.TempDir(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Stop)
	return c
}

// call does an API request and decodes the answer into out (nil skips).
func call(t *testing.T, c *Core, method, path string, body any, out any) int {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.Info().APIBaseURL+path, rd)
	req.Header.Set("Authorization", "Bearer "+c.Info().Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func dialWS(t *testing.T, c *Core, path string) *websocket.Conn {
	t.Helper()
	u := strings.Replace(c.Info().APIBaseURL, "http://", "ws://", 1) + path + "?token=" + c.Info().Token
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func readEvent(t *testing.T, conn *websocket.Conn, typ string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		var ev struct {
			Type    string         `json:"type"`
			Payload map[string]any `json:"payload"`
		}
		if err := wsjson.Read(ctx, conn, &ev); err != nil {
			t.Fatalf("waiting for %s: %v", typ, err)
		}
		if ev.Type == typ {
			return ev.Payload
		}
	}
}

func TestAPIRequiresTheTokenAndAnswersTheEnvelope(t *testing.T) {
	c := startCore(t, Config{})
	resp, err := http.Get(c.Info().APIBaseURL + "/api/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Error Error `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&env)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || env.Error.Code != "unauthorized" || env.Error.Action != ActionNone {
		t.Fatalf("no token: %d %+v", resp.StatusCode, env.Error)
	}
	if len(c.Info().Token) != 64 || !strings.HasPrefix(c.Info().MediaBaseURL, "http://127.0.0.1:") {
		t.Fatalf("info = %+v", c.Info())
	}
	var health map[string]any
	if call(t, c, "GET", "/api/v1/health", nil, &health) != 200 || health["ok"] != true {
		t.Fatalf("health = %v", health)
	}
	var ms struct{ Modes []ModeInfo }
	call(t, c, "GET", "/api/v1/modes", nil, &ms)
	if len(ms.Modes) != 2 || ms.Modes[0].ID != ModeBili || ms.Modes[1].ID != ModeYouTube || ms.Modes[0].AccentColor != "#FB7299" {
		t.Fatalf("modes = %+v", ms.Modes)
	}
	for _, m := range ms.Modes {
		if strings.HasPrefix(m.Name, "My") || m.Name == "" || m.Label == "" {
			t.Errorf("%s: unexpected platform name %q / %q", m.ID, m.Name, m.Label)
		}
	}
	if st := call(t, c, "GET", "/api/v1/modes/nope/feed", nil, &env); st != 404 || env.Error.Code != "not_found" {
		t.Fatalf("unknown mode: %d %+v", st, env.Error)
	}
}

func TestUnsupportedSourcesNeverReachTheAdapters(t *testing.T) {
	c := startCore(t, Config{})
	const retired = "retired"
	play := map[string]string{"source": retired, "id": "123"}
	for _, tc := range []struct {
		method, route string
		body          any
		status        int
	}{
		{"GET", "search?mode=retired&q=video", nil, 404},
		{"GET", "search/suggest?mode=retired&q=video", nil, 404},
		{"GET", "image?source=retired&url=https://example.invalid/cover", nil, 400},
		{"GET", "danmaku?source=retired&id=123", nil, 400},
		{"POST", "play", play, 404},
		{"POST", "play/interact", play, 404},
		{"POST", "play/progress", play, 400},
		{"POST", "auth/retired/qr/start", nil, 404},
		{"DELETE", "hub/history?source=retired&id=123", nil, 404},
		{"PUT", "settings", map[string]string{"defaultMode": retired}, 400},
	} {
		if st := call(t, c, tc.method, "/api/v1/"+tc.route, tc.body, nil); st != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.route, st, tc.status)
		}
	}
	for m, l := range c.modes {
		if l.loaded() != nil {
			t.Errorf("unexpected fallback to %s", m)
		}
	}
	if len(c.env.hub.Searches(0)) != 0 || len(c.env.hub.Recent(0)) != 0 {
		t.Error("unsupported source entered the library")
	}
}

func TestTVSettingsDiscardAnUnavailableDefault(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"defaultMode":"retired","danmakuArea":0.7}`), 0600); err != nil {
		t.Fatal(err)
	}
	st := openSettings(file)
	if s := st.Get(); s.DefaultMode != ModeBili || s.DanmakuArea != 0.7 {
		t.Fatalf("upgrade: %+v", s)
	}
	if _, _, err := st.Patch([]byte(`{"defaultMode":""}`)); err == nil {
		t.Error("accepted an empty default")
	}
}

// After a restart only the mode opened is built; a saved login of another
// mode still shows in the mode list and the accounts (#8).
func TestSavedLoginShowsBeforeModeIsOpened(t *testing.T) {
	c := startCore(t, Config{})
	path := filepath.Join(c.env.profileDir, "bilibili-session.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"sessdata":"fixture","bili_jct":"test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var ms struct{ Modes []ModeInfo }
	call(t, c, "GET", "/api/v1/modes", nil, &ms)
	for _, m := range ms.Modes {
		if m.SignedIn != (m.ID == ModeBili) {
			t.Fatalf("%s signedIn = %v", m.ID, m.SignedIn)
		}
	}
	var auth struct{ Modes map[Mode]AuthState }
	call(t, c, "GET", "/api/v1/auth/status", nil, &auth)
	if !auth.Modes[ModeBili].SignedIn || auth.Modes[ModeYouTube].SignedIn {
		t.Fatalf("auth = %+v", auth.Modes)
	}
	if c.modes[ModeYouTube].loaded() != nil {
		t.Fatal("listing logins built a mode never signed in")
	}
}

func TestSettingsPatchAndProxyValidation(t *testing.T) {
	c := startCore(t, Config{})
	var s Settings
	call(t, c, "PUT", "/api/v1/settings", map[string]any{"danmakuArea": 0.5, "defaultMode": "youtube"}, &s)
	if s.DanmakuArea != 0.5 || s.DefaultMode != ModeYouTube || !s.AutoNext {
		t.Fatalf("patched = %+v", s)
	}
	var env struct{ Error Error }
	if st := call(t, c, "PUT", "/api/v1/settings", map[string]any{"proxyUrl": "ftp://x"}, &env); st != 400 {
		t.Fatalf("bad proxy accepted: %d", st)
	}
	call(t, c, "GET", "/api/v1/settings", nil, &s)
	if s.ProxyURL != "" || s.DanmakuArea != 0.5 {
		t.Fatalf("after a rejected patch: %+v", s)
	}
}

func TestPickLANIP(t *testing.T) {
	const up = net.FlagUp | net.FlagBroadcast
	iface := func(name string, flags net.Flags, ips ...string) lanIface {
		i := lanIface{name: name, flags: flags}
		for _, ip := range ips {
			i.addrs = append(i.addrs, &net.IPNet{IP: net.ParseIP(ip)})
		}
		return i
	}
	for _, tc := range []struct {
		name   string
		route  string
		ifaces []lanIface
		want   string
	}{
		{"benchmark tunnel route", "198.18.0.1", []lanIface{
			iface("tun0", net.FlagUp|net.FlagPointToPoint, "198.18.0.1"),
			iface("wlan0", up, "192.168.1.50"),
		}, "192.168.1.50"},
		{"private tunnel route", "172.19.0.1", []lanIface{
			iface("utun4", net.FlagUp|net.FlagPointToPoint, "172.19.0.1"),
			iface("en0", up, "192.168.3.10"),
		}, "192.168.3.10"},
		{"private route on second LAN", "10.0.0.5", []lanIface{
			iface("en0", up, "192.168.1.10"),
			iface("en1", up, "10.0.0.5"),
		}, "10.0.0.5"},
		{"unassigned route", "10.0.0.99", []lanIface{
			iface("enp2s0", up, "10.0.0.5"),
			iface("wlp3s0", up, "192.168.1.10"),
		}, "192.168.1.10"},
		{"private before CGNAT route", "100.64.0.5", []lanIface{
			iface("eth0", up, "100.64.0.5", "172.16.2.3"),
		}, "172.16.2.3"},
		{"CGNAT before public route", "203.0.113.5", []lanIface{
			iface("eth0", up, "203.0.113.5", "100.127.255.254"),
		}, "100.127.255.254"},
		{"other unicast without a route", "", []lanIface{
			iface("Local Area Connection", up, "203.0.113.5"),
		}, "203.0.113.5"},
		{"only link-local and benchmark addresses", "198.18.0.1", []lanIface{
			iface("eth0", up, "169.254.3.4", "198.18.0.1", "198.19.255.254"),
		}, "127.0.0.1"},
		{"no unicast IPv4", "", []lanIface{
			iface("eth0", up, "0.0.0.0", "127.0.0.2", "224.0.0.1", "255.255.255.255", "fd00::1"),
		}, "127.0.0.1"},
		{"real bridge is the only LAN", "192.168.2.20", []lanIface{
			iface("bridge0", up, "192.168.2.20"),
			iface("utun3", net.FlagUp|net.FlagPointToPoint, "172.19.0.1"),
		}, "192.168.2.20"},
		{"real LAN before routed bridge", "10.1.0.2", []lanIface{
			iface("bridge100", up, "10.1.0.2"),
			iface("en0", up, "192.168.1.8"),
		}, "192.168.1.8"},
		{"no eligible interface", "", []lanIface{
			iface("eth0", net.FlagBroadcast, "10.0.0.1"),
			iface("vpn0", net.FlagUp|net.FlagPointToPoint, "10.0.0.2"),
			iface("pseudo0", net.FlagUp|net.FlagLoopback, "10.0.0.3"),
			iface("TAP-Windows", up, "10.0.0.4"),
		}, "127.0.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := pickLANIP(net.ParseIP(tc.route), tc.ifaces); got != tc.want {
				t.Errorf("pickLANIP(%q) = %s, want %s", tc.route, got, tc.want)
			}
		})
	}
}

// Android denies apps net.Interfaces (#306); the ioctl listing must name the
// same interfaces and IPv4 addresses where both work.
func TestIfconfListsWhatNetInterfacesDoes(t *testing.T) {
	got, err := ifconfIfaces()
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip("Linux and Android only")
	}
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	all, _ := net.Interfaces()
	for _, iface := range all {
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				want[fmt.Sprintf("%s %s up=%v", iface.Name, n.IP, iface.Flags&net.FlagUp != 0)] = true
			}
		}
	}
	for _, iface := range got {
		for _, a := range iface.addrs {
			line := fmt.Sprintf("%s %s up=%v", iface.name, a.(*net.IPNet).IP, iface.flags&net.FlagUp != 0)
			if !want[line] {
				t.Errorf("ifconf %q not in net.Interfaces %v", line, want)
			}
			delete(want, line)
		}
	}
	for line := range want {
		t.Errorf("net.Interfaces %q missing from ifconf", line)
	}
}

func TestEventsDuringWebSocketUpgrade(t *testing.T) {
	c := &Core{env: &env{token: "test", events: &events{}}}
	srv := httptest.NewUnstartedServer(c.routes())
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		// The client can act on the handshake before Accept returns.
		if state == http.StateHijacked {
			c.env.events.Emit(EvToast, map[string]string{"message": "connected"})
		}
	}
	srv.Start()
	defer srv.Close()
	c.info = Info{APIBaseURL: srv.URL, Token: c.env.token}
	conn := dialWS(t, c, "/api/v1/events")
	if p := readEvent(t, conn, EvToast); p["message"] != "connected" {
		t.Fatalf("first event = %v", p)
	}
}

func TestPhoneRemotePushesEventsToTheTV(t *testing.T) {
	c := startCore(t, Config{EnableRemoteWeb: true, DeviceName: "客厅电视"})
	remote := c.Info().RemoteWebURL
	if !strings.Contains(remote, "/remote?k=") {
		t.Fatalf("remoteWebUrl = %q", remote)
	}
	var health struct{ RemoteWebURL string }
	if call(t, c, "GET", "/api/v1/health", nil, &health); health.RemoteWebURL != remote {
		t.Fatalf("health remoteWebUrl = %q, want %q", health.RemoteWebURL, remote)
	}
	events := dialWS(t, c, "/api/v1/events")
	// The QR code's URL serves the page, and the TV hears a phone opened it; a guess does not.
	resp, err := http.Get(remote)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Contains(page, []byte("Bijou 手机助手")) || len(page) > 30<<10 {
		t.Fatalf("page: %d, %d bytes", resp.StatusCode, len(page))
	}
	if p := readEvent(t, events, EvToast); p["message"] != "手机已连接扫码助手" {
		t.Fatalf("toast on scan = %v", p)
	}
	base, key, _ := strings.Cut(remote, "/remote?k=")
	if resp, _ := http.Get(base + "/remote?k=wrong"); resp.StatusCode != 403 {
		t.Fatalf("wrong key = %d", resp.StatusCode)
	}
	send := func(path, key string, body any) *http.Response {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", base+"/remote/api/"+path, bytes.NewReader(b))
		req.Header.Set("X-Remote-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	push := func(path string, body any) int {
		resp := send(path, key, body)
		resp.Body.Close()
		return resp.StatusCode
	}
	// The page's connection line: the TV's name, or 403 for an old QR code.
	ping := send("ping", key, struct{}{})
	var pong struct{ Name string }
	json.NewDecoder(ping.Body).Decode(&pong)
	ping.Body.Close()
	if ping.StatusCode != 200 || pong.Name != "客厅电视" {
		t.Fatalf("ping = %d %+v", ping.StatusCode, pong)
	}
	if stale := send("ping", "old", struct{}{}); stale.StatusCode != 403 {
		t.Fatalf("ping with an old key = %d", stale.StatusCode)
	}
	if st := push("search", map[string]string{"query": "video", "mode": "retired"}); st != 400 {
		t.Fatalf("unsupported mode = %d", st)
	}
	if st := push("open", map[string]string{"text": "https://example.invalid/video/123"}); st != 400 {
		t.Fatalf("unsupported link = %d", st)
	}
	push("search", map[string]string{"query": "三体", "mode": "bili"})
	if p := readEvent(t, events, EvRemoteSearch); p["query"] != "三体" || p["mode"] != "bili" {
		t.Fatalf("search event = %v", p)
	}
	for _, link := range []string{
		"【标题】 https://www.bilibili.com/video/BV1xx411c7mD?share=1",
		"https://player.bilibili.com/player.html?isOutside=true&bvid=BV1xx411c7mD&p=1",
	} {
		push("open", map[string]string{"text": link})
		if p := readEvent(t, events, EvRemoteOpen); p["source"] != "bili" || p["id"] != "BV1xx411c7mD" {
			t.Fatalf("open event for %q = %v", link, p)
		}
	}
	push("open", map[string]string{"text": "https://youtu.be/M7lc1UVf-VE"})
	if p := readEvent(t, events, EvRemoteOpen); p["source"] != "youtube" || p["id"] != "M7lc1UVf-VE" {
		t.Fatalf("YouTube open event = %v", p)
	}
	push("key", map[string]string{"key": "ok"})
	if p := readEvent(t, events, EvRemoteKey); p["key"] != "ok" {
		t.Fatalf("key event = %v", p)
	}
	if st := push("key", map[string]string{"key": "power"}); st != 400 {
		t.Fatalf("unknown key = %d", st)
	}
	push("proxy", map[string]string{"proxyUrl": "socks5://192.168.1.2:1080"})
	if p := readEvent(t, events, EvRemoteProxy); p["proxyUrl"] != "socks5://192.168.1.2:1080" {
		t.Fatalf("proxy event = %v", p)
	}
}

func TestParseOpen(t *testing.T) {
	for in, want := range map[string]openTarget{
		"https://youtu.be/dQw4w9WgXcQ?si=x":                {Source: ModeYouTube, ID: "dQw4w9WgXcQ"},
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=10": {Source: ModeYouTube, ID: "dQw4w9WgXcQ"},
		"https://youtube.com/shorts/dQw4w9WgXcQ":           {Source: ModeYouTube, ID: "dQw4w9WgXcQ"},
		"av170001":                                         {Source: ModeBili, ID: "av170001"},
	} {
		if got, ok := parseOpen(in); !ok || got != want {
			t.Errorf("parseOpen(%q) = %+v %v, want %+v", in, got, ok, want)
		}
	}
	if _, ok := parseOpen("流浪地球"); ok {
		t.Error("a plain search word parsed as a link")
	}
}

func TestNativeBridgeRoundTrip(t *testing.T) {
	c := startCore(t, Config{})
	conn := dialWS(t, c, "/api/v1/native/bridge")
	go func() { // the Android app's side
		ctx := context.Background()
		for {
			var req bridgeRequest
			if err := wsjson.Read(ctx, conn, &req); err != nil {
				return
			}
			p := req.Params.(map[string]any)
			_ = wsjson.Write(ctx, conn, map[string]any{"id": req.ID, "result": map[string]any{
				"value": `{"echo":` + jsonString(p["url"].(string)) + `}`,
			}})
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for !c.env.bridge.Connected() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	v, err := bridgeEval(t.Context(), c.env.bridge, "https://www.youtube.com/", "return 1", true)
	if err != nil || string(v) != `{"echo":"https://www.youtube.com/"}` {
		t.Fatalf("eval = %s, %v", v, err)
	}
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }
func TestProgressGoesToHistoryAndDeleteHidesIt(t *testing.T) {
	c := startCore(t, Config{})
	card := MediaCard{Source: ModeBili, ID: "BV1xx411c7mD", Title: "标题", Cover: c.env.ImageURL(ModeBili, "https://i0.hdslb.com/a.jpg")}
	call(t, c, "POST", "/api/v1/play/progress", ProgressReport{Card: card, PositionSec: 145, DurationSec: 620}, nil)
	var h struct{ Items []MediaCard }
	call(t, c, "GET", "/api/v1/hub/history?limit=10", nil, &h)
	if len(h.Items) != 1 || h.Items[0].ProgressSec != 145 || h.Items[0].WatchedAt == nil ||
		!strings.Contains(h.Items[0].Cover, "/api/v1/image?") || !strings.Contains(h.Items[0].Cover, "hdslb.com") {
		t.Fatalf("history = %+v", h.Items)
	}
	if got := c.env.hub.Recent(0)[0].Cover; got != "https://i0.hdslb.com/a.jpg" {
		t.Fatalf("hub keeps %q, want the site's cover", got)
	}
	call(t, c, "DELETE", "/api/v1/hub/history?source=bili&id=BV1xx411c7mD", nil, nil)
	call(t, c, "GET", "/api/v1/hub/history", nil, &h)
	if len(h.Items) != 0 {
		t.Fatalf("after delete: %+v", h.Items)
	}
}

func TestHistoryFiltersUnknownHubSources(t *testing.T) {
	c := startCore(t, Config{})
	now := time.Now()
	c.env.hub.RecordBatch([]hub.Item{
		{Source: hub.Source("retired"), ID: "7001", Title: "旧视频", WatchedAt: now},
		{Source: hub.Bili, ID: "BV1xx411c7mD", Title: "哔哩哔哩视频", WatchedAt: now.Add(-time.Minute)},
	})
	for _, path := range []string{"/api/v1/hub/history", "/api/v1/hub/history?limit=1"} {
		var h struct{ Items []MediaCard }
		if st := call(t, c, "GET", path, nil, &h); st != http.StatusOK {
			t.Fatalf("%s: status %d", path, st)
		}
		if len(h.Items) != 1 || h.Items[0].Source != ModeBili || h.Items[0].ID != "BV1xx411c7mD" {
			t.Fatalf("%s: items = %+v, want only Bilibili item", path, h.Items)
		}
	}
}

func BenchmarkMergedHistory(b *testing.B) {
	c, err := Start(b.TempDir(), b.TempDir(), Config{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(c.Stop)
	const total = 1000
	base := time.Now()
	items := make([]hub.Item, total)
	for i := range items {
		src := hubSource(modes[i%len(modes)])
		if i%4 == 0 {
			src = hub.Source("retired")
		}
		items[i] = hub.Item{
			Source:    src,
			ID:        fmt.Sprintf("item-%d", i),
			Title:     fmt.Sprintf("title-%d", i),
			WatchedAt: base.Add(-time.Duration(i) * time.Second),
		}
	}
	c.env.hub.RecordBatch(items)
	if err := c.env.hub.Flush(); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		got := c.mergedHistory(ctx)
		if len(got) == 0 {
			b.Fatal("empty mergedHistory")
		}
	}
}

// TestCompanionPairSyncAndHandoff pairs the core with a real desktop
// companion server: the pairing brings the desktop's sessions, settings and
// history over, and the TV plays the episode named by the desktop's handoff.
func TestCompanionPairSyncAndHandoff(t *testing.T) {
	desk, _ := hub.OpenLog("")
	desk.Record(hub.Item{Source: hub.Bili, ID: "BV9", Title: "桌面看的", Progress: 90 * time.Second, WatchedAt: time.Now().Add(-time.Minute)})
	srv := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "书房电脑"}, companion.Handlers{
		History: desk,
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{Path: "bilibili-session.json", Data: []byte(`{"SESSDATA":"x"}`)},
				{Path: "settings.json", Data: []byte(`{"proxyUrl":"http://10.0.0.2:7890","danmakuBlock":["test"]}`)},
				{Path: "../escape.json", Data: []byte(`{}`)},
			}}, nil
		},
	})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	c := startCore(t, Config{DeviceID: "tv-test", DeviceName: "客厅电视"})
	events := dialWS(t, c, "/api/v1/events")
	code, _ := srv.NewCode()
	var paired map[string]any
	if st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{"host": "127.0.0.1", "port": srv.Port(), "code": code}, &paired); st != 200 || paired["peerName"] != "书房电脑" {
		t.Fatalf("pair: %d %v", st, paired)
	}
	if p := readEvent(t, events, EvToast); !strings.Contains(p["message"].(string), "已从电脑同步 2 项") {
		t.Fatalf("sync toast = %v", p)
	}
	sess, err := os.ReadFile(filepath.Join(c.env.profileDir, "bilibili-session.json"))
	if err != nil || string(sess) != `{"SESSDATA":"x"}` {
		t.Fatalf("session = %s, %v", sess, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(c.env.profileDir)), "escape.json")); err == nil {
		t.Fatal("a path outside the config dir was written")
	}
	if s := c.env.settings.Get(); s.ProxyURL != "http://10.0.0.2:7890" || len(s.DanmakuBlock) != 1 || s.DanmakuBlock[0] != "test" {
		t.Fatalf("settings = %+v", s)
	}
	found := false
	for _, it := range c.env.hub.Recent(0) {
		found = found || it.ID == "BV9"
	}
	if !found {
		t.Fatal("the desktop's history did not come over")
	}
	deadline := time.Now().Add(10 * time.Second)
	for srv.Online() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	for _, tc := range []struct {
		name                 string
		count, number, index int
	}{
		{"movie", 1, 1, 0},
		{"series first", 3, 1, 0},
		{"series last", 3, 3, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			it := hub.Item{Source: hub.Bili, ID: fakeBV, Episode: tc.number, Progress: 42 * time.Second}
			if srv.Handoff(companion.Handoff{Item: it, Episode: tc.index, PositionSec: 42}) != 1 {
				t.Fatal("the TV's event stream is not up")
			}
			p := readEvent(t, events, EvHandoff)
			card := p["card"].(map[string]any)
			if card["id"] != it.ID || card["source"] != string(it.Source) || card["episode"] != float64(tc.number) ||
				p["episode"] != float64(tc.index) || p["positionSec"] != float64(42) {
				t.Fatalf("handoff = %v", p)
			}
		})
	}
	var st map[string]any
	call(t, c, "GET", "/api/v1/companion/status", nil, &st)
	if st["paired"] != true || st["online"] != true {
		t.Fatalf("status = %v", st)
	}
}

func TestLocalFavorites(t *testing.T) {
	c := startCore(t, Config{})
	for _, m := range []Mode{ModeBili, ModeYouTube} {
		in := Interaction{Source: m, ID: "same", Action: "collect", On: true, Card: MediaCard{Title: string(m), Cover: c.env.ImageURL(m, "https://example.com/p.jpg"), DurationSec: 42}}
		var a PlayActions
		if status := call(t, c, "POST", "/api/v1/play/interact", in, &a); status != 200 || !a.Collected || !a.CanCollect || c.modes[m].loaded() != nil {
			t.Fatalf("local save for %s: %d %+v", m, status, a)
		}
	}
	rows, err := c.env.favorites.List()
	if err != nil || len(rows) != 2 || rows[0].Cover != "https://example.com/p.jpg" {
		t.Fatalf("stored rows: %+v %v", rows, err)
	}
	var page FeedPage
	if status := call(t, c, "GET", "/api/v1/modes/bili/feed?channel=favorites", nil, &page); status != 200 || len(page.Items) != 2 || page.Items[0].Source != ModeYouTube || page.Items[0].DurationSec != 42 || c.modes[ModeBili].loaded() != nil {
		t.Fatalf("local library: %d %+v", status, page)
	}
	in := Interaction{Source: ModeYouTube, ID: "same", Action: "collect", On: false}
	var a PlayActions
	if status := call(t, c, "POST", "/api/v1/play/interact", in, &a); status != 200 || a.Collected || !c.env.favorites.Has(hub.Bili, "same") || c.env.favorites.Has(hub.YouTube, "same") {
		t.Fatalf("remove: %d %+v", status, a)
	}
}
