package app

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/leaktest"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/localdata"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// Every setting is sorted into what bijou config get gives out and what it
// redacts, with the default the app takes (#21). A new one fails here until
// localdata.ConfigFields lists it.
func TestAgentConfigFields(t *testing.T) {
	var check func(prefix string, typ reflect.Type, def reflect.Value, fields []localdata.Field)
	check = func(prefix string, typ reflect.Type, def reflect.Value, fields []localdata.Field) {
		listed := map[string]localdata.Field{}
		for _, f := range fields {
			listed[f.Name] = f
		}
		for i := range typ.NumField() {
			name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
			f, ok := listed[name]
			if !ok {
				t.Errorf("setting %s%s is not in localdata.ConfigFields: list it, as Secret if it holds a key, a token or a password", prefix, name)
				continue
			}
			delete(listed, name)
			ft, v := typ.Field(i).Type, def.Field(i)
			if ft.Kind() == reflect.Pointer && ft.Elem().Kind() == reflect.Struct {
				if f.Class != localdata.Object {
					t.Errorf("%s%s is an object", prefix, name)
					continue
				}
				check(prefix+name+".", ft.Elem(), reflect.Zero(ft.Elem()), f.Fields)
				continue
			}
			if ft.Kind() == reflect.Pointer {
				continue // nil has a meaning of its own, below
			}
			want, _ := json.Marshal(v.Interface())
			got, _ := json.Marshal(f.Default)
			if s := string(want); s != string(got) && !(s == "null" && (string(got) == "[]" || string(got) == "{}")) {
				t.Errorf("%s%s defaults to %s, the app's %s", prefix, name, got, want)
			}
		}
		for name := range listed {
			t.Errorf("localdata.ConfigFields lists %s%s, which settings does not have", prefix, name)
		}
	}
	check("", reflect.TypeFor[settings](), reflect.ValueOf(defaultSettings), localdata.ConfigFields)

	// The settings that are nil by default read as the app takes nil.
	a := &app{}
	a.loadSettings(filepath.Join(t.TempDir(), "settings.json"))
	for key, want := range map[string]bool{"subtitles": !a.subtitlesOff, "subTranslate": a.subTranslate, "danmakuMerge": !a.dmMergeOff} {
		if got, err := localdata.Config(nil, key, false); err != nil || got.Value != want {
			t.Errorf("%s defaults to %v, the app's %v (%v)", key, got.Value, want, err)
		}
	}
}

// While the app runs, bijou reads what it holds in memory, not what its
// files last held.
func TestAgentLocalData(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	leaktest.Write(t, dir)
	a := testApp(&app{})
	a.loadSettings(filepath.Join(dir, "settings.json"))
	a.openHubLog()
	a.agent.app = a
	a.publishAgent(a.current())
	b, ctx := &a.agent, t.Context()
	go func() {
		for {
			select {
			case fn := <-a.posted:
				fn()
			case <-ctx.Done():
				return
			}
		}
	}()

	check := func(name string, v any, err error) {
		t.Helper()
		out, _ := json.Marshal(v)
		if err != nil || !strings.Contains(string(out), `"live":true`) {
			t.Fatalf("%s = %s, %v", name, out, err)
		}
		leaktest.Check(t, name, out)
	}
	cfg, err := b.Config(ctx, "")
	check("config", cfg, err)
	d, err := b.Downloads(ctx)
	check("downloads", d, err)
	if len(d.Items) != 1 {
		t.Fatalf("downloads = %+v", d)
	}
	f, err := b.Favorites(ctx)
	check("favorites", f, err)
	s, err := b.Searches(ctx, agentapi.ListQuery{})
	check("searches", s, err)

	a.recordItem(hub.Item{Source: hub.Bili, ID: "BV1new", Title: "刚看的", WatchedAt: time.Now()})
	h, err := b.History(ctx, agentapi.ListQuery{Local: true})
	check("history", h, err)
	if len(h.Items) != 3 || h.Items[0].ID != "BV1new" {
		t.Fatalf("history = %+v", h)
	}
	a.hub.Forget(hub.Bili, "BV1new")
	if h, _ = b.History(ctx, agentapi.ListQuery{Local: true}); len(h.Items) != 2 || h.Items[0].ID == "BV1new" {
		t.Fatalf("history gives what was deleted: %+v", h)
	}
}
