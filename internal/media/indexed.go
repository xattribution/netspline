package media

// Files with a list of all their frames: MP4 and MOV, AVI and FLV. The lists are read by
// github.com/gen2brain/demux; the frames themselves are read here, from the file that whoever
// asks brings along.

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/gen2brain/demux/avi"
	"github.com/gen2brain/demux/flv"
	"github.com/gen2brain/demux/mp4"
)

type entry struct {
	pts, dts time.Duration
	off      int64
	size     int
	key      bool
}

type list struct {
	t     *Track
	n     int
	at    func(i int) entry
	each  func(entry, []byte) frame // for pictures with start codes
	loose bool                      // sound that isn't cut into frames
}

type indexed struct {
	lists []list
	from  []time.Duration // where each piece begins
	lead  int             // the list whose key frames begin the pieces
	keys  []int           // its first frame in each piece
}

func (x *indexed) each(r io.ReaderAt, n int, want func(*Track) bool, fn func(frame) error, more func() bool) (err error) {
	defer guard(&err)
	if n < 0 || n >= len(x.from) {
		return ErrNothing
	}
	from, to := x.from[n], time.Duration(math.MaxInt64)
	if n+1 < len(x.from) {
		to = x.from[n+1]
	}
	type cursor struct {
		list
		i, end int
		cut    *cutter
	}
	var cs []*cursor
	for li, l := range x.lists {
		if !want(l.t) {
			continue
		}
		c := &cursor{list: l}
		if li == x.lead {
			if c.i, c.end = x.keys[n], l.n; n+1 < len(x.keys) {
				c.end = x.keys[n+1]
			}
		} else {
			c.i = l.find(from)
			if c.end = l.n; n+1 < len(x.from) {
				c.end = l.find(to)
			}
			if n == 0 {
				c.i = 0
			}
		}
		if l.loose {
			c.cut = newCutter(l.t)
		}
		cs = append(cs, c)
	}
	total := 0
	for past := false; ; {
		var c *cursor
		for _, k := range cs { // the one that comes first in the file
			end := k.end
			if past {
				end = k.n
			} else if k.i == k.end && k.cut != nil && len(k.cut.left) > 0 {
				end = min(k.end+1, k.n) // its last frame ends in the next run
			}
			if k.i < end && (c == nil || k.at(k.i).dts < c.at(c.i).dts) {
				c = k
			}
		}
		if c == nil || past && !more() {
			if past || !more() {
				return nil
			}
			past = true
			continue
		}
		e := c.at(c.i)
		c.i++
		if total += e.size; total > maxPiece && !past {
			return ErrFormat
		}
		b, err := read(r, e.off, e.size)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				continue // the file broke off; what is there plays
			}
			return err
		}
		if c.cut != nil {
			had := len(c.cut.left) > 0
			fs := c.cut.add(e.pts, b)
			if c.i > c.end && !past {
				if !had || len(fs) == 0 {
					continue
				}
				c.cut, fs, c.i = newCutter(c.t), fs[:1], c.end
			}
			for _, f := range fs {
				if err := fn(f); err != nil {
					return err
				}
			}
			continue
		}
		if c.each != nil {
			if err := fn(c.each(e, b)); err != nil {
				return err
			}
			continue
		}
		var dur time.Duration
		if c.i < c.n {
			dur = c.at(c.i).dts - e.dts
		} else if c.i > 1 {
			dur = e.dts - c.at(c.i-2).dts
		}
		if err := fn(frame{t: c.t, pts: e.pts, dts: e.dts, dur: dur, key: e.key, data: b}); err != nil {
			return err
		}
	}
}

// find is the first frame that isn't before t.
func (l list) find(t time.Duration) int {
	lo, hi := 0, l.n
	for lo < hi {
		if m := (lo + hi) / 2; l.at(m).dts < t {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo
}

// finish cuts the file into pieces along the key frames of its picture.
func (x *indexed) finish(f *File) error {
	x.lead = -1
	for i, l := range x.lists {
		if l.n > 0 && (x.lead < 0 || l.t.Kind == Video && x.lists[x.lead].t.Kind != Video) && l.t.Kind != Text {
			x.lead = i
		}
	}
	if x.lead < 0 {
		return ErrFormat
	}
	l := x.lists[x.lead]
	var keys []int
	for i := range l.n {
		if l.at(i).key {
			keys = append(keys, i)
		}
	}
	if len(keys) == 0 || keys[0] != 0 {
		keys = append([]int{0}, keys...)
	}
	for _, i := range cuts(len(keys), func(i int) time.Duration { return l.at(keys[i]).dts }) {
		x.keys = append(x.keys, keys[i])
		x.from = append(x.from, l.at(keys[i]).dts)
	}
	at := slices.Clone(x.from)
	for i, k := range x.keys { // people see the time a picture is shown at
		at[i] = max(l.at(k).pts, 0)
	}
	f.Pieces = secs(at)
	end := time.Duration(0)
	for _, l := range x.lists {
		if l.n > 1 && l.t.Kind != Text {
			e := l.at(l.n - 1)
			end = max(end, e.dts+(e.dts-l.at(l.n-2).dts))
		}
		f.Tracks = append(f.Tracks, l.t)
	}
	if f.Secs == 0 {
		f.Secs = end.Seconds()
	}
	f.c = x
	return nil
}

// ---- MP4, MOV, M4A, 3GP ----

func openMP4(f *File, r io.ReaderAt) error {
	m, err := mp4.Open(r, f.size)
	if err != nil { // one that broke off after its list of frames still has the first part
		if m, err = mp4.Open(r, max(f.size, statedSize(r, f.size))); err != nil {
			if stated := statedSize(r, f.size); stated > f.size && findMoov(r, f.size) == nil {
				return ErrCut
			}
			return err
		}
	}
	f.Box = "MP4"
	if strings.HasPrefix(m.MajorBrand, "qt") || m.MajorBrand == "" {
		f.Box = "QuickTime"
	}
	x := &indexed{}
	extra := mp4Extra(r, f.size)
	for i, t := range m.Tracks {
		if t.Len() == 0 || len(t.Entries) == 0 || t.Timescale == 0 {
			continue
		}
		e, out := t.Entries[0], &Track{ID: i + 1, Lang: t.Language, Default: true}
		if out.Lang == "und" || out.Lang == "```" {
			out.Lang = ""
		}
		switch t.Handler {
		case "vide":
			if strings.HasPrefix(t.Codec, "jpeg") && t.Len() < 3 || extra.pics[t.ID] {
				continue // the cover
			}
			out.Kind, out.W, out.H = Video, e.Width, e.Height
			setVideo(out, t.Codec, e.Config)
			f.Turn = extra.turn[t.ID]
		case "soun":
			out.Kind, out.Ch, out.Rate = Audio, e.Channels, e.SampleRate
			if e.Config == nil { // QuickTime keeps it one box further in
				e.Config = extra.conf[t.ID]
			}
			setMP4Audio(out, t.Codec, e.Config, extra.pcm[t.ID])
		case "sbtl", "text", "subt":
			if t.Codec != "tx3g" && t.Codec != "text" {
				continue
			}
			out.Kind, out.kind, out.Codec, out.Name = Text, "tx3g", "", "Subtitles"
		default:
			continue
		}
		tr, scale := t, int64(t.Timescale)
		l := list{t: out, n: t.Len(), at: func(i int) entry {
			s := tr.Info(i)
			return entry{pts: ticks(s.PTS, scale), dts: ticks(s.DTS, scale), off: s.Offset, size: s.Size, key: s.Key}
		}}
		if out.kind == "pcm" { // as many "samples" as there are samples
			block := max(out.Ch*(out.bits+7)/8, 1)
			l = pcmList(out, l, block)
		}
		x.lists = append(x.lists, l)
	}
	return x.finish(f)
}

func ticks(n, scale int64) time.Duration {
	return time.Duration(n/scale)*time.Second + time.Duration(n%scale)*time.Second/time.Duration(scale)
}

// pcmList reads PCM in runs of a tenth of a second or so instead of sample by sample.
func pcmList(t *Track, l list, block int) list {
	type run struct {
		off   int64
		size  int
		first int64
	}
	var runs []run
	var n int64
	for i := range l.n {
		e := l.at(i)
		if e.size <= 0 {
			e.size = block
		}
		if k := len(runs) - 1; k >= 0 && runs[k].off+int64(runs[k].size) == e.off && runs[k].size < 4096*block {
			runs[k].size += e.size
		} else {
			runs = append(runs, run{e.off, e.size, n})
		}
		n += int64(e.size / block)
	}
	return list{t: t, n: len(runs), at: func(i int) entry {
		at := ticks(runs[i].first, int64(max(t.Rate, 1)))
		return entry{pts: at, dts: at, off: runs[i].off, size: runs[i].size, key: true}
	}}
}

type mp4More struct {
	turn map[uint32]int
	pics map[uint32]bool
	pcm  map[uint32]pcmForm
	conf map[uint32][]byte // the setup of a sound
}

// mp4Extra is what the list of frames leaves out: which way the picture is turned, and how
// PCM sound is laid down.
func mp4Extra(r io.ReaderAt, size int64) mp4More {
	x := mp4More{turn: map[uint32]int{}, pics: map[uint32]bool{}, pcm: map[uint32]pcmForm{}, conf: map[uint32][]byte{}}
	moov := findMoov(r, size)
	var id uint32
	boxes(moov, func(k string, b []byte) bool {
		switch k {
		case "trak", "mdia", "minf", "stbl":
			return true
		case "tkhd":
			at := 12
			m := 40
			if len(b) > 0 && b[0] == 1 {
				at, m = 20, 52
			}
			if len(b) < m+36 {
				return false
			}
			id = binary.BigEndian.Uint32(b[at:])
			n := func(i int) int32 { return int32(binary.BigEndian.Uint32(b[m+4*i:])) >> 16 }
			switch [4]int32{n(0), n(1), n(3), n(4)} {
			case [4]int32{0, 1, -1, 0}:
				x.turn[id] = 90
			case [4]int32{-1, 0, 0, -1}:
				x.turn[id] = 180
			case [4]int32{0, -1, 1, 0}:
				x.turn[id] = 270
			}
			if b[3]&1 == 0 { // off: chapter pictures are
				x.pics[id] = true
			}
		case "stsd":
			if len(b) > 8+36 {
				x.pcm[id] = quickPCM(b[8:])
				for i := 8 + 36; i+8 < len(b) && i < 8+200; i++ { // three versions of this box put it in three places
					if k := string(b[i+4 : i+8]); k == "esds" || k == "alac" || k == "dac3" || k == "dec3" {
						if n := int(binary.BigEndian.Uint32(b[i:])); n > 8 && n <= len(b)-i && (k != "alac" || n > 28) {
							x.conf[id] = b[i+8 : i+n]
							break
						}
					}
				}
			}
		}
		return false
	})
	for id, off := range x.pics { // a file whose only picture is off still shows it
		if off && len(x.pics) == 1 {
			delete(x.pics, id)
		}
	}
	return x
}

// statedSize is where the last box would end if the file were whole.
func statedSize(r io.ReaderAt, size int64) (at int64) {
	var h [16]byte
	for i := 0; at+8 <= size && i < 1000; i++ {
		if n, _ := r.ReadAt(h[:], at); n < 8 {
			break
		}
		n := int64(binary.BigEndian.Uint32(h[:]))
		if n == 1 {
			n = int64(binary.BigEndian.Uint64(h[8:]))
		}
		if n < 8 || n > 1<<45 {
			break
		}
		at += n
	}
	return
}

func findMoov(r io.ReaderAt, size int64) []byte {
	var h [16]byte
	for at := int64(0); at+8 <= size; {
		if n, _ := r.ReadAt(h[:], at); n < 8 {
			return nil
		}
		n, head := int64(binary.BigEndian.Uint32(h[:])), int64(8)
		if n == 1 {
			n, head = int64(binary.BigEndian.Uint64(h[8:])), 16
		} else if n == 0 {
			n = size - at
		}
		if n < head {
			return nil
		}
		if string(h[4:8]) == "moov" {
			b, _ := read(r, at+head, int(min(n-head, maxFrame+1)))
			return b
		}
		at += n
	}
	return nil
}

// boxes calls fn for each box in b, and goes into those it says yes to.
func boxes(b []byte, fn func(kind string, body []byte) bool) {
	for len(b) >= 8 {
		n, head := uint64(binary.BigEndian.Uint32(b)), uint64(8)
		if n == 1 && len(b) >= 16 {
			n, head = binary.BigEndian.Uint64(b[8:]), 16
		} else if n == 0 {
			n = uint64(len(b))
		}
		if n < head || n > uint64(len(b)) {
			return
		}
		if fn(string(b[4:8]), b[head:n]) {
			boxes(b[head:n], fn)
		}
		b = b[n:]
	}
}

// ---- AVI ----

func openAVI(f *File, r io.ReaderAt) error {
	m, err := avi.Open(r, f.size)
	if err != nil {
		return err
	}
	f.Box = "AVI"
	x := &indexed{}
	for i, s := range m.Streams {
		if s.Len() == 0 || s.Rate == 0 || s.Scale == 0 {
			continue
		}
		out := &Track{ID: i + 1, Default: true, Title: s.Name}
		st := s
		l := list{t: out, n: s.Len(), at: func(i int) entry {
			e := st.Info(i)
			t := st.Time(e.Ticks)
			return entry{pts: t, dts: t, off: e.Offset, size: e.Size, key: e.Key}
		}}
		switch {
		case s.Type == "vids" && s.Video != nil:
			out.Kind, out.W, out.H = Video, abs(s.Video.Width), abs(s.Video.Height)
			c := s.Video.Compression
			if c == "" || c == "\x00\x00\x00\x00" {
				c = s.Handler
			}
			setVideo(out, c, nil)
			if out.kind == "mpeg4" {
				out.config = s.Video.Extra
			}
			if out.kind == "h264" || out.kind == "hevc" { // with start codes, and its own setup inside
				b, err := read(r, l.at(0).off, l.at(0).size)
				if err != nil {
					continue
				}
				if !annexB(b) {
					out.config = s.Video.Extra
					setVideo(out, c, out.config)
				} else {
					setFromStream(out, b)
					l.each = func(e entry, b []byte) frame {
						return frame{t: out, pts: e.pts, dts: e.dts, dur: st.Time(1), key: out.isKey(b), data: lengths(b, out.kind)}
					}
				}
			}
		case s.Type == "auds" && s.Audio != nil:
			out.Kind, out.Ch, out.Rate = Audio, s.Audio.Channels, s.Audio.SampleRate
			setWave(out, s.Audio.Tag, s.Audio.BitsPerSample, s.Audio.Extra)
			if framed(out.kind) {
				if b, err := read(r, l.at(0).off, l.at(0).size); err == nil {
					learnSound(out, b)
				}
				l.loose = true
			}
		default:
			continue
		}
		x.lists = append(x.lists, l)
	}
	return x.finish(f)
}

func abs(n int) int { return max(n, -n) }

// ---- FLV ----

func openFLV(f *File, r io.ReaderAt) error {
	m, err := flv.Open(r, f.size)
	if err != nil {
		return err
	}
	f.Box, f.Secs = "Flash video", m.Duration.Seconds()
	x := &indexed{}
	for i, t := range m.Tracks {
		if t.Len() == 0 {
			continue
		}
		var conf []byte
		if len(t.Configs) > 0 {
			conf = t.Configs[0]
		}
		out, tr := &Track{ID: i + 1, Default: true}, t
		l := list{t: out, n: t.Len(), at: func(i int) entry {
			s := tr.Info(i)
			return entry{pts: s.PTS, dts: s.DTS, off: s.Offset, size: s.Size, key: s.Key}
		}}
		if t.Type == flv.TagVideo {
			out.Kind, out.W, out.H = Video, t.Width, t.Height
			setVideo(out, cmpOr(t.FourCC, map[int]string{flv.VideoAVC: "avc1", flv.VideoHEVC: "hvc1", flv.VideoH263: "Sorenson", flv.VideoVP6: "VP6", flv.VideoVP6Alpha: "VP6"}[t.CodecID]), conf)
		} else {
			out.Kind, out.Ch, out.Rate = Audio, t.Channels, t.SampleRate
			switch t.CodecID {
			case flv.SoundAAC:
				setAAC(out, conf)
			case flv.SoundMP3, flv.SoundMP38k:
				setWave(out, 0x55, 0, nil)
			case flv.SoundPCM, flv.SoundPCMLE:
				setWave(out, 1, t.SampleBits, nil)
			default:
				out.Name = "an old Flash sound"
			}
		}
		x.lists = append(x.lists, l)
	}
	return x.finish(f)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
