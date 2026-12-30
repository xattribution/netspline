package picture

// What cameras write beside the numbers of the sensor: every one of them puts a finished JPEG
// into its RAW file, and that is what is shown. The numbers themselves are left alone. Most
// of these files are TIFFs by build, so scans and TIFFs come through here as well.

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
)

type tiffFile struct {
	r    io.ReaderAt
	size int64
	base int64
	bo   binary.ByteOrder
	next int64
}

type tag struct {
	kind  uint16
	count int64
	raw   [4]byte
}

type directory struct {
	t    *tiffFile
	tags map[uint16]tag
	next int64
}

func newTiff(r io.ReaderAt, size, base int64) (*tiffFile, bool) {
	var h [8]byte
	if n, _ := r.ReadAt(h[:], base); n < 8 {
		return nil, false
	}
	t := &tiffFile{r: r, size: size - base, base: base}
	switch string(h[:2]) {
	case "II":
		t.bo = binary.LittleEndian
	case "MM":
		t.bo = binary.BigEndian
	default:
		return nil, false
	}
	t.next = int64(t.bo.Uint32(h[4:]))
	return t, true
}

func (t *tiffFile) read(at int64, n int64) []byte {
	if at < 0 || n <= 0 || n > maxInner || at+n > t.size {
		return nil
	}
	b := make([]byte, n)
	if m, _ := t.r.ReadAt(b, t.base+at); int64(m) < n {
		return nil
	}
	return b
}

func (t *tiffFile) dir(at int64) *directory {
	h := t.read(at, 2)
	if h == nil {
		return nil
	}
	n := int64(t.bo.Uint16(h))
	b := t.read(at+2, n*12)
	if b == nil || n > 4000 {
		return nil
	}
	d := &directory{t: t, tags: make(map[uint16]tag, n)}
	for ; len(b) >= 12; b = b[12:] {
		d.tags[t.bo.Uint16(b)] = tag{t.bo.Uint16(b[2:]), int64(t.bo.Uint32(b[4:])), [4]byte(b[8:12])}
	}
	if e := t.read(at+2+n*12, 4); e != nil {
		d.next = int64(t.bo.Uint32(e))
	}
	return d
}

// all are the directories of the file and those inside them.
func (t *tiffFile) all() (out []*directory) {
	seen := map[int64]bool{}
	var walk func(at int64, deep int)
	walk = func(at int64, deep int) {
		for at > 0 && !seen[at] && len(out) < 40 && deep < 4 {
			seen[at] = true
			d := t.dir(at)
			if d == nil {
				return
			}
			out = append(out, d)
			for _, s := range d.nums(330, 16) {
				walk(s, deep+1)
			}
			at = d.next
		}
	}
	walk(t.next, 0)
	return
}

func (d *directory) nums(k uint16, most int64) (out []int64) {
	g, ok := d.tags[k]
	if !ok || g.count <= 0 || g.count > most {
		return nil
	}
	w := map[uint16]int64{1: 1, 3: 2, 4: 4, 7: 1, 13: 4}[g.kind]
	if w == 0 {
		return nil
	}
	b := g.raw[:]
	if g.count*w > 4 {
		b = d.t.read(int64(d.t.bo.Uint32(g.raw[:])), g.count*w)
	}
	for i := int64(0); i < g.count && int64(len(b)) >= w; i, b = i+1, b[w:] {
		switch w {
		case 1:
			out = append(out, int64(b[0]))
		case 2:
			out = append(out, int64(d.t.bo.Uint16(b)))
		case 4:
			out = append(out, int64(d.t.bo.Uint32(b)))
		}
	}
	return
}

func (d *directory) num(k uint16) int64 {
	if v := d.nums(k, 1<<12); len(v) > 0 {
		return v[0]
	}
	return 0
}

// place is where a JPEG lies.
type place struct{ at, n int64 }

func openRaw(r io.ReaderAt, size int64, e string, side int) (drawn, func(), error) {
	var h [148]byte
	_, _ = r.ReadAt(h[:], 0)
	turn := 1
	var ps []place
	switch {
	case string(h[4:8]) == "ftyp":
		turn, ps = cr3(r, size)
	case string(h[:8]) == "FUJIFILM":
		ps = []place{{int64(binary.BigEndian.Uint32(h[84:])), int64(binary.BigEndian.Uint32(h[88:]))}}
	default:
		t, ok := newTiff(r, size, 0)
		if !ok {
			return drawn{}, nil, ErrNone
		}
		ds := t.all()
		if len(ds) == 0 {
			return drawn{}, nil, ErrNone
		}
		if v := int(ds[0].num(274)); v >= 1 && v <= 8 {
			turn = v
		}
		if e == "tif" || e == "tiff" {
			d, free, err := openScan(r, size, ds[0])
			d.turn = turn
			return d, free, err
		}
		for _, d := range ds {
			if at, n := d.num(513), d.num(514); at > 0 && n > 0 {
				ps = append(ps, place{at, n})
			}
			if v := d.num(46); v > 0 { // Panasonic keeps it in a tag of its own
				g := d.tags[46]
				ps = append(ps, place{int64(t.bo.Uint32(g.raw[:])), g.count})
			}
			if c := d.num(259); c == 6 || c == 7 || c == 99 {
				if at, n := d.nums(273, 4), d.nums(279, 4); len(at) == 1 && len(n) == 1 && d.num(262) != 32803 {
					ps = append(ps, place{at[0], n[0]})
				}
			}
		}
	}
	// the smallest that is large enough, or the largest there is
	best, bestW := -1, 0
	for i, p := range ps {
		if p.at <= 0 || p.n < 1000 || p.at+p.n > size || p.n > maxInner {
			continue
		}
		h := readJPEGHead(io.NewSectionReader(r, p.at, p.n), p.n)
		w := max(h.w, h.h)
		if w == 0 || h.comps != 3 && h.comps != 1 {
			continue
		}
		enough := side > 0 && w >= side && (bestW < side || w < bestW)
		if best < 0 || enough || w > bestW && (side == 0 || bestW < side) {
			best, bestW = i, w
		}
	}
	if best < 0 {
		return drawn{}, nil, ErrNone
	}
	p := ps[best]
	d, free, err := openJPEG(io.NewSectionReader(r, p.at, p.n), p.n, side)
	if err == nil && d.turn <= 1 {
		d.turn = turn
	}
	return d, free, err
}

// cr3 finds the pictures in a file of Canon's newer cameras, which is built like an MP4.
func cr3(r io.ReaderAt, size int64) (turn int, ps []place) {
	turn = 1
	var walk func(at, end int64, deep int)
	walk = func(at, end int64, deep int) {
		var h [32]byte
		for i := 0; at+8 <= end && i < 200; i++ {
			if n, _ := r.ReadAt(h[:], at); n < 8 {
				return
			}
			n, head := int64(binary.BigEndian.Uint32(h[:])), int64(8)
			if n == 1 {
				n, head = int64(binary.BigEndian.Uint64(h[8:])), 16
			} else if n == 0 {
				n = end - at
			}
			if n < head || at+n > end {
				return
			}
			switch k := string(h[4:8]); k {
			case "moov", "trak", "mdia", "minf", "stbl":
				if deep < 6 {
					walk(at+head, at+n, deep+1)
				}
			case "uuid":
				skip := head + 16
				if binary.BigEndian.Uint32(h[head:]) == 0xeaf42b5e { // the one with the preview
					skip += 8
				}
				if deep < 6 {
					walk(at+skip, at+n, deep+1)
				}
			case "CMT1":
				if t, ok := newTiff(r, at+n, at+head); ok {
					if d := t.dir(t.next); d != nil {
						if v := int(d.num(274)); v >= 1 && v <= 8 {
							turn = v
						}
					}
				}
			case "THMB", "PRVW":
				b := make([]byte, 64)
				m, _ := r.ReadAt(b, at)
				if i := bytes.Index(b[:m], []byte("\xff\xd8\xff")); i > 0 && int64(i) < n {
					ps = append(ps, place{at + int64(i), n - int64(i)})
				}
			case "co64": // the first track is the picture in full, as a JPEG
				b := make([]byte, 16)
				if m, _ := r.ReadAt(b, at+8); m == 16 {
					ps = append(ps, place{int64(binary.BigEndian.Uint64(b[8:])), 0})
				}
			case "stsz":
				b := make([]byte, 16)
				if m, _ := r.ReadAt(b, at+8); m >= 12 {
					v := int64(binary.BigEndian.Uint32(b[4:]))
					if v == 0 {
						v = int64(binary.BigEndian.Uint32(b[12:]))
					}
					defer func(v int64) {
						if k := len(ps) - 1; k >= 0 && ps[k].n == 0 {
							ps[k].n = v
						}
					}(v)
				}
			}
			at += n
		}
	}
	walk(0, size, 0)
	return
}

// openScan is for TIFFs that are pictures and not a camera's.
func openScan(r io.ReaderAt, size int64, d *directory) (drawn, func(), error) {
	if d.num(259) != 7 {
		return openTIFF(r, size)
	}
	// JPEG in strips or tiles
	c := image.Config{Width: int(d.num(256)), Height: int(d.num(257))}
	n, err := area(c)
	if err != nil {
		return drawn{}, nil, err
	}
	at, ns := d.nums(273, 1<<16), d.nums(279, 1<<16)
	pw, ph := c.Width, int(d.num(278))
	if len(at) == 0 {
		at, ns = d.nums(324, 1<<16), d.nums(325, 1<<16)
		pw, ph = int(d.num(322)), int(d.num(323))
	}
	if ph <= 0 || ph > c.Height {
		ph = c.Height
	}
	if pw <= 0 || len(at) == 0 || len(at) != len(ns) || ph <= 0 {
		return drawn{}, nil, ErrNone
	}
	free, err := memory.take(n * 5)
	if err != nil {
		return drawn{}, nil, err
	}
	var tables []byte
	if g, ok := d.tags[347]; ok && g.count > 4 {
		tables = d.t.read(int64(d.t.bo.Uint32(g.raw[:])), min(g.count, 1<<16))
	}
	out := image.NewRGBA(image.Rect(0, 0, c.Width, c.Height))
	across := (c.Width + pw - 1) / pw
	left := 3*n + 1<<20 // pixels in all the parts together, whatever each of them says
	for i := range at {
		b := d.t.read(at[i], ns[i])
		if len(b) < 4 {
			continue
		}
		if len(tables) > 4 {
			b = append(bytes.Clone(tables[:len(tables)-2]), b[2:]...)
		}
		if d.num(262) == 2 { // red, green and blue as they are: said the way JPEG decoders know
			b = append([]byte("\xff\xd8\xff\xee\x00\x0eAdobe\x00\x64\x00\x00\x00\x00\x00"), b[2:]...)
		}
		h := readJPEGHead(bytes.NewReader(b), int64(len(b)))
		if k := int64(h.w) * int64(h.h); k > 2*int64(pw)*int64(ph)+1<<16 {
			continue
		} else if left -= k; left < 0 {
			break
		}
		m, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			continue
		}
		p := image.Pt(i%across*pw, i/across*ph)
		draw.Draw(out, m.Bounds().Add(p), m, image.Point{}, draw.Src)
	}
	return drawn{m: out}, free, nil
}

// ---- Photoshop ----

// openPSD reads the picture of all layers together that every program writes at the end.
func openPSD(r io.ReaderAt, size int64) (drawn, func(), error) {
	var h [26]byte
	if n, _ := r.ReadAt(h[:], 0); n < 26 {
		return drawn{}, nil, ErrNone
	}
	big := binary.BigEndian.Uint16(h[4:]) == 2
	ch, hh, w, depth, mode := int(binary.BigEndian.Uint16(h[12:])), int(binary.BigEndian.Uint32(h[14:])), int(binary.BigEndian.Uint32(h[18:])), int(binary.BigEndian.Uint16(h[22:])), int(binary.BigEndian.Uint16(h[24:]))
	n, err := area(image.Config{Width: w, Height: hh})
	if err != nil {
		return drawn{}, nil, err
	}
	use := map[int]int{1: 1, 2: 1, 3: 3, 4: 4, 8: 1}[mode]
	if use == 0 || ch < use || ch > 56 || depth != 8 && depth != 16 {
		return drawn{}, nil, ErrNone
	}
	at := int64(26)
	var palette, icc []byte
	for i := range 3 {
		var b [8]byte
		if n, _ := r.ReadAt(b[:], at); n < 4 {
			return drawn{}, nil, ErrNone
		}
		n, w := int64(binary.BigEndian.Uint32(b[:])), int64(4)
		if big && i == 2 {
			n, w = int64(binary.BigEndian.Uint64(b[:])), 8
		}
		if i == 0 && mode == 2 && n == 768 {
			palette = make([]byte, 768)
			_, _ = r.ReadAt(palette, at+4)
		}
		if i == 1 && n < 8<<20 && n > 0 {
			icc = psdColors(io.NewSectionReader(r, at+4, n), n)
		}
		if at += w + n; n < 0 || at >= size {
			return drawn{}, nil, ErrNone
		}
	}
	free, err := memory.take(n * 5)
	if err != nil {
		return drawn{}, nil, err
	}
	in := &buffered{r: io.NewSectionReader(r, at, size-at)}
	var k [2]byte
	if _, err := io.ReadFull(in, k[:]); err != nil || k[1] > 1 {
		free()
		return drawn{}, nil, ErrNone
	}
	if k[1] == 1 { // how long each row is, for all channels
		c := 2
		if big {
			c = 4
		}
		if _, err := io.CopyN(io.Discard, in, int64(hh)*int64(ch)*int64(c)); err != nil {
			free()
			return drawn{}, nil, err
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, w, hh))
	for i := range out.Pix {
		out.Pix[i] = 255
	}
	bytesPer := depth / 8
	row := make([]byte, w*bytesPer)
	for c := range use {
		for y := range hh {
			if k[1] == 0 {
				_, err = io.ReadFull(in, row)
			} else {
				err = unpack(in, row)
			}
			if err != nil {
				free()
				return drawn{}, nil, err
			}
			o := out.Pix[y*out.Stride:]
			for x := range w {
				v := row[x*bytesPer]
				switch {
				case mode == 2 && palette != nil:
					o[x*4], o[x*4+1], o[x*4+2] = palette[v], palette[256+int(v)], palette[512+int(v)]
				case use == 1:
					o[x*4], o[x*4+1], o[x*4+2] = v, v, v
				case c < 3:
					o[x*4+c] = v
				default: // black, over the three others
					for i := range 3 {
						o[x*4+i] = byte(int(o[x*4+i]) * int(v) / 255)
					}
				}
			}
		}
	}
	return drawn{m: out, icc: icc}, free, nil
}

func unpack(in *buffered, row []byte) error {
	for i := 0; i < len(row); {
		c, err := in.ReadByte()
		if err != nil {
			return err
		}
		switch n := int(int8(c)); {
		case n >= 0:
			m := min(n+1, len(row)-i)
			if _, err := io.ReadFull(in, row[i:i+m]); err != nil {
				return err
			}
			i += m
		case n > -128:
			v, err := in.ReadByte()
			if err != nil {
				return err
			}
			for range min(1-n, len(row)-i) {
				row[i] = v
				i++
			}
		}
	}
	return nil
}

func psdColors(r io.ReaderAt, size int64) []byte {
	var h [12]byte
	for at := int64(0); at+12 < size; {
		if n, _ := r.ReadAt(h[:], at); n < 12 || string(h[:4]) != "8BIM" {
			return nil
		}
		name := int64(h[6]) + 1
		name += name & 1
		var l [4]byte
		_, _ = r.ReadAt(l[:], at+6+name)
		n := int64(binary.BigEndian.Uint32(l[:]))
		if binary.BigEndian.Uint16(h[4:]) == 1039 && n < 4<<20 {
			b := make([]byte, n)
			if m, _ := r.ReadAt(b, at+10+name); int64(m) == n {
				return b
			}
			return nil
		}
		at += 10 + name + n + n&1
	}
	return nil
}
