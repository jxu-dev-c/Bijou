// Package sharelink reads a video out of what was shared: a link, a BV or
// av number, or a share text with words around them. The TV's phone
// remote and the bijou CLI read targets with it; it holds no UI.
package sharelink

import (
	"net/url"
	"regexp"
	"strings"

	"douyin/internal/hub"
)

// Link is a video a shared text names: its source and id, and the link
// itself where the mode resolves it (short links, Douyin's and TikTok's).
type Link struct {
	Source hub.Source
	ID     string
	URL    string
}

var (
	reBV      = regexp.MustCompile(`\b(BV[0-9A-Za-z]{10})\b`)
	reURL     = regexp.MustCompile(`https?://[^\s<>"'，。]+`)
	reYTID    = regexp.MustCompile(`^[0-9A-Za-z_-]{11}$`)
	reDigits  = regexp.MustCompile(`^\d{8,}$`)
	reAVID    = regexp.MustCompile(`(?i)\bav(\d+)\b`)
	reDYVideo = regexp.MustCompile(`/(?:video|note)/(\d+)`)
)

// Parse reads what was shared: a BV or av number, or a link to a video on
// one of the modes' sites (a share text with words around it is fine).
// Short links (b23.tv, v.douyin.com, vm.tiktok.com) go as URL, for the
// mode to resolve.
func Parse(text string) (Link, bool) {
	text = strings.TrimSpace(text)
	if m := reBV.FindStringSubmatch(text); m != nil {
		return Link{Source: hub.Bili, ID: m[1]}, true
	}
	raw := reURL.FindString(text)
	if raw == "" {
		if m := reAVID.FindStringSubmatch(text); m != nil {
			return Link{Source: hub.Bili, ID: "av" + m[1]}, true
		}
		return Link{}, false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Link{}, false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	host = strings.TrimPrefix(host, "m.")
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case host == "youtu.be" && reYTID.MatchString(segs[0]):
		return Link{Source: hub.YouTube, ID: segs[0]}, true
	case host == "youtube.com" || host == "music.youtube.com":
		if v := u.Query().Get("v"); reYTID.MatchString(v) {
			return Link{Source: hub.YouTube, ID: v}, true
		}
		if len(segs) == 2 && (segs[0] == "shorts" || segs[0] == "live") && reYTID.MatchString(segs[1]) {
			return Link{Source: hub.YouTube, ID: segs[1]}, true
		}
	case host == "b23.tv" || host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com"):
		return Link{Source: hub.Bili, URL: raw}, true
	case host == "douyin.com" || strings.HasSuffix(host, ".douyin.com") || host == "iesdouyin.com" || strings.HasSuffix(host, ".iesdouyin.com"):
		if m := reDYVideo.FindStringSubmatch(u.Path); m != nil {
			return Link{Source: hub.Douyin, ID: m[1], URL: raw}, true
		}
		if id := u.Query().Get("modal_id"); reDigits.MatchString(id) {
			return Link{Source: hub.Douyin, ID: id, URL: raw}, true
		}
		return Link{Source: hub.Douyin, URL: raw}, true
	case host == "tiktok.com" || strings.HasSuffix(host, ".tiktok.com"):
		if m := reDYVideo.FindStringSubmatch(u.Path); m != nil {
			return Link{Source: hub.TikTok, ID: m[1], URL: raw}, true
		}
		return Link{Source: hub.TikTok, URL: raw}, true
	}
	// Any other link: a stream or page MyTV may play.
	return Link{Source: hub.TVBox, URL: raw}, true
}
