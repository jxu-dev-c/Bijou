package agentapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// What the user keeps on the sites (#23), which only the running app, signed
// in to them, can ask for.
const (
	AccountsSchema = "bijou.accounts/v1"
	LibrarySchema  = "bijou.library/v1"
)

// Accounts are the user's on each site: one signed out is no error.
type Accounts struct {
	Schema   string    `json:"schema"`
	Accounts []Account `json:"accounts"`
}

type Account struct {
	Source   hub.Source `json:"source"`
	SignedIn bool       `json:"signedIn"`
	Name     string     `json:"name,omitempty"`
	Handle   string     `json:"handle,omitempty"`
	UID      string     `json:"uid,omitempty"` // Bilibili's mid, YouTube's channel
	Avatar   string     `json:"avatar,omitempty"`
	VIP      bool       `json:"vip,omitempty"` // 大会员
	VIPLabel string     `json:"vipLabel,omitempty"`
	CachedAt *time.Time `json:"cachedAt,omitempty"`
	// Error is why the site could not be asked: the rest is as the app last
	// knew it.
	Error *Error `json:"error,omitempty"`
}

// Kinds of Library.
const (
	LibraryHistory       = "history"
	LibraryFolders       = "folders"
	LibraryFolder        = "folder" // what one of them holds
	LibraryLiked         = "liked"
	LibrarySubscriptions = "subscriptions"
	LibraryFollowing     = "following"
)

// librarySources are the sites that have a kind.
var librarySources = map[string][]hub.Source{
	LibraryHistory:       {hub.Bili, hub.YouTube},
	LibraryFolders:       {hub.Bili},
	LibraryFolder:        {hub.Bili},
	LibraryLiked:         {hub.YouTube},
	LibrarySubscriptions: {hub.Bili, hub.YouTube},
	LibraryFollowing:     {hub.Bili},
}

// Library is what each site asked gave, one failing beside the others.
type Library struct {
	Schema string         `json:"schema"`
	Kind   string         `json:"kind"`
	Groups []LibraryGroup `json:"groups"`
}

// LibraryGroup is one site's: Items, Folders or People, by the kind.
type LibraryGroup struct {
	Source     hub.Source    `json:"source"`
	Items      []LibraryItem `json:"items,omitzero"`
	Folders    []Folder      `json:"folders,omitzero"`
	People     []Person      `json:"people,omitzero"`
	NextCursor string        `json:"nextCursor,omitempty"` // for --cursor; none at the end
	CachedAt   *time.Time    `json:"cachedAt,omitempty"`   // when the site answered
	Note       string        `json:"note,omitempty"`       // what the list lacks
	Error      *Error        `json:"error,omitempty"`
}

type LibraryItem struct {
	Item
	AddedAt     *time.Time `json:"addedAt,omitempty"`     // to the folder
	PublishedAt *time.Time `json:"publishedAt,omitempty"` // of a feed's
	Published   string     `json:"published,omitempty"`   // as the site words it, where it gives no time
}

type Folder struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Count int    `json:"count"`
}

type Person struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar,omitempty"`
	New    bool   `json:"new,omitempty"` // posted since the user last looked
}

// LibraryQuery asks for a kind, of the folder Folder for LibraryFolder.
type LibraryQuery struct {
	ListQuery
	Kind   string
	Folder int64
}

func (q LibraryQuery) Values() url.Values {
	v := q.ListQuery.Values()
	v.Set("kind", q.Kind)
	if q.Folder != 0 {
		v.Set("folder", fmt.Sprint(q.Folder))
	}
	return v
}

func ParseLibraryQuery(v url.Values) (LibraryQuery, error) {
	list, err := ParseListQuery(v)
	q := LibraryQuery{ListQuery: list, Kind: v.Get("kind")}
	if err != nil {
		return q, err
	}
	if q.Kind == LibraryFolder {
		n, err := ParseLimit(v.Get("folder"))
		if err != nil || n == 0 {
			return q, NewError(CodeBadRequest, fmt.Sprintf("收藏夹 %q 不是数字 ID", v.Get("folder")))
		}
		q.Folder = int64(n)
	}
	return q, nil
}

// Asked are the sites q goes to, and the cursor each starts from: those it
// names, or every one that has the kind; the cursor's own with a cursor.
func (q LibraryQuery) Asked() ([]hub.Source, Cursor, error) {
	have, ok := librarySources[q.Kind]
	if !ok {
		return nil, Cursor{}, NewError(CodeBadRequest, fmt.Sprintf("没有 %q 这种库", q.Kind))
	}
	var out []hub.Source
	for _, src := range have {
		if q.Has(src) {
			out = append(out, src)
		}
	}
	if len(out) == 0 {
		return nil, Cursor{}, NewError(CodeUnsupported, fmt.Sprintf("%s 没有这种库", q.Sources[0].Label()))
	}
	if q.Cursor == "" {
		return out, Cursor{}, nil
	}
	c, err := ParseCursor(q.Cursor)
	if err != nil {
		return nil, c, err
	}
	if c.Kind != q.Kind || c.Folder != q.Folder || !q.Has(c.Source) {
		return nil, c, NewError(CodeBadRequest, "--cursor 不是这个列表给出的")
	}
	return []hub.Source{c.Source}, c, nil
}

// Cursor is where a site's list goes on: Skip items into the page At, which
// is the site's own way to name it. Callers see it as String only.
type Cursor struct {
	Source hub.Source `json:"s"`
	Kind   string     `json:"k"`
	Folder int64      `json:"f,omitempty"`
	At     string     `json:"a,omitempty"`
	Skip   int        `json:"n,omitempty"`
}

func (c Cursor) String() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func ParseCursor(s string) (Cursor, error) {
	var c Cursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil || !c.Source.Supported() || c.Skip < 0 {
		return Cursor{}, NewError(CodeBadRequest, "--cursor 读不出来：要用上一页的 nextCursor")
	}
	return c, nil
}
