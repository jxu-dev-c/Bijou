// Package sharelink reads a video out of what was shared: a link, a BV or
// av number, or a share text with words around them. The TV's phone
// remote and the bijou CLI read targets with it; it holds no UI.
package sharelink

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// Link is a video a shared text names: its source and id, and the link
// itself where the mode resolves it (short links).
type Link struct {
	Source hub.Source
	ID     string
	URL    string
}

var (
	reBV   = regexp.MustCompile(`\b(BV[0-9A-Za-z]{10})\b`)
	reURL  = regexp.MustCompile(`https?://[^\s<>"'，。]+`)
	reYTID = regexp.MustCompile(`^[0-9A-Za-z_-]{11}$`)
	reAVID = regexp.MustCompile(`(?i)\bav(\d+)\b`)
)

// Parse reads what was shared: a BV or av number, or a link to a video on
// one of the modes' sites (a share text with words around it is fine).
// Bilibili short links stay as URLs for the client to resolve.
func Parse(text string) (Link, bool) {
	text = strings.TrimSpace(text)
	raw := reURL.FindString(text)
	if raw == "" {
		if m := reBV.FindStringSubmatch(text); m != nil {
			return Link{Source: hub.Bili, ID: m[1]}, true
		}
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
		if m := reBV.FindStringSubmatch(u.Path); m != nil {
			return Link{Source: hub.Bili, ID: m[1]}, true
		}
		if id := u.Query().Get("bvid"); id != "" && reBV.FindString(id) == id {
			return Link{Source: hub.Bili, ID: id}, true
		}
		return Link{Source: hub.Bili, URL: raw}, true
	}
	return Link{}, false
}
