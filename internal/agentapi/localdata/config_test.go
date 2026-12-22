package localdata

import (
	"reflect"
	"testing"
)

// A saved value is read into the type of its default, which each field has.
func TestConfigReadsSavedValues(t *testing.T) {
	var check func(fields []Field)
	check = func(fields []Field) {
		for _, f := range fields {
			if f.Class == Object {
				check(f.Fields)
			} else if f.Default == nil {
				t.Errorf("%s has no default", f.Name)
			}
		}
	}
	check(ConfigFields)

	got, err := Config([]byte(`{"chatPicks":{"codex":{"model":"m"}},"lang":"en"}`), "", false)
	if err != nil {
		t.Fatal(err)
	}
	all := got.Value.(map[string]any)
	if want := map[string]map[string]string{"codex": {"model": "m"}}; !reflect.DeepEqual(all["chatPicks"], want) || all["lang"] != "en" {
		t.Errorf("chatPicks %v, lang %v", all["chatPicks"], all["lang"])
	}
}
