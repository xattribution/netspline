// Package picture makes small pictures of files: of photos in all the formats cameras and
// programs write, of films (one of their own pictures), of sound (its cover), of documents
// that carry a picture of themselves, and of models for 3D printers.
//
// The files are strangers' and the machine may be a small one, so the size a file states is
// looked at before anything is decoded, and all decoding at one time shares a fixed amount
// of memory.
package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"path"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/gen2brain/h265/heic"
	"github.com/gen2brain/jxl"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	"golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

var (
	ErrNone  = errors.New("there is no picture of this file")
	ErrLarge = errors.New("the picture is too large to be made smaller here")
)

const (
	Small  = 360  // in a list
	Screen = 2048 // as large as a screen shows it
	Whole  = 0    // as it is

	budget   = 192 << 20 // of memory for everything that is decoded at one time
	alone    = 400 << 20 // for one large picture with nothing beside it
	maxFile  = 512 << 20
	maxInner = 64 << 20 // of a picture inside another file
	maxWhole = 64e6     // pixels of a picture that is shown whole
)

// Exts are the files Make may find a picture in.
var Exts = map[string]bool{}

// Plain are the pictures every browser shows as they are.
var Plain = map[string]bool{"jpg": true, "jpeg": true, "jfif": true, "png": true, "apng": true, "gif": true, "webp": true, "avif": true, "bmp": true, "ico": true, "svg": true}

func init() {
	for _, e := range strings.Fields(`jpg jpeg jfif jpe png apng gif webp bmp tif tiff heic heif hif jxl psd psb
		dng cr2 cr3 crw nef nrw arw srf sr2 orf rw2 raf pef srw 3fr erf kdc mos iiq raw rwl
		mp4 m4v mov qt 3gp 3g2 mkv webm ts m2ts mts m2t avi divx flv f4v
		mp3 m4a m4b flac aif aiff
		epub docx pptx xlsx odt ods odp pages numbers key cbz 3mf stl gcode bgcode`) {
		Exts[e] = true
	}
}

// ---- memory ----

type purse struct {
	mu   sync.Mutex
	c    *sync.Cond
	left int64
}

var memory = func() *purse { p := &purse{left: budget}; p.c = sync.NewCond(&p.mu); return p }()

// take waits until n bytes are free. What needs more than there is gets nothing. After a
// large picture the memory goes back at once: the next one may be for something else.
func (p *purse) take(n int64) (func(), error) {
	if n > alone {
		return nil, ErrLarge
	}
	large := n > 32<<20
	n = min(n, budget)
	p.mu.Lock()
	for p.left < n {
		p.c.Wait()
	}
	p.left -= n
	p.mu.Unlock()
	return func() {
		if large {
			debug.FreeOSMemory()
		}
		p.mu.Lock()
		p.left += n
		p.c.Broadcast()
		p.mu.Unlock()
	}, nil
}

// drawn is a decoded picture and what one has to know to show it.
type drawn struct {
	m    image.Image
	turn int    // 1 to 8, as EXIF counts
	icc  []byte // its colors, when they aren't the usual ones
}

func ext(name string) string { return strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")) }

// Make returns a JPEG of the file, no longer than side on its longer side.
func Make(r io.ReaderAt, size int64, name string, side int) (out []byte, err error) {
	defer func() {
		if x := recover(); x != nil {
			out, err = nil, fmt.Errorf("%w: %v", ErrNone, x)
		}
	}()
	if size <= 0 {
		return nil, ErrNone
	}
	d, free, err := open(r, size, name, side)
	if err != nil {
		return nil, err
	}
	defer free()
	m := orient(scale(d.m, side), d.turn)
	q := 80
	if side != Small {
		q = 88
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, m, &jpeg.Options{Quality: q}); err != nil {
		return nil, err
	}
	return withICC(buf.Bytes(), d.icc), nil
}

func none() {}

func open(r io.ReaderAt, size int64, name string, side int) (drawn, func(), error) {
	head := make([]byte, 64)
	n, _ := r.ReadAt(head, 0)
	head = head[:n]
	at := func(i int, s string) bool { return len(head) >= i+len(s) && string(head[i:i+len(s)]) == s }
	e := ext(name)
	switch {
	case at(0, "\xff\xd8\xff"):
		return openJPEG(r, size, side)
	case at(0, "\x89PNG"), at(0, "GIF8"), at(0, "BM") && e == "bmp":
		return openPlain(io.NewSectionReader(r, 0, size), size)
	case at(0, "RIFF") && at(8, "WEBP"):
		return openWebP(r, size)
	case at(4, "ftyp") && (at(8, "heic") || at(8, "heix") || at(8, "heim") || at(8, "heis") || at(8, "hevc") || at(8, "mif1") || at(8, "msf1")) && e != "avif":
		return openHEIC(r, size, side)
	case at(4, "ftypcrx"), at(0, "FUJIFILMCCD-RAW"), at(0, "II*\x00"), at(0, "MM\x00*"), at(0, "IIRO"), at(0, "IIRS"), at(0, "IIU\x00"), at(0, "MMOR"):
		return openRaw(r, size, e, side)
	case at(0, "8BPS"):
		return openPSD(r, size)
	case at(0, "\xff\x0a"), at(0, "\x00\x00\x00\x0cJXL "):
		return openJXL(r, size)
	case at(0, "PK\x03\x04"):
		return openZip(r, size, e, side)
	case at(0, "ID3"), at(0, "fLaC"), e == "m4a", e == "m4b":
		return openCover(r, size, side)
	case e == "stl":
		return openSTL(r, size, side)
	case e == "gcode", e == "bgcode":
		return openGCode(r, size, side)
	}
	return openFilm(r, size, name, side)
}

// inner is a picture that lies in another file.
func inner(b []byte, side int) (drawn, func(), error) {
	if len(b) < 12 || len(b) > maxInner {
		return drawn{}, nil, ErrNone
	}
	r := bytes.NewReader(b)
	switch {
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return openJPEG(r, int64(len(b)), side)
	case bytes.HasPrefix(b, []byte("\x89PNG")), bytes.HasPrefix(b, []byte("GIF8")), bytes.HasPrefix(b, []byte("BM")):
		return openPlain(r, int64(len(b)))
	case bytes.HasPrefix(b, []byte("RIFF")):
		return openWebP(r, int64(len(b)))
	}
	return drawn{}, nil, ErrNone
}

// Inner is Make for a picture that lies in another file.
func Inner(b []byte, side int) (out []byte, err error) {
	defer func() {
		if x := recover(); x != nil {
			out, err = nil, fmt.Errorf("%w: %v", ErrNone, x)
		}
	}()
	d, free, err := inner(b, side)
	if err != nil {
		return nil, err
	}
	defer free()
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, orient(scale(d.m, side), d.turn), &jpeg.Options{Quality: 86})
	return buf.Bytes(), err
}

func area(c image.Config) (int64, error) {
	if c.Width <= 0 || c.Height <= 0 || c.Width > 1<<17 || c.Height > 1<<17 {
		return 0, ErrLarge
	}
	return int64(c.Width) * int64(c.Height), nil
}

func openPlain(r io.ReadSeeker, size int64) (drawn, func(), error) {
	c, _, err := image.DecodeConfig(r)
	if err != nil {
		return drawn{}, nil, err
	}
	n, err := area(c)
	if err != nil {
		return drawn{}, nil, err
	}
	per := int64(4)
	switch c.ColorModel {
	case color.NRGBA64Model, color.RGBA64Model:
		per = 8
	case color.GrayModel:
		per = 1
	}
	if _, ok := c.ColorModel.(color.Palette); ok {
		per = 1
	}
	free, err := memory.take(n * per)
	if err != nil {
		return drawn{}, nil, err
	}
	if _, err = r.Seek(0, io.SeekStart); err == nil {
		var m image.Image
		if m, _, err = image.Decode(&buffered{r: r}); err == nil {
			return drawn{m: m}, free, nil
		}
	}
	free()
	return drawn{}, nil, err
}

// buffered reads in large bites: the files may be on another machine.
type buffered struct {
	r    io.Reader
	b    []byte
	i, n int
}

func (x *buffered) fill() error {
	if x.b == nil {
		x.b = make([]byte, 128<<10)
	}
	n, err := x.r.Read(x.b)
	x.i, x.n = 0, n
	if n > 0 {
		return nil
	}
	if err == nil {
		err = io.ErrNoProgress
	}
	return err
}

func (x *buffered) Read(p []byte) (int, error) {
	if x.i == x.n {
		if err := x.fill(); err != nil {
			return 0, err
		}
	}
	n := copy(p, x.b[x.i:x.n])
	x.i += n
	return n, nil
}

func (x *buffered) ReadByte() (byte, error) {
	if x.i == x.n {
		if err := x.fill(); err != nil {
			return 0, err
		}
	}
	x.i++
	return x.b[x.i-1], nil
}

// ---- JPEG ----

type jpegHead struct {
	turn        int
	icc, thumb  []byte
	progressive bool
	w, h, comps int
	sub         int64 // chroma samples for each pixel, in halves
}

func readJPEGHead(r io.ReaderAt, size int64) (h jpegHead) {
	h.turn = 1
	parts := map[byte][]byte{}
	var m [4]byte
	for at := int64(2); at+4 <= size && at < 64<<20; {
		if n, _ := r.ReadAt(m[:], at); n < 4 || m[0] != 0xff {
			return
		}
		if m[1] == 0xff {
			at++
			continue
		}
		if m[1] == 0xda || m[1] == 0xd9 {
			break
		}
		n := int(binary.BigEndian.Uint16(m[2:]))
		k := m[1]
		if k == 0xe1 || k == 0xe2 || k >= 0xc0 && k <= 0xcf && k != 0xc4 && k != 0xc8 && k != 0xcc {
			b := make([]byte, max(n-2, 0))
			if g, _ := r.ReadAt(b, at+4); g < len(b) {
				return
			}
			switch {
			case k == 0xe1 && bytes.HasPrefix(b, []byte("Exif\x00\x00")):
				h.turn, h.thumb = readExif(b[6:])
			case k == 0xe2 && bytes.HasPrefix(b, []byte("ICC_PROFILE\x00")) && len(b) > 14:
				parts[b[12]] = b[14:]
			case k >= 0xc0 && k <= 0xcf && len(b) >= 6:
				h.progressive = k == 0xc2
				h.h, h.w, h.comps = int(binary.BigEndian.Uint16(b[1:])), int(binary.BigEndian.Uint16(b[3:])), int(b[5])
				if h.sub = 4; len(b) > 7 && h.comps == 3 {
					h.sub = 4 / max(int64(b[7]>>4)*int64(b[7]&15), 1)
				}
			}
		}
		at += 2 + int64(n)
	}
	for i := 1; i <= len(parts); i++ {
		h.icc = append(h.icc, parts[byte(i)]...)
	}
	return
}

// Turn is which way up a JPEG is, from the beginning of it: 1 to 8, as EXIF counts.
func Turn(b []byte) int { return readJPEGHead(bytes.NewReader(b), int64(len(b))).turn }

func openJPEG(r io.ReaderAt, size int64, side int) (drawn, func(), error) {
	h := readJPEGHead(r, size)
	n, err := area(image.Config{Width: h.w, Height: h.h})
	if err != nil {
		return drawn{}, nil, err
	}
	need := n + n*h.sub/2
	if h.comps == 4 {
		need = n * 8
	}
	if h.progressive { // all of it lies there as numbers before the first row is done
		need += need * 4
	}
	free, err := memory.take(need)
	if err != nil {
		if t := readJPEGHead(bytes.NewReader(h.thumb), int64(len(h.thumb))); side == Small && h.thumb != nil && t.w < 2000 && t.h < 2000 { // the camera put a small one in
			if m, err := jpeg.Decode(bytes.NewReader(h.thumb)); err == nil {
				return drawn{m: m, turn: h.turn, icc: h.icc}, none, nil
			}
		}
		return drawn{}, nil, err
	}
	m, err := jpeg.Decode(&buffered{r: io.NewSectionReader(r, 0, size)})
	if err != nil {
		free()
		return drawn{}, nil, err
	}
	return drawn{m: m, turn: h.turn, icc: h.icc}, free, nil
}

// readExif finds which way is up, and the small picture cameras add.
func readExif(b []byte) (turn int, thumb []byte) {
	turn = 1
	t, ok := newTiff(bytes.NewReader(b), int64(len(b)), 0)
	if !ok {
		return
	}
	ds := t.all()
	for i, d := range ds {
		if i == 0 {
			if v := int(d.num(274)); v >= 1 && v <= 8 {
				turn = v
			}
			continue
		}
		if at, n := d.num(513), d.num(514); at > 0 && n > 0 && at+n <= int64(len(b)) {
			thumb = b[at : at+n]
		}
	}
	return
}

const iccMost = 65519

// withICC puts the colors a picture was made for into a JPEG.
func withICC(b, icc []byte) []byte {
	if len(icc) < 128 || len(icc) > 2*iccMost || string(icc[16:20]) != "RGB " || len(b) < 2 {
		return b
	}
	out := append(make([]byte, 0, len(b)+len(icc)+40), b[:2]...)
	count := (len(icc) + iccMost - 1) / iccMost
	for i := range count {
		p := icc[i*iccMost : min((i+1)*iccMost, len(icc))]
		out = append(out, 0xff, 0xe2)
		out = binary.BigEndian.AppendUint16(out, uint16(len(p)+16))
		out = append(append(append(out, "ICC_PROFILE\x00"...), byte(i+1), byte(count)), p...)
	}
	return append(out, b[2:]...)
}

// displayP3 is the profile for pictures of phones that only name their colors by number.
var displayP3 = sync.OnceValue(func() []byte {
	fix := func(b []byte, v ...float64) []byte {
		for _, x := range v {
			b = binary.BigEndian.AppendUint32(b, uint32(int32(x*65536+.5*sign(x))))
		}
		return b
	}
	xyz := func(v ...float64) []byte { return fix([]byte("XYZ \x00\x00\x00\x00"), v...) }
	text := func(s string) []byte {
		b := []byte("mluc\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x0cenUS")
		b = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(b, uint32(2*len(s))), 28)
		for _, c := range []byte(s) {
			b = append(b, 0, c)
		}
		return b
	}
	curve := fix([]byte("para\x00\x00\x00\x00\x00\x03\x00\x00"), 2.4, 1/1.055, .055/1.055, 1/12.92, .04045)
	tags := []struct {
		k string
		v []byte
	}{{"desc", text("Display P3")}, {"cprt", text("No copyright")}, {"wtpt", xyz(.9642, 1, .82491)}, {"rXYZ", xyz(.51512, .2412, -.00105)}, {"gXYZ", xyz(.29198, .69225, .04189)}, {"bXYZ", xyz(.1571, .06657, .78407)}, {"rTRC", curve}, {"gTRC", curve}, {"bTRC", curve}}
	table, data := []byte{0, 0, 0, byte(len(tags))}, []byte{}
	for _, t := range tags {
		table = append(table, t.k...)
		table = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(table, uint32(132+12*len(tags)+len(data))), uint32(len(t.v)))
		data = append(data, t.v...)
		for len(data)%4 != 0 {
			data = append(data, 0)
		}
	}
	head := make([]byte, 128)
	binary.BigEndian.PutUint32(head, uint32(128+len(table)+len(data)))
	head[8] = 4
	copy(head[12:], "mntrRGB XYZ \x07\xea\x00\x01\x00\x01")
	copy(head[36:], "acsp")
	copy(head[68:], fix(nil, .9642, 1, .82491))
	return append(append(head, table...), data...)
})

func sign(x float64) float64 {
	if x < 0 {
		return -1
	}
	return 1
}

// ---- WebP ----

func openWebP(r io.ReaderAt, size int64) (drawn, func(), error) {
	if size > maxFile {
		return drawn{}, nil, ErrLarge
	}
	var h [30]byte
	_, _ = r.ReadAt(h[:], 0)
	if string(h[12:16]) != "VP8X" || h[20]&2 == 0 {
		return openPlain(io.NewSectionReader(r, 0, size), size)
	}
	// one that moves: its first picture, as a file of its own
	var c [8]byte
	for at := int64(30); at+24 < size; {
		if n, _ := r.ReadAt(c[:], at); n < 8 {
			break
		}
		n := int64(binary.LittleEndian.Uint32(c[4:]))
		if string(c[:4]) == "ANMF" && n > 16 && n < maxInner {
			b := make([]byte, n)
			if m, _ := r.ReadAt(b, at+8); int64(m) < n {
				break
			}
			le24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
			w, hi := le24(b[6:]), le24(b[9:])
			var o []byte
			if body := b[16:]; string(body[:4]) == "ALPH" {
				o = append([]byte("VP8X\x0a\x00\x00\x00\x10\x00\x00\x00"), byte(w), byte(w>>8), byte(w>>16), byte(hi), byte(hi>>8), byte(hi>>16))
			}
			o = append(o, b[16:]...)
			f := append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(o)+4)), "WEBP"...)
			return openPlain(bytes.NewReader(append(f, o...)), int64(len(o)+12))
		}
		at += 8 + n + n&1
	}
	return drawn{}, nil, ErrNone
}

// ---- HEIC and JPEG XL ----

// honest says whether the parts a HEIC names for its pictures are together about as large as
// the file. One can say that a picture is all of the file, sixty thousand times over.
func honest(b []byte) bool {
	most := 4*uint64(len(b)) + 1<<20
	var walk func(b []byte, inMeta bool) bool
	walk = func(in []byte, inMeta bool) bool {
		for len(in) >= 8 {
			n, head := uint64(binary.BigEndian.Uint32(in)), uint64(8)
			if n == 1 && len(in) >= 16 {
				n, head = binary.BigEndian.Uint64(in[8:]), 16
			} else if n == 0 {
				n = uint64(len(in))
			}
			if n < head || n > uint64(len(in)) {
				return true
			}
			switch body, k := in[head:n], string(in[4:8]); {
			case k == "meta" && len(body) > 4:
				if !walk(body[4:], true) {
					return false
				}
			case k == "iloc" && inMeta && !partsFit(body, uint64(len(b)), most):
				return false
			}
			in = in[n:]
		}
		return true
	}
	return walk(b, false)
}

// partsFit adds up what is in an iloc: the length of each part, 0 for all there is.
func partsFit(b []byte, size, most uint64) bool {
	take := func(n int) (v uint64) {
		for ; n > 0 && len(b) > 0; n-- {
			v, b = v<<8|uint64(b[0]), b[1:]
		}
		return
	}
	version := take(1)
	take(3)
	x := take(2)
	offs, lens, base, index := int(x>>12), int(x>>8&15), int(x>>4&15), int(x&15)
	if version == 0 {
		index = 0
	}
	id := 2
	if version == 2 {
		id = 4
	}
	sum := uint64(0)
	for n := take(id); n > 0 && len(b) > 0; n-- {
		if take(id); version > 0 {
			take(2)
		}
		take(2 + base)
		for k := take(2); k > 0 && len(b) > 0; k-- {
			take(index + offs)
			v := take(lens)
			if v == 0 {
				v = size
			}
			if sum += min(v, size); sum > most {
				return false
			}
		}
	}
	return true
}

func openHEIC(r io.ReaderAt, size int64, side int) (drawn, func(), error) {
	if size > maxInner*2 {
		return drawn{}, nil, ErrLarge
	}
	b := make([]byte, size)
	if n, err := r.ReadAt(b, 0); int64(n) < size {
		return drawn{}, nil, err
	}
	if !honest(b) {
		return drawn{}, nil, ErrLarge
	}
	o := heic.Options{AutoRotate: true, FrameSizeLimit: alone / 8, Threads: 2}
	c, err := heic.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return drawn{}, nil, err
	}
	if side == Small { // the small one the phone made is enough, unless it's tiny
		if t, err := heic.DecodeThumbnailConfig(bytes.NewReader(b)); err == nil && max(t.Width, t.Height) >= 240 && max(t.Width, t.Height) <= 2048 && sameShape(t, c) {
			if m, err := heic.DecodeThumbnail(bytes.NewReader(b), o); err == nil {
				d := drawn{m: m}
				if d.icc = heicColors(b); d.m.Bounds().Dx() > 0 {
					return d, none, nil
				}
			}
		}
	}
	n, err := area(c)
	if err != nil {
		return drawn{}, nil, err
	}
	free, err := memory.take(n * 8)
	if err != nil {
		return drawn{}, nil, err
	}
	m, info, err := heic.DecodeColor(bytes.NewReader(b), o)
	if err != nil {
		free()
		return drawn{}, nil, err
	}
	d := drawn{m: m, icc: info.ICCP}
	if d.icc == nil && info.Primaries == 12 {
		d.icc = displayP3()
	}
	return d, free, nil
}

func sameShape(a, b image.Config) bool {
	x, y := float64(a.Width)/float64(max(a.Height, 1)), float64(b.Width)/float64(max(b.Height, 1))
	return x/y < 1.03 && x/y > .97 || x*y < 1.03 && x*y > .97
}

// heicColors looks for the colors without decoding the picture.
func heicColors(b []byte) []byte {
	i := bytes.Index(b[:min(len(b), 1<<20)], []byte("colr"))
	if i < 4 || i+12 > len(b) {
		return nil
	}
	n := int(binary.BigEndian.Uint32(b[i-4:]))
	switch k := string(b[i+4 : i+8]); {
	case (k == "prof" || k == "rICC") && n > 12 && i-4+n <= len(b):
		return b[i+8 : i-4+n]
	case k == "nclx" && binary.BigEndian.Uint16(b[i+8:]) == 12:
		return displayP3()
	}
	return nil
}

func openJXL(r io.ReaderAt, size int64) (drawn, func(), error) {
	if size > maxInner*2 {
		return drawn{}, nil, ErrLarge
	}
	c, err := jxl.DecodeConfig(&buffered{r: io.NewSectionReader(r, 0, size)})
	if err != nil {
		return drawn{}, nil, err
	}
	n, err := area(c)
	if err != nil {
		return drawn{}, nil, err
	}
	free, err := memory.take(n * 30)
	if err != nil {
		return drawn{}, nil, err
	}
	m, err := jxl.Decode(&buffered{r: io.NewSectionReader(r, 0, size)})
	if err != nil {
		free()
		return drawn{}, nil, err
	}
	return drawn{m: m}, free, nil
}

func openTIFF(r io.ReaderAt, size int64) (drawn, func(), error) {
	c, err := tiff.DecodeConfig(io.NewSectionReader(r, 0, size))
	if err != nil {
		return drawn{}, nil, err
	}
	n, err := area(c)
	if err != nil {
		return drawn{}, nil, err
	}
	free, err := memory.take(n * 6)
	if err != nil {
		return drawn{}, nil, err
	}
	m, err := tiff.Decode(io.NewSectionReader(r, 0, size))
	if err != nil {
		free()
		return drawn{}, nil, err
	}
	return drawn{m: m}, free, nil
}

// ---- making it smaller ----

// scale makes m no longer than side. First whole blocks of pixels become one, which is
// quick, and then the rest of the way is gone with care.
func scale(m image.Image, side int) *image.RGBA {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	tw, th := w, h
	if long := max(w, h); side > 0 && long > side {
		tw, th = max(1, (w*side+long/2)/long), max(1, (h*side+long/2)/long)
	}
	k := 1
	if long := max(w, h); side > 0 {
		k = max(1, long/(2*max(tw, th)))
		// for a screen a few pixels more or less don't matter, and half the time is saved
		if n := (long + side/2) / side; side >= Screen && n > 1 && long/n > side*85/100 && long/n < side*115/100 {
			k, tw, th = n, max(w/n, 1), max(h/n, 1)
		}
	}
	if n := float64(w) * float64(h) / maxWhole; side == Whole && n > 1 {
		k = int(math.Ceil(math.Sqrt(n)))
		tw, th = max(w/k, 1), max(h/k, 1)
	}
	var src image.Image
	switch m := m.(type) {
	case *image.YCbCr:
		src = planesOf(m).shrink(k)
	case planar:
		src = m.shrink(k)
	case *image.NRGBA:
		src = shrinkNRGBA(m, k)
	case *image.NRGBA64:
		src = shrinkNRGBA64(m, k)
	default:
		src = shrinkAny(m, k)
	}
	if s, ok := src.(*image.RGBA); ok && s.Rect.Dx() == tw && s.Rect.Dy() == th {
		return s
	}
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src) // what is see-through becomes white
	if src.Bounds().Dx() == tw && src.Bounds().Dy() == th {            // the scaler would take ten times the memory
		draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Over)
		return dst
	}
	draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	return dst
}

func shrinkNRGBA(m *image.NRGBA, k int) image.Image {
	if k == 1 {
		return m
	}
	w, h := max(m.Rect.Dx()/k, 1), max(m.Rect.Dy()/k, 1)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var r, g, b, n uint32
			for j := range k {
				i := (y*k+j)*m.Stride + x*k*4
				for _, p := range chunks(m.Pix[i : i+4*k]) {
					a := uint32(p[3])
					r, g, b, n = r+uint32(p[0])*a+255*(255-a), g+uint32(p[1])*a+255*(255-a), b+uint32(p[2])*a+255*(255-a), n+255
				}
			}
			o := out.Pix[y*out.Stride+x*4:][:4]
			o[0], o[1], o[2], o[3] = byte(r/n), byte(g/n), byte(b/n), 255
		}
	}
	return out
}

// shrinkAny is shrinkNRGBA for all other kinds, a few rows at a time.
func shrinkAny(m image.Image, k int) image.Image {
	if k == 1 {
		return m
	}
	b := m.Bounds()
	w, h := max(b.Dx()/k, 1), max(b.Dy()/k, 1)
	out, rows := image.NewRGBA(image.Rect(0, 0, w, h)), image.NewNRGBA(image.Rect(0, 0, max(b.Dx(), k), k))
	for y := range h {
		draw.Draw(rows, rows.Rect, m, image.Pt(b.Min.X, b.Min.Y+y*k), draw.Src)
		copy(out.Pix[y*out.Stride:], shrinkNRGBA(rows, k).(*image.RGBA).Pix[:4*w])
	}
	return out
}

func chunks(b []byte) [][4]byte {
	out := make([][4]byte, 0, 16)
	for ; len(b) >= 4; b = b[4:] {
		out = append(out, [4]byte(b))
	}
	return out
}

func shrinkNRGBA64(m *image.NRGBA64, k int) image.Image {
	out := image.NewNRGBA(image.Rect(0, 0, m.Rect.Dx(), m.Rect.Dy()))
	for i := range out.Pix {
		out.Pix[i] = m.Pix[2*i]
	}
	return shrinkNRGBA(out, k)
}

// orient turns a picture the way EXIF says.
func orient(src *image.RGBA, o int) image.Image {
	if o <= 1 || o > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if o >= 5 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			copy(dst.Pix[dy*dst.Stride+dx*4:][:4], src.Pix[y*src.Stride+x*4:][:4])
		}
	}
	return dst
}
