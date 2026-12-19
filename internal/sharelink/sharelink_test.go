package sharelink

import (
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func TestParseSupportedLinks(t *testing.T) {
	for text, want := range map[string]Link{
		"看看 BV1xx411c7mD": {Source: hub.Bili, ID: "BV1xx411c7mD"},
		"av123":           {Source: hub.Bili, ID: "av123"},
		"https://www.bilibili.com/video/BV1xx411c7mD/?p=2":              {Source: hub.Bili, ID: "BV1xx411c7mD"},
		"https://player.bilibili.com/player.html?bvid=BV1xx411c7mD":     {Source: hub.Bili, ID: "BV1xx411c7mD"},
		"https://www.bilibili.com/video/BV1xx411c7mD?bvid=BV1yy411c7mD": {Source: hub.Bili, ID: "BV1xx411c7mD"},
		"分享 https://b23.tv/xyz。":                                        {Source: hub.Bili, URL: "https://b23.tv/xyz"},
		"https://youtu.be/M7lc1UVf-VE?si=abc":                           {Source: hub.YouTube, ID: "M7lc1UVf-VE"},
		"https://m.youtube.com/watch?v=M7lc1UVf-VE":                     {Source: hub.YouTube, ID: "M7lc1UVf-VE"},
		"https://youtube.com/shorts/M7lc1UVf-VE":                        {Source: hub.YouTube, ID: "M7lc1UVf-VE"},
		"https://youtube.com/live/M7lc1UVf-VE":                          {Source: hub.YouTube, ID: "M7lc1UVf-VE"},
	} {
		if got, ok := Parse(text); !ok || got != want {
			t.Errorf("Parse(%q) = %+v, %v, want %+v", text, got, ok, want)
		}
	}
	for _, text := range []string{
		"", "https://example.org/a.mp4", "https://youtube.com.example.org/watch?v=M7lc1UVf-VE",
		"https://bilibili.com@example.org/video/BV1xx411c7mD", "https://example.org/av123", "https://youtu.be/malformed",
		"https://player.bilibili.com.example.org/player.html?bvid=BV1xx411c7mD",
	} {
		if got, ok := Parse(text); ok {
			t.Errorf("Parse(%q) accepted unsupported source: %+v", text, got)
		}
	}
}
