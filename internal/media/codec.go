package media

// What the pictures and sounds in a file are, in the words MP4 and browsers have for them.

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"

	"github.com/gen2brain/h264/avc"
	"github.com/gen2brain/h265/hevc"
	"github.com/gen2brain/mp3"
	"github.com/gravity-zero/ac3go/ac3"
)

// setVideo takes the four letters a container has for a codec and the codec's setup.
func setVideo(t *Track, fourcc string, config []byte) {
	t.config = config
	switch strings.ToLower(strings.TrimRight(fourcc, "\x00 ")) {
	case "avc1", "avc3", "h264", "x264", "davc", "vssh":
		t.kind, t.Name = "h264", "H.264"
		if len(config) >= 7 && config[0] == 1 {
			t.Codec = "avc1." + hex.EncodeToString(config[1:4])
		}
	case "hvc1", "hev1", "hevc", "h265", "x265", "dvh1", "dvhe":
		t.kind, t.Name = "hevc", "HEVC"
		if len(config) >= 23 {
			t.Codec = hevcWords(config)
		}
	case "vp08", "vp80":
		t.kind, t.Name = "vp8", "VP8"
	case "vp09", "vp90":
		t.kind, t.Name = "vp9", "VP9"
		if len(config) >= 7 {
			t.Codec = fmt.Sprintf("vp09.%02d.%02d.%02d", config[4], config[5], config[6]>>4)
		}
	case "av01":
		t.kind, t.Name = "av1", "AV1"
		if len(config) >= 4 {
			depth := 8
			if config[2]&0x40 != 0 {
				depth = 10
				if config[2]&0x20 != 0 {
					depth = 12
				}
			}
			tier := "M"
			if config[2]&0x80 != 0 {
				tier = "H"
			}
			t.Codec = fmt.Sprintf("av01.%d.%02d%s.%02d", config[1]>>5, config[1]&31, tier, depth)
		}
	case "mp4v", "divx", "dx50", "xvid", "fmp4", "3iv2", "mp4s", "rmp4":
		t.kind, t.Name = "mpeg4", "MPEG-4 Visual"
	case "s263", "h263", "u263":
		t.kind, t.Name = "h263", "H.263"
	case "mjpg", "mjpa", "mjpb", "jpeg", "avrn", "dmb1":
		t.kind, t.Name = "mjpeg", "Motion JPEG"
	case "mpg2", "mpeg", "mx5p", "hdv1", "hdv2", "hdv3", "xdvc", "m2v1", "mp2v":
		t.kind, t.Name = "mpeg2", "MPEG-2"
	case "mpg1", "m1v1", "mp1v":
		t.kind, t.Name = "mpeg1", "MPEG-1"
	case "apch", "apcn", "apcs", "apco", "ap4h", "ap4x":
		t.kind, t.Name = "prores", "ProRes"
	case "wmv1", "wmv2", "wmv3", "mp42", "mp43", "div3", "mpg4":
		t.kind, t.Name = "wmv", "Windows Media"
	case "wvc1", "vc-1", "wmva":
		t.kind, t.Name = "vc1", "VC-1"
	case "vvc1", "vvi1":
		t.kind, t.Name = "vvc", "VVC"
	default:
		t.kind, t.Name = "other", cmpOr(plain(fourcc, 12), "an unknown kind of video")
	}
}

func hevcWords(c []byte) string {
	space := [...]string{"", "A", "B", "C"}[c[1]>>6]
	tier := "L"
	if c[1]&0x20 != 0 {
		tier = "H"
	}
	s := fmt.Sprintf("hvc1.%s%d.%X.%s%d", space, c[1]&31, bits.Reverse32(binary.BigEndian.Uint32(c[2:])), tier, c[12])
	more := c[6:12]
	for len(more) > 0 && more[len(more)-1] == 0 {
		more = more[:len(more)-1]
	}
	for _, b := range more {
		s += fmt.Sprintf(".%X", b)
	}
	return s
}

func setAAC(t *Track, asc []byte) {
	t.kind, t.Name, t.config = "aac", "AAC", asc
	rate, ch, kind := aacSetup(asc)
	if rate == 0 {
		return
	}
	t.Rate, t.Codec = rate, "mp4a.40."+strconv.Itoa(kind)
	if ch > 0 {
		t.Ch = ch
	}
	t.frame = ticks(1024, int64(rate))
}

var aacRates = [...]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// aacSetup reads an AudioSpecificConfig: the rate and channels of the core, and the profile.
func aacSetup(b []byte) (rate, ch, kind int) {
	if len(b) < 2 {
		return
	}
	v := uint64(0)
	for i := range 8 {
		v <<= 8
		if i < len(b) {
			v |= uint64(b[i])
		}
	}
	left := 64
	take := func(n int) int { left -= n; return int(v>>left) & (1<<n - 1) }
	if kind = take(5); kind == 31 {
		kind = 32 + take(6)
	}
	if i := take(4); i == 15 {
		rate = take(24)
	} else if i < len(aacRates) {
		rate = aacRates[i]
	}
	if ch = take(4); ch == 7 {
		ch = 8
	}
	return
}

// setMP4Audio is for a sound track of an MP4 or QuickTime file.
func setMP4Audio(t *Track, fourcc string, config []byte, form pcmForm) {
	t.config = config
	switch k := strings.TrimRight(fourcc, " "); k {
	case "mp4a":
		oti, asc := esds(config)
		switch oti {
		case 0x69, 0x6b:
			setWave(t, 0x55, 0, nil)
		case 0xa5:
			setWave(t, 0x2000, 0, nil)
		case 0xa6:
			setWave(t, 0x2002, 0, nil)
		case 0xa9, 0xaa, 0xab, 0xac:
			setWave(t, 0x2001, 0, nil)
		case 0xad:
			t.kind, t.Name = "opus", "Opus"
		case 0xdd:
			t.kind, t.Name = "vorbis", "Vorbis"
		default:
			setAAC(t, asc)
		}
	case ".mp3", "ms\x00U":
		setWave(t, 0x55, 0, nil)
	case "ac-3", "sac3":
		setWave(t, 0x2000, 0, nil)
	case "ec-3":
		setWave(t, 0x2002, 0, nil)
	case "dtsc", "dtsh", "dtsl", "dtse", "dtsx":
		setWave(t, 0x2001, 0, nil)
	case "alac":
		if len(config) >= 28 { // a full box: version and flags come first
			config = config[4:]
		}
		setALAC(t, config)
	case "Opus":
		t.kind, t.Name, t.Codec, t.Rate = "opus", "Opus", "opus", 48000
	case "fLaC":
		t.kind, t.Name, t.Codec = "flac", "FLAC", "flac"
	case "samr", "sawb", "sawp":
		t.kind, t.Name = "amr", "AMR"
	case "sowt", "twos", "in24", "in32", "fl32", "fl64", "lpcm", "ipcm", "fpcm", "raw", "NONE", "ulaw", "alaw":
		if form.bits == 0 {
			form = pcmForm{bits: 16, big: k == "twos"}
		}
		if form.rate > 0 {
			t.Rate, t.Ch = form.rate, form.ch
		}
		setPCM(t, form)
	default:
		t.kind, t.Name = "other", cmpOr(plain(k, 12), "an unknown kind of sound")
	}
}

// setWave is for a sound with a number from Windows, as AVI and Matroska have it.
func setWave(t *Track, tag uint16, depth int, extra []byte) {
	switch tag {
	case 1:
		setPCM(t, pcmForm{bits: depth, byteOnly: depth == 8})
	case 3:
		setPCM(t, pcmForm{bits: depth, float: true})
	case 0x50:
		t.kind, t.Name, t.As = "mp2", "MPEG layer 2", "flac"
	case 0x55:
		t.kind, t.Name, t.Codec, t.As = "mp3", "MP3", "mp4a.6B", "flac"
	case 0x2000:
		t.kind, t.Name, t.Codec, t.As = "ac3", "AC-3", "ac-3", "flac"
	case 0x2002:
		t.kind, t.Name, t.Codec, t.As = "eac3", "E-AC-3", "ec-3", "flac"
	case 0x2001:
		t.kind, t.Name = "dts", "DTS"
	case 0xff, 0x706d, 0x1610:
		if tag == 0x1610 && len(extra) > 12 {
			extra = extra[12:]
		}
		setAAC(t, extra)
	case 0x160, 0x161, 0x162, 0x163:
		t.kind, t.Name = "wma", "Windows Media sound"
	default:
		t.kind, t.Name = "other", "an unknown kind of sound"
	}
	if (t.kind == "mp3" || t.kind == "mp2") && t.Rate > 0 {
		t.frame = ticks(1152, int64(t.Rate))
	}
}

func setPCM(t *Track, f pcmForm) {
	t.kind, t.Name, t.pcm, t.bits = "pcm", "PCM", f, f.bits
	if f.bits == 8 || f.bits == 16 || f.bits == 24 || f.bits == 32 || f.float && f.bits == 64 {
		t.As = "flac"
	}
}

// esds finds the kind of sound and its setup in an MP4 descriptor.
func esds(b []byte) (oti byte, asc []byte) {
	if len(b) < 4 {
		return
	}
	b = b[4:]
	for len(b) > 2 {
		tag, n := b[0], 0
		b = b[1:]
		for i := 0; i < 4 && len(b) > 0; i++ {
			c := b[0]
			b = b[1:]
			if n = n<<7 | int(c&127); c < 128 {
				break
			}
		}
		n = min(n, len(b))
		switch tag {
		case 3:
			if n < 3 {
				return
			}
			b = b[3:]
		case 4:
			if n < 13 {
				return
			}
			oti = b[0]
			b = b[13:]
		case 5:
			return oti, b[:n]
		default:
			b = b[n:]
		}
	}
	return
}

// ---- streams with start codes ----

func annexB(b []byte) bool {
	return bytes.HasPrefix(b, []byte{0, 0, 1}) || bytes.HasPrefix(b, []byte{0, 0, 0, 1})
}

// units calls fn for each unit of a stream with start codes.
func units(b []byte, fn func([]byte)) {
	code := []byte{0, 0, 1}
	i := bytes.Index(b, code)
	for i >= 0 {
		b = b[i+3:]
		i = bytes.Index(b, code)
		u := b
		if i >= 0 {
			u = b[:i]
		}
		if u = bytes.TrimRight(u, "\x00"); len(u) > 0 {
			fn(u)
		}
	}
}

// lengths puts the length of each unit where the start codes were.
func lengths(b []byte, kind string) []byte {
	out := make([]byte, 0, len(b)+16)
	units(b, func(u []byte) {
		if kind == "h264" && u[0]&31 == 9 || kind == "hevc" && u[0]>>1&63 == 35 {
			return // where a picture begins: MP4 says that itself
		}
		out = binary.BigEndian.AppendUint32(out, uint32(len(u)))
		out = append(out, u...)
	})
	return out
}

// isKey says whether a picture with start codes can be decoded without the ones before it.
func (t *Track) isKey(b []byte) (key bool) {
	units(b, func(u []byte) {
		if t.kind == "h264" {
			n := u[0] & 31
			key = key || n == 5 || n == 7
		} else {
			n := u[0] >> 1 & 63
			key = key || n >= 16 && n <= 21
		}
	})
	return
}

// setFromStream makes an MP4 setup out of the one that lies in the stream itself.
func setFromStream(t *Track, b []byte) bool {
	var sps, pps, vps [][]byte
	units(b, func(u []byte) {
		if t.kind == "h264" {
			switch u[0] & 31 {
			case 7:
				sps = append(sps, u)
			case 8:
				pps = append(pps, u)
			}
			return
		}
		switch u[0] >> 1 & 63 {
		case 32:
			vps = append(vps, u)
		case 33:
			sps = append(sps, u)
		case 34:
			pps = append(pps, u)
		}
	})
	if len(sps) == 0 || len(pps) == 0 || len(sps[0]) < 5 {
		return false
	}
	if t.kind == "h264" {
		s := sps[0]
		c := []byte{1, s[1], s[2], s[3], 0xff, 0xe1}
		c = append(binary.BigEndian.AppendUint16(c, uint16(len(s))), s...)
		c = append(c, 1)
		c = append(binary.BigEndian.AppendUint16(c, uint16(len(pps[0]))), pps[0]...)
		if n, ok := avc.ParseNAL(s); ok {
			if p, err := avc.ParseSPS(n.RBSP); err == nil {
				t.W, t.H = p.Width(), p.Height()
				if s[1] == 100 || s[1] == 110 || s[1] == 122 || s[1] == 144 {
					c = append(c, 0xfc|byte(p.ChromaFormatIDC), 0xf8|byte(p.BitDepthLumaMinus8), 0xf8|byte(p.BitDepthChromaMinus8), 0)
				}
			}
		}
		setVideo(t, "avc1", c)
		return true
	}
	n, ok := hevc.ParseNAL(sps[0])
	if !ok {
		return false
	}
	ptl, ok := hevc.ProfileTierLevel(n.RBSP)
	if !ok || len(ptl) < 12 {
		return false
	}
	chroma, depth, depthC, _ := hevc.SPSFormat(n.RBSP)
	c := append([]byte{1}, ptl[:12]...)
	c = append(c, 0xf0, 0, 0xfc, 0xfc|byte(chroma), 0xf8|byte(max(depth, 8)-8), 0xf8|byte(max(depthC, 8)-8), 0, 0, 0x0f, 0)
	for _, l := range []struct {
		kind byte
		us   [][]byte
	}{{32, vps}, {33, sps}, {34, pps}} {
		if len(l.us) == 0 {
			continue
		}
		c[22]++
		c = append(c, 0x80|l.kind, 0, byte(len(l.us)))
		for _, u := range l.us {
			c = append(binary.BigEndian.AppendUint16(c, uint16(len(u))), u...)
		}
	}
	if w, h := hevcSize(n.RBSP); w > 0 {
		t.W, t.H = w, h
	}
	setVideo(t, "hvc1", c)
	return true
}

// hevcSize reads the size of the picture out of a sequence parameter set.
func hevcSize(b []byte) (w, h int) {
	r := bitReader{b: b}
	r.skip(4)
	layers := int(r.take(3))
	r.skip(1 + 88 + 8)
	var has [8][2]bool
	for i := range layers {
		has[i] = [2]bool{r.take(1) == 1, r.take(1) == 1}
	}
	if layers > 0 {
		r.skip(2 * (8 - layers))
	}
	for i := range layers {
		if has[i][0] {
			r.skip(88)
		}
		if has[i][1] {
			r.skip(8)
		}
	}
	r.golomb()
	chroma := r.golomb()
	if chroma == 3 {
		r.skip(1)
	}
	w, h = int(r.golomb()), int(r.golomb())
	if r.take(1) == 1 {
		sx, sy := 1, 1
		if chroma == 1 || chroma == 2 {
			sx = 2
		}
		if chroma == 1 {
			sy = 2
		}
		w -= sx * int(r.golomb()+r.golomb())
		h -= sy * int(r.golomb()+r.golomb())
	}
	if r.bad || w <= 0 || h <= 0 || w > 1<<15 || h > 1<<15 {
		return 0, 0
	}
	return
}

type bitReader struct {
	b   []byte
	at  int // in bits
	bad bool
}

func (r *bitReader) take(n int) uint32 {
	v := uint32(0)
	for range n {
		i := r.at >> 3
		if i >= len(r.b) {
			r.bad = true
			return 0
		}
		v = v<<1 | uint32(r.b[i]>>(7-r.at&7))&1
		r.at++
	}
	return v
}

func (r *bitReader) skip(n int) {
	if r.at += n; r.at > len(r.b)*8 {
		r.bad = true
	}
}

func (r *bitReader) golomb() uint32 {
	n := 0
	for r.take(1) == 0 {
		if n++; n > 31 || r.bad {
			r.bad = true
			return 0
		}
	}
	return 1<<n - 1 + r.take(n)
}

// ---- sound that isn't cut into frames ----

// framed says whether a kind of sound finds its own frames in a run of bytes.
func framed(kind string) bool {
	return kind == "mp3" || kind == "mp2" || kind == "ac3" || kind == "eac3" || kind == "adts"
}

// soundFrame is how long the frame at the start of b is in bytes and samples; 0 when there is none.
func soundFrame(kind string, b []byte) (n, samples, rate, ch int) {
	switch kind {
	case "mp3", "mp2":
		h, err := mp3.ParseHeader(b)
		if err == nil && h.Length > 4 {
			return h.Length, h.Samples, h.SampleRate, h.Channels
		}
	case "ac3", "eac3":
		var s ac3.SyncInfo
		if ac3.ParseSyncInfo(b, &s) == nil && s.FrameSize > 0 {
			samples, rate, err := ac3.PacketSamples(b[:min(s.FrameSize, len(b))])
			if err != nil { // the rest of it comes later
				samples, rate = 1536, s.SampleRate
			}
			return s.FrameSize, samples, rate, 0
		}
	case "adts":
		if len(b) >= 7 && b[0] == 0xff && b[1]&0xf6 == 0xf0 {
			n = int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5])>>5
			if i := int(b[2] >> 2 & 15); n > 7 && i < len(aacRates) {
				return n, 1024 * (int(b[6]&3) + 1), aacRates[i], int(b[2]&1)<<2 | int(b[3]>>6)
			}
		}
	}
	return
}

// learnSound takes from the first frame of a run what the container doesn't say.
func learnSound(t *Track, b []byte) bool {
	for i := 0; i+8 < len(b) && i < 1<<16; i++ {
		n, samples, rate, ch := soundFrame(t.kind, b[i:])
		if n == 0 {
			continue
		}
		if i+n+8 < len(b) { // the next one follows, or it was only a pattern
			if m, _, _, _ := soundFrame(t.kind, b[i+n:]); m == 0 {
				continue
			}
		}
		if t.kind == "adts" {
			kind, ri := int(b[i+2]>>6)+1, int(b[i+2]>>2&15)
			asc := []byte{byte(kind<<3 | ri>>1), byte(ri<<7 | ch<<3)}
			setAAC(t, asc)
			t.kind = "adts"
			return true
		}
		if (t.kind == "ac3" || t.kind == "eac3") && i+n <= len(b) {
			t.config, t.kind = dolbySetup(b[i:i+n]), "ac3"
			t.Codec, t.Name = "ac-3", "AC-3"
			var s ac3.SyncInfo
			if ac3.ParseSyncInfo(b[i:], &s) == nil && b[i+5]>>3 > 10 {
				t.kind, t.Codec, t.Name = "eac3", "ec-3", "E-AC-3"
			}
			if h := new(ac3.Header); ac3.ParseHeader(b[i:i+n], h) == nil {
				ch = len(h.Layout())
			}
		}
		if ch > 0 {
			t.Ch = ch
		}
		t.Rate, t.frame = rate, ticks(int64(samples), int64(rate))
		return true
	}
	return false
}

// dolbySetup is the box MP4 wants beside AC-3 (dac3) and E-AC-3 (dec3), made from a frame.
func dolbySetup(b []byte) []byte {
	if len(b) < 8 {
		return nil
	}
	r := bitReader{b: b, at: 32}
	if b[5]>>3 <= 10 {
		fscod, frmsize := r.take(2), r.take(6)
		bsid, bsmod, acmod := r.take(5), r.take(3), r.take(3)
		if acmod&1 != 0 && acmod != 1 {
			r.skip(2)
		}
		if acmod&4 != 0 {
			r.skip(2)
		}
		if acmod == 2 {
			r.skip(2)
		}
		v := fscod<<22 | bsid<<17 | bsmod<<14 | acmod<<11 | r.take(1)<<10 | frmsize>>1<<5
		return []byte{byte(v >> 16), byte(v >> 8), byte(v)}
	}
	r.at = 16
	r.skip(5)
	size := r.take(11)
	fscod := r.take(2)
	r.skip(2)
	acmod, lfe, bsid := r.take(3), r.take(1), r.take(5)
	rate := (size + 1) * 2 * 8 * 48000 / 1536 / 1000
	v := uint64(rate)<<27 | uint64(fscod)<<22 | uint64(bsid)<<17 | uint64(acmod)<<9 | uint64(lfe)<<8
	return []byte{byte(v >> 32), byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

// cutter makes frames out of runs of sound that begin and end anywhere.
type cutter struct {
	t    *Track
	kind string
	left []byte
	at   time.Duration
}

func newCutter(t *Track) *cutter { return &cutter{t: t, kind: t.kind, at: noTime} }

// add takes the next run, which begins at pts.
func (c *cutter) add(pts time.Duration, b []byte) (out []frame) {
	if pts != noTime && (c.at == noTime || len(c.left) == 0 || (pts-c.at).Abs() > 300*time.Millisecond) {
		if c.at = pts; len(c.left) > 0 && c.t.frame > 0 {
			c.at -= c.t.frame / 2
		}
	}
	c.left = append(c.left, b...)
	i := 0
	for i+8 < len(c.left) {
		n, samples, rate, _ := soundFrame(c.kind, c.left[i:])
		if n == 0 {
			i++
			continue
		}
		if i+n > len(c.left) {
			break
		}
		if i+n+8 <= len(c.left) {
			if m, _, _, _ := soundFrame(c.kind, c.left[i+n:]); m == 0 {
				i++
				continue
			}
		}
		dur, data := ticks(int64(samples), int64(rate)), bytes.Clone(c.left[i:i+n])
		if c.kind == "adts" {
			head := 7
			if data[1]&1 == 0 {
				head = 9
			}
			data = data[min(head, len(data)):]
		}
		out = append(out, frame{t: c.t, pts: c.at, dts: c.at, dur: dur, key: true, data: data})
		c.at += dur
		i += n
	}
	if c.left = c.left[i:]; len(c.left) > 1<<20 {
		c.left = nil
	}
	return out
}
