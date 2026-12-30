package media

// Pieces of fragmented MP4, for Media Source Extensions in a browser and for HLS.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"golang.org/x/image/vp8"
)

// Pick is what of a file is wanted: a picture, a sound, or both.
type Pick struct {
	Video, Audio *Track
	Flac         bool // the sound as FLAC instead of as it is
}

const videoScale = 90000

// Type is the MIME type of the pieces.
func (p Pick) Type() string {
	var cs []string
	kind := "audio"
	if p.Video != nil {
		kind, cs = "video", append(cs, p.Video.Codec)
	}
	if p.Audio != nil {
		if p.Flac {
			cs = append(cs, "flac")
		} else {
			cs = append(cs, p.Audio.Codec)
		}
	}
	return kind + `/mp4; codecs="` + strings.Join(cs, ",") + `"`
}

// packs says whether a codec can go into MP4 here.
func (t *Track) packs() bool {
	switch t.kind {
	case "h264", "hevc", "av1":
		return len(t.config) > 0 && t.Codec != ""
	case "vp9":
		return true
	case "aac", "adts", "opus", "flac", "alac":
		return len(t.config) > 0
	case "mp3":
		return true
	case "ac3", "eac3":
		return len(t.config) > 0
	}
	return false
}

func box(kind string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	b := append(binary.BigEndian.AppendUint32(make([]byte, 0, n), uint32(n)), kind...)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func u16(v ...int) (b []byte) {
	for _, x := range v {
		b = binary.BigEndian.AppendUint16(b, uint16(x))
	}
	return
}

func u32(v ...int) (b []byte) {
	for _, x := range v {
		b = binary.BigEndian.AppendUint32(b, uint32(x))
	}
	return
}

var turned = map[int][]byte{0: u32(1<<16, 0, 0, 0, 1<<16, 0, 0, 0, 1<<30), 90: u32(0, 1<<16, 0, -1<<16, 0, 0, 0, 0, 1<<30), 180: u32(-1<<16, 0, 0, 0, -1<<16, 0, 0, 0, 1<<30), 270: u32(0, -1<<16, 0, 1<<16, 0, 0, 0, 0, 1<<30)}

// Setup writes what comes before the first piece.
func (f *File) Setup(w io.Writer, r io.ReaderAt, p Pick) error {
	b, err := f.setup(r, p)
	if err == nil {
		_, err = w.Write(b)
	}
	return err
}

func (f *File) setup(r io.ReaderAt, p Pick) (b []byte, err error) {
	defer guard(&err)
	var traks, trex [][]byte
	add := func(id, scale int, t *Track, entry []byte) {
		handler, head, size := "vide", box("vmhd", u32(1, 0, 0)), u32(max(t.W, 1)<<16, max(t.H, 1)<<16)
		volume := 0
		matrix := turned[f.Turn]
		if t.Kind == Audio {
			handler, head, size, volume, matrix = "soun", box("smhd", u32(0, 0)), u32(0, 0), 0x100, turned[0]
		}
		traks = append(traks, box("trak",
			box("tkhd", u32(3, 0, 0, id, 0, 0, 0, 0), u16(0, 0, volume, 0), matrix, size),
			box("mdia", box("mdhd", u32(0, 0, 0, scale, 0), u16(0x55c4, 0)), box("hdlr", u32(0, 0), []byte(handler), u32(0, 0, 0), []byte{0}),
				box("minf", head, box("dinf", box("dref", u32(0, 1), box("url ", u32(1)))),
					box("stbl", box("stsd", u32(0, 1), entry), box("stts", u32(0, 0)), box("stsc", u32(0, 0)), box("stsz", u32(0, 0, 0)), box("stco", u32(0, 0)))))))
		trex = append(trex, box("trex", u32(0, id, 1, 0, 0, 0)))
	}
	if t := p.Video; t != nil {
		if !t.packs() {
			return nil, ErrFormat
		}
		kind, conf := "", []byte(nil)
		switch t.kind {
		case "h264":
			kind, conf = "avc1", box("avcC", t.config)
		case "hevc":
			kind, conf = "hvc1", box("hvcC", t.config)
		case "av1":
			kind, conf = "av01", box("av1C", t.config)
		case "vp9":
			if t.config == nil {
				return nil, ErrFormat
			}
			kind, conf = "vp09", box("vpcC", t.config)
		}
		add(1, videoScale, t, box(kind, u32(0), u16(0, 1), u32(0, 0, 0, 0), u16(t.W, t.H), u32(72<<16, 72<<16, 0), u16(1), make([]byte, 32), u16(24, 0xffff), conf))
	}
	if t := p.Audio; t != nil {
		kind, conf, ch, rate, depth := "mp4a", []byte(nil), t.Ch, t.Rate, 16
		if p.Flac {
			s, err := f.firstSound(r, t)
			if err != nil {
				return nil, err
			}
			kind, ch, rate, depth = "fLaC", len(s.ch), s.rate, s.bits
			conf = box("dfLa", flacInfo(min(max(len(s.ch[0]), 16), flacMost), rate, ch, s.bits))
		} else {
			if !t.packs() {
				return nil, ErrFormat
			}
			switch t.kind {
			case "aac", "adts":
				conf = box("esds", descriptor(0x40, t.config))
			case "mp3":
				conf = box("esds", descriptor(0x6b, nil))
			case "opus":
				kind, conf = "Opus", box("dOps", t.config)
			case "flac":
				kind, conf = "fLaC", box("dfLa", t.config)
				if len(t.config) >= 8+18 { // it says in its own setup how fine it is
					depth = int(t.config[8+12]&1)<<4 | int(t.config[8+13]>>4) + 1
				}
			case "alac":
				kind, conf = "alac", box("alac", u32(0), t.config)
			case "ac3":
				kind, conf = "ac-3", box("dac3", t.config)
			case "eac3":
				kind, conf = "ec-3", box("dec3", t.config)
			}
		}
		if rate > 0xffff {
			rate = 0
		}
		add(2, max(t.Rate, 1), t, box(kind, u32(0), u16(0, 1), u32(0, 0), u16(ch, depth, 0, 0), u32(rate<<16), conf))
	}
	b = box("ftyp", []byte("iso6"), u32(0), []byte("iso6mp41"))
	return append(b, box("moov", append(append([][]byte{box("mvhd", u32(0, 0, 0, 1000, 0, 1<<16), u16(0x100, 0), u32(0, 0), turned[0], make([]byte, 24), u32(3))}, traks...), box("mvex", trex...))...)...), nil
}

// descriptor is an esds with the kind of sound and its setup.
func descriptor(oti byte, asc []byte) []byte {
	d := append([]byte{oti, 0x15}, make([]byte, 11)...)
	if asc != nil {
		d = append(append(d, 5, byte(len(asc))), asc...)
	}
	b := append(append([]byte{0, 2, 0, 4, byte(len(d))}, d...), 6, 1, 2)
	return append([]byte{0, 0, 0, 0, 3, byte(len(b))}, b...)
}

// firstSound decodes a frame, to know what the sound becomes.
func (f *File) firstSound(r io.ReaderAt, t *Track) (s samples, err error) {
	d := t.sounder()
	if d == nil || t.As == "" {
		return s, ErrFormat
	}
	got, tries := false, 0
	done := errors.New("")
	for n := 0; n < min(3, len(f.Pieces)) && !got; n++ {
		e := f.c.each(r, n, func(x *Track) bool { return x == t }, func(x frame) error {
			v, err := d.decode(x.data)
			if err == nil && len(v.ch) > 0 && len(v.ch[0]) > 0 {
				s, got = v, true
				return done
			}
			if tries++; tries > 200 {
				return ErrFormat
			}
			return nil
		}, func() bool { return false })
		if e != nil && e != done {
			return s, e
		}
	}
	if !got {
		return s, ErrFormat
	}
	return s, nil
}

const flacMost = 4096 // samples in one frame

// Piece writes piece n.
func (f *File) Piece(w io.Writer, r io.ReaderAt, n int, p Pick) (err error) {
	defer guard(&err)
	var pics, snds []frame
	need := 0
	if p.Audio != nil && p.Flac {
		if need = p.Audio.warm(); p.Audio.sounder() == nil {
			return ErrFormat
		}
	}
	after := 0 // frames of sound taken from the next piece
	past := false
	size := 0
	err = f.c.each(r, n, func(t *Track) bool { return t == p.Video || t == p.Audio }, func(x frame) error {
		if x.t == p.Video {
			if !past && len(x.data) > 0 { // an empty one says: the same again
				pics = append(pics, x)
				size += len(x.data)
			}
			return nil
		}
		if past {
			after++
		}
		snds = append(snds, x)
		if size += len(x.data); size > maxPiece {
			return ErrFormat
		}
		return nil
	}, func() bool {
		past = true
		return after < need
	})
	if err != nil {
		return err
	}
	if p.Video != nil && len(pics) > 0 && !pics[0].key && n > 0 { // what comes before the first whole picture can't be shown
		if i := slices.IndexFunc(pics, func(x frame) bool { return x.key }); i > 0 {
			pics = pics[i:]
		}
	}
	var frags []fragment
	if len(pics) > 0 {
		frags = append(frags, videoFragment(pics))
	}
	if len(snds) > 0 {
		var g fragment
		if p.Flac {
			g, err = flacFragment(p.Audio, snds, n > 0, need)
		} else {
			g = soundFragment(p.Audio, snds)
		}
		if err != nil {
			return err
		}
		if len(g.data) > 0 {
			frags = append(frags, g)
		}
	}
	if len(frags) == 0 {
		return ErrNothing
	}
	return writePiece(w, n+1, frags)
}

type fragment struct {
	id    int
	start int64 // in the track's own units
	run   []byte
	count int
	data  [][]byte
}

func clampTime(d time.Duration, scale int64) int64 {
	d = max(d, 0)
	return int64(d/time.Second)*scale + int64(d%time.Second)*scale/int64(time.Second)
}

// videoFragment gives each picture a time to be decoded at: the times they are shown at, in
// order. Most containers don't say more than that, and it is all a decoder needs.
func videoFragment(fs []frame) fragment {
	pts := make([]int64, len(fs))
	for i, f := range fs {
		pts[i] = clampTime(f.pts, videoScale)
	}
	dts := slices.Clone(pts)
	slices.Sort(dts)
	last := int64(videoScale / 30)
	if n := len(dts); n > 1 {
		last = max((dts[n-1]-dts[0])/int64(n-1), 1)
	} else if fs[0].dur > 0 {
		last = max(clampTime(fs[0].dur, videoScale), 1)
	}
	g := fragment{id: 1, start: dts[0], count: len(fs)}
	for i, f := range fs {
		d := last
		if i+1 < len(dts) {
			d = dts[i+1] - dts[i]
		}
		flags := 0x01010000
		if f.key {
			flags = 0x02000000
		}
		g.run = append(g.run, u32(int(min(d, math.MaxInt32)), len(f.data), flags, int(pts[i]-dts[i]))...)
		g.data = append(g.data, f.data)
	}
	return g
}

func soundFragment(t *Track, fs []frame) fragment {
	scale := int64(max(t.Rate, 1))
	for len(fs) > 1 && fs[0].pts < 0 && fs[0].pts+ticks(int64(t.length(fs[0])), scale) <= time.Millisecond { // what a decoder needs to warm up
		fs = fs[1:]
	}
	g := fragment{id: 2, start: clampTime(fs[0].pts, scale)}
	at := g.start
	for i, f := range fs {
		if len(f.data) == 0 {
			continue
		}
		d := int64(t.length(f))
		if i+1 < len(fs) { // a gap in the sound stays one
			if next := clampTime(fs[i+1].pts, scale); d <= 0 || next-at-d > scale/16 {
				d = max(next-at, 1)
			}
		} else if d <= 0 {
			d = max(clampTime(f.dur, scale), 1)
		}
		at += d
		g.run = append(g.run, u32(int(min(d, math.MaxInt32)), len(f.data), 0x02000000, 0)...)
		g.data = append(g.data, f.data)
		g.count++
	}
	return g
}

// length is how many samples a frame holds, 0 when only the times say.
func (t *Track) length(f frame) int {
	switch t.kind {
	case "aac", "adts":
		return 1024
	case "opus":
		return opusLength(f.data)
	case "mp3", "ac3", "eac3":
		_, n, _, _ := soundFrame(t.kind, f.data)
		return n
	case "flac":
		if b := f.data; len(b) > 5 {
			switch c := b[2] >> 4; {
			case c == 1:
				return 192
			case c >= 2 && c <= 5:
				return 576 << (c - 2)
			case c >= 8:
				return 256 << (c - 8)
			}
		}
	case "alac":
		return int(t.frame * time.Duration(t.Rate) / time.Second)
	}
	return 0
}

func opusLength(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	c := b[0] >> 3
	one := 0
	switch {
	case c < 12:
		one = [...]int{480, 960, 1920, 2880}[c&3]
	case c < 16:
		one = 480 << (c & 1)
	default:
		one = 120 << (c & 3)
	}
	switch b[0] & 3 {
	case 0:
		return one
	case 1, 2:
		return 2 * one
	}
	if len(b) > 1 {
		return one * int(b[1]&63)
	}
	return one
}

// flacFragment decodes the frames of a piece. The first ones only warm the decoder up, unless
// the piece is the first of the file: their sound came with the piece before, which took them
// from here for the same reason.
func flacFragment(t *Track, fs []frame, later bool, warm int) (g fragment, err error) {
	d := t.sounder()
	g = fragment{id: 2, start: -1}
	scale := int64(max(t.Rate, 1))
	wrong := 0
	at := int64(0)
	for i, f := range fs {
		s, err := d.decode(f.data)
		if err != nil || len(s.ch) == 0 || len(s.ch[0]) == 0 {
			wrong++
			continue
		}
		if later && i < warm || f.pts+f.dur <= 0 && f.pts < 0 && i+1 < len(fs) {
			continue
		}
		now := clampTime(f.pts, scale)
		if g.start < 0 {
			g.start, at = now, now
		} else if now-at > scale/16 { // a gap: the frame before it is made that much longer
			k := len(g.run) - 16
			binary.BigEndian.PutUint32(g.run[k:], binary.BigEndian.Uint32(g.run[k:])+uint32(min(now-at, math.MaxInt32)))
			at = now
		}
		for len(s.ch[0]) > 0 {
			n := min(len(s.ch[0]), flacMost)
			part := samples{bits: s.bits, rate: s.rate, ch: make([][]int32, len(s.ch))}
			for c := range s.ch {
				part.ch[c], s.ch[c] = s.ch[c][:n], s.ch[c][n:]
			}
			b := flacFrame(part, at&(1<<36-1))
			at += int64(n)
			g.run = append(g.run, u32(n, len(b), 0x02000000, 0)...)
			g.data = append(g.data, b)
			g.count++
		}
	}
	if g.start < 0 && wrong > 0 {
		return g, ErrFormat
	}
	return g, nil
}

func writePiece(w io.Writer, seq int, gs []fragment) error {
	head := func(offs []int) []byte {
		parts := [][]byte{box("mfhd", u32(0, seq))}
		for i, g := range gs {
			run := append(u32(0x01000f01, g.count, offs[i]), g.run...)
			parts = append(parts, box("traf", box("tfhd", u32(0x020000, g.id)), box("tfdt", u32(1<<24), binary.BigEndian.AppendUint64(nil, uint64(max(g.start, 0)))), box("trun", run)))
		}
		return box("moof", parts...)
	}
	offs := make([]int, len(gs))
	at := len(head(offs)) + 8
	for i, g := range gs {
		offs[i] = at
		for _, d := range g.data {
			at += len(d)
		}
	}
	h := head(offs)
	if _, err := w.Write(append(h, u32(at-len(h))...)); err != nil {
		return err
	}
	if _, err := io.WriteString(w, "mdat"); err != nil {
		return err
	}
	for _, g := range gs {
		for _, d := range g.data {
			if _, err := w.Write(d); err != nil {
				return err
			}
		}
	}
	return nil
}

// Playlist is the file as HLS, for players that take only that. at makes the address of the
// setup (-1) and of each piece.
func (f *File) Playlist(at func(n int) string) string {
	var b strings.Builder
	most := 1.0
	for i := range f.Pieces {
		most = max(most, f.length(i))
	}
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-MAP:URI=\"%s\"\n", int(math.Ceil(most)), at(-1))
	for i := range f.Pieces {
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s\n", f.length(i), at(i))
	}
	return b.String() + "#EXT-X-ENDLIST\n"
}

func (f *File) length(i int) float64 {
	end := f.Secs
	if i+1 < len(f.Pieces) {
		end = f.Pieces[i+1]
	}
	return max(end-f.Pieces[i], .001)
}

// ---- subtitles ----

// Line is one of the texts under a film.
type Line struct {
	From float64 `json:"t"`
	Secs float64 `json:"d"`
	Text string  `json:"x"`
}

// Lines are the texts of t in piece n.
func (f *File) Lines(r io.ReaderAt, n int, t *Track) (out []Line, err error) {
	defer guard(&err)
	out = []Line{}
	err = f.c.each(r, n, func(x *Track) bool { return x == t }, func(x frame) error {
		s := string(x.data)
		switch t.kind {
		case "ass", "ssa":
			if p := strings.SplitN(s, ",", 9); len(p) == 9 {
				s = p[8]
			}
			s = unASS(s)
		case "tx3g":
			if len(x.data) < 2 {
				return nil
			}
			s = string(x.data[2:min(2+int(binary.BigEndian.Uint16(x.data)), len(x.data))])
		}
		if s = Words(s); s != "" && len(out) < 5000 {
			out = append(out, Line{x.pts.Seconds(), min(max(x.dur.Seconds(), 0), 60), s})
		}
		return nil
	}, func() bool { return false })
	for i := range out { // one that doesn't say how long it stays
		if out[i].Secs == 0 {
			out[i].Secs = 4
			if i+1 < len(out) {
				out[i].Secs = min(out[i+1].From-out[i].From, 6)
			}
		}
	}
	if errors.Is(err, ErrNothing) {
		err = nil
	}
	return
}

func unASS(s string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			break
		}
		k := strings.IndexByte(s[i:], '}')
		if k < 0 {
			break
		}
		b.WriteString(s[:i])
		if strings.Contains(s[i:i+k], `\p1`) { // a drawing, not words
			return ""
		}
		s = s[i+k+1:]
	}
	b.WriteString(s)
	return strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, " ").Replace(b.String())
}

// Words takes the marks out of a subtitle. What is left is only ever shown as text.
func Words(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\r", ""), "\uFFFD")
	var b strings.Builder
	for s != "" {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			break
		}
		k := strings.IndexByte(s[i:], '>')
		if k < 0 || k > 200 || k < 2 || !(s[i+1] == '/' || s[i+1] >= 'a' && s[i+1] <= 'z' || s[i+1] >= 'A' && s[i+1] <= 'Z') {
			b.WriteString(s[:i+1])
			s = s[i+1:]
			continue
		}
		b.WriteString(s[:i])
		s = s[i+k+1:]
	}
	b.WriteString(s)
	out := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&nbsp;", " ", "&#39;", "'", "&quot;", `"`).Replace(b.String())
	if r := []rune(out); len(r) > 1000 {
		out = string(r[:1000])
	}
	return strings.TrimSpace(out)
}

// ---- single pictures ----

// Still is one whole picture of a film, as it is coded.
type Still struct {
	Kind   string // h264, hevc, mpeg4, h263, mjpeg, vp8, vp9, av1 …
	Config []byte
	Data   []byte
	Turn   int
	t      *Track
}

// Still finds a picture at about the given share of the film.
func (f *File) Still(r io.ReaderAt, share float64) (s Still, err error) {
	defer guard(&err)
	t := f.first(Video)
	if t == nil {
		return s, ErrNothing
	}
	done := errors.New("")
	for _, n := range []int{f.PieceAt(time.Duration(share * f.Secs * float64(time.Second))), 0} {
		err = f.c.each(r, n, func(x *Track) bool { return x == t }, func(x frame) error {
			if !x.key || len(x.data) == 0 {
				return nil
			}
			s = Still{Kind: t.kind, Config: t.config, Data: x.data, Turn: f.Turn, t: t}
			return done
		}, func() bool { return false })
		if err == done {
			return s, nil
		}
	}
	return s, cmpErr(err, ErrNothing)
}

// Film is the picture as a film of one picture, for someone who has a decoder for it.
func (f *File) Film(w io.Writer, s Still) error {
	t := *s.t
	if t.kind == "vp9" && t.config == nil {
		t.config = vp9Setup(s.Data)
	}
	b, err := f.setup(nil, Pick{Video: &t})
	if err != nil {
		return err
	}
	if _, err := w.Write(b); err != nil {
		return err
	}
	return writePiece(w, 1, []fragment{videoFragment([]frame{{t: &t, key: true, dur: time.Second, data: s.Data}})})
}

// vp9Setup reads what MP4 wants to know about VP9 out of a whole picture.
func vp9Setup(b []byte) []byte {
	r := bitReader{b: b}
	if r.take(2) != 2 {
		return nil
	}
	profile := r.take(1) | r.take(1)<<1
	if profile == 3 {
		r.skip(1)
	}
	if r.take(1) == 1 || r.take(1) == 1 { // shown again, or not whole
		return nil
	}
	r.skip(2 + 24)
	depth := uint32(8)
	if profile >= 2 {
		depth = 10 + 2*r.take(1)
	}
	space, chroma := r.take(3), uint32(1)
	_ = space
	if profile&1 == 1 {
		chroma = 3
	}
	if r.bad {
		return nil
	}
	return []byte{1, 0, 0, 0, byte(profile), 41, byte(depth<<4 | chroma<<1), 2, 2, 2, 0, 0}
}

// VP8 decodes a whole picture of VP8.
func VP8(b []byte) (*vp8.Decoder, vp8.FrameHeader, error) {
	d := vp8.NewDecoder()
	d.Init(bytes.NewReader(b), len(b))
	h, err := d.DecodeFrameHeader()
	return d, h, err
}
