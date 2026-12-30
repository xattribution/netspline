package media

// Matroska and WebM. Only the head of the file and its list of places to jump to are read
// when it is opened: a film of 40 GB opens as fast as a short one. A file without that list
// is walked from cluster to cluster, which reads a few bytes of each.

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"slices"
	"strings"
	"time"
)

type mkv struct {
	size   int64
	scale  int64 // nanoseconds of one tick
	tracks map[uint64]*mkvTrack
	lead   uint64 // the track whose key frames begin the pieces
	from   []mkvPlace
}

type mkvPlace struct {
	at  time.Duration
	off int64 // of the cluster
}

type mkvTrack struct {
	*Track
	strip  []byte // the same first bytes of every frame, left out of the file
	zlib   bool
	locked bool // encrypted, or packed in a way nobody uses
	each   time.Duration
	delay  time.Duration
}

// element reads the head of the element at off.
func element(r io.ReaderAt, off, end int64) (id uint32, n, body int64, err error) {
	var b [12]byte
	m, _ := r.ReadAt(b[:], off)
	if off >= end || m < 2 {
		return 0, 0, 0, io.EOF
	}
	id, i := idOf(b[:m])
	if i == 0 {
		return 0, 0, 0, ErrFormat
	}
	n, k := sizeOf(b[i:m])
	if k == 0 {
		return 0, 0, 0, ErrFormat
	}
	return id, n, off + int64(i+k), nil
}

func idOf(b []byte) (uint32, int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n := 1
	for m := byte(0x80); b[0]&m == 0; m >>= 1 {
		n++
	}
	if n > 4 || n > len(b) {
		return 0, 0
	}
	v := uint32(0)
	for _, c := range b[:n] {
		v = v<<8 | uint32(c)
	}
	return v, n
}

// sizeOf is -1 for an element that doesn't say how long it is.
func sizeOf(b []byte) (int64, int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n, m := 1, byte(0x80)
	for ; b[0]&m == 0; m >>= 1 {
		n++
	}
	if n > len(b) {
		return 0, 0
	}
	v, all := int64(b[0]&(m-1)), b[0]&(m-1) == m-1
	for _, c := range b[1:n] {
		v, all = v<<8|int64(c), all && c == 0xff
	}
	if all {
		return -1, n
	}
	return v, n
}

// inside calls fn for each element in b.
func inside(b []byte, fn func(id uint32, b []byte)) {
	for len(b) > 1 {
		id, i := idOf(b)
		if i == 0 {
			return
		}
		n, k := sizeOf(b[i:])
		if k == 0 || n < 0 || n > int64(len(b)-i-k) {
			return
		}
		fn(id, b[i+k:i+k+int(n)])
		b = b[i+k+int(n):]
	}
}

func number(b []byte) (v uint64) {
	for _, c := range b[:min(len(b), 8)] {
		v = v<<8 | uint64(c)
	}
	return
}

func float(b []byte) float64 {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b))
	}
	return 0
}

const (
	idEBML, idSegment, idSeekHead, idInfo, idTracks, idCues, idCluster = 0x1A45DFA3, 0x18538067, 0x114D9B74, 0x1549A966, 0x1654AE6B, 0x1C53BB6B, 0x1F43B675
	idTags, idChapters, idAttach                                       = 0x1254C367, 0x1043A770, 0x1941A469
)

func openMKV(f *File, r io.ReaderAt) error {
	_, n, at, err := element(r, 0, f.size)
	if err != nil || n < 0 {
		return ErrFormat
	}
	head, _ := read(r, at, int(min(n, 4096)))
	f.Box = "Matroska"
	inside(head, func(id uint32, b []byte) {
		if id == 0x4282 && string(bytes.TrimRight(b, "\x00")) == "webm" {
			f.Box = "WebM"
		}
	})
	id, n, start, err := element(r, at+n, f.size)
	if err != nil || id != idSegment {
		return ErrFormat
	}
	end := f.size
	if n >= 0 {
		end = min(end, start+n)
	}
	x := &mkv{size: end, scale: 1e6, tracks: map[uint64]*mkvTrack{}}
	var cues []byte
	var first int64
	seen, seek := map[uint32]bool{}, map[uint32]int64{}
	take := func(id uint32, n, body int64) error {
		if n < 0 || seen[id] {
			return nil
		}
		switch id {
		case idSeekHead, idInfo, idTracks, idCues:
			b, err := read(r, body, int(min(n, maxFrame+1)))
			if err != nil {
				return err
			}
			seen[id] = true
			switch id {
			case idSeekHead:
				inside(b, func(_ uint32, b []byte) {
					var to uint32
					var pos int64
					inside(b, func(id uint32, b []byte) {
						if id == 0x53AB {
							to = uint32(number(b))
						} else if id == 0x53AC {
							pos = int64(number(b))
						}
					})
					if _, ok := seek[to]; !ok && to != 0 {
						seek[to] = start + pos
					}
				})
			case idInfo:
				ticks := 0.0
				inside(b, func(id uint32, b []byte) {
					if id == 0x2AD7B1 {
						x.scale = int64(min(max(number(b), 1), 1e9))
					} else if id == 0x4489 {
						ticks = float(b)
					}
				})
				f.Secs = ticks * float64(x.scale) / 1e9
			case idTracks:
				x.readTracks(f, b)
			case idCues:
				cues = b
			}
		}
		return nil
	}
	for at, i := start, 0; at < end && i < 4000; i++ {
		id, n, body, err := element(r, at, end)
		if err != nil {
			break
		}
		if id == idCluster {
			first = at
			break
		}
		if err := take(id, n, body); err != nil {
			return err
		}
		if n < 0 {
			break
		}
		at = body + n
	}
	for _, want := range []uint32{idInfo, idTracks, idCues} {
		if at, ok := seek[want]; ok && !seen[want] {
			if id, n, body, err := element(r, at, end); err == nil && id == want {
				_ = take(id, n, body) // a list cut off with the end of the file is done without
			}
		}
	}
	if len(f.Tracks) == 0 || first == 0 {
		return ErrFormat
	}
	lead := f.first(Video)
	if lead == nil {
		lead = f.first(Audio)
	}
	if lead == nil {
		return ErrFormat
	}
	x.lead = uint64(lead.ID)
	var all []mkvPlace
	if cues != nil {
		inside(cues, func(_ uint32, b []byte) {
			var t time.Duration
			inside(b, func(id uint32, b []byte) {
				if id == 0xB3 {
					t = x.time(int64(number(b)))
				} else if id == 0xB7 {
					var track, pos uint64
					inside(b, func(id uint32, b []byte) {
						if id == 0xF7 {
							track = number(b)
						} else if id == 0xF1 {
							pos = number(b)
						}
					})
					if off := start + int64(pos); track == x.lead && off < end {
						all = append(all, mkvPlace{t, off})
					}
				}
			})
		})
	}
	if len(all) == 0 {
		all = x.walk(r, first, end)
	}
	if len(all) == 0 {
		return ErrFormat
	}
	slices.SortStableFunc(all, func(a, b mkvPlace) int { return int(min(max(a.off-b.off, -1), 1)) })
	if all[0].off > first {
		all = append([]mkvPlace{{0, first}}, all...)
	}
	for _, i := range cuts(len(all), func(i int) time.Duration { return all[i].at }) {
		x.from = append(x.from, all[i])
	}
	ts := make([]time.Duration, len(x.from))
	for i, p := range x.from {
		ts[i] = p.at
	}
	f.Pieces = secs(ts)
	if f.Secs == 0 || cues == nil { // broken off, or never finished: what is there
		f.Secs = max(f.Secs*0, (x.from[len(x.from)-1].at + pieceTime).Seconds())
	}
	f.c = x
	return nil
}

func (x *mkv) time(ticks int64) time.Duration {
	if ticks > int64(longest)/x.scale || ticks < -int64(longest)/x.scale {
		return longest
	}
	return time.Duration(ticks * x.scale)
}

// walk finds the clusters of a file that has no list of them, and those that begin with a
// picture that needs none before it.
func (x *mkv) walk(r io.ReaderAt, at, end int64) (all []mkvPlace) {
	for n := 0; at < end && n < 1<<18; n++ {
		id, size, body, err := element(r, at, end)
		if err != nil {
			break
		}
		if id != idCluster {
			if size < 0 {
				break
			}
			at = body + size
			continue
		}
		p, key, next := mkvPlace{off: at}, false, body
		b := make([]byte, 4096)
		m, _ := r.ReadAt(b, body)
		b = b[:m]
		for i := 0; i < len(b); { // its time and the first block of the picture
			id, k := idOf(b[i:])
			if k == 0 {
				break
			}
			n, l := sizeOf(b[i+k:])
			if l == 0 || n < 0 {
				break
			}
			v := b[i+k+l : min(int64(len(b)), int64(i+k+l)+n)]
			if id == 0xE7 {
				p.at = x.time(int64(number(v)))
			} else if id == 0xA3 && len(v) > 4 {
				if t, w := sizeOf(v); uint64(t) == x.lead {
					key = len(v) > w+2 && v[w+2]&0x80 != 0
					break
				}
			} else if id == 0xA0 { // a group: whether it needs others isn't said up front
				inner := int64(0)
				key = true
				inside(v, func(id uint32, b []byte) {
					if id == 0xFB {
						key = false
					}
					inner++
				})
				break
			}
			i += k + l + int(min(n, 1<<30))
		}
		if key {
			all = append(all, p)
		}
		if size < 0 { // no size: the next one is looked for
			next = x.nextCluster(r, body, end)
			if next < 0 {
				break
			}
			at = next
			continue
		}
		at = body + size
	}
	return
}

func (x *mkv) nextCluster(r io.ReaderAt, at, end int64) int64 {
	for at < end {
		id, n, body, err := element(r, at, end)
		if err != nil || n < 0 && id != idCluster {
			return -1
		}
		if id == idCluster {
			return at
		}
		at = body + n
	}
	return -1
}

func (x *mkv) readTracks(f *File, b []byte) {
	inside(b, func(id uint32, b []byte) {
		if id != 0xAE || len(f.Tracks) > 200 {
			return
		}
		t := &mkvTrack{Track: &Track{Default: true}}
		var num, kind, w, h, dw, dh, depth uint64
		var codec, tongue string
		var private []byte
		rate := 8000.0
		ch := uint64(1)
		on := true
		inside(b, func(id uint32, b []byte) {
			switch id {
			case 0xD7:
				num = number(b)
			case 0x83:
				kind = number(b)
			case 0xB9:
				on = number(b) != 0
			case 0x88:
				t.Default = number(b) != 0
			case 0x86:
				codec = string(bytes.TrimRight(b, "\x00"))
			case 0x63A2:
				private = bytes.Clone(b)
			case 0x536E:
				t.Title = string(bytes.TrimRight(b, "\x00"))
			case 0x22B59C:
				t.Lang = string(bytes.TrimRight(b, "\x00"))
			case 0x22B59D:
				tongue = string(bytes.TrimRight(b, "\x00"))
			case 0x23E383:
				t.each = time.Duration(min(number(b), uint64(time.Hour)))
			case 0x56AA:
				t.delay = time.Duration(min(number(b), uint64(time.Hour)))
			case 0xE0:
				inside(b, func(id uint32, b []byte) {
					switch id {
					case 0xB0:
						w = number(b)
					case 0xBA:
						h = number(b)
					case 0x54B0:
						dw = number(b)
					case 0x54BA:
						dh = number(b)
					}
				})
			case 0xE1:
				inside(b, func(id uint32, b []byte) {
					switch id {
					case 0xB5:
						rate = float(b)
					case 0x9F:
						ch = number(b)
					case 0x6264:
						depth = number(b)
					}
				})
			case 0x6D80:
				inside(b, func(_ uint32, b []byte) {
					var scope, algo uint64 = 1, 0
					packed := false
					var strip []byte
					inside(b, func(id uint32, b []byte) {
						switch id {
						case 0x5032:
							scope = number(b)
						case 0x5033:
							t.locked = t.locked || number(b) == 1
						case 0x5034:
							packed = true
							inside(b, func(id uint32, b []byte) {
								if id == 0x4254 {
									algo = number(b)
								} else if id == 0x4255 {
									strip = bytes.Clone(b)
								}
							})
						case 0x5035:
							t.locked = true
						}
					})
					if packed && scope&1 != 0 {
						switch algo {
						case 0:
							t.zlib = true
						case 3:
							t.strip = strip
						default:
							t.locked = true
						}
					}
				})
			}
		})
		if tongue != "" {
			t.Lang = tongue
		}
		if t.Lang == "und" {
			t.Lang = ""
		}
		if num == 0 || num > 1<<30 || !on || t.locked {
			return
		}
		t.ID = int(num)
		switch kind {
		case 1:
			t.Kind, t.W, t.H = Video, int(min(w, 1<<16)), int(min(h, 1<<16))
			setMKVVideo(t.Track, codec, private)
			_, _ = dw, dh
		case 2:
			t.Kind, t.Ch, t.Rate = Audio, int(min(ch, 64)), int(min(max(rate, 1), 1<<20))
			setMKVAudio(t.Track, codec, private, int(depth))
		case 17:
			if codec != "S_TEXT/UTF8" && codec != "S_TEXT/ASS" && codec != "S_TEXT/SSA" && codec != "S_TEXT/WEBVTT" && codec != "S_TEXT/ASCII" {
				return // pictures of text: DVDs and Blu-rays have them
			}
			t.Kind, t.kind, t.Name = Text, strings.ToLower(strings.TrimPrefix(codec, "S_TEXT/")), "Subtitles"
		default:
			return
		}
		x.tracks[num] = t
		f.Tracks = append(f.Tracks, t.Track)
	})
}

func setMKVVideo(t *Track, codec string, private []byte) {
	switch {
	case codec == "V_MPEG4/ISO/AVC":
		setVideo(t, "avc1", private)
	case codec == "V_MPEGH/ISO/HEVC":
		setVideo(t, "hvc1", private)
	case codec == "V_VP8":
		setVideo(t, "vp80", nil)
	case codec == "V_VP9":
		setVideo(t, "vp90", nil)
	case codec == "V_AV1":
		setVideo(t, "av01", private)
	case strings.HasPrefix(codec, "V_MPEG4/ISO"):
		setVideo(t, "mp4v", private)
	case codec == "V_MPEG4/MS/V3":
		setVideo(t, "mp43", nil)
	case codec == "V_MPEG2":
		setVideo(t, "mpg2", private)
	case codec == "V_MPEG1":
		setVideo(t, "mpg1", private)
	case codec == "V_MJPEG":
		setVideo(t, "mjpg", nil)
	case codec == "V_PRORES":
		setVideo(t, "apcn", private)
	case codec == "V_MS/VFW/FOURCC" && len(private) >= 40:
		setVideo(t, string(private[16:20]), private[40:])
		if t.kind == "h264" || t.kind == "hevc" { // it lies there as in AVI, which nothing here takes apart
			t.Codec = ""
		}
	default:
		setVideo(t, strings.TrimPrefix(codec, "V_"), nil)
	}
}

func setMKVAudio(t *Track, codec string, private []byte, depth int) {
	switch {
	case strings.HasPrefix(codec, "A_AAC"):
		if len(private) < 2 { // written before there was a setup
			for i, r := range aacRates {
				if r == t.Rate {
					private = []byte{byte(2<<3 | i>>1), byte(i<<7 | t.Ch<<3)}
				}
			}
		}
		setAAC(t, private)
	case codec == "A_AC3", strings.HasPrefix(codec, "A_AC3/"):
		setWave(t, 0x2000, 0, nil)
	case codec == "A_EAC3":
		setWave(t, 0x2002, 0, nil)
	case strings.HasPrefix(codec, "A_DTS"):
		setWave(t, 0x2001, 0, nil)
	case codec == "A_MPEG/L3":
		setWave(t, 0x55, 0, nil)
	case codec == "A_MPEG/L2", codec == "A_MPEG/L1":
		setWave(t, 0x50, 0, nil)
	case codec == "A_OPUS":
		t.kind, t.Name, t.Codec, t.config, t.Rate = "opus", "Opus", "opus", opusSetup(private), 48000
	case codec == "A_VORBIS":
		t.kind, t.Name = "vorbis", "Vorbis"
	case codec == "A_FLAC":
		t.kind, t.Name, t.Codec, t.config = "flac", "FLAC", "flac", flacSetup(private)
	case codec == "A_ALAC":
		setALAC(t, private)
	case codec == "A_PCM/INT/LIT":
		setPCM(t, pcmForm{bits: depth, byteOnly: depth == 8})
	case codec == "A_PCM/INT/BIG":
		setPCM(t, pcmForm{bits: depth, big: true})
	case codec == "A_PCM/FLOAT/IEEE":
		setPCM(t, pcmForm{bits: depth, float: true})
	case codec == "A_TRUEHD", codec == "A_MLP":
		t.kind, t.Name = "truehd", "Dolby TrueHD"
	case codec == "A_MS/ACM" && len(private) >= 18:
		setWave(t, binary.LittleEndian.Uint16(private), depth, private[18:])
	default:
		t.kind, t.Name = "other", strings.TrimPrefix(codec, "A_")
	}
}

// opusSetup turns the head of an Ogg Opus stream into the box MP4 has.
func opusSetup(b []byte) []byte {
	if len(b) < 19 || string(b[:8]) != "OpusHead" {
		return []byte{0, 2, 0, 0, 0, 0, 0xbb, 0x80, 0, 0, 0}
	}
	o := []byte{0, b[9]}
	o = binary.BigEndian.AppendUint16(o, binary.LittleEndian.Uint16(b[10:]))
	o = binary.BigEndian.AppendUint32(o, binary.LittleEndian.Uint32(b[12:]))
	o = binary.BigEndian.AppendUint16(o, binary.LittleEndian.Uint16(b[16:]))
	return append(o, b[18:]...)
}

// flacSetup is the box around FLAC's own setup: only what it has to have.
func flacSetup(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte("fLaC"))
	if len(b) < 38 || b[0]&127 != 0 {
		return nil
	}
	return append([]byte{0, 0, 0, 0, 0x80, 0, 0, 34}, b[4:38]...)
}

// ---- reading a piece ----

func (x *mkv) each(r io.ReaderAt, n int, want func(*Track) bool, fn func(frame) error, more func() bool) (err error) {
	defer guard(&err)
	if n < 0 || n >= len(x.from) {
		return ErrNothing
	}
	from := x.from[n]
	to := mkvPlace{at: math.MaxInt64, off: x.size}
	if n+1 < len(x.from) {
		to = x.from[n+1]
	}
	in := &forward{r: bufio.NewReaderSize(io.NewSectionReader(r, from.off, x.size-from.off), 256<<10), at: from.off}
	begun, past, total := n == 0, false, 0
	var cluster int64   // its time in ticks
	var clusterAt int64 // and where it lies
	stop := errors.New("")
	block := func(b []byte, simple, key bool, dur time.Duration) error {
		num, w := sizeOf(b)
		if w == 0 || len(b) < w+3 {
			return nil
		}
		t := x.tracks[uint64(num)]
		if t == nil {
			return nil
		}
		flags := b[w+2]
		if simple {
			key = flags&0x80 != 0
		}
		at := x.time(cluster+int64(int16(binary.BigEndian.Uint16(b[w:])))) - t.delay
		if uint64(num) == x.lead && key {
			if !begun && clusterAt >= from.off && at >= from.at-2*time.Millisecond-t.delay {
				begun = true
			}
			if !past && clusterAt >= to.off && at >= to.at-2*time.Millisecond-t.delay {
				past = true
			}
		}
		if past && !more() {
			return stop
		}
		if !begun || !want(t.Track) {
			return nil
		}
		frames, err := lace(b[w+3:], flags>>1&3)
		if err != nil {
			return nil
		}
		step := cmpDur(t.each, t.frame)
		if len(frames) == 1 && dur > 0 {
			step = dur
		}
		for i, d := range frames {
			if t.zlib {
				z, err := zlib.NewReader(bytes.NewReader(d))
				if err != nil {
					continue
				}
				if d, _ = io.ReadAll(io.LimitReader(z, 1<<20)); len(d) == 1<<20 {
					continue
				}
			} else if len(t.strip) > 0 {
				d = append(bytes.Clone(t.strip), d...)
			}
			if total += len(d); total > maxPiece && !past {
				return ErrFormat
			}
			p := at + time.Duration(i)*step
			if err := fn(frame{t: t.Track, pts: p, dts: p, dur: step, key: key || t.Kind != Video, data: d}); err != nil {
				return err
			}
		}
		return nil
	}
	for {
		id, size, err := in.head()
		if err != nil {
			return nil // the end, also of a file that broke off
		}
		switch id {
		case idCluster:
			clusterAt = in.from
			continue // into it
		case 0xE7:
			b, err := in.take(size)
			if err != nil {
				return nil
			}
			cluster = int64(number(b))
		case 0xA3:
			b, err := in.take(size)
			if err != nil {
				return nil
			}
			if err := block(b, true, false, 0); err == stop {
				return nil
			} else if err != nil {
				return err
			}
		case 0xA0:
			b, err := in.take(size)
			if err != nil {
				return nil
			}
			var body []byte
			key, dur := true, time.Duration(0)
			inside(b, func(id uint32, b []byte) {
				switch id {
				case 0xA1:
					body = b
				case 0xFB:
					key = false
				case 0x9B:
					dur = x.time(int64(number(b)))
				}
			})
			if err := block(body, false, key, dur); err == stop {
				return nil
			} else if err != nil {
				return err
			}
		default:
			if size < 0 {
				if id == idSegment {
					continue
				}
				return nil
			}
			if err := in.skip(size); err != nil {
				return nil
			}
		}
	}
}

func cmpDur(a, b time.Duration) time.Duration {
	if a > 0 {
		return a
	}
	return b
}

// forward reads a file from front to back and knows where it is.
type forward struct {
	r    *bufio.Reader
	at   int64
	from int64 // where the last element began
}

func (f *forward) head() (id uint32, n int64, err error) {
	b, _ := f.r.Peek(12)
	if len(b) < 2 {
		return 0, 0, io.EOF
	}
	id, i := idOf(b)
	if i == 0 {
		return 0, 0, ErrFormat
	}
	n, k := sizeOf(b[i:])
	if k == 0 {
		return 0, 0, ErrFormat
	}
	f.from = f.at
	return id, n, f.skip(int64(i + k))
}

func (f *forward) take(n int64) ([]byte, error) {
	if n < 0 || n > maxFrame {
		return nil, ErrFormat
	}
	b := make([]byte, n)
	m, err := io.ReadFull(f.r, b)
	f.at += int64(m)
	return b, err
}

func (f *forward) skip(n int64) error {
	for n > 0 {
		m, err := f.r.Discard(int(min(n, 1<<30)))
		f.at, n = f.at+int64(m), n-int64(m)
		if err != nil {
			return err
		}
	}
	return nil
}

// lace takes a block with several frames apart.
func lace(b []byte, how byte) ([][]byte, error) {
	if how == 0 {
		return [][]byte{b}, nil
	}
	if len(b) < 1 {
		return nil, ErrFormat
	}
	n := int(b[0]) + 1
	b = b[1:]
	sizes := make([]int, n)
	switch how {
	case 1: // Xiph
		for i := range n - 1 {
			for {
				if len(b) == 0 {
					return nil, ErrFormat
				}
				c := b[0]
				b = b[1:]
				if sizes[i] += int(c); c < 255 {
					break
				}
			}
		}
	case 2:
		if len(b)%n != 0 {
			return nil, ErrFormat
		}
		for i := range sizes {
			sizes[i] = len(b) / n
		}
	case 3: // EBML: the first in full, the others as differences
		for i := range n - 1 {
			v, w := sizeOf(b)
			if w == 0 {
				return nil, ErrFormat
			}
			b = b[w:]
			if i > 0 {
				v = v - (1<<(7*w-1) - 1) + int64(sizes[i-1])
			}
			if v < 0 || v > int64(len(b)) {
				return nil, ErrFormat
			}
			sizes[i] = int(v)
		}
	}
	if how != 2 {
		rest := len(b)
		for _, s := range sizes[:n-1] {
			rest -= s
		}
		if rest < 0 {
			return nil, ErrFormat
		}
		sizes[n-1] = rest
	}
	out := make([][]byte, n)
	for i, s := range sizes {
		out[i], b = b[:s], b[s:]
	}
	return out, nil
}
