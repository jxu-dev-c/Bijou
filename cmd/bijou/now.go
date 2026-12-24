package main

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// now is what plays now (#22), each position brought up to when it answers
// as text; JSON gives it as the app saw it, with observedAt.
func now(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		var n agentapi.NowPlaying
		if err := r.get(agentapi.RouteNow, nil, &n); err != nil {
			return err
		}
		return r.show(n, func(w io.Writer) { writeNow(w, n, time.Now()) })
	}
}

func writeNow(w io.Writer, n agentapi.NowPlaying, at time.Time) {
	if len(n.Players) == 0 {
		fmt.Fprintln(w, "现在没有在播放的视频")
		if l := n.LastFocused; l != nil {
			fmt.Fprintf(w, "上次在看：%s（%s）\n    %s\n", l.Title, l.Target, l.URL)
		}
		return
	}
	for _, p := range n.Players {
		mark := " "
		if n.Focused != nil && *n.Focused == p.Slot {
			mark = "*"
		}
		fmt.Fprintf(w, "%s %s  %s\n", mark, p.Slot, p.Title)
		state := "播放中"
		switch {
		case p.Paused:
			state = "已暂停"
		case p.Seeking:
			state = "正在跳转"
		case p.Buffering:
			state = "缓冲中"
		}
		pos := "直播"
		if !p.IsLive {
			pos = agentapi.Clock(p.At(at)) + " / " + agentapi.Clock(p.DurationSec)
		}
		fmt.Fprintf(w, "    %s  %s  %gx  %s\n", pos, state, p.Rate, p.WindowMode)
		if p.PartTitle != "" {
			fmt.Fprintf(w, "    第 %d 集/P：%s\n", p.Page, p.PartTitle)
		}
		if p.Author != "" {
			fmt.Fprintf(w, "    %s\n", p.Author)
		}
		if p.Chapter != nil {
			fmt.Fprintf(w, "    章节 %d：%s\n", p.Chapter.Index, p.Chapter.Title)
		}
		if p.Cue != nil {
			fmt.Fprintf(w, "    字幕：%s\n", p.Cue.Text)
		}
		fmt.Fprintf(w, "    %s\n", p.URL)
	}
}
