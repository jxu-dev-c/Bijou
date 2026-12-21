package agentapi

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// The user's data on this computer (#21): what the app answers from memory
// while it runs (live true), and bijou reads from the app's files when it
// does not. internal/agentapi/localdata fills these in for both.
const (
	ConfigSchema    = "bijou.config/v1"
	FavoritesSchema = "bijou.favorites/v1"
	HistorySchema   = "bijou.history/v1"
	SearchesSchema  = "bijou.searches/v1"
	DownloadsSchema = "bijou.downloads/v1"
)

// Config is the user's settings, or the one at Key: only the settings
// localdata lists, its secrets redacted.
type Config struct {
	Schema string `json:"schema"`
	Live   bool   `json:"live"`
	Key    string `json:"key,omitempty"`
	Value  any    `json:"value"`
}

type Favorites struct {
	Schema string     `json:"schema"`
	Live   bool       `json:"live"`
	Items  []Favorite `json:"items"`
}

type Favorite struct {
	Item
	SavedAt time.Time `json:"savedAt"`
}

// FavoritesOf is rows as bijou gives them.
func FavoritesOf(rows []hub.Favorite, live bool) Favorites {
	out := Favorites{Schema: FavoritesSchema, Live: live, Items: make([]Favorite, len(rows))}
	for i, row := range rows {
		out.Items[i] = Favorite{Item: ItemOf(row.Item), SavedAt: row.SavedAt}
	}
	return out
}

// Searches are the recent searches, newest first.
type Searches struct {
	Schema string   `json:"schema"`
	Live   bool     `json:"live"`
	Items  []Search `json:"items"`
}

// Search is one of them; one typed for every source has no Source.
type Search struct {
	Query  string     `json:"q"`
	Source hub.Source `json:"src,omitempty"`
	At     time.Time  `json:"at"`
}

// Downloads are the YouTube videos downloaded or downloading.
type Downloads struct {
	Schema string     `json:"schema"`
	Live   bool       `json:"live"`
	Items  []Download `json:"items"`
}

type Download struct {
	Source    hub.Source `json:"src"`
	ID        string     `json:"id"`
	Title     string     `json:"title,omitempty"`
	Path      string     `json:"path"`
	Completed bool       `json:"completed"`
	Error     string     `json:"error,omitempty"`
}

// ListQuery narrows a list: to the sources named (every one when none is),
// to what came after Since, and to Limit items (all when 0).
type ListQuery struct {
	Sources    []hub.Source
	Since      time.Time
	Limit      int
	Unfinished bool // only videos stopped part way
	Local      bool // only this computer's history
	Cloud      bool // only the sites' history
	Cursor     string
	Refresh    bool // past the cache
}

// Has reports whether q asks for src.
func (q ListQuery) Has(src hub.Source) bool {
	return len(q.Sources) == 0 || slices.Contains(q.Sources, src)
}

// Values is q as a request's query.
func (q ListQuery) Values() url.Values {
	v := url.Values{}
	if len(q.Sources) > 0 {
		names := make([]string, len(q.Sources))
		for i, s := range q.Sources {
			names[i] = string(s)
		}
		v.Set("source", strings.Join(names, ","))
	}
	if !q.Since.IsZero() {
		v.Set("since", q.Since.Format(time.RFC3339))
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Cursor != "" {
		v.Set("cursor", q.Cursor)
	}
	for name, on := range map[string]bool{"unfinished": q.Unfinished, "local": q.Local, "cloud": q.Cloud, "refresh": q.Refresh} {
		if on {
			v.Set(name, "1")
		}
	}
	return v
}

// ParseListQuery reads what Values wrote.
func ParseListQuery(v url.Values) (ListQuery, error) {
	q := ListQuery{
		Unfinished: v.Get("unfinished") == "1", Local: v.Get("local") == "1",
		Cloud: v.Get("cloud") == "1", Refresh: v.Get("refresh") == "1", Cursor: v.Get("cursor"),
	}
	var err error
	if q.Sources, err = ParseSources(v.Get("source")); err != nil {
		return q, err
	}
	if q.Since, err = ParseSince(v.Get("since"), time.Now()); err != nil {
		return q, err
	}
	q.Limit, err = ParseLimit(v.Get("limit"))
	return q, err
}

// ParseSources reads --source: bili, youtube or both with a comma, "" for
// every one.
func ParseSources(s string) ([]hub.Source, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var out []hub.Source
	for _, name := range strings.Split(s, ",") {
		src := hub.Source(strings.ToLower(strings.TrimSpace(name)))
		if !src.Supported() {
			return nil, NewError(CodeBadRequest, fmt.Sprintf("没有 %q 这个来源：可以用 bili 或 youtube", name))
		}
		if !slices.Contains(out, src) {
			out = append(out, src)
		}
	}
	return out, nil
}

// ParseLimit reads --limit, "" for none.
func ParseLimit(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, NewError(CodeBadRequest, fmt.Sprintf("条数 %q 不是正整数", s))
	}
	return n, nil
}

// ParseSince reads --since: how long before now (7d, 2w, 24h, 90m), a date
// or an RFC 3339 time; "" is the zero time.
func ParseSince(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	for _, unit := range []struct {
		suffix string
		length time.Duration
	}{{"d", 24 * time.Hour}, {"w", 7 * 24 * time.Hour}} {
		if n, err := strconv.Atoi(strings.TrimSuffix(s, unit.suffix)); err == nil && strings.HasSuffix(s, unit.suffix) && n > 0 && n < 36500 {
			return now.Add(-time.Duration(n) * unit.length), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return now.Add(-d), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation(time.DateOnly, s, now.Location()); err == nil {
		return t, nil
	}
	return time.Time{}, NewError(CodeBadRequest, fmt.Sprintf("时间范围 %q 读不出来：可以写 7d、24h、2026-12-01", s))
}

// Pick is the items q asks for, in the order they came.
func (q ListQuery) Pick(items []hub.Item) []Item {
	out := []Item{}
	for _, it := range items {
		if q.Limit > 0 && len(out) == q.Limit {
			break
		}
		if q.Has(it.Source) && (q.Since.IsZero() || !it.WatchedAt.Before(q.Since)) && (!q.Unfinished || it.Unfinished()) {
			out = append(out, ItemOf(it))
		}
	}
	return out
}

// History is what was watched, newest first.
type History struct {
	Schema string `json:"schema"`
	Live   bool   `json:"live"`
	Scope  string `json:"scope"` // HistoryLocal or HistoryMerged
	Items  []Item `json:"items"`
	// Errors are the sites a merged one lacks, and why.
	Errors map[hub.Source]*Error `json:"errors,omitempty"`
}

const (
	HistoryLocal  = "local"  // what was played on this computer
	HistoryMerged = "merged" // and the first page of each site's
)
