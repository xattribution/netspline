package picture

import (
	"image"
	"image/color"
	"math"
)

// planar is a picture as films and JPEGs have it: light in one plane, color in two smaller
// ones, with the numbers that turn it into red, green and blue.
type planar struct {
	y, cb, cr     []uint8
	y16, b16, r16 []uint16
	depth         int
	strideY       int
	strideC       int
	x0, y0, w, h  int
	sx, sy        int // how many pixels one bit of color covers
	gray          bool
	full          bool // the numbers go from 0 to 255 instead of from 16 to 235
	matrix        int  // 1: HD, 9: UHD, else as in old television and JPEG
	transfer      int  // 16 and 18 are the two kinds of HDR
}

func (p planar) ColorModel() color.Model { return color.RGBAModel }
func (p planar) Bounds() image.Rectangle { return image.Rect(0, 0, p.w, p.h) }
func (p planar) At(x, y int) color.Color { return color.RGBA{} } // drawn by shrink only

func planesOf(m *image.YCbCr) planar {
	p := planar{y: m.Y, cb: m.Cb, cr: m.Cr, depth: 8, strideY: m.YStride, strideC: m.CStride, w: m.Rect.Dx(), h: m.Rect.Dy(), sx: 1, sy: 1, full: true}
	switch m.SubsampleRatio {
	case image.YCbCrSubsampleRatio422:
		p.sx = 2
	case image.YCbCrSubsampleRatio420:
		p.sx, p.sy = 2, 2
	case image.YCbCrSubsampleRatio440:
		p.sy = 2
	case image.YCbCrSubsampleRatio411:
		p.sx = 4
	case image.YCbCrSubsampleRatio410:
		p.sx, p.sy = 4, 2
	}
	return p
}

// shrink makes one pixel out of each k by k.
func (p planar) shrink(k int) *image.RGBA {
	w, h := max(p.w/k, 1), max(p.h/k, 1)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	kr, kb := .299, .114
	switch p.matrix {
	case 1:
		kr, kb = .2126, .0722
	case 9, 10:
		kr, kb = .2627, .0593
	}
	kg := 1 - kr - kb
	top := float64(int(1)<<p.depth - 1)
	one := float64(int(1) << (p.depth - 8))
	lo, spanY, spanC := 16*one, 219*one, 224*one
	if p.full {
		lo, spanY, spanC = 0, top, top
	}
	mid := 128 * one
	// in fixed point, sixteen bits behind the comma
	fix := func(f float64) int64 { return int64(math.Round(f * 65536)) }
	my, mrV, mgU, mgV, mbU := fix(255/spanY), fix(2*(1-kr)*255/spanC), fix(2*(1-kb)*kb/kg*255/spanC), fix(2*(1-kr)*kr/kg*255/spanC), fix(2*(1-kb)*255/spanC)
	clip := func(v int64) byte { return byte(min(max((v+32768)>>16, 0), 255)) }
	hdr := p.transfer == 16 || p.transfer == 18
	var map3 func(r, g, b int64) (byte, byte, byte)
	if hdr {
		map3 = toneMap(p.transfer, p.matrix == 9 || p.matrix == 10)
	}
	kx, ky := max(k/p.sx, 1), max(k/p.sy, 1)
	for y := range h {
		sy := p.y0 + y*k
		row := out.Pix[y*out.Stride:]
		for x := range w {
			sx := p.x0 + x*k
			var sum int64
			for j := range k {
				i := (sy+j)*p.strideY + sx
				if p.y16 != nil {
					for _, v := range p.y16[i : i+k] {
						sum += int64(v)
					}
				} else {
					for _, v := range p.y[i : i+k] {
						sum += int64(v)
					}
				}
			}
			n := int64(k * k)
			l := (sum*my)/n - fix(lo*255/spanY)
			r, g, b := l, l, l
			if !p.gray {
				var u, v int64
				cx, cy := sx/p.sx, sy/p.sy
				for j := range ky {
					i := (cy+j)*p.strideC + cx
					if p.b16 != nil {
						for q := range kx {
							u, v = u+int64(p.b16[i+q]), v+int64(p.r16[i+q])
						}
					} else {
						for q := range kx {
							u, v = u+int64(p.cb[i+q]), v+int64(p.cr[i+q])
						}
					}
				}
				n := int64(kx * ky)
				m := int64(mid) * n
				u, v = u-m, v-m
				r, g, b = l+v*mrV/n, l-u*mgU/n-v*mgV/n, l+u*mbU/n
			}
			o := row[x*4 : x*4+4 : x*4+4]
			if hdr {
				o[0], o[1], o[2] = map3(r, g, b)
			} else {
				o[0], o[1], o[2] = clip(r), clip(g), clip(b)
			}
			o[3] = 255
		}
	}
	return out
}

// toneMap makes the bright pictures of HDR films fit what a small JPEG can show.
func toneMap(transfer int, wide bool) func(r, g, b int64) (byte, byte, byte) {
	var in [1024]float64 // to light, where 1 is a white wall
	for i := range in {
		e := float64(i) / 1023
		if transfer == 16 {
			const m1, m2, c1, c2, c3 = .1593017578125, 78.84375, .8359375, 18.8515625, 18.6875
			v := math.Pow(e, 1/m2)
			in[i] = math.Pow(max(v-c1, 0)/(c2-c3*v), 1/m1) * 10000 / 203
		} else {
			const a, b, c = .17883277, .28466892, .55991073
			if v := e * e / 3; e > .5 {
				in[i] = (math.Exp((e-c)/a) + b) / 12 * 3.77
			} else {
				in[i] = v * 3.77
			}
		}
	}
	out := func(v float64) byte {
		v = max(v, 0)
		v = v * (1 + v/16) / (1 + v*.45) * 1.3 // soft towards the top
		if v = min(v, 1); v <= .0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - .055
		}
		return byte(v*255 + .5)
	}
	at := func(v int64) float64 { return in[min(max(v*1023/255/65536, 0), 1023)] }
	return func(r, g, b int64) (byte, byte, byte) {
		x, y, z := at(r), at(g), at(b)
		if wide {
			x, y, z = 1.6605*x-.5876*y-.0728*z, -.1246*x+1.1329*y-.0083*z, -.0182*x-.1006*y+1.1187*z
		}
		return out(x), out(y), out(z)
	}
}
