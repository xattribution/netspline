package picture

// Pictures of files that aren't pictures: films, sound, documents and things to print.

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"io"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/gen2brain/h264/avc"
	"github.com/gen2brain/h265/hevc"
	"github.com/gen2brain/mpeg4"

	"netspline/internal/media"
)

// ---- films ----

func openFilm(r io.ReaderAt, size int64, name string, side int) (drawn, func(), error) {
	f, err := media.Open(r, size, name)
	if err != nil {
		return drawn{}, nil, ErrNone
	}
	var last error = ErrNone
	var dark drawn
	for _, share := range []float64{.1, .35, .6} { // films begin in the dark
		s, err := f.Still(r, share)
		if err != nil {
			last = err
			break
		}
		d, free, err := openStill(s, side)
		if err != nil {
			last = err
			break
		}
		free()
		d.turn = map[int]int{90: 6, 180: 3, 270: 8}[s.Turn]
		if dark.m == nil {
			dark = d
		}
		if !black(d.m) {
			return d, none, nil
		}
		if f.Secs < 2 {
			break
		}
	}
	if dark.m != nil {
		return dark, none, nil
	}
	return drawn{}, nil, last
}

func black(m image.Image) bool {
	p, ok := m.(planar)
	if !ok || p.y == nil {
		return false
	}
	sum, n := 0, 0
	for y := p.y0; y < p.y0+p.h; y += 8 {
		for x := p.x0; x < p.x0+p.w; x += 8 {
			sum, n = sum+int(p.y[y*p.strideY+x]), n+1
		}
	}
	return n > 0 && sum/n < 26
}

func openStill(s media.Still, side int) (drawn, func(), error) {
	most := alone / 6
	switch s.Kind {
	case "h264":
		units, size := setupUnits(s)
		d := avc.Decoder{Threads: 1, SizeLimit: most}
		var got *avc.Picture
		for _, b := range append(units, split(s.Data, size)...) {
			n, ok := avc.ParseNAL(b)
			if !ok {
				continue
			}
			ps, err := d.DecodeNAL(n)
			if len(ps) > 0 {
				got = ps[0]
				break
			}
			if err != nil {
				return drawn{}, nil, err
			}
		}
		if got == nil {
			if ps := d.Flush(); len(ps) > 0 {
				got = ps[0]
			}
		}
		if got == nil {
			return drawn{}, nil, ErrNone
		}
		p := planar{y: got.Y, cb: got.Cb, cr: got.Cr, y16: got.Y16, b16: got.Cb16, r16: got.Cr16, depth: max(got.BitDepth, 8), strideY: got.StrideY, strideC: got.StrideC,
			x0: got.CropX, y0: got.CropY, w: got.CropW, h: got.CropH, full: got.Color.FullRange, matrix: matrixOf(int(got.Color.Matrix), got.CropH), transfer: int(got.Color.Transfer)}
		p.chroma(got.ChromaFormat)
		return drawn{m: p}, none, nil
	case "hevc":
		units, size := setupUnits(s)
		var d hevc.Decoder
		d.Threads(2)
		d.FrameSizeLimit(most)
		var got *hevc.Picture
		for _, b := range append(units, split(s.Data, size)...) {
			n, ok := hevc.ParseNAL(b)
			if !ok {
				continue
			}
			ps, err := d.DecodeNAL(n)
			if len(ps) > 0 {
				got = ps[0]
				break
			}
			if err != nil {
				return drawn{}, nil, err
			}
		}
		if got == nil {
			ps, _ := d.EndPicture()
			if ps = append(ps, d.Flush()...); len(ps) > 0 {
				got = ps[0]
			}
		}
		if got == nil {
			return drawn{}, nil, ErrNone
		}
		p := planar{y: got.Y, cb: got.Cb, cr: got.Cr, y16: got.Y16, b16: got.Cb16, r16: got.Cr16, depth: max(got.BitDepth, 8), strideY: got.StrideY, strideC: got.StrideC,
			x0: got.CropX, y0: got.CropY, w: got.CropW, h: got.CropH, full: got.FullRange, matrix: matrixOf(int(got.ColorMatrix), got.CropH), transfer: int(got.ColorTransfer)}
		p.chroma(got.ChromaFormat)
		return drawn{m: p}, none, nil
	case "mpeg4", "h263":
		d := mpeg4.NewDecoder(map[string]string{"h263": "H263"}[s.Kind])
		if len(s.Config) > 0 && s.Kind == "mpeg4" {
			_, _ = d.Decode(mpeg4Setup(s.Config))
		}
		ps, err := d.Decode(s.Data)
		if len(ps) == 0 {
			ps = d.Flush()
		}
		if len(ps) == 0 {
			if err == nil {
				err = ErrNone
			}
			return drawn{}, nil, err
		}
		p := planar{y: ps[0].Y, cb: ps[0].Cb, cr: ps[0].Cr, depth: 8, strideY: ps[0].StrideY, strideC: ps[0].StrideC, w: ps[0].Width, h: ps[0].Height, sx: 2, sy: 2}
		return drawn{m: p}, none, nil
	case "vp8":
		d, h, err := media.VP8(s.Data)
		if err != nil || h.Width*h.Height > most {
			return drawn{}, nil, ErrNone
		}
		m, err := d.DecodeFrame()
		if err != nil {
			return drawn{}, nil, err
		}
		p := planesOf(m)
		p.full = false
		return drawn{m: p}, none, nil
	case "mjpeg":
		b := s.Data
		if i := bytes.Index(b, []byte("\xff\xd8")); i > 0 {
			b = b[i:]
		}
		return inner(b, side)
	}
	return drawn{}, nil, ErrNone
}

func matrixOf(m, h int) int {
	if m == 2 || m == 0 { // it doesn't say: large pictures are HD
		if h >= 720 {
			return 1
		}
		return 5
	}
	return m
}

func (p *planar) chroma(format int) {
	p.sx, p.sy = 1, 1
	switch format {
	case 0:
		p.gray = true
	case 1:
		p.sx, p.sy = 2, 2
	case 2:
		p.sx = 2
	}
	if p.y16 == nil {
		p.depth = 8
	}
}

func mpeg4Setup(b []byte) []byte {
	if i := bytes.Index(b, []byte{0, 0, 1}); i >= 0 {
		return b[i:]
	}
	return b
}

func split(b []byte, size int) (out [][]byte) {
	for len(b) > size {
		n := 0
		for _, c := range b[:size] {
			n = n<<8 | int(c)
		}
		if b = b[size:]; n <= 0 || n > len(b) {
			break
		}
		out, b = append(out, b[:n]), b[n:]
	}
	return
}

// setupUnits takes the parameter sets out of an avcC or hvcC.
func setupUnits(s media.Still) (out [][]byte, size int) {
	b := s.Config
	size = 4
	take := func(n int) {
		for range n {
			if len(b) < 2 {
				b = nil
				return
			}
			k := int(binary.BigEndian.Uint16(b))
			if b = b[2:]; k > len(b) {
				b = nil
				return
			}
			out, b = append(out, b[:k]), b[k:]
		}
	}
	if s.Kind == "h264" {
		if len(b) < 7 {
			return
		}
		size = int(b[4]&3) + 1
		n := int(b[5] & 31)
		b = b[6:]
		if take(n); len(b) > 0 {
			n, b = int(b[0]), b[1:]
			take(n)
		}
		return
	}
	if len(b) < 23 {
		return
	}
	size = int(b[21]&3) + 1
	n := int(b[22])
	b = b[23:]
	for range n {
		if len(b) < 3 {
			return
		}
		k := int(binary.BigEndian.Uint16(b[1:]))
		b = b[3:]
		take(k)
	}
	return
}

// ---- the covers of sound ----

func openCover(r io.ReaderAt, size int64, side int) (drawn, func(), error) {
	b := media.Cover(r, size)
	if b == nil {
		return drawn{}, nil, ErrNone
	}
	return inner(b, side)
}

// ---- documents and books ----

// what in them is a picture of the whole
var zipPictures = []string{"previews/preview.jpg", "preview.jpg", "quicklook/preview.jpg", "quicklook/thumbnail.jpg", "docprops/thumbnail.jpeg", "docprops/thumbnail.jpg", "docprops/thumbnail.png", "metadata/plate_1.png", "metadata/thumbnail.png", "thumbnails/thumbnail.png"}

func openZip(r io.ReaderAt, size int64, e string, side int) (drawn, func(), error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return drawn{}, nil, err
	}
	byName := map[string]*zip.File{}
	for _, f := range z.File {
		byName[strings.ToLower(f.Name)] = f
	}
	var f *zip.File
	switch e {
	case "epub":
		f = byName[strings.ToLower(epubCover(z))]
	case "cbz":
		var ps []*zip.File
		for _, x := range z.File {
			if k := ext(x.Name); (k == "jpg" || k == "jpeg" || k == "png" || k == "webp") && !strings.HasPrefix(path.Base(x.Name), ".") && !strings.HasPrefix(x.Name, "__MACOSX") {
				ps = append(ps, x)
			}
		}
		if len(ps) > 0 {
			f = slices.MinFunc(ps, func(a, b *zip.File) int { return strings.Compare(a.Name, b.Name) })
		}
	default:
		for _, n := range zipPictures {
			if f = byName[n]; f != nil {
				break
			}
		}
	}
	if f == nil {
		return drawn{}, nil, ErrNone
	}
	b, err := Unzip(f, maxInner)
	if err != nil {
		return drawn{}, nil, err
	}
	return inner(b, side)
}

// Unzip reads one file of a zip, and none that is larger than most, whatever it says.
func Unzip(f *zip.File, most int64) ([]byte, error) {
	in, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	// room for what it says it holds, if that can be true: nothing packs better than 1100 to 1
	n := int64(min(f.UncompressedSize64, f.CompressedSize64*1100, uint64(most)))
	buf := bytes.NewBuffer(make([]byte, 0, n+bytes.MinRead))
	_, err = buf.ReadFrom(io.LimitReader(in, most+1))
	b := buf.Bytes()
	if int64(len(b)) > most {
		return nil, ErrLarge
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}

// epubCover is the name of the picture on the front of a book.
func epubCover(z *zip.Reader) string {
	root := ""
	attr := func(s, k string) string {
		if i := strings.Index(s, k+`="`); i >= 0 {
			s = s[i+len(k)+2:]
			if i = strings.IndexByte(s, '"'); i >= 0 {
				return s[:i]
			}
		}
		return ""
	}
	for _, f := range z.File {
		if strings.EqualFold(f.Name, "META-INF/container.xml") {
			b, _ := Unzip(f, 1<<20)
			root = attr(string(b), "full-path")
		}
	}
	for _, f := range z.File {
		if f.Name != root || root == "" {
			continue
		}
		b, _ := Unzip(f, 8<<20)
		s, id := string(b), ""
		for _, m := range strings.Split(s, "<meta")[1:] {
			if m, _, _ = strings.Cut(m, ">"); attr(m, "name") == "cover" {
				id = attr(m, "content")
			}
		}
		for _, m := range strings.Split(s, "<item ")[1:] {
			m, _, _ = strings.Cut(m, ">")
			m = " " + m
			if strings.HasPrefix(attr(m, "media-type"), "image/") && (strings.Contains(attr(m, "properties"), "cover-image") || id != "" && attr(m, " id") == id) {
				return path.Join(path.Dir(root), attr(m, " href"))
			}
		}
	}
	return ""
}

// ---- things to print ----

const (
	maxSides = 3_000_000
	maxDrawn = 2_000_000_000 // pixels looked at for all of them
)

// openSTL draws a model as it would stand on a table, lit from the left.
func openSTL(r io.ReaderAt, size int64, side int) (drawn, func(), error) {
	if side == 0 || side > 1024 {
		side = 1024
	}
	free, err := memory.take(min(size, 200<<20) + int64(side)*int64(side)*8)
	if err != nil || size > 200<<20 {
		if err == nil {
			free()
		}
		return drawn{}, nil, ErrLarge
	}
	vs := readSTL(r, size)
	if len(vs) < 9 {
		free()
		return drawn{}, nil, ErrNone
	}
	const a, b = .6, .5 // from where one looks at it
	sa, ca, sb, cb := math.Sin(a), math.Cos(a), math.Sin(b), math.Cos(b)
	turn := func(v []float32) [3]float64 {
		x, y, z := float64(v[0]), float64(v[1]), float64(v[2])
		x, y = x*ca-y*sa, x*sa+y*ca
		return [3]float64{x, -(z*cb + y*sb), y*cb - z*sb}
	}
	lo, hi := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}, [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for i := 0; i+3 <= len(vs); i += 3 {
		p := turn(vs[i:])
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], p[k]), max(hi[k], p[k])
		}
	}
	span := max(hi[0]-lo[0], hi[1]-lo[1])
	if !(span > 0) || math.IsInf(span, 0) {
		free()
		return drawn{}, nil, ErrNone
	}
	fit := float64(side) * .88 / span
	ox, oy := (float64(side)-(hi[0]-lo[0])*fit)/2, (float64(side)-(hi[1]-lo[1])*fit)/2
	out := image.NewRGBA(image.Rect(0, 0, side, side))
	for i := range out.Pix {
		out.Pix[i] = 0xf2
	}
	deep := make([]float32, side*side)
	for i := range deep {
		deep[i] = math.MaxFloat32
	}
	left := maxDrawn
	for i := 0; i+9 <= len(vs); i += 9 {
		var p [3][3]float64
		for k := range 3 {
			q := turn(vs[i+3*k:])
			p[k] = [3]float64{(q[0]-lo[0])*fit + ox, (q[1]-lo[1])*fit + oy, q[2] - lo[2]}
		}
		ux, uy, uz := p[1][0]-p[0][0], p[1][1]-p[0][1], (p[1][2]-p[0][2])*fit
		vx, vy, vz := p[2][0]-p[0][0], p[2][1]-p[0][1], (p[2][2]-p[0][2])*fit
		nx, ny, nz := uy*vz-uz*vy, uz*vx-ux*vz, ux*vy-uy*vx
		l := math.Sqrt(nx*nx + ny*ny + nz*nz)
		if !(l > 0) || nz == 0 {
			continue
		}
		light := .3 + .7*math.Abs(nx*-.35+ny*-.75+nz*-.55)/l
		x0, x1 := int(max(min(p[0][0], p[1][0], p[2][0]), 0)), int(min(max(p[0][0], p[1][0], p[2][0])+1, float64(side-1)))
		y0, y1 := int(max(min(p[0][1], p[1][1], p[2][1]), 0)), int(min(max(p[0][1], p[1][1], p[2][1])+1, float64(side-1)))
		if left -= max(x1-x0+1, 0) * max(y1-y0+1, 0); left < 0 { // sides upon sides, as no real thing has them
			free()
			return drawn{}, nil, ErrLarge
		}
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				fx, fy := float64(x)+.5, float64(y)+.5
				w0 := (p[1][0]-fx)*(p[2][1]-fy) - (p[2][0]-fx)*(p[1][1]-fy)
				w1 := (p[2][0]-fx)*(p[0][1]-fy) - (p[0][0]-fx)*(p[2][1]-fy)
				w2 := nz - w0 - w1
				if w0*nz < 0 || w1*nz < 0 || w2*nz < 0 {
					continue
				}
				z := float32((w0*p[0][2] + w1*p[1][2] + w2*p[2][2]) / nz)
				if at := y*side + x; z < deep[at] {
					deep[at] = z
					o := out.Pix[at*4:]
					o[0], o[1], o[2] = byte(130*light+20), byte(155*light+22), byte(200*light+25)
				}
			}
		}
	}
	for i := 3; i < len(out.Pix); i += 4 {
		out.Pix[i] = 255
	}
	return drawn{m: out}, free, nil
}

func readSTL(r io.ReaderAt, size int64) (vs []float32) {
	var h [84]byte
	n, _ := r.ReadAt(h[:], 0)
	count := int64(binary.LittleEndian.Uint32(h[80:]))
	if n == 84 && 84+count*50 == size {
		if count > maxSides {
			return nil
		}
		in := bufio.NewReaderSize(io.NewSectionReader(r, 84, size-84), 1<<16)
		vs = make([]float32, 0, count*9)
		var b [50]byte
		for range count {
			if _, err := io.ReadFull(in, b[:]); err != nil {
				return
			}
			for i := range 9 {
				vs = append(vs, finite(math.Float32frombits(binary.LittleEndian.Uint32(b[12+4*i:]))))
			}
		}
		return
	}
	if !bytes.HasPrefix(bytes.TrimSpace(h[:]), []byte("solid")) {
		return nil
	}
	s := bufio.NewScanner(io.NewSectionReader(r, 0, size))
	for s.Scan() && len(vs) < maxSides*9 {
		f := strings.Fields(s.Text())
		if len(f) == 4 && f[0] == "vertex" {
			for _, x := range f[1:] {
				v, _ := strconv.ParseFloat(x, 32)
				vs = append(vs, finite(float32(v)))
			}
		}
	}
	return vs[:len(vs)/9*9]
}

func finite(v float32) float32 {
	if v != v || v > 1e9 || v < -1e9 {
		return 0
	}
	return v
}

// openGCode takes the picture that slicers write at the beginning.
func openGCode(r io.ReaderAt, size int64, side int) (drawn, func(), error) {
	b := make([]byte, min(size, 2<<20))
	n, _ := r.ReadAt(b, 0)
	var best []byte
	for _, p := range bytes.Split(b[:n], []byte("thumbnail begin"))[1:] {
		body, _, ok := bytes.Cut(p, []byte("thumbnail end"))
		if !ok {
			break
		}
		var s []byte
		for i, l := range bytes.Split(body, []byte("\n")) {
			if i > 0 {
				s = append(s, bytes.Trim(l, "; \r")...)
			}
		}
		if d, err := base64.StdEncoding.DecodeString(string(s)); err == nil && len(d) > len(best) {
			best = d
		}
	}
	if best == nil { // the binary kind has them as they are
		if i := bytes.Index(b[:n], []byte("\x89PNG\r\n")); i > 0 {
			best = b[i:n]
		}
	}
	return inner(best, side)
}
