package pixel

import "image"

// Upright applies an EXIF orientation. Metadata is not passed on.
func Upright(m Reduced, orientation int) image.Image {
	w, h := m.W, m.H
	if orientation >= 5 && orientation <= 8 {
		w, h = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			sx, sy := x, y
			switch orientation {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, w-1-x
			case 7:
				sx, sy = h-1-y, w-1-x
			case 8:
				sx, sy = h-1-y, x
			}
			p := m.RGB[3*(sy*m.W+sx):][:3]
			q := out.Pix[out.PixOffset(x, y):][:4]
			q[0], q[1], q[2], q[3] = p[0], p[1], p[2], 255
		}
	}
	return out
}
