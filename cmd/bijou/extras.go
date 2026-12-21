package main

import (
	"flag"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// What there is of a video beside its words (#30).

// frame has the app take the picture and writes the file itself: the app
// writes none where the command line says.
func frame(fs *flag.FlagSet) func(r *request) error {
	var q agentapi.FrameQuery
	targetFlag(fs, &q.Target)
	out := fs.String("out", "", "把 PNG 写到这个文件，- 是 stdout；不写时在 JSON 的 png 里（base64）")
	width := fs.String("max-width", "", "最宽多少像素，默认 1280")
	fs.BoolVar(&q.UI, "ui", false, "截整个窗口，不只是视频画面")
	return func(r *request) error {
		n, err := agentapi.ParseLimit(*width)
		if err != nil {
			return err
		}
		q.MaxWidth = n
		var f agentapi.Frame
		if err := r.get(agentapi.RouteFrame, q.Values(), &f); err != nil {
			return err
		}
		if *out != "" {
			if err := r.writeFile(*out, f.PNG); err != nil || *out == "-" {
				return err
			}
			f.PNG, f.Path = nil, *out
		}
		return r.show(f, func(w io.Writer) {
			at := "直播"
			if f.PositionSec != nil {
				at = agentapi.Clock(*f.PositionSec)
			}
			row(w, f.Title, at, fmt.Sprintf("%d×%d", f.Width, f.Height), f.Path)
			if f.Path == "" {
				fmt.Fprintln(r.stderr, "bijou: 图片没有保存；用 --out 文件.png")
			}
		})
	}
}

func comments(fs *flag.FlagSet) func(r *request) error {
	var q agentapi.CommentsQuery
	targetFlag(fs, &q.Target)
	top := fs.String("top", "", "最多几条，默认 20")
	fs.StringVar(&q.Sort, "sort", agentapi.SortHot, "hot 或 new；YouTube 只有 hot")
	fs.BoolVar(&q.Replies, "replies", false, "带上每条的第一页回复")
	return func(r *request) error {
		n, err := agentapi.ParseLimit(*top)
		if err != nil {
			return err
		}
		q.Top = n
		if _, err := agentapi.ParseCommentsQuery(q.Values()); err != nil {
			return err
		}
		var c agentapi.Comments
		if err := r.get(agentapi.RouteComments, q.Values(), &c); err != nil {
			return err
		}
		return r.show(c, func(w io.Writer) {
			writeComments(w, c.Items, "")
			r.note(c.Note)
		})
	}
}

// note tells a person what an answer leaves out.
func (r *request) note(s string) {
	if s != "" {
		fmt.Fprintln(r.stderr, "bijou:", s)
	}
}

func writeComments(w io.Writer, list []agentapi.Comment, indent string) {
	for _, c := range list {
		likes := c.LikesText
		if likes == "" && c.Likes > 0 {
			likes = strconv.FormatInt(c.Likes, 10)
		}
		if likes != "" {
			likes = "赞 " + likes
		}
		pinned := ""
		if c.Pinned {
			pinned = "置顶"
		}
		var about []string
		for _, s := range []string{c.Author, when(c.At) + c.Published, likes, pinned} {
			if s != "" {
				about = append(about, s)
			}
		}
		if len(about) > 0 {
			fmt.Fprintf(w, "%s%s\n", indent, strings.Join(about, "  "))
		}
		fmt.Fprintf(w, "%s  %s\n", indent, strings.Join(strings.Fields(c.Text), " "))
		writeComments(w, c.Replies, indent+"    ")
	}
}

func danmaku(fs *flag.FlagSet) func(r *request) error {
	var q agentapi.DanmakuQuery
	targetFlag(fs, &q.Target)
	fs.StringVar(&q.From, "from", "", "从哪里开始，如 10:00 或 -30s")
	fs.StringVar(&q.To, "to", "", "到哪里为止")
	fs.BoolVar(&q.Peaks, "peaks", false, "只要弹幕最密的几段和那里说得最多的")
	limit := fs.String("limit", "", "最多几条，默认 500，多的均匀地取")
	return func(r *request) error {
		n, err := agentapi.ParseLimit(*limit)
		if err != nil {
			return err
		}
		q.Limit = n
		if _, err := agentapi.ParseDanmakuQuery(q.Values()); err != nil {
			return err
		}
		var d agentapi.Danmaku
		if err := r.get(agentapi.RouteDanmaku, q.Values(), &d); err != nil {
			return err
		}
		return r.show(d, func(w io.Writer) {
			writeDanmaku(w, d)
			r.note(d.Note)
		})
	}
}

func writeDanmaku(w io.Writer, d agentapi.Danmaku) {
	for _, it := range d.Items {
		fmt.Fprintf(w, "[%s] %s\n", agentapi.Clock(it.At), strings.Join(strings.Fields(it.Text), " "))
	}
	for _, p := range d.Peaks {
		row(w, agentapi.Clock(p.Start)+"–"+agentapi.Clock(p.End), fmt.Sprintf("%d 条", p.Count), strings.Join(p.Samples, " / "))
	}
}

func segments(fs *flag.FlagSet) func(r *request) error {
	var target string
	targetFlag(fs, &target)
	return func(r *request) error {
		var s agentapi.Segments
		if err := r.get(agentapi.RouteSegments, url.Values{"target": {target}}, &s); err != nil {
			return err
		}
		return r.show(s, func(w io.Writer) {
			for _, x := range s.Segments {
				row(w, agentapi.Clock(x.Start)+"–"+agentapi.Clock(x.End), x.Name, x.Action)
			}
		})
	}
}
