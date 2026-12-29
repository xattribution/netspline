package media

// Sound that browsers have no decoder for, made into samples and packed again as FLAC, which
// they all have one for and which loses nothing.

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/bits"
	"slices"
	"time"

	"github.com/gen2brain/mp3"
	"github.com/gravity-zero/ac3go/ac3"
	"github.com/gravity-zero/ac3go/pcm"
)

// samples are one frame's, a row for each channel.
type samples struct {
	ch   [][]int32
	bits int
	rate int
}

// a sounder decodes one kind of sound.
type sounder interface {
	decode(b []byte) (samples, error)
}

// warm says how many frames before the first one a decoder needs to be right from its start.
func (t *Track) warm() int {
	switch t.kind {
	case "ac3", "eac3":
		return 1
	case "mp3", "mp2":
		return 2
	}
	return 0
}

func (t *Track) sounder() sounder {
	switch t.kind {
	case "ac3", "eac3":
		d := ac3.NewDecoder()
		_ = d.SetDownmix(pcm.LayoutStereo)
		return &dolby{d: d}
	case "mp3", "mp2":
		return &mpeg{d: mp3.NewDecoder()}
	case "alac":
		if a, err := newALAC(t.config); err == nil {
			return a
		}
	case "pcm":
		return &plainPCM{f: t.pcm, ch: max(t.Ch, 1), rate: t.Rate}
	}
	return nil
}

func toInt16(rows [][]float32) [][]int32 {
	out := make([][]int32, len(rows))
	for c, r := range rows {
		o := make([]int32, len(r))
		for i, v := range r {
			o[i] = int32(math.RoundToEven(float64(min(max(v*32768, -32768), 32767))))
		}
		out[c] = o
	}
	return out
}

type dolby struct{ d *ac3.Decoder }

func (x *dolby) decode(b []byte) (samples, error) {
	var out samples
	for len(b) > 7 {
		if err := x.d.DecodeFrame(b); err != nil {
			if out.ch == nil {
				return out, err
			}
			break
		}
		rows := make([][]float32, x.d.OutputChannels())
		for c := range rows {
			rows[c] = x.d.Samples(c)
		}
		got := toInt16(rows)
		if out.ch == nil {
			out = samples{ch: got, bits: 16, rate: x.d.Header().Sync.SampleRate}
		} else if len(got) == len(out.ch) {
			for c := range got {
				out.ch[c] = append(out.ch[c], got[c]...)
			}
		}
		n := x.d.AccessUnitSize()
		if n <= 0 || n >= len(b) {
			break
		}
		b = b[n:]
	}
	return out, nil
}

type mpeg struct {
	d *mp3.Decoder
	b []float32
}

func (x *mpeg) decode(b []byte) (samples, error) {
	v, err := x.d.DecodeFrame(x.b[:0], b)
	if err != nil {
		return samples{}, err
	}
	x.b = v
	h := x.d.Header()
	rows := make([][]float32, max(h.Channels, 1))
	for c := range rows {
		rows[c] = make([]float32, len(v)/len(rows))
		for i := range rows[c] {
			rows[c][i] = v[i*len(rows)+c]
		}
	}
	return samples{ch: toInt16(rows), bits: 16, rate: h.SampleRate}, nil
}

// ---- PCM ----

type pcmForm struct {
	bits       int
	big, float bool
	byteOnly   bool // 8 bits from 0 to 255 instead of -128 to 127
	law        byte // 'u' or 'a'
	rate, ch   int
}

type plainPCM struct {
	f        pcmForm
	ch, rate int
}

func (x *plainPCM) decode(b []byte) (samples, error) {
	n := x.f.bits / 8
	if n == 0 || x.ch > 8 {
		return samples{}, ErrFormat
	}
	out := samples{ch: make([][]int32, x.ch), bits: min(x.f.bits, 24), rate: x.rate}
	if x.f.float || x.f.law != 0 {
		out.bits = 16
		if x.f.float {
			out.bits = 24
		}
	}
	count := len(b) / n / x.ch
	for c := range out.ch {
		o := make([]int32, count)
		for i := range o {
			s := b[(i*x.ch+c)*n:][:n]
			var v uint64
			for k := range n {
				if x.f.big {
					v = v<<8 | uint64(s[k])
				} else {
					v |= uint64(s[k]) << (8 * k)
				}
			}
			switch {
			case x.f.float:
				f := float64(math.Float32frombits(uint32(v)))
				if n == 8 {
					f = math.Float64frombits(v)
				}
				if f != f {
					f = 0
				}
				o[i] = int32(math.Round(min(max(f, -1), 1) * (1<<23 - 1)))
			case x.f.law == 'u':
				u := ^byte(v)
				m := (int32(u&15)<<3 + 0x84) << (u >> 4 & 7)
				if o[i] = m - 0x84; u&0x80 != 0 {
					o[i] = -o[i]
				}
			case x.f.law == 'a':
				a := byte(v) ^ 0x55
				m, e := int32(a&15)<<4+8, a>>4&7
				if e > 0 {
					m = (m + 0x100) << (e - 1)
				}
				if o[i] = m; a&0x80 == 0 {
					o[i] = -m
				}
			case x.f.byteOnly:
				o[i] = int32(v) - 128
			default:
				if o[i] = int32(v<<(64-8*n)>>(64-8*n)<<(32-8*n)) >> (32 - 8*n); n == 4 {
					o[i] >>= 8
				}
			}
		}
		out.ch[c] = o
	}
	return out, nil
}

// quickPCM reads how PCM lies in a QuickTime or MP4 file from the description of the track.
func quickPCM(b []byte) (f pcmForm) {
	k, v, rest := string(b[4:8]), binary.BigEndian.Uint16(b[16:]), 36
	f.ch, f.bits, f.rate = int(binary.BigEndian.Uint16(b[24:])), int(binary.BigEndian.Uint16(b[26:])), int(binary.BigEndian.Uint32(b[32:])>>16)
	f.big = k != "sowt"
	var flags uint32
	switch v {
	case 1:
		rest = 52
	case 2:
		if rest = 72; len(b) < 72 {
			return pcmForm{}
		}
		f.rate, f.ch = int(math.Float64frombits(binary.BigEndian.Uint64(b[40:]))), int(binary.BigEndian.Uint32(b[48:]))
		f.bits, flags = int(binary.BigEndian.Uint32(b[56:])), binary.BigEndian.Uint32(b[60:])
		f.float, f.big = flags&1 != 0, flags&2 != 0
	}
	switch k {
	case "in24":
		f.bits = 24
	case "in32":
		f.bits = 32
	case "fl32":
		f.bits, f.float = 32, true
	case "fl64":
		f.bits, f.float = 64, true
	case "ulaw", "alaw":
		f.bits, f.law = 8, k[0]
	case "raw ":
		f.byteOnly = f.bits == 8
	case "fpcm":
		f.float = true
	}
	if rest < len(b) {
		boxes(b[rest:], func(k string, b []byte) bool {
			switch {
			case k == "enda" && len(b) >= 2:
				f.big = b[1] == 0
			case k == "pcmC" && len(b) >= 6:
				f.big, f.bits = b[4]&1 == 0, int(b[5])
			}
			return k == "wave"
		})
	}
	if f.ch < 1 || f.ch > 8 || f.rate < 1000 || f.rate > 1<<20 {
		f.ch, f.rate = 0, 0
	}
	return
}

// ---- AIFF and streams of AC-3 ----

// even is a file with frames of one size, one after the other.
type even struct {
	t       *Track
	off     int64
	size    int64
	block   int // bytes of one frame
	count   int64
	samples int64 // of one frame
	per     int64 // frames in a piece
}

func (x *even) each(r io.ReaderAt, n int, want func(*Track) bool, fn func(frame) error, more func() bool) (err error) {
	defer guard(&err)
	i := int64(n) * x.per
	if n < 0 || i >= x.count {
		return ErrNothing
	}
	for end := i + x.per; i < x.count && (i < end || more()); i++ {
		b := make([]byte, x.block)
		m, _ := r.ReadAt(b, x.off+i*int64(x.block))
		if m == 0 {
			return nil
		}
		at := ticks(i*x.samples, int64(x.t.Rate))
		if err := fn(frame{t: x.t, pts: at, dts: at, dur: ticks(x.samples, int64(x.t.Rate)), key: true, data: b[:m]}); err != nil {
			return err
		}
	}
	return nil
}

func (x *even) finish(f *File) error {
	if x.t.Rate <= 0 || x.block <= 0 || x.size < int64(x.block) {
		return ErrFormat
	}
	x.count = (x.size + int64(x.block) - 1) / int64(x.block)
	total := ticks(x.count*x.samples, int64(x.t.Rate))
	x.per = max(int64(pieceTime)*int64(x.t.Rate)/int64(time.Second)/x.samples, x.count/maxPieces+1)
	x.t.ID, x.t.Default = 1, true
	f.Tracks, f.Secs, f.c = []*Track{x.t}, total.Seconds(), x
	for i := int64(0); i < x.count; i += x.per {
		f.Pieces = append(f.Pieces, ticks(i*x.samples, int64(x.t.Rate)).Seconds())
	}
	return nil
}

func openAIFF(f *File, r io.ReaderAt) error {
	f.Box = "AIFF"
	x := &even{t: &Track{Kind: Audio}, samples: 4096}
	form := pcmForm{big: true}
	var h [8]byte
	for at := int64(12); at+8 <= f.size; {
		if n, _ := r.ReadAt(h[:], at); n < 8 {
			break
		}
		n := int64(binary.BigEndian.Uint32(h[4:]))
		switch string(h[:4]) {
		case "COMM":
			b, err := read(r, at+8, int(min(n, 64)))
			if err != nil || len(b) < 18 {
				return ErrFormat
			}
			x.t.Ch, form.bits = int(binary.BigEndian.Uint16(b)), (int(binary.BigEndian.Uint16(b[6:]))+7)/8*8
			e := int(binary.BigEndian.Uint16(b[8:])) - 16383 - 63 // the rate, in 80 bits
			x.t.Rate = int(math.Ldexp(float64(binary.BigEndian.Uint64(b[10:])), max(min(e, 0), -63)))
			if len(b) >= 22 {
				switch string(b[18:22]) {
				case "NONE", "twos", "in24", "in32":
				case "sowt":
					form.big = false
				case "fl32", "FL32":
					form.float, form.bits = true, 32
				case "ulaw", "ULAW", "alaw", "ALAW":
					form.bits, form.law = 8, b[18]|0x20
				default:
					return ErrFormat
				}
			}
		case "SSND":
			x.off, x.size = at+16, min(n-8, f.size-at-16)
		}
		at += 8 + n + n&1
	}
	if x.t.Ch < 1 || x.t.Ch > 8 || form.bits < 8 || form.bits > 32 || x.off == 0 {
		return ErrFormat
	}
	setPCM(x.t, form)
	x.block = 4096 * x.t.Ch * form.bits / 8
	return x.finish(f)
}

// openWAV is for the plain sound in a WAV. Phones have players that take only some of them.
func openWAV(f *File, r io.ReaderAt) error {
	f.Box = "WAV"
	x := &even{t: &Track{Kind: Audio}, samples: 4096}
	form := pcmForm{}
	var h [8]byte
	for at := int64(12); at+8 <= f.size && x.off == 0; {
		if n, _ := r.ReadAt(h[:], at); n < 8 {
			break
		}
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		switch string(h[:4]) {
		case "fmt ":
			b, err := read(r, at+8, int(min(n, 40)))
			if err != nil || len(b) < 16 {
				return ErrFormat
			}
			kind := binary.LittleEndian.Uint16(b)
			if kind == 0xfffe && len(b) >= 26 { // the kind stands further on
				kind = binary.LittleEndian.Uint16(b[24:])
			}
			x.t.Ch, x.t.Rate, form.bits = int(binary.LittleEndian.Uint16(b[2:])), int(binary.LittleEndian.Uint32(b[4:])), (int(binary.LittleEndian.Uint16(b[14:]))+7)/8*8
			switch kind {
			case 1:
				form.byteOnly = form.bits == 8
			case 3:
				form.float = true
			case 6, 7:
				form.bits, form.law = 8, map[uint16]byte{6: 'a', 7: 'u'}[kind]
			default:
				return ErrFormat
			}
		case "data":
			if n == 0 || n == 0xffffffff { // written before anyone knew how long it gets
				n = f.size
			}
			x.off, x.size = at+8, min(n, f.size-at-8)
		}
		at += 8 + n + n&1
	}
	if x.t.Ch < 1 || x.t.Ch > 8 || x.t.Rate < 1 || form.bits < 8 || form.bits > 32 && !(form.float && form.bits == 64) || form.float && form.bits < 32 || x.off == 0 {
		return ErrFormat
	}
	setPCM(x.t, form)
	x.block = 4096 * x.t.Ch * form.bits / 8
	return x.finish(f)
}

// openAC3 is for a stream of AC-3 with nothing around it. All of it is walked, from the head
// of one frame to the next: some streams have frames of two sizes.
func openAC3(f *File, r io.ReaderAt) error {
	f.Box = "Dolby Digital"
	if f.size > 2<<30 {
		return ErrFormat
	}
	b := make([]byte, 16384)
	n, _ := r.ReadAt(b, 0)
	t := &Track{ID: 1, Kind: Audio, kind: "ac3", Default: true}
	if !learnSound(t, b[:n]) {
		return ErrFormat
	}
	t.As = "flac"
	var es []entry
	in := bufio.NewReaderSize(io.NewSectionReader(r, 0, f.size), 64<<10)
	count := int64(0)
	for at := int64(0); ; {
		h, _ := in.Peek(8)
		if len(h) < 8 {
			break
		}
		n, samples, _, _ := soundFrame(t.kind, h)
		if n == 0 {
			n = 1
		} else {
			when := ticks(count, int64(t.Rate))
			es = append(es, entry{pts: when, dts: when, off: at, size: n, key: true})
			count += int64(samples)
		}
		m, err := in.Discard(n)
		if at += int64(m); err != nil {
			break
		}
	}
	x := &indexed{lists: []list{{t: t, n: len(es), at: func(i int) entry { return es[i] }}}}
	return x.finish(f)
}

// ---- FLAC ----

type bitWriter struct {
	b    []byte
	v    uint64
	left uint
}

func (w *bitWriter) put(v uint64, n uint) {
	for n > 32 {
		n -= 32
		w.put(v>>n&(1<<32-1), 32)
	}
	w.v, w.left = w.v<<n|v&(1<<n-1), w.left+n
	for w.left >= 8 {
		w.left -= 8
		w.b = append(w.b, byte(w.v>>w.left))
	}
}

func (w *bitWriter) unary(n uint32) {
	for ; n >= 32; n -= 32 {
		w.put(0, 32)
	}
	w.put(1, uint(n)+1)
}

func (w *bitWriter) align() {
	if w.left > 0 {
		w.put(0, 8-w.left)
	}
}

var crc8, crc16 = func() (a [256]byte, b [256]uint16) {
	for i := range 256 {
		c, d := byte(i), uint16(i)<<8
		for range 8 {
			c = c<<1 ^ 7*(c>>7)
			d = d<<1 ^ 0x8005*(d>>15)
		}
		a[i], b[i] = c, d
	}
	return
}()

// flacInfo is the setup of a stream of frames of n samples, in the box MP4 has for it. Apple's
// decoder doesn't take a stream whose smallest and largest frame differ here. A last one that is
// shorter is no matter to it.
func flacInfo(n, rate, ch, depth int) []byte {
	w := bitWriter{b: []byte{0, 0, 0, 0, 0x80, 0, 0, 34}}
	w.put(uint64(n), 16)
	w.put(uint64(n), 16)
	w.put(0, 48)
	w.put(uint64(rate), 20)
	w.put(uint64(ch-1), 3)
	w.put(uint64(depth-1), 5)
	w.put(0, 36)
	return append(w.b, make([]byte, 16)...)
}

// appendNumber writes a number of up to 36 bits the way UTF-8 writes letters.
func appendNumber(b []byte, v int64) []byte {
	if v < 0x80 {
		return append(b, byte(v))
	}
	n := 1 // bytes after the first
	for n < 6 && v>>(6*n) >= 1<<(6-n) {
		n++
	}
	b = append(b, byte(0xff<<(7-n))|byte(v>>(6*n)))
	for n--; n >= 0; n-- {
		b = append(b, 0x80|byte(v>>(6*n)&63))
	}
	return b
}

// flacRate is how a frame says its rate: a number that stands for it, and for a rare one what
// follows. A frame may leave it to the setup, but then Apple's decoder gives no sound at all.
func flacRate(rate int) (kind, more uint64, wide uint) {
	if k := slices.Index([]int{0, 88200, 176400, 192000, 8000, 16000, 22050, 24000, 32000, 44100, 48000, 96000}, rate); k > 0 {
		return uint64(k), 0, 0
	}
	switch {
	case rate%1000 == 0 && rate < 256000:
		return 12, uint64(rate / 1000), 8
	case rate < 1<<16:
		return 13, uint64(rate), 16
	case rate%10 == 0 && rate < 10<<16:
		return 14, uint64(rate / 10), 16
	}
	return 0, 0, 0
}

// flacFrame packs samples, the first of which is number at. They come back as they were.
func flacFrame(s samples, at int64) []byte {
	n := len(s.ch[0])
	w := bitWriter{b: make([]byte, 0, n*len(s.ch)*s.bits/12+64)}
	w.put(0xfff9, 16) // frames may differ in length
	w.put(7, 4)       // the number of samples follows in 16 bits
	kind, rate, wide := flacRate(s.rate)
	w.put(kind, 4)
	w.put(uint64(len(s.ch)-1), 4)
	w.put(map[int]uint64{8: 1, 16: 4, 24: 6}[s.bits], 3)
	w.put(0, 1)
	w.b = appendNumber(w.b, at)
	w.put(uint64(n-1), 16)
	w.put(rate, wide)
	c := byte(0)
	for _, b := range w.b {
		c = crc8[c^b]
	}
	w.put(uint64(c), 8)
	for _, x := range s.ch {
		flacChannel(&w, x, uint(s.bits))
	}
	w.align()
	d := uint16(0)
	for _, b := range w.b {
		d = d<<8 ^ crc16[byte(d>>8)^b]
	}
	return binary.BigEndian.AppendUint16(w.b, d)
}

func flacChannel(w *bitWriter, x []int32, depth uint) {
	same := true
	for _, v := range x {
		if v != x[0] {
			same = false
			break
		}
	}
	if same {
		w.put(0, 8)
		w.put(uint64(uint32(x[0])), depth)
		return
	}
	// how far each sample is from what the ones before it lead one to expect
	var d [4]int64
	var sum [5]uint64
	for i, v := range x {
		e := int64(v)
		if i >= 4 {
			sum[0] += uint64(max(e, -e))
		}
		for k := range 4 {
			e, d[k] = e-d[k], e
			if i >= 4 {
				sum[k+1] += uint64(max(e, -e))
			}
		}
	}
	order := 0
	for k, v := range sum {
		if v < sum[order] {
			order = k
		}
	}
	if len(x) <= 16 {
		order = 0
	}
	res := make([]int32, len(x))
	d = [4]int64{}
	fits := true
	for i, v := range x {
		e := int64(v)
		for k := range order {
			e, d[k] = e-d[k], e
		}
		if i >= order && (e > 1<<29 || e < -1<<29) {
			fits = false
		}
		res[i] = int32(e)
	}
	if !fits {
		w.put(1<<1, 8)
		for _, v := range x {
			w.put(uint64(uint32(v)), depth)
		}
		return
	}
	w.put(uint64(8+order)<<1, 8)
	for _, v := range x[:order] {
		w.put(uint64(uint32(v)), depth)
	}
	parts := uint(4) // sixteen parts, each with a length of its own
	for parts > 0 && (len(x)&(1<<parts-1) != 0 || len(x)>>parts <= order) {
		parts--
	}
	w.put(1, 2) // lengths of five bits
	w.put(uint64(parts), 4)
	size := len(x) >> parts
	for p := range 1 << parts {
		r := res[p*size : (p+1)*size]
		if p == 0 {
			r = r[order:]
		}
		total := uint64(0)
		for _, v := range r {
			total += uint64(uint32(v<<1 ^ v>>31))
		}
		k := uint(0)
		if n := uint64(len(r)); n > 0 && total > n {
			k = min(uint(bits.Len64(total/n))-1, 30)
		}
		w.put(uint64(k), 5)
		for _, v := range r {
			u := uint32(v<<1 ^ v>>31)
			w.unary(u >> k)
			w.put(uint64(u), k)
		}
	}
}

// ---- ALAC ----

func setALAC(t *Track, cookie []byte) {
	t.kind, t.Name, t.Codec, t.config = "alac", "Apple Lossless", "alac", cookie
	if a, err := newALAC(cookie); err == nil {
		t.As, t.Rate, t.Ch = "flac", a.rate, a.ch
		t.frame = ticks(int64(a.n), int64(a.rate))
	}
}

// alac decodes Apple Lossless, after the description Apple published under the Apache license.
type alac struct {
	n, bits, pb, mb, kb, ch, rate int
}

func newALAC(b []byte) (*alac, error) {
	if len(b) < 24 {
		return nil, ErrFormat
	}
	a := &alac{n: int(binary.BigEndian.Uint32(b)), bits: int(b[5]), pb: int(b[6]), mb: int(b[7]), kb: int(b[8]), ch: int(b[9]), rate: int(binary.BigEndian.Uint32(b[20:]))}
	if a.n < 16 || a.n > 1<<14 || a.ch < 1 || a.ch > 8 || a.rate < 1000 || a.rate > 1<<20 || a.bits != 16 && a.bits != 20 && a.bits != 24 && a.bits != 32 {
		return nil, ErrFormat
	}
	return a, nil
}

func (a *alac) decode(b []byte) (s samples, err error) {
	defer func() {
		if x := recover(); x != nil {
			err = fmt.Errorf("%w: %v", ErrFormat, x)
		}
	}()
	r := bitReader{b: b}
	s = samples{bits: min((a.bits+7)/8*8, 24), rate: a.rate}
	for len(s.ch) < a.ch && !r.bad {
		tag := r.take(3)
		if tag == 7 {
			break
		}
		if tag == 3 { // the channel for the lowest sounds
			tag = 0
		}
		if tag > 1 {
			return s, ErrFormat
		}
		got, err := a.element(&r, int(tag)+1)
		if err != nil {
			return s, err
		}
		s.ch = append(s.ch, got...)
	}
	if len(s.ch) != a.ch || r.bad {
		return s, ErrFormat
	}
	for _, c := range s.ch {
		if len(c) != len(s.ch[0]) {
			return s, ErrFormat
		}
		for i := range c {
			if a.bits == 20 {
				c[i] <<= 4
			} else if a.bits == 32 {
				c[i] >>= 8
			}
		}
	}
	if a.ch > 2 { // Apple begins with the center
		order := map[int][]int{3: {1, 2, 0}, 4: {1, 2, 0, 3}, 5: {1, 2, 0, 3, 4}, 6: {1, 2, 0, 5, 3, 4}, 7: {1, 2, 0, 6, 3, 4, 5}, 8: {3, 4, 0, 7, 5, 6, 1, 2}}[a.ch]
		in := s.ch
		s.ch = make([][]int32, a.ch)
		for i, k := range order {
			s.ch[i] = in[k]
		}
	}
	return s, nil
}

func (a *alac) element(r *bitReader, ch int) ([][]int32, error) {
	r.skip(4 + 12)
	partial, shift, plain := r.take(1), int(r.take(2))*8, r.take(1)
	n := a.n
	if partial == 1 {
		n = int(r.take(16))<<16 | int(r.take(16))
	}
	if n < 1 || n > a.n {
		return nil, ErrFormat
	}
	out := make([][]int32, ch)
	for c := range out {
		out[c] = make([]int32, n)
	}
	if plain == 1 {
		for i := range n {
			for c := range out {
				out[c][i] = int32(r.take(a.bits)<<(32-a.bits)) >> (32 - a.bits)
			}
		}
		return out, nil
	}
	width := a.bits - shift + ch - 1
	if width > 32 || width < 1 {
		return nil, ErrFormat
	}
	mixBits, mixRes := int(r.take(8)), int32(int8(r.take(8)))
	type plan struct {
		mode, den, pb int
		coef          []int32
	}
	ps := make([]plan, ch)
	for c := range ps {
		p := &ps[c]
		p.mode, p.den, p.pb = int(r.take(4)), int(r.take(4)), int(r.take(3))
		p.coef = make([]int32, r.take(5))
		for i := range p.coef {
			p.coef[i] = int32(int16(r.take(16)))
		}
	}
	var low bitReader
	if shift > 0 {
		low = *r
		r.skip(shift * n * ch)
	}
	for c, p := range ps {
		a.rice(r, out[c], width, a.pb*p.pb/4)
		if p.mode != 0 {
			unpredict(out[c], nil, width, 0, true)
		}
		unpredict(out[c], p.coef, width, p.den, len(p.coef) == 31)
	}
	if ch == 2 && mixRes != 0 {
		for i, u := range out[0] {
			v := out[1][i]
			l := u + v - (mixRes*v)>>mixBits
			out[0][i], out[1][i] = l, l-v
		}
	}
	if shift > 0 {
		for i := range n {
			for c := range out {
				out[c][i] = out[c][i]<<shift | int32(low.take(shift))
			}
		}
	}
	if r.bad {
		return nil, ErrFormat
	}
	return out, nil
}

// rice reads n numbers, each as long as the ones before it lead one to expect.
func (a *alac) rice(r *bitReader, out []int32, width, pb int) {
	mb := uint32(a.mb)
	zero := false
	one := func(m uint32, k int, width int) uint32 {
		n := uint32(0)
		for n < 9 && r.take(1) == 1 {
			n++
		}
		if n >= 9 {
			return r.take(width)
		}
		if k <= 1 {
			return n * m
		}
		v := r.take(k)
		if v < 2 {
			r.at--
			return n * m
		}
		return n*m + v - 1
	}
	for i := 0; i < len(out) && !r.bad; {
		k := min(31-bits.LeadingZeros32(mb>>9+3), a.kb)
		v := one(1<<k-1, k, width)
		u := v
		if zero {
			u++
		}
		if out[i] = int32(u >> 1); u&1 == 1 {
			out[i] = -int32(u>>1) - 1
		}
		i++
		if mb = uint32(pb)*u + mb - uint32(uint64(uint32(pb)*mb)>>9); v > 0xffff {
			mb = 0xffff
		}
		zero = false
		if mb<<2 < 512 && i < len(out) {
			k := bits.LeadingZeros32(mb) - 24 + int((mb+16)>>6)
			run := one((1<<k-1)&(1<<a.kb-1), k, 16)
			i += int(run)
			zero = run < 65535
			mb = 0
		}
	}
}

// unpredict adds back what the encoder took off each sample because the ones before said it.
func unpredict(x []int32, coef []int32, width, den int, plain bool) {
	cut := 32 - width
	n := len(coef)
	if n == 0 && !plain {
		return
	}
	if plain {
		for i := 1; i < len(x); i++ {
			x[i] = (x[i] + x[i-1]) << cut >> cut
		}
		return
	}
	for i := 1; i <= n && i < len(x); i++ {
		x[i] = (x[i] + x[i-1]) << cut >> cut
	}
	half := int32(0)
	if den > 0 {
		half = 1 << (den - 1)
	}
	sign := func(v int32) int32 {
		if v > 0 {
			return 1
		} else if v < 0 {
			return -1
		}
		return 0
	}
	for i := n + 1; i < len(x); i++ {
		top := x[i-n-1]
		sum := int32(0)
		for k, c := range coef {
			sum += c * (x[i-1-k] - top)
		}
		left := x[i]
		s := sign(left)
		x[i] = (left + top + (sum+half)>>den) << cut >> cut
		if s == 0 {
			continue
		}
		for k := n - 1; k >= 0; k-- {
			d := top - x[i-1-k]
			g := sign(d) * s
			coef[k] -= g
			left -= int32(n-k) * ((g * d) >> den)
			if left*s <= 0 {
				break
			}
		}
	}
}
