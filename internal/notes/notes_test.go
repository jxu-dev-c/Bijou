package notes

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func sec(f float64) *float64 { return &f }

func open(t *testing.T, path string) *Store {
	t.Helper()
	s := new(Store)
	if err := s.Open(path); err != nil {
		t.Fatal(err)
	}
	return s
}

var yt = Video{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}

func TestStore(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), File)
	s := open(t, path)
	n, err := s.Add(Note{Author: Agent, Target: yt, At: sec(754.2), Text: " 记一下 ", Tags: []string{"概念"}})
	if err != nil || !strings.HasPrefix(n.ID, "n_") || n.Text != "记一下" || n.CreatedAt.IsZero() {
		t.Fatalf("Add = %+v, %v", n, err)
	}
	for _, bad := range []Note{{Target: yt, Text: " "}, {Text: "x"}, {Target: yt, Text: "x", AtEnd: sec(3)}, {Target: yt, Text: "x", At: sec(4), AtEnd: sec(3)}} {
		if _, err := s.Add(bad); err == nil {
			t.Errorf("Add took %+v", bad)
		}
	}
	before, _ := s.List()
	edited, err := s.Edit(n.ID, func(n *Note) { n.Text, n.ID, n.Tags[0] = "改了", "other", "x" })
	if err != nil || edited.ID != n.ID || edited.UpdatedAt == nil || !edited.CreatedAt.Equal(n.CreatedAt) {
		t.Fatalf("Edit = %+v, %v", edited, err)
	}
	if before[0].Text != "记一下" || before[0].Tags[0] != "概念" {
		t.Fatalf("Edit changed what List gave: %+v", before)
	}
	if got, err := open(t, path).Get(n.ID); err != nil || got.Text != "改了" || *got.At != 754.2 {
		t.Fatalf("read back %+v, %v", got, err)
	}
	if _, err := s.Edit("n_nope", func(*Note) {}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.Remove(n.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remove(n.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if rows, _ := open(t, path).List(); len(rows) != 0 {
		t.Fatalf("still has %+v", rows)
	}
}

func TestConcurrentAdds(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), File)
	s := open(t, path)
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			if _, err := s.Add(Note{Target: yt, Text: "x"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	rows, _ := open(t, path).List()
	ids := map[string]bool{}
	for _, n := range rows {
		ids[n.ID] = true
	}
	if len(rows) != 40 || len(ids) != 40 {
		t.Fatalf("%d notes, %d ids", len(rows), len(ids))
	}
}

// A file that cannot be read is not written over, and a write that fails
// leaves the file and what List gives.
func TestDamagedFileAndFailedWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, File)
	for _, damaged := range []string{`[{"id":"n_1"`, `[{"id":"n_1"}]`} {
		os.WriteFile(path, []byte(damaged), 0o600)
		s := new(Store)
		if s.Open(path) == nil {
			t.Fatalf("opened %s", damaged)
		}
		if _, err := s.Add(Note{Target: yt, Text: "x"}); err == nil {
			t.Fatal("Add on a damaged file")
		}
		for _, id := range []string{"n_1"} {
			if _, err := s.Remove(id); err == nil || errors.Is(err, ErrNotFound) {
				t.Fatalf("Remove = %v", err)
			}
			if _, err := s.Edit(id, func(*Note) {}); err == nil {
				t.Fatal("Edit on a damaged file")
			}
		}
		if b, _ := os.ReadFile(path); string(b) != damaged {
			t.Fatalf("wrote over it: %s", b)
		}
	}

	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o700)
	s := open(t, filepath.Join(sub, File))
	if _, err := s.Add(Note{Target: yt, Text: "first"}); err != nil {
		t.Fatal(err)
	}
	os.Rename(sub, sub+"2")
	os.WriteFile(sub, nil, 0o600) // no directory to write into
	if _, err := s.Add(Note{Target: yt, Text: "second"}); err == nil {
		t.Fatal("wrote to no directory")
	}
	if rows, _ := s.List(); len(rows) != 1 {
		t.Fatalf("a failed write was published: %+v", rows)
	}
	if rows, _ := open(t, filepath.Join(sub+"2", File)).List(); len(rows) != 1 || rows[0].Text != "first" {
		t.Fatalf("the file changed: %+v", rows)
	}
}

func TestFilter(t *testing.T) {
	now := time.Now()
	rows := []Note{
		{ID: "1", CreatedAt: now, Target: Video{Source: hub.Bili, ID: "BV1", Part: 2}, Tags: []string{"A", "b"}},
		{ID: "2", CreatedAt: now, Target: Video{Source: hub.Bili, ID: "BV1"}},
		{ID: "3", CreatedAt: now.Add(-time.Hour), Target: Video{Source: hub.Bili, ID: "ep7", SeasonID: 3}},
		{ID: "4", CreatedAt: now, Target: yt, Tags: []string{"b"}},
	}
	for name, tc := range map[string]struct {
		f    Filter
		want string
	}{
		"all":    {Filter{}, "1234"},
		"limit":  {Filter{Limit: 2}, "12"},
		"video":  {Filter{Video: Video{Source: hub.Bili, ID: "BV1"}}, "12"},
		"P1":     {Filter{Video: Video{Source: hub.Bili, ID: "BV1", Part: 1}}, "2"},
		"P2":     {Filter{Video: Video{Source: hub.Bili, ID: "BV1", Part: 2}}, "1"},
		"season": {Filter{Video: Video{Source: hub.Bili, ID: "ss3", SeasonID: 3}}, "3"},
		"tag":    {Filter{Tags: []string{"B"}}, "14"},
		"tags":   {Filter{Tags: []string{"b", "a"}}, "1"},
		"source": {Filter{Sources: []hub.Source{hub.YouTube}}, "4"},
		"since":  {Filter{Since: now.Add(-time.Minute)}, "124"},
	} {
		got := ""
		for _, n := range tc.f.Pick(rows) {
			got += n.ID
		}
		if got != tc.want {
			t.Errorf("%s = %s, want %s", name, got, tc.want)
		}
	}
}

func TestMarkdown(t *testing.T) {
	rows := []Note{
		{Target: yt, At: sec(3700), Text: "后面", VideoTitle: "一个 [视频]", VideoAuthor: "频道"},
		{Target: Video{Source: hub.Bili, ID: "BV1", Part: 2}, Text: "整个视频"},
		{Target: yt, At: sec(754.2), AtEnd: sec(790), Text: "前面\n第二行", Quote: "原话\n两行", Tags: []string{"待 复习"}},
	}
	got := Markdown(rows, func(v Video, sec float64) string { return "https://x/" + v.ID + "?t=" + clock(sec) })
	want := `## [一个 \[视频\]](https://x/dQw4w9WgXcQ?t=0:00)

频道

- [12:34–13:10](https://x/dQw4w9WgXcQ?t=12:34) 前面
  第二行 #待-复习

  > 原话
  > 两行

- [1:01:40](https://x/dQw4w9WgXcQ?t=1:01:40) 后面

## [bili:BV1 · P2](https://x/BV1?t=0:00)

- 整个视频
`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
