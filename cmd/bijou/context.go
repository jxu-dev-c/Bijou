package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/localdata"
)

// What an agent answers from in one (#25), and the two ways to find a video.

func contextCommand(fs *flag.FlagSet) func(r *request) error {
	var q agentapi.ContextQuery
	var window, with, chars string
	targetFlag(fs, &q.Target)
	fs.StringVar(&window, "window", "", "当前位置前后一共多长的字幕，默认 120s")
	fs.StringVar(&with, "with", "", "还要这些：comments、danmaku，逗号分隔")
	fs.StringVar(&chars, "max-chars", "", "整个 JSON 最多多少个字：依次压简介、章节、弹幕、评论、字幕")
	return func(r *request) error {
		q, err := agentapi.ParseContextQuery(url.Values{"target": {q.Target}, "window": {window}, "with": {with}, "maxChars": {chars}})
		if err != nil {
			return err
		}
		if _, err := agentapi.ParseTarget(q.Target); err != nil {
			return err
		}
		var c agentapi.Context
		if err := r.get(agentapi.RouteContext, q.Values(), &c); err != nil {
			return err
		}
		return r.show(c, func(w io.Writer) { writeContext(w, c) })
	}
}

func writeContext(w io.Writer, c agentapi.Context) {
	if p := c.Player; p != nil {
		writeNow(w, agentapi.NowPlaying{Focused: &p.Slot, Players: []agentapi.PlayerSnapshot{*p}}, time.Now())
		fmt.Fprintln(w)
	}
	writeVideo(w, c.Video)
	missing := func(what string, err *agentapi.Error) {
		if err != nil {
			fmt.Fprintf(w, "\n没有%s：%s（%s）\n", what, err.Message, err.Code)
		}
	}
	if t := c.Transcript; t != nil {
		fmt.Fprintf(w, "\n字幕（%s %s）：\n%s", t.Lang, t.Kind, t.Text)
	}
	missing("字幕", c.TranscriptError)
	if c.Danmaku != nil {
		fmt.Fprintln(w, "\n弹幕：")
		writeDanmaku(w, *c.Danmaku)
	}
	missing("弹幕", c.DanmakuError)
	if c.Comments != nil {
		fmt.Fprintln(w, "\n评论：")
		writeComments(w, c.Comments.Items, "")
	}
	missing("评论", c.CommentsError)
	if c.Note != "" {
		fmt.Fprintln(w, "\n"+c.Note)
	}
}

// resolve answers what the text alone tells when the app does not run.
func resolve(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		s, err := r.one("resolve 少了链接、BV 号、av 号或分享文本")
		if err != nil {
			return err
		}
		if _, _, err := agentapi.ParseLink(s); err != nil {
			return err
		}
		v, err := local(r, agentapi.RouteResolve, url.Values{"target": {s}}, func(localdata.Dir) (agentapi.Resolved, error) { return agentapi.ResolveText(s) })
		if err != nil {
			return err
		}
		return r.show(v, func(w io.Writer) {
			title := v.Title
			if v.PartTitle != "" {
				title += " · " + v.PartTitle
			}
			row(w, v.Name, title, v.Author, v.URL)
			if v.Note != "" {
				fmt.Fprintln(w, v.Note)
			}
		})
	}
}

func search(fs *flag.FlagSet) func(r *request) error {
	query := listFlags(fs, false)
	return func(r *request) error {
		q, err := query()
		if err != nil {
			return err
		}
		if len(r.args) == 0 || strings.TrimSpace(r.args[0]) == "" {
			return usageError{errors.New("search 少了要搜的内容")}
		}
		v := q.Values()
		v.Set("q", r.args[0])
		var s agentapi.SearchResults
		if err := r.get(agentapi.RouteSearch, v, &s); err != nil {
			return err
		}
		return r.show(s, func(w io.Writer) {
			for _, g := range s.Groups {
				writeItems(w, g.Items)
				if g.Error != nil {
					fmt.Fprintf(r.stderr, "bijou: %s：%s（%s）\n", g.Source.Label(), g.Error.Message, g.Error.Code)
				}
			}
		})
	}
}
