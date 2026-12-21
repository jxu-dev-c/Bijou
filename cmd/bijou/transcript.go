package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// What a video says, and what its site says of it (#24).

func videoInfo(fs *flag.FlagSet) func(r *request) error {
	var target string
	targetFlag(fs, &target)
	return func(r *request) error {
		var v agentapi.VideoInfo
		if err := r.get(agentapi.RouteVideo, url.Values{"target": {target}}, &v); err != nil {
			return err
		}
		return r.show(v, func(w io.Writer) { writeVideo(w, v) })
	}
}

func writeVideo(w io.Writer, v agentapi.VideoInfo) {
	line := func(name, value string) {
		if value != "" {
			fmt.Fprintf(w, "%s：%s\n", name, value)
		}
	}
	line("标题", v.Title)
	line("分集", v.PartTitle)
	line("作者", v.Author)
	line("链接", v.URL)
	if v.DurationSec > 0 {
		line("时长", agentapi.Clock(v.DurationSec))
	}
	line("发布", when(v.PublishedAt)+v.Published)
	if s := v.Stats; s != nil {
		var out []string
		for _, x := range []struct {
			name string
			n    int64
			text string
		}{{"播放", s.Views, s.ViewsText}, {"点赞", s.Likes, s.LikesText}, {"评论", s.Comments, ""}, {"弹幕", s.Danmaku, ""}, {"投币", s.Coins, ""}, {"收藏", s.Favorites, ""}} {
			if x.text == "" && x.n > 0 {
				x.text = strconv.FormatInt(x.n, 10)
			}
			if x.text != "" {
				out = append(out, x.name+" "+x.text)
			}
		}
		line("数据", strings.Join(out, "，"))
	}
	line("标签", strings.Join(v.Tags, "、"))
	line("限制", v.Restricted)
	line("说明", v.Note)
	line("简介", v.Description)
	for _, ch := range v.Chapters {
		fmt.Fprintf(w, "章节 %d [%s] %s\n", ch.Index, agentapi.Clock(ch.Start), ch.Title)
	}
	for _, p := range v.Parts {
		row(w, fmt.Sprintf("P%d", p.Index), p.Title, agentapi.Clock(p.DurationSec))
	}
	if s := v.Season; s != nil {
		line("合集", s.Title)
		for _, e := range s.Episodes {
			row(w, strconv.Itoa(e.Index), e.Target, e.Title, agentapi.Clock(e.DurationSec))
		}
	}
}

func transcript(fs *flag.FlagSet) func(r *request) error {
	var q agentapi.TranscriptQuery
	var window, chars, chapter string
	targetFlag(fs, &q.Target)
	fs.StringVar(&q.Lang, "lang", "", "哪种语言，如 en、zh-CN；默认视频原来的语言")
	fs.StringVar(&q.Kind, "kind", "", "哪种字幕：manual、auto、translated、aisub 或 asr")
	fs.StringVar(&q.Around, "around", "", "只要这个时间前后的：now 或 12:34")
	fs.StringVar(&window, "window", "", "--around 前后一共多长，默认 90s")
	fs.StringVar(&q.From, "from", "", "从哪里开始")
	fs.StringVar(&q.To, "to", "", "到哪里为止")
	fs.StringVar(&chapter, "chapter", "", "只要第几章")
	fs.StringVar(&chars, "max-chars", "", "最多多少个字，从两端往中间删")
	fs.BoolVar(&q.Refresh, "refresh", false, "不用缓存的字幕；和 --allow-asr 一起用时重新转写")
	allow := fs.Bool("allow-asr", false, "没有字幕就用你配置的语音识别接口转写整片，可能会收费")
	minutes := fs.String("max-minutes", "", "视频超过多少分钟就不转写")
	async := fs.Bool("async", false, "不等转写完成，只给出任务 id；要和 --kind asr --allow-asr 一起用")
	return func(r *request) (err error) {
		if window != "" {
			if q.Window, err = agentapi.ParseWindow(window); err != nil {
				return err
			}
		}
		if q.MaxChars, err = agentapi.ParseLimit(chars); err != nil {
			return err
		}
		if q.Chapter, err = agentapi.ParseLimit(chapter); err != nil {
			return err
		}
		if err := q.Check(); err != nil {
			return err
		}
		ask := agentapi.Transcribe{Target: q.Target, Lang: q.Lang, AllowASR: *allow, Refresh: q.Refresh}
		if ask.MaxMinutes, err = agentapi.ParseLimit(*minutes); err != nil {
			return err
		}
		switch {
		case *allow && q.Kind != "" && q.Kind != agentapi.KindASR:
			return usageError{errors.New("--allow-asr 只能和 --kind asr 一起用")}
		case !*allow && (*async || *minutes != ""):
			return usageError{errors.New("--async 和 --max-minutes 要和 --allow-asr 一起用")}
		case *async && q.Kind != agentapi.KindASR:
			return usageError{errors.New("--async 要和 --kind asr 一起用")}
		}
		if *async {
			var j agentapi.TranscriptJob
			if err := r.send(agentapi.RouteTranscribe, ask, &j); err != nil {
				return err
			}
			return r.showJob(j)
		}
		var t agentapi.Transcript
		if again := *allow && q.Refresh && q.Kind == agentapi.KindASR; !again {
			err = r.get(agentapi.RouteTranscript, q.Values(), &t)
			none := agentapi.Code(err) == agentapi.CodeNoTranscript
			if err == nil {
				none = t.Kind == agentapi.KindAISub // which has heard only a part
			}
			if !*allow || !none {
				if err != nil {
					return err
				}
				return r.showTranscript(t)
			}
		}
		j, err := r.transcribe(ask)
		if err != nil {
			return err
		}
		// What was asked about may have changed since, as focus does.
		q.Target, q.Kind, q.Lang, q.Refresh = j.Target.String(), agentapi.KindASR, j.Lang, false
		if err := r.get(agentapi.RouteTranscript, q.Values(), &t); err != nil {
			return err
		}
		return r.showTranscript(t)
	}
}

// showTranscript writes t in the format asked for; what the text formats
// leave out goes to stderr.
func (r *request) showTranscript(t agentapi.Transcript) error {
	if r.format != "json" {
		if !t.Complete {
			fmt.Fprintln(r.stderr, "bijou: 这份字幕只覆盖视频的一部分")
		}
		if t.Truncated {
			fmt.Fprintln(r.stderr, "bijou: 字幕被 --max-chars 截短了")
		}
		if t.Note != "" {
			fmt.Fprintln(r.stderr, "bijou:", t.Note)
		}
	}
	return r.show(t, func(w io.Writer) { io.WriteString(w, t.Text(r.format)) })
}

func transcriptTracks(fs *flag.FlagSet) func(r *request) error {
	var target string
	targetFlag(fs, &target)
	return func(r *request) error {
		var t agentapi.Tracks
		if err := r.get(agentapi.RouteTracks, url.Values{"target": {target}}, &t); err != nil {
			return err
		}
		return r.show(t, func(w io.Writer) {
			for _, s := range t.Tracks {
				row(w, s.Lang, s.Kind, s.Label)
			}
		})
	}
}
