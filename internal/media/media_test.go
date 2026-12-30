package media

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func load(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func openTest(t testing.TB, name string) (*File, *bytes.Reader) {
	t.Helper()
	b := load(t, name)
	r := bytes.NewReader(b)
	f, err := Open(r, int64(len(b)), name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f, r
}

// run is what one track's part of a piece says.
type run struct {
	start     uint64
	total     uint64
	count     int
	bytes     int
	key       bool
	low, high int64 // of the times things are shown at
}

func readPiece(t *testing.T, b []byte) map[uint32]run {
	t.Helper()
	out := map[uint32]run{}
	var mdat int
	at := 0
	boxes(b, func(k string, x []byte) bool {
		if k == "moof" {
			at = 8 + len(x)
		}
		if k == "mdat" {
			mdat = len(x)
		}
		return false
	})
	sum := 0
	boxes(b, func(k string, x []byte) bool {
		if k != "moof" {
			return false
		}
		boxes(x, func(k string, x []byte) bool {
			if k != "traf" {
				return false
			}
			var id uint32
			var r run
			boxes(x, func(k string, x []byte) bool {
				switch k {
				case "tfhd":
					id = binary.BigEndian.Uint32(x[4:])
				case "tfdt":
					r.start = binary.BigEndian.Uint64(x[4:])
				case "trun":
					n := int(binary.BigEndian.Uint32(x[4:]))
					if off := int(binary.BigEndian.Uint32(x[8:])); off != at+8+sum {
						t.Errorf("track %d begins at %d, its data at %d", id, off, at+8+sum)
					}
					r.count, r.low = n, 1<<62
					when := int64(r.start)
					for i := range n {
						s := x[12+16*i:]
						d, size, flags, shift := binary.BigEndian.Uint32(s), binary.BigEndian.Uint32(s[4:]), binary.BigEndian.Uint32(s[8:]), int32(binary.BigEndian.Uint32(s[12:]))
						if i == 0 {
							r.key = flags&0x10000 == 0
						}
						r.low, r.high = min(r.low, when+int64(shift)), max(r.high, when+int64(shift))
						r.total, r.bytes, when = r.total+uint64(d), r.bytes+int(size), when+int64(d)
					}
					sum += r.bytes
				}
				return false
			})
			out[id] = r
			return false
		})
		return false
	})
	if sum != mdat {
		t.Errorf("%d bytes are listed and %d are there", sum, mdat)
	}
	return out
}

func TestPieces(t *testing.T) {
	for _, c := range []struct {
		name, box string
		kinds     string // of its tracks
		video     string // the codec as a browser asks for it
		pictures  int
		samples   int // of sound; within one frame
	}{
		{"film.mkv", "Matroska", "h264 ac3 aac utf8 utf8", "avc1.", 90, 9 * 48000},
		{"camera.mts", "MPEG transport stream", "h264 ac3", "avc1.", 90, 9 * 48000},
		{"h264-mp3.avi", "AVI", "h264 mp3", "avc1.", 90, 9 * 48000},
		{"old-divx.avi", "AVI", "mpeg4 mp3", "", 0, 9 * 48000},
		{"hevc-10bit.mov", "QuickTime", "hevc aac", "hvc1.2.4.", 90, 9 * 48000},
		{"vp9-opus.webm", "WebM", "vp9 opus", "vp09.00.", 90, 9 * 48000},
		{"flash.flv", "Flash video", "h264 aac", "avc1.", 90, 9 * 44100},
		{"h264-aac.mp4", "MP4", "h264 aac", "avc1.", 90, 9 * 48000},
		{"lossless-alac.m4a", "MP4", "alac", "", 0, 3 * 44100},
		{"film.ac3", "Dolby Digital", "ac3", "", 0, 3 * 44100},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, r := openTest(t, c.name)
			var kinds []string
			for _, x := range f.Tracks {
				k := x.kind
				if k == "adts" {
					k = "aac"
				}
				kinds = append(kinds, k)
			}
			if f.Box != c.box || strings.Join(kinds, " ") != c.kinds {
				t.Errorf("%s with %v", f.Box, kinds)
			}
			p := Pick{Video: f.first(Video), Audio: f.first(Audio)}
			if p.Video != nil && !strings.HasPrefix(p.Video.Codec, c.video) || c.video == "" && p.Video != nil && p.Video.Codec != "" {
				t.Errorf("video %q", p.Video.Codec)
			}
			if c.pictures == 0 {
				p.Video = nil
			}
			p.Flac = p.Audio.As != ""
			var b bytes.Buffer
			if err := f.Setup(&b, r, p); err != nil {
				t.Fatal(err)
			}
			pictures, samples, last := 0, 0, map[uint32]uint64{}
			for n := range f.Pieces {
				b.Reset()
				if err := f.Piece(&b, r, n, p); err != nil {
					t.Fatal(n, err)
				}
				got := readPiece(t, b.Bytes())
				if v, ok := got[1]; p.Video != nil && (!ok || !v.key) {
					t.Errorf("piece %d doesn't begin with a whole picture", n)
				}
				for id, x := range got { // one ends where the next begins
					slack := uint64(videoScale / 5)
					if id == 2 {
						slack = 1600
					}
					if n > 0 && (x.start+slack < last[id] || x.start > last[id]+slack) {
						t.Errorf("piece %d of track %d begins at %d, the one before ended at %d", n, id, x.start, last[id])
					}
					last[id] = x.start + x.total
				}
				pictures += got[1].count
				samples += int(got[2].total)
			}
			if pictures != c.pictures {
				t.Errorf("%d pictures, not %d", pictures, c.pictures)
			}
			if d := samples - c.samples; d < -3200 || d > 4096 {
				t.Errorf("%d samples of sound, not %d", samples, c.samples)
			}
		})
	}
}

// Sound that is decoded here comes back whole: nothing is lost where two pieces meet, and
// lossless sound stays what it was.
func TestSoundIsWhole(t *testing.T) {
	f, r := openTest(t, "lossless-alac.m4a")
	got := decodeAll(t, f, r)
	// the same tone the sample was made of, one channel copied to both
	if len(got) != 2 || !slices.Equal(got[0], got[1]) {
		t.Fatal("two channels that differ")
	}
	peak := int32(0)
	for _, v := range got[0] {
		peak = max(peak, v, -v)
	}
	if peak < 1000 || peak > 32767 {
		t.Error("the loudest sample is", peak)
	}
	// one frame alone against the same frame out of the run
	d := f.first(Audio).sounder()
	i := 0
	for n := range f.Pieces {
		_ = f.c.each(r, n, func(*Track) bool { return true }, func(x frame) error {
			s, err := d.decode(x.data)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(s.ch[0], got[0][i:i+len(s.ch[0])]) {
				t.Fatal("packed and unpacked differ at", i)
			}
			i += len(s.ch[0])
			return nil
		}, func() bool { return false })
	}
	if i != len(got[0]) {
		t.Error(i, "samples went in and", len(got[0]), "came out")
	}
	// AC-3 decoded piece by piece is AC-3 decoded in one go
	f, r = openTest(t, "film.mkv")
	got = decodeAll(t, f, r)
	d, i = f.first(Audio).sounder(), 0
	for n := range f.Pieces {
		_ = f.c.each(r, n, func(x *Track) bool { return x == f.first(Audio) }, func(x frame) error {
			s, err := d.decode(x.data)
			if err != nil {
				t.Fatal(err)
			}
			for c := range s.ch {
				if !slices.Equal(s.ch[c], got[c][i:i+len(s.ch[c])]) {
					t.Fatalf("piece %d: a click at sample %d", n, i)
				}
			}
			i += len(s.ch[0])
			return nil
		}, func() bool { return false })
	}
}

func decodeAll(t *testing.T, f *File, r *bytes.Reader) (out [][]int32) {
	a := f.first(Audio)
	for n := range f.Pieces {
		var fs []frame
		past, after := false, 0
		_ = f.c.each(r, n, func(x *Track) bool { return x == a }, func(x frame) error {
			if past {
				after++
			}
			fs = append(fs, x)
			return nil
		}, func() bool { past = true; return after < a.warm() })
		g, err := flacFragment(a, fs, n > 0, a.warm())
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range g.data {
			s := unflac(t, b)
			if out == nil {
				out = make([][]int32, len(s))
			}
			for c := range s {
				out[c] = append(out[c], s[c]...)
			}
		}
	}
	return
}

func TestFlacRates(t *testing.T) {
	for rate, want := range map[int][2]uint64{44100: {9, 0}, 48000: {10, 0}, 192000: {3, 0}, 11025: {13, 11025}, 12000: {12, 12}, 64000: {12, 64}, 384000: {14, 38400}} {
		if k, v, n := flacRate(rate); k != want[0] || v != want[1] || (n > 0) != (k > 11) {
			t.Error(rate, k, v, n)
		}
		got := unflac(t, flacFrame(samples{bits: 16, rate: rate, ch: [][]int32{{1, 2, 3, 5, 8, -13}}}, 7))
		if len(got) != 1 || len(got[0]) != 6 || got[0][5] != -13 {
			t.Error(rate, got)
		}
	}
	b := flacInfo(1536, 48000, 6, 16)
	if x := binary.BigEndian.Uint32(b[8:]); x != 1536<<16|1536 {
		t.Errorf("the frames are said to be from %d to %d samples long", x>>16, x&0xffff)
	}
}

// unflac reads the frames flacFrame writes, by FLAC's own description.
func unflac(t *testing.T, b []byte) [][]int32 {
	t.Helper()
	d := uint16(0)
	for _, x := range b[:len(b)-2] {
		d = d<<8 ^ crc16[byte(d>>8)^x]
	}
	if d != binary.BigEndian.Uint16(b[len(b)-2:]) {
		t.Fatal("the check sum is wrong")
	}
	r := bitReader{b: b, at: 16 + 4}
	rate := r.take(4)
	if rate == 0 {
		t.Fatal("a frame doesn't say its rate, and Apple's decoder wants it to")
	}
	ch, depth := int(r.take(4))+1, map[uint32]int{1: 8, 4: 16, 6: 24}[r.take(3)]
	r.skip(1)
	if c := r.take(8); c >= 0x80 { // the number of its first sample
		for ; c&0x40 != 0; c <<= 1 {
			r.skip(8)
		}
	}
	n := int(r.take(16)) + 1
	r.skip(8 + map[uint32]int{12: 8, 13: 16, 14: 16}[rate])
	sign := func(v uint32, n int) int32 { return int32(v<<(32-n)) >> (32 - n) }
	out := make([][]int32, ch)
	for c := range out {
		x := make([]int32, n)
		kind := r.take(8) >> 1
		switch {
		case kind == 0:
			v := sign(r.take(depth), depth)
			for i := range x {
				x[i] = v
			}
		case kind == 1:
			for i := range x {
				x[i] = sign(r.take(depth), depth)
			}
		default:
			order := int(kind) - 8
			for i := range order {
				x[i] = sign(r.take(depth), depth)
			}
			r.skip(2)
			parts := r.take(4)
			size := n >> parts
			for p := range 1 << parts {
				k := int(r.take(5))
				for i := p * size; i < (p+1)*size; i++ {
					if i < order {
						continue
					}
					q := uint32(0)
					for r.take(1) == 0 && !r.bad {
						q++
					}
					u := q<<k | r.take(k)
					e := int32(u>>1) ^ -int32(u&1)
					switch order {
					case 1:
						e += x[i-1]
					case 2:
						e += 2*x[i-1] - x[i-2]
					case 3:
						e += 3*x[i-1] - 3*x[i-2] + x[i-3]
					case 4:
						e += 4*x[i-1] - 6*x[i-2] + 4*x[i-3] - x[i-4]
					}
					x[i] = e
				}
			}
		}
		out[c] = x
	}
	if r.bad {
		t.Fatal("the frame ends too soon")
	}
	return out
}

func TestNumbers(t *testing.T) {
	for _, v := range []int64{0, 0x7f, 0x80, 0x7ff, 0x800, 0xffff, 0x10000, 0x10ffff} {
		if got := string(appendNumber(nil, v)); got != string(rune(v)) && v != 0xd800 {
			t.Errorf("%x became %x", v, got)
		}
	}
	if got := appendNumber(nil, 1<<36-1); len(got) != 7 || got[0] != 0xfe || got[6] != 0xbf {
		t.Errorf("%x", got)
	}
}

func TestSubtitles(t *testing.T) {
	f, r := openTest(t, "film.mkv")
	var all []Line
	for n := range f.Pieces {
		l, err := f.Lines(r, n, f.Tracks[4])
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, l...)
	}
	if len(all) != 5 && len(all) != 6 || all[1].Text != "Line 2 auf Deutsch, für alle" || all[1].From != 2 || all[1].Secs != 1.8 {
		t.Errorf("%+v", all)
	}
	for in, want := range map[string]string{"<i>Hello</i>\r\n<font color=\"red\">you</font>": "Hello\nyou", "3 < 4": "3 < 4", "a &amp; b": "a & b", "<b": "<b"} {
		if got := Words(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
	if got := unASS(`{\an8}One\NTwo{\b1} three`); got != "One\nTwo three" {
		t.Errorf("%q", got)
	}
}

func TestCovers(t *testing.T) {
	for _, n := range []string{"cover.mp3", "cover.flac", "cover.m4a"} {
		b := load(t, n)
		if c := Cover(bytes.NewReader(b), int64(len(b))); !bytes.HasPrefix(c, []byte("\xff\xd8\xff")) {
			t.Errorf("%s: %.10q", n, c)
		}
	}
}

func TestBrokenOff(t *testing.T) {
	whole := load(t, "film.mkv")
	b := whole[:len(whole)/2] // without the list at the end
	r := bytes.NewReader(b)
	f, err := Open(r, int64(len(b)), "film.mkv")
	if err != nil || len(f.Pieces) == 0 {
		t.Fatal(err)
	}
	var w bytes.Buffer
	if err := f.Piece(&w, r, 0, Pick{Video: f.first(Video)}); err != nil || readPiece(t, w.Bytes())[1].count < 20 {
		t.Error("the first half of it doesn't play", err)
	}
	b = load(t, "hevc-10bit.mov")
	if _, err := Open(bytes.NewReader(b[:len(b)/2]), int64(len(b)/2), "x.mp4"); err != ErrCut {
		t.Error("an MP4 without its end:", err)
	}
}

// Whatever is in a file, reading it ends with an error at worst, and takes no longer than the
// file it was made from. The race detector alone makes both ten times slower.
func TestDamagedFiles(t *testing.T) {
	read := func(p string, b []byte) {
		r := bytes.NewReader(b)
		_ = Cover(r, int64(len(b)))
		f, err := Open(r, int64(len(b)), p)
		if err != nil {
			return
		}
		pick := Pick{Video: f.first(Video), Audio: f.first(Audio)}
		pick.Flac = pick.Audio != nil && pick.Audio.As != ""
		_ = f.Setup(new(bytes.Buffer), r, pick)
		for n := range min(len(f.Pieces), 3) {
			_ = f.Piece(new(bytes.Buffer), r, n, pick)
		}
		_, _ = f.Still(r, .5)
	}
	all, _ := filepath.Glob("testdata/*")
	rnd := rand.New(rand.NewSource(1))
	for _, p := range all {
		whole := load(t, filepath.Base(p))
		began := time.Now()
		read(p, whole)
		most := 10*time.Second + 3*60*time.Since(began)
		began = time.Now()
		for i := range 60 {
			b := bytes.Clone(whole)
			for range 1 + rnd.Intn(30) {
				at := rnd.Intn(len(b))
				if i%2 == 0 {
					at = rnd.Intn(min(len(b), 2000)) // where most of the numbers are
				}
				b[at] = byte(rnd.Intn(256))
			}
			if i%5 == 0 {
				b = b[:rnd.Intn(len(b))]
			}
			read(p, b)
		}
		if d := time.Since(began); d > most {
			t.Errorf("%s: %v, at most %v", p, d, most)
		}
	}
}

// A WAV of every kind comes back with the sound that is in it.
func TestWAV(t *testing.T) {
	le := binary.LittleEndian
	const n = 6000
	val := func(i, c int) float64 { return math.Sin(float64(i)/20) * .5 * float64(1-2*c) }
	for _, k := range []struct {
		name       string
		kind, bits int
		wide       bool
		put        func([]byte, float64) []byte
	}{
		{"8", 1, 8, false, func(b []byte, v float64) []byte { return append(b, byte(math.Round(v*127)+128)) }},
		{"16", 1, 16, false, func(b []byte, v float64) []byte { return le.AppendUint16(b, uint16(int16(v*32767))) }},
		{"24", 1, 24, true, func(b []byte, v float64) []byte {
			x := int32(v * (1<<23 - 1))
			return append(b, byte(x), byte(x>>8), byte(x>>16))
		}},
		{"float", 3, 32, true, func(b []byte, v float64) []byte { return le.AppendUint32(b, math.Float32bits(float32(v))) }},
	} {
		size := k.bits / 8
		tag, more := uint16(k.kind), []byte(nil)
		if k.wide {
			tag, more = 0xfffe, append([]byte{22, 0, byte(k.bits), 0, 3, 0, 0, 0, byte(k.kind), 0}, make([]byte, 14)...)
		}
		head := le.AppendUint16(le.AppendUint16(nil, tag), 2)
		head = le.AppendUint32(le.AppendUint32(head, 48000), uint32(48000*2*size))
		head = append(le.AppendUint16(le.AppendUint16(head, uint16(2*size)), uint16(k.bits)), more...)
		b := append([]byte("RIFF\xff\xff\xff\xffWAVELIST\x02\x00\x00\x00abfmt "), le.AppendUint32(nil, uint32(len(head)))...)
		b = append(append(append(b, head...), "data"...), le.AppendUint32(nil, uint32(n*2*size))...)
		for i := range n {
			b = k.put(k.put(b, val(i, 0)), val(i, 1))
		}
		in := bytes.NewReader(b)
		f, err := Open(in, int64(len(b)), "a.wav")
		if err != nil {
			t.Fatal(k.name, err)
		}
		if a := f.Tracks[0]; a.As != "flac" || a.Ch != 2 || a.Rate != 48000 || f.Secs < .125 || f.Secs > .125+4096/48000. {
			t.Errorf("%s: %+v, %v s", k.name, a, f.Secs)
		}
		got := 0
		err = f.c.each(in, 0, func(*Track) bool { return true }, func(x frame) error {
			s, err := f.Tracks[0].sounder().decode(x.data)
			for i := range s.ch[0] {
				for c := range 2 {
					if v := float64(s.ch[c][i]) / float64(int64(1)<<(s.bits-1)); math.Abs(v-val(got+i, c)) > .02 {
						t.Fatalf("%s: sample %d of %d is %v, not %v", k.name, got+i, c, v, val(got+i, c))
					}
				}
			}
			got += len(s.ch[0])
			return err
		}, func() bool { return false })
		if err != nil || got != n {
			t.Error(k.name, got, err)
		}
		for cut := range len(b) - n { // damaged ones only fail
			if cut < 120 || cut%977 == 0 {
				_, _ = Open(bytes.NewReader(b[:cut]), int64(cut), "a.wav")
			}
		}
	}
}
