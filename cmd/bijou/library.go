package main

import (
	"flag"
	"fmt"
	"io"
	"net/url"
	"strconv"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// The user's accounts and libraries on the sites (#23), through the app.

func accounts(fs *flag.FlagSet) func(r *request) error {
	refresh := fs.Bool("refresh", false, "不用一分钟内的缓存")
	return func(r *request) error {
		q := url.Values{}
		if *refresh {
			q.Set("refresh", "1")
		}
		var a agentapi.Accounts
		if err := r.get(agentapi.RouteAccounts, q, &a); err != nil {
			return err
		}
		return r.show(a, func(w io.Writer) {
			for _, acc := range a.Accounts {
				state := "未登录"
				if acc.SignedIn {
					state = "已登录"
				}
				row(w, string(acc.Source), state, acc.Name, acc.Handle, acc.UID, acc.VIPLabel)
			}
		})
	}
}

// pageFlags are the flags of a site's list: --cursor and --refresh.
func pageFlags(fs *flag.FlagSet) func(q *agentapi.ListQuery) {
	cursor := fs.String("cursor", "", "从上一页的 nextCursor 接着列")
	refresh := fs.Bool("refresh", false, "不用一分钟内的缓存")
	return func(q *agentapi.ListQuery) { q.Cursor, q.Refresh = *cursor, *refresh }
}

func libraryList(kind string) func(fs *flag.FlagSet) func(r *request) error {
	return func(fs *flag.FlagSet) func(r *request) error {
		query, more := listFlags(fs, true), pageFlags(fs)
		return func(r *request) error {
			list, err := query()
			if err != nil {
				return err
			}
			more(&list)
			q := agentapi.LibraryQuery{ListQuery: list, Kind: kind}
			if len(r.args) > 0 {
				id, err := strconv.ParseInt(r.args[0], 10, 64)
				if err != nil || id < 1 {
					return usageError{fmt.Errorf("收藏夹 %q 不是数字 ID", r.args[0])}
				}
				q.Kind, q.Folder = agentapi.LibraryFolder, id
			}
			return r.library(q)
		}
	}
}

func (r *request) library(q agentapi.LibraryQuery) error {
	if _, _, err := q.Asked(); err != nil {
		return err
	}
	var l agentapi.Library
	if err := r.get(agentapi.RouteLibrary, q.Values(), &l); err != nil {
		return err
	}
	return r.show(l, func(w io.Writer) {
		for _, g := range l.Groups {
			for _, f := range g.Folders {
				row(w, strconv.FormatInt(f.ID, 10), f.Title, strconv.Itoa(f.Count))
			}
			for _, p := range g.People {
				row(w, p.ID, p.Name)
			}
			items := make([]agentapi.Item, len(g.Items))
			for i, it := range g.Items {
				items[i] = it.Item
			}
			writeItems(w, items)
			if g.Note != "" {
				fmt.Fprintf(r.stderr, "%s：%s\n", g.Source, g.Note)
			}
			if g.NextCursor != "" {
				fmt.Fprintf(r.stderr, "%s：还有更多，接着列用 --cursor %s\n", g.Source, g.NextCursor)
			}
			if g.Error != nil {
				fmt.Fprintf(r.stderr, "%s：%s（%s）\n", g.Source, g.Error.Message, g.Error.Code)
			}
		}
	})
}
