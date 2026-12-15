package rich

import (
	"image"
	"image/color"
	"math"
)

// IsVectorGlyph reports whether r is drawn by the rich rasterizer's built-in
// vector shape renderer rather than the proportional font (avoiding tofu boxes
// for status, progress, dropdown, and task checkbox glyphs).
func IsVectorGlyph(r rune) bool {
	switch r {
	case '●', '◐', '✓', '✗', '▾', '▰', '▱', '☐', '☑':
		return true
	}
	return false
}

// drawVectorGlyph renders UI glyphs that proportional body fonts commonly lack
// as crisp anti-aliased vector shapes directly into dst.
func drawVectorGlyph(dst *image.RGBA, r rune, penX, baseline, adv int, sizePx float64, col color.RGBA, pal Palette) bool {
	if !IsVectorGlyph(r) {
		return false
	}
	if adv <= 0 {
		adv = int(math.Round(sizePx * 0.65))
	}
	cx := float64(penX) + float64(adv)*0.5
	cy := float64(baseline) - sizePx*0.32
	stroke := math.Max(1.35, sizePx*0.105)

	switch r {
	case '●':
		rad := math.Max(2.2, sizePx*0.23)
		fillCircle(dst, cx, cy, rad, col)
	case '◐':
		rad := math.Max(2.5, sizePx*0.24)
		fillHalfCircle(dst, cx, cy, rad, stroke*0.85, col)
	case '✓':
		s := sizePx * 0.34
		drawSegment(dst, cx-s*0.85, cy+s*0.05, cx-s*0.18, cy+s*0.75, stroke, col)
		drawSegment(dst, cx-s*0.18, cy+s*0.75, cx+s*0.95, cy-s*0.75, stroke, col)
	case '✗':
		s := sizePx * 0.27
		drawSegment(dst, cx-s, cy-s, cx+s, cy+s, stroke, col)
		drawSegment(dst, cx+s, cy-s, cx-s, cy+s, stroke, col)
	case '▾':
		w := math.Max(2.4, sizePx*0.22)
		h := math.Max(2.0, sizePx*0.17)
		fillTriangle(dst, cx-w, cy-h*0.5, cx+w, cy-h*0.5, cx, cy+h, col)
	case '▰':
		bw := math.Max(3.0, float64(adv)-2.0)
		bh := math.Max(3.5, sizePx*0.34)
		fillRoundedRect(dst, cx-bw*0.5, cy-bh*0.5, bw, bh, 1.0, col)
	case '▱':
		bw := math.Max(3.0, float64(adv)-2.0)
		bh := math.Max(3.5, sizePx*0.34)
		emptyCol := pal.Muted
		if emptyCol.A == 0 {
			emptyCol = col
		}
		strokeRoundedRect(dst, cx-bw*0.5, cy-bh*0.5, bw, bh, 1.0, 1.15, emptyCol)
	case '☐':
		sz := math.Max(7.0, sizePx*0.66)
		boxCol := pal.Muted
		if boxCol.A == 0 {
			boxCol = col
		}
		strokeRoundedRect(dst, cx-sz*0.5, cy-sz*0.5, sz, sz, 2.0, math.Max(1.25, sizePx*0.085), boxCol)
	case '☑':
		sz := math.Max(7.0, sizePx*0.66)
		fillCol := pal.Alert[1] // theme Green
		if fillCol.A == 0 {
			fillCol = col
		}
		fillRoundedRect(dst, cx-sz*0.5, cy-sz*0.5, sz, sz, 2.0, fillCol)
		checkCol := pal.Bg
		if checkCol.A == 0 {
			checkCol = color.RGBA{R: 0x1e, G: 0x22, B: 0x2a, A: 0xff}
		}
		s := sz * 0.30
		drawSegment(dst, cx-s*0.85, cy+s*0.05, cx-s*0.15, cy+s*0.75, math.Max(1.3, sizePx*0.095), checkCol)
		drawSegment(dst, cx-s*0.15, cy+s*0.75, cx+s*0.95, cy-s*0.72, math.Max(1.3, sizePx*0.095), checkCol)
	}
	return true
}

func blendPixel(dst *image.RGBA, x, y int, c color.RGBA, alpha float64) {
	if alpha <= 0 || !image.Pt(x, y).In(dst.Bounds()) {
		return
	}
	if alpha > 1 {
		alpha = 1
	}
	a := alpha * float64(c.A) / 255.0
	off := dst.PixOffset(x, y)
	dr := float64(dst.Pix[off+0])
	dg := float64(dst.Pix[off+1])
	db := float64(dst.Pix[off+2])
	da := float64(dst.Pix[off+3]) / 255.0
	inv := 1.0 - a
	dst.Pix[off+0] = uint8(math.Round(float64(c.R)*a + dr*inv))
	dst.Pix[off+1] = uint8(math.Round(float64(c.G)*a + dg*inv))
	dst.Pix[off+2] = uint8(math.Round(float64(c.B)*a + db*inv))
	outA := a + da*inv
	if outA > 1 {
		outA = 1
	}
	dst.Pix[off+3] = uint8(math.Round(outA * 255.0))
}

func fillCircle(dst *image.RGBA, cx, cy, rad float64, c color.RGBA) {
	x0, x1 := int(math.Floor(cx-rad-1)), int(math.Ceil(cx+rad+1))
	y0, y1 := int(math.Floor(cy-rad-1)), int(math.Ceil(cy+rad+1))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) - rad
			blendPixel(dst, x, y, c, clamp01(0.5-d))
		}
	}
}

func fillHalfCircle(dst *image.RGBA, cx, cy, rad, stroke float64, c color.RGBA) {
	x0, x1 := int(math.Floor(cx-rad-2)), int(math.Ceil(cx+rad+2))
	y0, y1 := int(math.Floor(cy-rad-2)), int(math.Ceil(cy+rad+2))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			dist := math.Hypot(px-cx, py-cy)
			var a float64
			if px <= cx {
				a = clamp01(0.5 - (dist - rad))
			} else {
				ring := math.Abs(dist-(rad-stroke*0.5)) - stroke*0.5
				a = clamp01(0.5 - ring)
			}
			blendPixel(dst, x, y, c, a)
		}
	}
}

func drawSegment(dst *image.RGBA, ax, ay, bx, by, thickness float64, c color.RGBA) {
	half := thickness * 0.5
	x0 := int(math.Floor(math.Min(ax, bx) - half - 1))
	x1 := int(math.Ceil(math.Max(ax, bx) + half + 1))
	y0 := int(math.Floor(math.Min(ay, by) - half - 1))
	y1 := int(math.Ceil(math.Max(ay, by) + half + 1))
	dx, dy := bx-ax, by-ay
	len2 := dx*dx + dy*dy
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			t := 0.0
			if len2 > 0 {
				t = clamp01(((px-ax)*dx + (py-ay)*dy) / len2)
			}
			d := math.Hypot(px-(ax+t*dx), py-(ay+t*dy)) - half
			blendPixel(dst, x, y, c, clamp01(0.5-d))
		}
	}
}

func fillTriangle(dst *image.RGBA, x1, y1, x2, y2, x3, y3 float64, c color.RGBA) {
	minX := int(math.Floor(math.Min(x1, math.Min(x2, x3)) - 1))
	maxX := int(math.Ceil(math.Max(x1, math.Max(x2, x3)) + 1))
	minY := int(math.Floor(math.Min(y1, math.Min(y2, y3)) - 1))
	maxY := int(math.Ceil(math.Max(y1, math.Max(y2, y3)) + 1))
	edge := func(ax, ay, bx, by, px, py float64) float64 {
		return (px-ax)*(by-ay) - (py-ay)*(bx-ax)
	}
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			// 2x2 supersampling for crisp anti-aliased edges.
			hits := 0
			for sy := 0; sy < 2; sy++ {
				for sx := 0; sx < 2; sx++ {
					px := float64(x) + 0.25 + float64(sx)*0.5
					py := float64(y) + 0.25 + float64(sy)*0.5
					e1 := edge(x1, y1, x2, y2, px, py)
					e2 := edge(x2, y2, x3, y3, px, py)
					e3 := edge(x3, y3, x1, y1, px, py)
					if (e1 >= 0 && e2 >= 0 && e3 >= 0) || (e1 <= 0 && e2 <= 0 && e3 <= 0) {
						hits++
					}
				}
			}
			if hits > 0 {
				blendPixel(dst, x, y, c, float64(hits)/4.0)
			}
		}
	}
}

func roundedRectSDF(px, py, cx, cy, hw, hh, rad float64) float64 {
	qx := math.Abs(px-cx) - (hw - rad)
	qy := math.Abs(py-cy) - (hh - rad)
	out := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	in := math.Min(math.Max(qx, qy), 0)
	return out + in - rad
}

func fillRoundedRect(dst *image.RGBA, x, y, w, h, rad float64, c color.RGBA) {
	cx, cy := x+w*0.5, y+h*0.5
	hw, hh := w*0.5, h*0.5
	x0, x1 := int(math.Floor(x-1)), int(math.Ceil(x+w+1))
	y0, y1 := int(math.Floor(y-1)), int(math.Ceil(y+h+1))
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			d := roundedRectSDF(float64(px)+0.5, float64(py)+0.5, cx, cy, hw, hh, rad)
			blendPixel(dst, px, py, c, clamp01(0.5-d))
		}
	}
}

func strokeRoundedRect(dst *image.RGBA, x, y, w, h, rad, stroke float64, c color.RGBA) {
	cx, cy := x+w*0.5, y+h*0.5
	hw, hh := w*0.5, h*0.5
	x0, x1 := int(math.Floor(x-2)), int(math.Ceil(x+w+2))
	y0, y1 := int(math.Floor(y-2)), int(math.Ceil(y+h+2))
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			d := roundedRectSDF(float64(px)+0.5, float64(py)+0.5, cx, cy, hw, hh, rad)
			ring := math.Abs(d+stroke*0.5) - stroke*0.5
			blendPixel(dst, px, py, c, clamp01(0.5-ring))
		}
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
