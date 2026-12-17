package app

import (
	"testing"
	"time"
)

func hoverFly(a *app, f *dmField, list *[]bullet) func(at time.Duration, pt dmPointer) map[string]dmFlying {
	return func(at time.Duration, pt dmPointer) map[string]dmFlying {
		flying, _ := flyDanmakuIn(a, f, *list, sameDanmaku, at, 1280, 720, flight, pt)
		m := map[string]dmFlying{}
		for _, fl := range flying {
			m[fl.d.Text] = fl
		}
		return m
	}
}

func pointerOn(fl dmFlying) dmPointer { return dmPointer{x: fl.x + 10, y: fl.y + 5, over: true} }

// The comment under the pointer stands where it is however long the pointer
// stays, past its own flight and the live room dropping comments that have
// flown; let go with nothing behind it in its lane, it flies on from where it
// stood, not from where its time would have it, and once it has crossed
// nothing of it is kept.
func TestDanmakuHoverHolds(t *testing.T) {
	t.Parallel()
	a := &app{}
	s := &bulletFixture{danmaku: []bullet{{At: 0, Text: "旁边飞过"}, {At: 100 * time.Millisecond, Text: "停一下看看"}}}
	fly := hoverFly(a, &s.dm, &s.danmaku)
	first := fly(2*time.Second, dmPointer{})["停一下看看"]
	if first.y == fly(2*time.Second, dmPointer{})["旁边飞过"].y {
		t.Fatal("in one lane")
	}
	on := pointerOn(first)
	if got := fly(2*time.Second, on)["停一下看看"]; !got.held || got.x != first.x || got.y != first.y {
		t.Fatalf("pointer on it: %+v, was %+v", got, first)
	}
	s.dm.prune(20*time.Second, flight)
	held := fly(20*time.Second, on)
	if got := held["停一下看看"]; !got.held || got.x != first.x || got.y != first.y || len(held) != 1 {
		t.Fatalf("held past its flight: %v, stood at %+v", held, first)
	}
	if got := fly(21*time.Second, dmPointer{})["停一下看看"]; got.held || got.x != first.x || got.y != first.y {
		t.Fatalf("let go: %+v, stood at %+v", got, first)
	}
	want := first.x - float32(time.Second)/float32(flight)*(1280+a.danmakuText("停一下看看").w)
	if got := fly(22*time.Second, dmPointer{})["停一下看看"]; got.x-want < -0.5 || got.x-want > 0.5 {
		t.Fatalf("a second after letting go at x %v, want %v", got.x, want)
	}
	if got := fly(21*time.Second+flight, dmPointer{}); len(got) != 0 || len(s.dm.held) != 0 || len(s.dm.lane) != 0 {
		t.Fatalf("crossed: %v, held %v, lanes %v", got, s.dm.held, s.dm.lane)
	}
}

// Held a while as the next in its lane came up on it, a comment let go flies
// on from where it stood all the way across, to the left edge, rather than
// vanish: moved to the nearest lane clear for it, not over the other; one
// setting off after it was let go keeps clear of where it is.
func TestDanmakuHoverLetGoFliesAcross(t *testing.T) {
	t.Parallel()
	a := &app{}
	list := []bullet{{At: 0, Text: "第一条弹幕"}, {At: 2 * time.Second, Text: "第二条弹幕"}}
	fly := hoverFly(a, &dmField{}, &list)
	at := fly(3*time.Second, dmPointer{})
	if at["第一条弹幕"].y != at["第二条弹幕"].y {
		t.Fatalf("not one lane: %v", at)
	}
	stood := fly(3*time.Second, pointerOn(at["第一条弹幕"]))["第一条弹幕"]
	if held := fly(5*time.Second, pointerOn(stood)); held["第一条弹幕"].x != stood.x || held["第二条弹幕"].d.Text == "" {
		t.Fatalf("not held with the next coming up on it: %v, stood at %+v", held, stood)
	}
	let := fly(5*time.Second, dmPointer{})
	if got := let["第一条弹幕"]; got.x != stood.x || let["第二条弹幕"].d.Text == "" {
		t.Fatalf("let go: %v, stood at %+v", let, stood)
	}
	if let["第一条弹幕"].y == let["第二条弹幕"].y {
		t.Fatalf("let go over the one that came up on it: %v", let)
	}
	tw := a.danmakuText("第一条弹幕").w
	across := time.Duration(float64(stood.x+tw) / float64(1280+tw) * float64(flight)) // from where it stood until all of it has left
	if got := fly(5*time.Second+across-100*time.Millisecond, dmPointer{})["第一条弹幕"]; got.d.Text == "" || got.x > 0 {
		t.Fatalf("gone before reaching the left edge: %+v", got)
	}
	if got := fly(5*time.Second+across+100*time.Millisecond, dmPointer{})["第一条弹幕"]; got.d.Text != "" {
		t.Fatalf("still shown past the left edge: %+v", got)
	}

	list = []bullet{{At: 0, Text: "第一条弹幕"}}
	fly = hoverFly(a, &dmField{}, &list)
	held := fly(300*time.Millisecond, dmPointer{})["第一条弹幕"]
	fly(300*time.Millisecond, pointerOn(held))
	fly(time.Second, dmPointer{})
	list = append(list, bullet{At: 1100 * time.Millisecond, Text: "第三条弹幕"})
	if got := fly(1200*time.Millisecond, dmPointer{}); got["第三条弹幕"].y == got["第一条弹幕"].y {
		t.Fatalf("set off over the one let go: %v", got)
	}
}
