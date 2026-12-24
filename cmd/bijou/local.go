package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/localdata"
)

// The user's data on this computer (#21).

func configGet(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		key := ""
		if len(r.args) > 0 {
			key = r.args[0]
		}
		v, err := local(r, agentapi.RouteConfig, url.Values{"key": {key}}, func(d localdata.Dir) (agentapi.Config, error) { return d.Config(key) })
		if err != nil {
			return err
		}
		return r.show(v, func(w io.Writer) { writeValue(w, v.Value) })
	}
}

// writeValue writes a setting for a person: a plain one as it is, else JSON.
func writeValue(w io.Writer, v any) {
	if s, ok := v.(string); ok {
		fmt.Fprintln(w, s)
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// listFlags are the flags of a list: --source and --limit, and --since
// where since says so.
func listFlags(fs *flag.FlagSet, since bool) func() (agentapi.ListQuery, error) {
	source := fs.String("source", "", "只要这些来源：bili、youtube，逗号分隔")
	limit := fs.String("limit", "", "最多几条")
	from := new(string)
	if since {
		from = fs.String("since", "", "只要这之后的：7d、24h 或 2026-12-01")
	}
	return func() (q agentapi.ListQuery, err error) {
		if q.Sources, err = agentapi.ParseSources(*source); err != nil {
			return q, err
		}
		if q.Since, err = agentapi.ParseSince(*from, time.Now()); err != nil {
			return q, err
		}
		q.Limit, err = agentapi.ParseLimit(*limit)
		return q, err
	}
}

// history is this computer's with each site's first page merged in, or one
// of the two alone. With the app not running it is this computer's.
func history(fs *flag.FlagSet) func(r *request) error {
	query := listFlags(fs, true)
	onlyLocal := fs.Bool("local", false, "只要本机的记录")
	cloud := fs.Bool("cloud", false, "只要平台的记录，可以翻页")
	unfinished := fs.Bool("unfinished", false, "只要没看完的")
	more := pageFlags(fs)
	return func(r *request) error {
		q, err := query()
		if err != nil {
			return err
		}
		q.Unfinished, q.Local = *unfinished, *onlyLocal
		more(&q)
		switch {
		case *cloud && *onlyLocal:
			return usageError{errors.New("--local 和 --cloud 只能选一个")}
		case *cloud:
			return r.library(agentapi.LibraryQuery{ListQuery: q, Kind: agentapi.LibraryHistory})
		case q.Cursor != "":
			return usageError{errors.New("--cursor 要和 --cloud 一起用")}
		}
		h, err := local(r, agentapi.RouteHistory, q.Values(), func(d localdata.Dir) (agentapi.History, error) { return d.History(q) })
		if err != nil {
			return err
		}
		return r.show(h, func(w io.Writer) { writeItems(w, h.Items) })
	}
}

func searches(fs *flag.FlagSet) func(r *request) error {
	query := listFlags(fs, false)
	return func(r *request) error {
		q, err := query()
		if err != nil {
			return err
		}
		list, err := local(r, agentapi.RouteSearches, q.Values(), func(d localdata.Dir) (agentapi.Searches, error) { return d.Searches(q) })
		if err != nil {
			return err
		}
		return r.show(list, func(w io.Writer) {
			for _, s := range list.Items {
				row(w, s.Query, string(s.Source), when(&s.At))
			}
		})
	}
}

func downloads(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		list, err := local(r, agentapi.RouteDownloads, nil, localdata.Dir.Downloads)
		if err != nil {
			return err
		}
		return r.show(list, func(w io.Writer) {
			for _, d := range list.Items {
				state := "未完成"
				if d.Completed {
					state = "已完成"
				}
				row(w, string(d.Source)+":"+d.ID, state, d.Title, d.Path, d.Error)
			}
		})
	}
}

func favorites(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		list, err := local(r, agentapi.RouteFavorites, nil, localdata.Dir.Favorites)
		if err != nil {
			return err
		}
		return r.show(list, func(w io.Writer) {
			for _, it := range list.Items {
				row(w, string(it.Source)+":"+it.ID, it.Title, it.Author, it.URL)
			}
		})
	}
}

func writeItems(w io.Writer, items []agentapi.Item) {
	for _, it := range items {
		pos := ""
		switch {
		case it.Live:
			pos = "直播"
		case it.Dur > 0:
			pos = agentapi.Clock(it.Pos) + "/" + agentapi.Clock(it.Dur)
		case it.Pos > 0:
			pos = agentapi.Clock(it.Pos)
		}
		row(w, string(it.Source)+":"+it.ID, it.Title, it.Author, pos, when(it.At), it.URL)
	}
}

// row writes cells on a line of their own, tabs between them and none left
// at the end; what a cell holds stays on the line.
func row(w io.Writer, cells ...string) {
	for i, c := range cells {
		cells[i] = strings.Join(strings.Fields(c), " ")
	}
	fmt.Fprintln(w, strings.TrimRight(strings.Join(cells, "\t"), "\t"))
}

func when(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

func num(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}
