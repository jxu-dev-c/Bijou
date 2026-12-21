package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/localdata"
	"github.com/jxu-dev-c/Bijou/internal/notes"
)

// Notes (#26): read from the app or its file, written by the app only.

// tagsFlag is --tag, given once for each tag or with commas.
type tagsFlag []string

func (f *tagsFlag) String() string { return strings.Join(*f, ",") }

func (f *tagsFlag) Set(s string) error {
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			*f = append(*f, t)
		}
	}
	return nil
}

func notesAdd(fs *flag.FlagSet) func(r *request) error {
	var q agentapi.NoteAdd
	var tags tagsFlag
	targetFlag(fs, &q.Target)
	fs.StringVar(&q.At, "at", "", "在视频的哪里：now、12:34 或 -10s")
	fs.StringVar(&q.To, "to", "", "到哪里为止")
	fs.StringVar(&q.Quote, "quote", "", "引用时间点前后多长的字幕，如 30s")
	fs.StringVar(&q.By, "by", notes.User, "谁写的：user 或 agent")
	fs.Var(&tags, "tag", "标签，可以给几次")
	return func(r *request) error {
		if len(r.args) == 0 {
			return usageError{errors.New("notes add 要有笔记内容")}
		}
		q.Text, q.Tags = r.args[0], tags
		var n agentapi.OneNote
		if err := r.send(agentapi.RouteNoteAdd, q, &n); err != nil {
			return err
		}
		return r.showNote(n)
	}
}

// targetFlag is --target.
func targetFlag(fs *flag.FlagSet, into *string) {
	fs.StringVar(into, "target", "", "哪个视频，默认正在看的（focus）")
}

func notesQuery(fs *flag.FlagSet) func() (agentapi.NotesQuery, error) {
	list := listFlags(fs, true)
	var tags tagsFlag
	target := fs.String("target", "", "只要这个视频的")
	fs.Var(&tags, "tag", "只要带这个标签的，可以给几次")
	return func() (agentapi.NotesQuery, error) {
		q, err := list()
		return agentapi.NotesQuery{ListQuery: q, Target: *target, Tags: tags}, err
	}
}

func (r *request) notes(q agentapi.NotesQuery) (agentapi.Notes, error) {
	return local(r, agentapi.RouteNotes, q.Values(), func(d localdata.Dir) (agentapi.Notes, error) { return d.Notes(q) })
}

func notesList(fs *flag.FlagSet) func(r *request) error {
	query := notesQuery(fs)
	return func(r *request) error {
		q, err := query()
		if err != nil {
			return err
		}
		list, err := r.notes(q)
		if err != nil {
			return err
		}
		return r.show(list, func(w io.Writer) {
			for _, n := range list.Items {
				row(w, n.ID, when(&n.CreatedAt), n.VideoTitle, noteTime(n), n.Text)
			}
		})
	}
}

func notesShow(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		id, err := r.one("notes show 要有笔记的 id")
		if err != nil {
			return err
		}
		n, err := local(r, agentapi.RouteNote, url.Values{"id": {id}}, func(d localdata.Dir) (agentapi.OneNote, error) { return d.Note(id) })
		if err != nil {
			return err
		}
		return r.showNote(n)
	}
}

// one is the command's first argument, which it cannot do without.
func (r *request) one(missing string) (string, error) {
	if len(r.args) == 0 || strings.TrimSpace(r.args[0]) == "" {
		return "", usageError{errors.New(missing)}
	}
	return r.args[0], nil
}

func notesEdit(fs *flag.FlagSet) func(r *request) error {
	var tags tagsFlag
	at := fs.String("at", "", "在视频的哪里，如 12:34；none 去掉")
	to := fs.String("to", "", "到哪里为止；none 去掉")
	quote := fs.String("quote-text", "", "引用的原话")
	fs.Var(&tags, "tag", "换成这些标签；--tag \"\" 清空")
	return func(r *request) error {
		id, err := r.one("notes edit 要有笔记的 id")
		if err != nil {
			return err
		}
		q := agentapi.NoteEdit{ID: id}
		if len(r.args) > 1 {
			q.Text = &r.args[1]
		}
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "at":
				q.At = at
			case "to":
				q.To = to
			case "quote-text":
				q.Quote = quote
			case "tag":
				list := append([]string{}, tags...)
				q.Tags = &list
			}
		})
		if q == (agentapi.NoteEdit{ID: id}) {
			return usageError{errors.New("notes edit 没有说要改什么")}
		}
		var n agentapi.OneNote
		if err := r.send(agentapi.RouteNoteEdit, q, &n); err != nil {
			return err
		}
		return r.showNote(n)
	}
}

func notesRemove(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		id, err := r.one("notes rm 要有笔记的 id")
		if err != nil {
			return err
		}
		var n agentapi.OneNote
		if err := r.send(agentapi.RouteNoteRm, agentapi.NoteID{ID: id}, &n); err != nil {
			return err
		}
		return r.show(n, func(w io.Writer) { fmt.Fprintln(w, "已删除", n.Note.ID) })
	}
}

func notesExport(fs *flag.FlagSet) func(r *request) error {
	query := notesQuery(fs)
	out := fs.String("out", "-", "写到这个文件")
	links := fs.String("links", "web", "时间链接指向哪里：web 是平台的网页，bijou 是在 Bijou 里打开")
	return func(r *request) error {
		if *links != "web" && *links != "bijou" {
			return usageError{fmt.Errorf("--links 只能是 web 或 bijou，不是 %q", *links)}
		}
		q, err := query()
		if err != nil {
			return err
		}
		list, err := r.notes(q)
		if err != nil {
			return err
		}
		if r.format == "json" {
			if *out == "-" {
				return r.show(list, nil)
			}
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			if err := enc.Encode(list); err != nil {
				return err
			}
			return r.writeFile(*out, b.Bytes())
		}
		return r.writeFile(*out, []byte(agentapi.NotesMarkdown(list.Items, *links == "bijou")))
	}
}

func noteTime(n notes.Note) string {
	if n.At == nil {
		return ""
	}
	if n.AtEnd != nil {
		return agentapi.Clock(*n.At) + "–" + agentapi.Clock(*n.AtEnd)
	}
	return agentapi.Clock(*n.At)
}

func (r *request) showNote(n agentapi.OneNote) error {
	return r.show(n, func(w io.Writer) {
		fmt.Fprintf(w, "%s  %s  %s\n", n.Note.ID, when(&n.Note.CreatedAt), n.Note.Author)
		row(w, n.Note.VideoTitle, noteTime(n.Note), agentapi.NoteTarget(n.Note.Target).String())
		fmt.Fprintln(w, n.Note.Text)
		if n.Note.Quote != "" {
			fmt.Fprintf(w, "> %s\n", strings.ReplaceAll(n.Note.Quote, "\n", "\n> "))
		}
		if len(n.Note.Tags) > 0 {
			fmt.Fprintln(w, "#"+strings.Join(n.Note.Tags, " #"))
		}
	})
}
