package media

import (
	"errors"
	"image"
	"math"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

func TestLayerReleasesPixelsAndNativeObjects(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping slow integration test in short mode")
	}
	path, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	live, err := OpenNative(t.Context(), "file://"+path, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if w, h, err := live.WaitReady(); err != nil || w != 160 || h != 90 {
		t.Fatalf("ready: %dx%d %v", w, h, err)
	}
	live.Pause() // as app.build leaves it: the layer must still get a picture
	onMain := func(fn func()) {
		t.Helper()
		done := make(chan struct{})
		block := objc.NewBlock(func(_ objc.Block) { fn(); close(done) })
		defer block.Release()
		func() {
			defer autorelease()()
			objc.ID(objc.GetClass("NSOperationQueue")).Send(sel("mainQueue")).Send(sel("addOperationWithBlock:"), block)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("main queue did not execute video-layer operation")
		}
	}
	var layer *Layer
	onMain(func() { layer, err = live.NewLayer() })
	if err != nil {
		t.Fatal(err)
	}
	defer onMain(layer.Close)
	if live.out != 0 || live.frame != nil {
		t.Fatal("native layer retained the RGBA output or pixels")
	}
	for end := time.Now().Add(3 * time.Second); !layer.Ready(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("paused native layer never got its first picture")
		}
	}
	live.Seek(250 * time.Millisecond)
	live.Play()
	deadline := time.Now().Add(2 * time.Second)
	for live.Seeking() && time.Now().Before(deadline) {
		f, err := live.Frame()
		if err != nil {
			t.Fatal(err)
		}
		if f.Image != nil {
			t.Fatal("native presentation allocated an RGBA frame")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if live.Seeking() || live.Position() < 200*time.Millisecond {
		t.Fatal("seek without pixel output did not resume")
	}
	for _, paused := range []bool{false, true} {
		if paused {
			live.Pause()
		} else {
			live.Play()
		}
		image, err := live.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if image.Bounds().Dx() != 160 || image.Bounds().Dy() != 90 {
			t.Fatalf("snapshot dimensions: %v", image.Bounds())
		}
		if live.out != 0 || live.frame != nil {
			t.Fatal("capture left a permanent pixel output")
		}
	}
	lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	var initWeak func(unsafe.Pointer, objc.ID) objc.ID
	var loadWeak func(unsafe.Pointer) objc.ID
	var destroyWeak func(unsafe.Pointer)
	purego.RegisterLibFunc(&initWeak, lib, "objc_initWeak")
	purego.RegisterLibFunc(&loadWeak, lib, "objc_loadWeak")
	purego.RegisterLibFunc(&destroyWeak, lib, "objc_destroyWeak")
	var weak [2]objc.ID
	func() {
		defer autorelease()()
		initWeak(unsafe.Pointer(&weak[0]), layer.layer)
		initWeak(unsafe.Pointer(&weak[1]), live.item)
	}()
	defer func() { destroyWeak(unsafe.Pointer(&weak[0])); destroyWeak(unsafe.Pointer(&weak[1])) }()
	onMain(layer.Close)
	if err := live.UsePixels(); err != nil {
		t.Fatal(err)
	}
	live.Seek(100 * time.Millisecond)
	live.Play()
	if f, err := live.Next(); err != nil || f.Image == nil {
		t.Fatalf("pixel fallback failed: %v", err)
	}
	live.Close()
	deadline = time.Now().Add(3 * time.Second)
	for {
		alive := func() bool {
			defer autorelease()()
			return loadWeak(unsafe.Pointer(&weak[0])) != 0 || loadWeak(unsafe.Pointer(&weak[1])) != 0
		}()
		if !alive {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("native layer or player item outlived Close")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// A picture shown whole keeps no mask, whose offscreen pass would keep HDR
// video from reaching the display directly; a viewport cropping it gets one.
func TestLayerMasksOnlyWhenCropped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping slow integration test in short mode")
	}
	path, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	live, err := OpenNative(t.Context(), "file://"+path, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if _, _, err := live.WaitReady(); err != nil {
		t.Fatal(err)
	}
	onMain := func(fn func()) {
		t.Helper()
		done := make(chan struct{})
		block := objc.NewBlock(func(_ objc.Block) { defer close(done); defer autorelease()(); fn() })
		defer block.Release()
		func() {
			defer autorelease()()
			objc.ID(objc.GetClass("NSOperationQueue")).Send(sel("mainQueue")).Send(sel("addOperationWithBlock:"), block)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("main queue did not execute video-layer operation")
		}
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		t.Fatal(err)
	}
	var layer *Layer
	onMain(func() { layer, err = live.NewLayer() })
	if err != nil {
		t.Fatal(err)
	}
	defer onMain(layer.Close)
	// Mounted as PlaceIn mounts it, in a host beside MyGo's surface, but
	// with no window or backing layer: AppKit, loaded late into the test
	// process, cannot make layer-backed views.
	const window = 1
	var parent objc.ID
	onMain(func() {
		rect := layerRect{W: 400, H: 300}
		parent = objc.ID(objc.GetClass("NSView")).Send(sel("alloc")).Send(sel("initWithFrame:"), rect)
		layer.surface = objc.ID(objc.GetClass("NSView")).Send(sel("alloc")).Send(sel("initWithFrame:"), rect)
		layer.view = objc.ID(objc.GetClass("NSView")).Send(sel("alloc")).Send(sel("initWithFrame:"), rect)
		parent.Send(sel("addSubview:"), layer.view)
		parent.Send(sel("addSubview:"), layer.surface)
		layer.window = window
	})
	defer onMain(func() { parent.Send(sel("release")) })
	whole := ui.Rect{X: 0, Y: 0, W: 400, H: 225}
	for _, step := range []struct {
		clip   ui.Rect
		radius float32
		turns  int
		bounds layerRect
		mask   layerRect
	}{
		{whole, 0, 0, layerRect{W: 400, H: 225}, layerRect{}},
		{ui.Rect{Y: 100, W: 400, H: 125}, 0, 0, layerRect{W: 400, H: 225}, layerRect{W: 400, H: 125}},
		{ui.Rect{Y: 100, W: 400, H: 125}, 0, 1, layerRect{W: 225, H: 400}, layerRect{X: 100, W: 125, H: 400}},
		{whole, 12, 0, layerRect{W: 400, H: 225}, layerRect{}},
	} {
		var bounds, maskFrame layerRect
		onMain(func() {
			if err = layer.PlaceIn(window, whole, step.clip, false, step.radius, step.turns); err == nil {
				bounds = objc.Send[layerRect](layer.layer, sel("bounds"))
				if mask := layer.layer.Send(sel("mask")); mask != 0 {
					maskFrame = objc.Send[layerRect](mask, sel("frame"))
				}
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		if bounds != step.bounds || maskFrame != step.mask {
			t.Fatalf("%d°, clip %v: bounds %v, mask %v, want %v and %v", step.turns*90, step.clip, bounds, maskFrame, step.bounds, step.mask)
		}
	}
	onMain(func() {
		if objc.Send[bool](layer.layer, sel("respondsToSelector:"), sel("preferredDynamicRange")) {
			if r := layer.layer.Send(sel("preferredDynamicRange")); r == 0 || objc.Send[string](r, sel("UTF8String")) != "high" {
				err = errors.New("the video layer does not ask for the display's HDR headroom")
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	// Each reflection starts five points inside the picture, turned or not.
	const inset = 5
	picture := ui.Rect{X: 100, Y: 60, W: 160, H: 90}
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.01 }
	for turns := range 4 {
		var got [4]layerPoint
		var layers int
		onMain(func() {
			host := objc.ID(objc.GetClass("CALayer")).Send(sel("layer"))
			mask := image.NewAlpha(image.Rect(0, 0, 4, 3))
			if err = layer.surroundIn(host, Surround{Room: ui.Rect{W: 400, H: 300}, Picture: picture, Turns: turns, Stretch: 2, Inset: inset, Radius: 40, Blur: mask, Shades: [2]*image.Alpha{mask, mask}}); err != nil {
				return
			}
			layer.Shade([2]float32{0.5, 0.2}, 0)
			layer.SurroundReady()
			// The middle of each edge, in the part beside it: over, left, right, under.
			for i, part := range []int{1, 3, 5, 7} {
				p := layer.around.parts[part].picture
				b := objc.Send[layerRect](p, sel("bounds"))
				edge := [4]layerPoint{{X: b.W / 2, Y: inset}, {X: inset, Y: b.H / 2}, {X: b.W - inset, Y: b.H / 2}, {X: b.W / 2, Y: b.H - inset}}
				// Which of the picture's own edges is there once it is turned.
				at := [4][4]int{{0, 1, 2, 3}, {1, 3, 0, 2}, {3, 2, 1, 0}, {2, 0, 3, 1}}[turns][i]
				got[i] = objc.Send[layerPoint](p, sel("convertPoint:toLayer:"), edge[at], layer.around.field)
			}
			layer.EndSurround()
			if subs := host.Send(sel("sublayers")); subs != 0 {
				layers = objc.Send[int](subs, sel("count"))
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		want := [4]layerPoint{{X: 180, Y: 60}, {X: 100, Y: 105}, {X: 260, Y: 105}, {X: 180, Y: 150}}
		for i := range want {
			if !near(got[i].X, want[i].X) || !near(got[i].Y, want[i].Y) {
				t.Errorf("%d°: the picture's edges are met at %v, want %v", turns*90, got, want)
				break
			}
		}
		if layer.around != nil || layers > 0 {
			t.Errorf("%d°: %d layers left", turns*90, layers)
		}
	}
}
