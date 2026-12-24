package agentapi

import (
	"context"
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func TestAppLink(t *testing.T) {
	for _, tc := range []struct {
		t    Target
		sec  float64
		want string
	}{
		{Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}, 754.9, "bijou://open?src=bili&id=BV1xx411c7mD&p=2&t=754"},
		{Target{Source: hub.Bili, ID: "ep123"}, 754, "bijou://open?src=bili&id=ep123&t=754"},
		{Target{Source: hub.Bili, ID: "live:21"}, 0, "bijou://open?src=bili&id=live%3A21"},
		{Target{Source: hub.YouTube, ID: "av123456789"}, 12, "bijou://open?src=youtube&id=av123456789&t=12"},
		{Target{Source: hub.YouTube, ID: "-_4w9WgXcQa"}, 0, "bijou://open?src=youtube&id=-_4w9WgXcQa"},
	} {
		got := tc.t.AppLink(tc.sec)
		if got != tc.want {
			t.Errorf("AppLink = %s, want %s", got, tc.want)
		}
		if target, at, err := ParseLink(got); err != nil || target != tc.t || at != float64(int(tc.sec)) {
			t.Errorf("ParseLink(%q) = %+v %v %v", got, target, at, err)
		}
		back, sec, err := ParseAppLink(got)
		if err != nil || back != tc.t || sec != float64(int(tc.sec)) {
			t.Errorf("%s reads back %+v %v %v", got, back, sec, err)
		}
	}
	if got := (Target{Slot: SlotMain}).AppLink(3); got != "" {
		t.Error(got)
	}
	for _, bad := range []string{
		"", "https://open?src=bili&id=ep1", "bijou://play?src=bili&id=ep1", "bijou://open/x?src=bili&id=ep1", "bijou://open", "bijou:open?src=bili&id=ep1",
		"bijou://open?src=bili&id=ep1&cmd=x", "bijou://open?src=bili&id=ep1&id=ep2", "bijou://open?src=douyin&id=1", "bijou://open?src=bili&id=../x",
		"bijou://open?src=youtube&id=short", "bijou://open?src=bili&id=ep1&p=2", "bijou://open?src=bili&id=BV1xx411c7mD&p=0", "bijou://open?src=bili&id=BV1xx411c7mD&t=-1",
		"bijou://open?src=bili&id=BV1xx411c7mD&t=1e9", "bijou://open?src=bili&id=BV1xx411c7mD%3Fp%3D3", "bijou://u:p@open?src=bili&id=ep1", "bijou://open?src=http&id=//evil.example",
		"bijou://open?src=&id=main", "bijou://open?src=bili&id=ep1#x",
	} {
		if got, _, err := ParseAppLink(bad); err == nil {
			t.Errorf("%q = %+v", bad, got)
		}
	}
}

func TestControlCheck(t *testing.T) {
	for _, ok := range []Control{
		{Action: ControlOpen, Target: "https://youtu.be/dQw4w9WgXcQ", At: "12:34"}, {Action: ControlSeek, At: "chapter:3"}, {Action: ControlSeek, At: "-10s"},
		{Action: ControlPlay}, {Action: ControlRate, Rate: 0.25}, {Action: ControlRate, Rate: 4}, {Action: ControlSubtitle, Lang: "off", Target: "main"},
	} {
		if err := ok.Check(); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
	for _, bad := range []Control{
		{}, {Action: "delete"}, {Action: ControlOpen}, {Action: ControlOpen, Target: "main"}, {Action: ControlOpen, Target: "bili:BV1xx411c7mD", At: "x"},
		{Action: ControlSeek}, {Action: ControlSeek, At: "chapter:0"}, {Action: ControlSeek, At: "chapter:x"}, {Action: ControlRate}, {Action: ControlRate, Rate: 4.5}, {Action: ControlSubtitle},
	} {
		if err := bad.Check(); Code(err) != CodeBadRequest || err == nil {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

type controlApp struct {
	fakeProvider
	did []string
}

func (p *controlApp) Control(_ context.Context, q Control) (Controlled, error) {
	p.did = append(p.did, q.Action)
	return Controlled{Schema: ControlSchema, Action: q.Action}, nil
}

// control needs both switches, and says which is off.
func TestControlSwitches(t *testing.T) {
	t.Parallel()
	path := sockPath(t)
	p := &controlApp{}
	srv, err := Listen(path, p)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	cl, err := Dial(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	messages := map[string]bool{}
	for _, st := range []Status{{}, {AgentRead: true}, {AgentControl: true}} {
		p.mu.Lock()
		p.st = st
		p.mu.Unlock()
		err := cl.Post(t.Context(), RouteControl, Control{Action: ControlPlay}, &Controlled{})
		if Code(err) != CodeAgentDisabled {
			t.Errorf("%+v: %v", st, err)
		} else {
			messages[err.Error()] = true
		}
	}
	if len(messages) != 3 || len(p.did) != 0 {
		t.Errorf("messages %v, did %v", messages, p.did)
	}
	p.mu.Lock()
	p.st = Status{AgentRead: true, AgentControl: true}
	p.mu.Unlock()
	if err := cl.Post(t.Context(), RouteControl, Control{Action: ControlPlay}, &Controlled{}); err != nil || len(p.did) != 1 {
		t.Errorf("%v, did %v", err, p.did)
	}
}
