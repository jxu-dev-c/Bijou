// Package leaktest checks that what bijou gives an agent holds no login, key
// or token (#21): a profile whose every secret carries a mark, and a check
// that no output does. Each new command's tests run it over that profile.
package leaktest

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mark is in every secret of the profile Write makes.
const Mark = "LEAKMARK7f3a"

// Settings is a settings.json with every secret set, the proxy's and the
// 空降助手 server's passwords, and the tokens a platform since removed left.
const Settings = `{
	"agentRead": true, "volume": 0.4, "keyBindings": {"speedUp": "Shift+Period"},
	"aiSub": {"baseUrl": "https://user:LEAKMARK7f3a-base@asr.example.com/v1?key=LEAKMARK7f3a-query", "model": "whisper-1",
		"apiKey": "sk-LEAKMARK7f3a-asr", "llmApiKey": "sk-LEAKMARK7f3a-llm",
		"llmBaseUrl": "https://llm.example.com/v1", "oldSecret": "LEAKMARK7f3a-old"},
	"proxyUrl": "http://user:LEAKMARK7f3a-proxy@127.0.0.1:7890",
	"biliSponsorServer": "https://user:LEAKMARK7f3a-sponsor@sponsor.example.com",
	"extPlayerArgs": "--http-proxy=http://user:LEAKMARK7f3a-args@127.0.0.1:7890 --fs",
	"douyinToken": "LEAKMARK7f3a-douyin", "kick": {"accessToken": "LEAKMARK7f3a-kick"}
}`

// Files are the profile's files but settings.json: the logins, whose bytes
// no command may read out, and the user's data.
var Files = map[string]string{
	"bilibili-session.json": `{"cookies":[{"name":"SESSDATA","value":"LEAKMARK7f3a-sessdata"}],"csrf":"LEAKMARK7f3a-csrf"}`,
	"bilibili-device.json":  `{"buvid3":"LEAKMARK7f3a-buvid"}`,
	"youtube-session.json":  `{"refresh_token":"LEAKMARK7f3a-refresh"}`,
	"companion.json":        `{"devices":[{"token":"LEAKMARK7f3a-companion"}]}`,
	"webdav.json":           `{"password":"LEAKMARK7f3a-webdav"}`,
	"hub.json": `{"version":1,"watched":[
		{"src":"bili","id":"BV1xx411c7mD","title":"B站视频","author":"阿三","dur":600000000000,"pos":60000000000,"at":"2026-12-13T20:15:00Z"},
		{"src":"youtube","id":"dQw4w9WgXcQ","title":"YouTube 视频","live":true,"at":"2026-12-14T20:15:00Z"},
		{"src":"bili","id":"BV1hidden111","title":"删掉的","at":"2026-12-10T00:00:00Z"},
		{"src":"douyin","id":"LEAKMARK7f3a-removed","title":"旧平台","at":"2026-12-15T00:00:00Z"}],
		"searches":[{"q":"全局","at":"2026-12-14T20:15:00Z"},{"q":"油管","src":"youtube","at":"2026-12-13T20:15:00Z"}],
		"hidden":{"bili:BV1hidden111":"2026-12-11T00:00:00Z"}}`,
	"favorites.json": `[{"src":"bili","id":"BV1xx411c7mD","ref":123,"title":"收藏","savedAt":"2026-12-13T20:15:00Z"}]`,
	"notes.json": `[{"id":"n_1","createdAt":"2026-12-14T20:15:00Z","author":"user","target":{"source":"bili","id":"BV1xx411c7mD","part":2},"at":754,"text":"一条笔记","quote":"原话","tags":["概念"],"videoTitle":"B站视频"},
		{"id":"n_2","createdAt":"2026-12-13T20:15:00Z","author":"agent","target":{"source":"youtube","id":"dQw4w9WgXcQ"},"text":"整个视频","videoTitle":"YouTube 视频"}]`,
	"youtube-downloads.json": `[{"VideoID":"dQw4w9WgXcQ","Title":"下载","Dst":"/tmp/a.mp4","Video":{"URL":"https://r1.googlevideo.com/?sig=LEAKMARK7f3a-sabr"},
		"Completed":false,"Error":"Get \"https://r1.googlevideo.com/videoplayback?sig=LEAKMARK7f3a-dl\": EOF"}]`,
}

// Write puts the profile in dir.
func Write(t testing.TB, dir string) {
	t.Helper()
	put := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("settings.json", Settings)
	for name, body := range Files {
		put(name, body)
	}
}

// Check fails t where what holds out, what of command, holds a secret.
func Check(t testing.TB, command string, out []byte) {
	t.Helper()
	if i := bytes.Index(out, []byte(Mark)); i >= 0 {
		end := min(len(out), i+len(Mark)+12)
		t.Errorf("%s gives out a secret: …%s…", command, out[i:end])
	}
}

// Snapshot is what dir holds, to compare before and after a run that must
// write nothing.
func Snapshot(t testing.TB, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSocket != 0 {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		var sum [32]byte
		if fi.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum = sha256.Sum256(raw)
		}
		fmt.Fprintf(&b, "%s %v %v %x\n", path, fi.Mode(), fi.ModTime().UnixNano(), sum)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
