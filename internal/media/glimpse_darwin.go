package media

import (
	"image"
	"structs"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

// glimpseEdge is the longest side of Glimpse's pictures, in pixels.
const glimpseEdge = 320

// Glimpse returns the picture now showing, shrunk to glimpseEdge, into img if
// it has that size, or nil while there is none newer than the last. AVPlayer
// scales it as it decodes, so that a stream an AVPlayerLayer shows needs no
// buffers of its full size (see OpenNative). The output stays attached until
// EndGlimpse or Close.
func (l *Live) Glimpse(img *image.RGBA) *image.RGBA {
	defer autorelease()()
	picture, still := l.glimpseNow(img)
	if still { // a paused video hands an output nothing until it seeks
		l.Seek(l.Position())
	}
	return picture
}

func (l *Live) glimpseNow(img *image.RGBA) (picture *image.RGBA, still bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.seekDone != nil && !l.seekDone.Load() {
		return nil, false
	}
	if l.glimpse == 0 {
		size := objc.Send[struct {
			_    structs.HostLayout
			W, H float64
		}](l.item, sel("presentationSize"))
		if size.W <= 0 || size.H <= 0 {
			return nil, false
		}
		k := min(1, glimpseEdge/max(size.W, size.H))
		l.glimpse = objc.ID(clsItemOutput).Send(sel("alloc")).Send(sel("initWithPixelBufferAttributes:"), nsDict(
			"PixelFormatType", nsInt(0x42475241), "Width", nsInt(max(2, int(size.W*k))), "Height", nsInt(max(2, int(size.H*k)))))
		if l.glimpse == 0 {
			return nil, false
		}
		l.item.Send(sel("addOutput:"), l.glimpse)
		return nil, l.vod && l.paused
	}
	at := objc.Send[cmTime](l.player, sel("currentTime"))
	if !objc.Send[bool](l.glimpse, sel("hasNewPixelBufferForItemTime:"), at) {
		return nil, false
	}
	pb := uintptr(l.glimpse.Send(sel("copyPixelBufferForItemTime:itemTimeForDisplay:"), at, unsafe.Pointer(nil)))
	if pb == 0 {
		return nil, false
	}
	defer cfRelease(pb)
	return bgra(pb, img), false
}

// EndGlimpse lets go of what Glimpse attached.
func (l *Live) EndGlimpse() {
	defer autorelease()()
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		l.endGlimpseLocked()
	}
}

func (l *Live) endGlimpseLocked() {
	if l.glimpse != 0 {
		l.item.Send(sel("removeOutput:"), l.glimpse)
		l.glimpse.Send(sel("release"))
		l.glimpse = 0
	}
}
