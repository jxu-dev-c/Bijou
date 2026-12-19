package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func han(texts []string, skip ...string) []string {
	var out []string
	for _, s := range texts {
		if hasHan(s) && !contains(skip, s) {
			out = append(out, s)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// chooseLang picks name in 设置 → 外观与窗口's Language segmented control.
func chooseLang(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(tl("外观与窗口")); err != nil {
		t.Fatalf("外观与窗口: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click(name); err != nil {
		t.Fatalf("%s: %v; %q", name, err, tt.Texts())
	}
	tt.Frame()
}

// #228: Language in 外观与窗口 turns the whole window English at once, every
// settings page with it, is kept in settings.json for the next launch, and
// turns it back to Chinese the same way.
func TestEnglishLanguageSetting(t *testing.T) {
	defer setUILang("")
	file := filepath.Join(t.TempDir(), "settings.json")
	a := testApp(&app{})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	chooseLang(t, tt, "English")
	if !tt.HasText("Settings") || !tt.HasText("Appearance") || tt.HasText("外观与窗口") {
		t.Fatalf("English did not take at once: %q", tt.Texts())
	}
	keep := []string{"Language · 界面语言", "Language / 界面语言", "简体中文", "@作者", "作"} // the picker, and the video behind
	for _, name := range settingsPageNames {
		if err := tt.Click(tl(name)); err != nil {
			t.Fatalf("page %s: %v; %q", tl(name), err, tt.Texts())
		}
		tt.Frame()
		body, _ := tt.Find(tl(name))
		var left []string
		for range 8 { // the whole page, scrolled through
			for _, s := range han(tt.Texts(), keep...) {
				if !contains(left, s) {
					left = append(left, s)
				}
			}
			tt.Scroll(body.X+300, body.Y+200, 0, 300)
			tt.Frame()
		}
		if len(left) > 0 {
			t.Errorf("settings → %s still shows Chinese: %q", tl(name), left)
		}
	}

	flushTestSettings(t, a)
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"lang": "en"`) {
		t.Fatalf("English not saved: %s %v", b, err)
	}
	setUILang("")
	next := testApp(&app{})
	next.loadSettings(file)
	if uiLang() != langEnglish {
		t.Fatal("the next launch did not read English back")
	}
	tt2 := newTester(next)
	tt2.Frame()
	if err := tt2.Click("Settings"); err != nil {
		t.Fatalf("the next launch's dock not English: %v; %q", err, tt2.Texts())
	}
	tt2.Frame()

	chooseLang(t, tt2, "简体中文")
	if !tt2.HasText("外观与窗口") || tt2.HasText("Appearance") {
		t.Fatalf("Chinese did not come back: %q", tt2.Texts())
	}
	flushTestSettings(t, next)
	if b, _ := os.ReadFile(file); strings.Contains(string(b), `"lang"`) {
		t.Fatalf("Chinese still saved as another language: %s", b)
	}
}

// In English the choices still do what they do in Chinese, and save the
// same values: 互动面板位置 and 切走窗口时.
func TestEnglishKeepsChoicesWorking(t *testing.T) {
	setUILang(langEnglish)
	defer setUILang("")
	a := testApp(&app{secondary: []secondaryPage{pageSettings}})
	tt := newTester(a)
	tt.Frame()
	clickScrolled(t, a, tt, tl("下方"))
	tt.Frame()
	if !a.commentsBelow {
		t.Fatalf("评论区下方 %v", a.commentsBelow)
	}
	if err := tt.Click(tl("外观与窗口")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clickScrolled(t, a, tt, tl("自动暂停"))
	tt.Frame()
	if a.blurAction != blurPause || a.current().BlurAction != blurPause {
		t.Fatalf("自动暂停 saved as %q", a.blurAction)
	}
}

func TestTlTemplates(t *testing.T) {
	setUILang(langEnglish)
	defer setUILang("")
	for zh, want := range map[string]string{
		"已关注 阿三":          "Followed 阿三",
		"点赞没成功：timeout":   "Like failed: timeout",
		"取消点赞没成功：timeout": "Unlike failed: timeout",
		"赞评论没成功：x":        "Couldn't like the comment: x",
		"取消赞评论没成功：x":      "Couldn't unlike the comment: x",
		"一条视频的标题":         "一条视频的标题",
	} {
		if got := tl(zh); got != want {
			t.Errorf("tl(%q) = %q, want %q", zh, got, want)
		}
	}
	if got := tl(fmt.Sprintf("共 %d 集", 12)); got != "12 episodes" {
		t.Errorf("共 12 集 = %q", got)
	}
	if got := tl("SVP 插帧（mpv）"); got != "SVP frame interpolation (mpv)" {
		t.Errorf("SVP 插帧（mpv） = %q", got)
	}
	if got := tl("Anime4K（mpv）"); got != "Anime4K (mpv)" {
		t.Errorf("Anime4K（mpv） = %q", got)
	}
	if count(12345) != "12.3K" || biliCount(250_000_000) != "250M" {
		t.Errorf("counts: %s %s", count(12345), biliCount(250_000_000))
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	if got := ago(now.Add(-3*time.Hour), now); got != "3 h ago" {
		t.Errorf("ago = %q", got)
	}
}

// In English each mode's window, its dock, tabs, bars and empty pages,
// shows no Chinese of its own: what is left is the fixtures' titles and
// names.
func TestEnglishModes(t *testing.T) {
	setUILang(langEnglish)
	defer setUILang("")
	fixtures := []string{"@作者", "作", "作者"}
	look := func(t *testing.T, a *app, tt *ui.Tester, frames int) {
		t.Helper()
		var left []string
		for range frames {
			select {
			case fn := <-a.posted:
				fn()
			case <-time.After(10 * time.Millisecond):
			}
			tt.Frame()
			for _, s := range han(tt.Texts(), fixtures...) {
				if !contains(left, s) {
					left = append(left, s)
				}
			}
		}
		if len(left) > 0 {
			t.Errorf("%s shows Chinese: %q", a.mode, left)
		}
	}
	t.Run("youtube", func(t *testing.T) {
		a := testApp(&app{posted: make(chan func(), 64)})
		a.switchMode(modeYouTube)
		tt := newTester(a)
		look(t, a, tt, 3)
		if err := tt.Click(tl("切换模式")); err != nil { // the brand menu: every mode
			t.Fatalf("%v; %q", err, tt.Texts())
		}
		look(t, a, tt, 2)
	})
	t.Run("bili", func(t *testing.T) {
		a, tt, _ := newBiliTestApp(t, &stubBiliService{})
		a.switchMode(modeBili)
		look(t, a, tt, 20)
	})
	t.Run("hub", func(t *testing.T) {
		a := newHubApp(t) // loads settings, Chinese in them
		setUILang(langEnglish)
		tt := newTester(a)
		tt.Frame()
		if err := tt.Click(tl("历史")); err != nil {
			t.Fatalf("%v; %q", err, tt.Texts())
		}
		drainPost(t, a)
		look(t, a, tt, 3)
	})
}
