package media

import (
	"image"

	"github.com/egoist/mygo/ui"
)

// Surround is what fills a room around a Layer's picture: the picture itself,
// mirrored outward and drawn out, blurred more and more and darkened. The
// system's compositor draws it from the player's own frames, so it moves with
// the picture and has its colors, and costs this process nothing as it plays.
type Surround struct {
	Room, Picture ui.Rect // where PlaceIn's rects are
	Turns         int     // of the picture, clockwise
	Stretch       float64 // how many times further out than in the picture
	Inset         float64 // margin to omit from each edge, in Picture's units

	// Blur is how much of Radius the room is blurred by, and each of Shades
	// where it can be darkened (Shade), at any size.
	Radius float64
	Blur   *image.Alpha
	Shades [2]*image.Alpha
}
