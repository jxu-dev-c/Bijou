package media

import (
	"errors"
	"image"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// surround is a Layer's, in its host view, under the picture.
type surround struct {
	root, field objc.ID // root counts from the top left, whatever the host does
	parts       [9]struct{ clip, picture objc.ID }
	shades      [2]objc.ID
}

var cg struct {
	once       sync.Once
	err        error
	data       func(alloc uintptr, capacity int) uintptr
	setLength  func(data uintptr, n int)
	bytes      func(data uintptr) *byte
	provider   func(data uintptr) uintptr
	image      func(w, h, bits, pixelBits, stride uintptr, space uintptr, info uint32, provider, decode uintptr, interpolate bool, intent int32) uintptr
	deviceRGB  func() uintptr
	colorSpace uintptr
}

func loadCG() error {
	cg.once.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			cg.err = err
			return
		}
		h, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			cg.err = err
			return
		}
		purego.RegisterLibFunc(&cg.data, cf, "CFDataCreateMutable")
		purego.RegisterLibFunc(&cg.setLength, cf, "CFDataSetLength")
		purego.RegisterLibFunc(&cg.bytes, cf, "CFDataGetMutableBytePtr")
		purego.RegisterLibFunc(&cg.provider, h, "CGDataProviderCreateWithCFData")
		purego.RegisterLibFunc(&cg.image, h, "CGImageCreate")
		purego.RegisterLibFunc(&cg.deviceRGB, h, "CGColorSpaceCreateDeviceRGB")
		cg.colorSpace = cg.deviceRGB()
	})
	return cg.err
}

// alphaImage is a as a black CGImage, to be released.
func alphaImage(a *image.Alpha) uintptr {
	w, h := a.Rect.Dx(), a.Rect.Dy()
	// Write the black RGBA pixels directly into the provider's storage.
	// The layer can keep them after the caller reuses the alpha plane.
	data := cg.data(0, w*h*4)
	if data == 0 {
		return 0
	}
	cg.setLength(data, w*h*4)
	// macOS on both arm64 and amd64 is little endian. Write all
	// four bytes together with alpha in the last byte.
	pix := unsafe.Slice((*uint32)(unsafe.Pointer(cg.bytes(data))), w*h)
	for y := range h {
		row, out := a.Pix[y*a.Stride:][:w], pix[y*w:][:w]
		for x, alpha := range row {
			out[x] = uint32(alpha) << 24
		}
	}
	provider := cg.provider(data)
	cfRelease(data)
	if provider == 0 {
		return 0
	}
	const premultipliedLast = 1
	img := cg.image(uintptr(w), uintptr(h), 8, 32, uintptr(w*4), cg.colorSpace, premultipliedLast, provider, 0, true, 0)
	cfRelease(provider)
	return img
}

// variableBlur is the system's blur whose radius an image varies, that of its
// own bars' edges. It has no public name: 0 where a system has none.
func variableBlur(radius float64, mask uintptr) objc.ID {
	class := objc.ID(objc.GetClass("CAFilter"))
	if class == 0 || !objc.Send[bool](class, sel("respondsToSelector:"), sel("filterWithType:")) {
		return 0
	}
	f := class.Send(sel("filterWithType:"), nsString("variableBlur"))
	if f == 0 || !objc.Send[bool](f.Send(sel("inputKeys")), sel("containsObject:"), nsString("inputMaskImage")) {
		return 0
	}
	set := func(key string, v objc.ID) { f.Send(sel("setValue:forKey:"), v, nsString(key)) }
	set("inputRadius", objc.ID(clsNumber).Send(sel("numberWithDouble:"), radius))
	set("inputMaskImage", objc.ID(mask))
	set("inputNormalizeEdges", objc.ID(clsNumber).Send(sel("numberWithBool:"), true))
	return f
}

// Surround fills the room around the picture PlaceIn last placed. Call it as
// any of s changes; it fails where the system cannot draw it.
func (v *Layer) Surround(s Surround) error {
	defer autorelease()()
	if v.layer == 0 || v.view == 0 {
		return errors.New("media: video layer is in no window")
	}
	return v.surroundIn(v.view.Send(sel("layer")), s)
}

// surroundIn is Surround in host, the view's layer.
func (v *Layer) surroundIn(host objc.ID, s Surround) error {
	if err := loadCG(); err != nil {
		return err
	}
	mask := alphaImage(s.Blur)
	if mask == 0 {
		return errors.New("media: cannot create blur mask")
	}
	defer cfRelease(mask)
	blur := variableBlur(s.Radius, mask)
	if blur == 0 {
		return errors.New("media: the system has no variable blur")
	}
	transaction := objc.ID(objc.GetClass("CATransaction"))
	transaction.Send(sel("begin"))
	defer transaction.Send(sel("commit"))
	transaction.Send(sel("setDisableActions:"), true)

	if v.around == nil {
		v.around = newSurround(host, v.layer.Send(sel("player")), v.gravities[1])
	}
	a := v.around
	room := layerRect{X: float64(s.Room.X), Y: float64(s.Room.Y), W: float64(s.Room.W), H: float64(s.Room.H)}
	a.root.Send(sel("setFrame:"), objc.Send[layerRect](host, sel("bounds")))
	a.field.Send(sel("setFrame:"), room)
	for i, shade := range a.shades {
		shade.Send(sel("setFrame:"), room)
		img := alphaImage(s.Shades[i])
		if img == 0 {
			return errors.New("media: cannot create shade mask")
		}
		shade.Send(sel("setContents:"), objc.ID(img))
		cfRelease(img)
	}

	// The room in nine parts: the picture's place, and what is beside it.
	x0, y0 := float64(s.Picture.X-s.Room.X), float64(s.Picture.Y-s.Room.Y)
	w, h := float64(s.Picture.W), float64(s.Picture.H)
	xs, ys := [4]float64{0, x0, x0 + w, room.W}, [4]float64{0, y0, y0 + h, room.H}
	bounds := layerRect{W: w, H: h}
	if s.Turns%2 == 1 {
		bounds.W, bounds.H = h, w
	}
	cos, sin := [4]float64{1, 0, -1, 0}[s.Turns], [4]float64{0, 1, 0, -1}[s.Turns]
	// Keep the clips and centers fixed. Enlarge each copy so the inset
	// edges meet at the seams, including where two reflections meet.
	side := func(i int, from, size float64) (mid, scale float64) {
		scale = 1
		if size > 2*s.Inset {
			scale = size / (size - 2*s.Inset)
		}
		switch i {
		case 0:
			return from - s.Stretch*size/2, -s.Stretch * scale
		case 2:
			return from + size + s.Stretch*size/2, -s.Stretch * scale
		}
		return from + size/2, scale
	}
	for i, part := range a.parts {
		col, row := i%3, i/3
		clip := layerRect{X: xs[col], Y: ys[row], W: max(0, xs[col+1]-xs[col]), H: max(0, ys[row+1]-ys[row])}
		part.clip.Send(sel("setFrame:"), clip)
		part.clip.Send(sel("setHidden:"), clip.W <= 0 || clip.H <= 0)
		cx, sx := side(col, x0, w)
		cy, sy := side(row, y0, h)
		part.picture.Send(sel("setBounds:"), bounds)
		part.picture.Send(sel("setPosition:"), layerPoint{X: cx - clip.X, Y: cy - clip.Y})
		part.picture.Send(sel("setAffineTransform:"), layerAffine{A: cos * sx, B: sin * sy, C: -sin * sx, D: cos * sy})
	}
	a.field.Send(sel("setFilters:"), objc.ID(objc.GetClass("NSArray")).Send(sel("arrayWithObject:"), blur))
	a.root.Send(sel("setHidden:"), false)
	return nil
}

func newSurround(host, player, gravity objc.ID) *surround {
	layer := func(class string, in objc.ID) objc.ID {
		l := objc.ID(objc.GetClass(class)).Send(sel("new"))
		l.Send(sel("setMasksToBounds:"), true)
		in.Send(sel("addSublayer:"), l)
		return l
	}
	a := &surround{}
	a.root = layer("CALayer", host)
	a.root.Send(sel("setZPosition:"), float64(-2)) // the picture's is -1
	a.root.Send(sel("setGeometryFlipped:"), !objc.Send[bool](host, sel("isGeometryFlipped")))
	a.field = layer("CALayer", a.root)
	high := dynamicRangeHigh()
	for i := range a.parts {
		p := &a.parts[i]
		p.clip = layer("CALayer", a.field)
		p.picture = layer("AVPlayerLayer", p.clip)
		p.picture.Send(sel("setVideoGravity:"), gravity)
		if high != 0 && objc.Send[bool](p.picture, sel("respondsToSelector:"), sel("setPreferredDynamicRange:")) {
			p.picture.Send(sel("setPreferredDynamicRange:"), high) // as the picture's
		}
		p.picture.Send(sel("setPlayer:"), player)
	}
	for i := range a.shades {
		a.shades[i] = layer("CALayer", a.root)
		a.shades[i].Send(sel("setOpacity:"), float32(0))
	}
	return a
}

// SurroundReady reports whether all of the room shows the video.
func (v *Layer) SurroundReady() bool {
	defer autorelease()()
	if v.around == nil {
		return false
	}
	for _, p := range v.around.parts {
		if !objc.Send[bool](p.clip, sel("isHidden")) && !objc.Send[bool](p.picture, sel("isReadyForDisplay")) {
			return false
		}
	}
	return true
}

// Shade darkens the room by amounts, from 0 to 1, where its shades are.
func (v *Layer) Shade(amounts [2]float32, over time.Duration) {
	defer autorelease()()
	if v.around == nil {
		return
	}
	transaction := objc.ID(objc.GetClass("CATransaction"))
	transaction.Send(sel("begin"))
	transaction.Send(sel("setAnimationDuration:"), over.Seconds())
	transaction.Send(sel("setDisableActions:"), over <= 0)
	for i, shade := range v.around.shades {
		shade.Send(sel("setOpacity:"), amounts[i])
	}
	transaction.Send(sel("commit"))
}

// EndSurround takes away what Surround put up.
func (v *Layer) EndSurround() {
	defer autorelease()()
	a := v.around
	if a == nil {
		return
	}
	v.around = nil
	transaction := objc.ID(objc.GetClass("CATransaction"))
	transaction.Send(sel("begin"))
	transaction.Send(sel("setDisableActions:"), true)
	a.root.Send(sel("removeFromSuperlayer"))
	for _, p := range a.parts {
		p.picture.Send(sel("setPlayer:"), objc.ID(0))
		p.picture.Send(sel("release"))
		p.clip.Send(sel("release"))
	}
	for _, shade := range a.shades {
		shade.Send(sel("release"))
	}
	a.field.Send(sel("release"))
	a.root.Send(sel("release"))
	transaction.Send(sel("commit"))
}
