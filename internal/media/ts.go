package media

// MPEG transport streams: recorded television, and what camcorders write (AVCHD, .mts). They
// have no list of anything, so where pieces begin is estimated from the time that is written
// into the stream here and there; the piece itself then begins at the first whole picture
// after that place.

import (
	"bufio"
	"bytes"
	"io"
	"time"
)

type ts struct {
	size   int64
	packet int64 // 188, or 192 with a time in front
	first  int64 // where the first packet begins
	step   int64
	zero   int64 // the first time in it, in 1/90000 s
	pids   map[int]*Track
	lead   int
}

// tsPacket finds the length of a packet and where the first one begins.
func tsPacket(b []byte) (packet, first int64) {
	for _, n := range []int{188, 192, 204} {
		for i := range min(n, len(b)) {
			ok := i+4*n < len(b)
			for k := 0; ok && k < 5; k++ {
				ok = b[i+k*n] == 0x47
			}
			if ok {
				return int64(n), int64(i)
			}
		}
	}
	return 0, 0
}

func openTS(f *File, r io.ReaderAt, packet, first int64) error {
	x := &ts{size: f.size, packet: packet, first: first, pids: map[int]*Track{}}
	f.Box = "MPEG transport stream"
	pmts := map[int]bool{}
	begin := map[int][]byte{}
	need := 0
	// the first megabytes say what is in it
	err := x.packets(r, first, func(pid int, start bool, b []byte, _ int64) bool {
		switch {
		case pid == 0 && start && len(pmts) == 0:
			for t := section(b, 0); len(t) >= 4; t = t[4:] {
				if t[0]|t[1] != 0 {
					pmts[int(t[2]&31)<<8|int(t[3])] = true
					break // the first programme
				}
			}
		case pmts[pid] && start && len(x.pids) == 0:
			t := section(b, 2)
			if len(t) < 4 {
				return true
			}
			n := int(t[2]&15)<<8 | int(t[3])
			for t = t[min(4+n, len(t)):]; len(t) >= 5; {
				pid, n := int(t[1]&31)<<8|int(t[2]), int(t[3]&15)<<8|int(t[4])
				if n > len(t)-5 {
					break
				}
				if tr := tsTrack(t[0], t[5:5+n]); tr != nil && len(x.pids) < 60 {
					tr.ID, tr.Default = pid, true
					x.pids[pid] = tr
					f.Tracks = append(f.Tracks, tr)
					if framed(tr.kind) || tr.kind == "h264" || tr.kind == "hevc" {
						need++
					}
				}
				t = t[5+n:]
			}
		case x.pids[pid] != nil:
			t := x.pids[pid]
			if t.frame != 0 || t.config != nil || !(framed(t.kind) || t.kind == "h264" || t.kind == "hevc") {
				return true
			}
			if b := begin[pid]; b != nil && (start || len(b) > 1<<20) { // one whole packet of it is there
				if _, _, body := pes(b); body != nil && (t.Kind == Video && setFromStream(t, body) || t.Kind == Audio && learnSound(t, body)) {
					need--
					delete(begin, pid)
					return need > 0
				}
				delete(begin, pid)
			}
			if start {
				begin[pid] = bytes.Clone(b)
			} else if begin[pid] != nil {
				begin[pid] = append(begin[pid], b...)
			}
		}
		return true
	}, 24<<20)
	if err != nil {
		return err
	}
	lead := f.first(Video)
	if lead == nil {
		lead = f.first(Audio)
	}
	if lead == nil {
		return ErrFormat
	}
	x.lead = lead.ID
	start, ok := x.timeAt(r, first)
	if !ok {
		return ErrFormat
	}
	x.zero = start
	// how long all of it is, then a place every few seconds
	last := int64(0)
	for back := int64(1 << 20); back <= 16<<20; back *= 4 {
		if t := x.lastTime(r, max(f.size-back, 0)); t >= 0 {
			last = t
			break
		}
	}
	total := time.Duration(last) * time.Second / 90000
	f.Secs = total.Seconds()
	n := int64(total / pieceTime)
	x.step = max(f.size/max(n, 1), 512<<10)
	x.step = max(x.step, f.size/600)
	x.step -= x.step % packet
	var at []time.Duration
	for off := int64(0); first+off < f.size; off += x.step {
		t := time.Duration(0)
		if off > 0 {
			v, ok := x.timeAt(r, first+off)
			if !ok {
				break
			}
			t = time.Duration(x.since(v)) * time.Second / 90000
			if t < at[len(at)-1] || t > longest { // the clock was set anew in between
				t = at[len(at)-1]
			}
		}
		at = append(at, t)
	}
	f.Pieces, f.Loose = secs(at), true
	if f.Secs < f.Pieces[len(at)-1] {
		f.Secs = f.Pieces[len(at)-1]
	}
	f.c = x
	return nil
}

// since counts from the first picture on. The clock in the stream starts anew every 26 hours,
// and the sound may begin a little earlier than the picture.
func (x *ts) since(t int64) int64 {
	v := (t - x.zero) & (1<<33 - 1)
	if v > 1<<32 {
		v -= 1 << 33
	}
	return v
}

// section is what a table that begins in b holds, without head and check sum.
func section(b []byte, skip int) []byte {
	if len(b) < 1 || int(b[0])+9 > len(b) {
		return nil
	}
	b = b[1+int(b[0]):]
	n := int(b[1]&15)<<8 | int(b[2])
	b = b[:min(3+n, len(b))]
	if len(b) < 8+4 {
		return nil
	}
	if skip == 2 {
		return b[8 : len(b)-4]
	}
	return b[8 : len(b)-4]
}

func tsTrack(kind byte, more []byte) *Track {
	t := &Track{Kind: Audio}
	for d := more; len(d) >= 2 && int(d[1]) <= len(d)-2; d = d[2+int(d[1]):] {
		v := d[2 : 2+int(d[1])]
		switch d[0] {
		case 0x0a:
			if len(v) >= 3 {
				t.Lang = string(v[:3])
			}
		case 0x05:
			if s := string(v); len(v) >= 4 && kind == 6 {
				kind = map[string]byte{"AC-3": 0x81, "EAC3": 0x87, "HEVC": 0x24, "DTS1": 0x82, "DTS2": 0x82, "DTS3": 0x82}[s[:4]]
			}
		case 0x6a:
			kind = 0x81
		case 0x7a:
			kind = 0x87
		case 0x7b:
			kind = 0x82
		}
	}
	switch kind {
	case 0x1b:
		t.Kind = Video
		setVideo(t, "avc1", nil)
	case 0x24:
		t.Kind = Video
		setVideo(t, "hvc1", nil)
	case 0x01:
		t.Kind = Video
		setVideo(t, "mpg1", nil)
	case 0x02:
		t.Kind = Video
		setVideo(t, "mpg2", nil)
	case 0x10:
		t.Kind = Video
		setVideo(t, "mp4v", nil)
	case 0xea:
		t.Kind = Video
		setVideo(t, "wvc1", nil)
	case 0x03, 0x04:
		setWave(t, 0x50, 0, nil)
	case 0x0f:
		t.kind, t.Name = "adts", "AAC"
	case 0x11:
		t.kind, t.Name = "other", "AAC (LATM)"
	case 0x81:
		setWave(t, 0x2000, 0, nil)
	case 0x84, 0x87, 0xa1:
		setWave(t, 0x2002, 0, nil)
	case 0x82, 0x85, 0x86, 0x8a:
		setWave(t, 0x2001, 0, nil)
	case 0x83:
		t.kind, t.Name = "truehd", "Dolby TrueHD"
	default:
		return nil
	}
	return t
}

// packets calls fn with what each packet from off on carries, until it says no or limit
// bytes went by.
func (x *ts) packets(r io.ReaderAt, off int64, fn func(pid int, start bool, b []byte, at int64) bool, limit int64) error {
	off = x.first + (off-x.first)/x.packet*x.packet
	in := bufio.NewReaderSize(io.NewSectionReader(r, off, min(x.size-off, limit)), 192*1024)
	b := make([]byte, 188)
	gap := int(x.packet - 188)
	for ; ; off += x.packet {
		if _, err := io.ReadFull(in, b); err != nil {
			return nil
		}
		if gap > 0 {
			_, _ = in.Discard(gap)
		}
		for b[0] != 0x47 { // bytes were lost: the next place that looks like a beginning
			i := bytes.IndexByte(b[1:], 0x47) + 1
			if i == 0 {
				i = 188
			}
			copy(b, b[i:])
			if _, err := io.ReadFull(in, b[188-i:]); err != nil {
				return nil
			}
			off += int64(i)
		}
		if b[1]&0x80 != 0 || b[3]&0xc0 != 0 { // damaged, or for paying viewers only
			continue
		}
		body := b[4:]
		switch b[3] >> 4 & 3 {
		case 0, 2:
			continue
		case 3:
			if int(body[0]) >= len(body) {
				continue
			}
			body = body[1+int(body[0]):]
		}
		if !fn(int(b[1]&31)<<8|int(b[2]), b[1]&0x40 != 0, body, off) {
			return nil
		}
	}
}

// pes takes the head off a packet of the stream: when it is shown and decoded, or -1.
func pes(b []byte) (pts, dts int64, body []byte) {
	if len(b) < 9 || b[0] != 0 || b[1] != 0 || b[2] != 1 {
		return -1, -1, nil
	}
	stamp := func(b []byte) int64 {
		return int64(b[0]>>1&7)<<30 | int64(b[1])<<22 | int64(b[2]>>1)<<15 | int64(b[3])<<7 | int64(b[4]>>1)
	}
	pts, dts = -1, -1
	if b[7]&0x80 != 0 && len(b) >= 14 {
		pts = stamp(b[9:])
		if dts = pts; b[7]&0x40 != 0 && len(b) >= 19 {
			dts = stamp(b[14:])
		}
	}
	return pts, dts, b[min(9+int(b[8]), len(b)):]
}

// timeAt is the first time written at or after off.
func (x *ts) timeAt(r io.ReaderAt, off int64) (t int64, ok bool) {
	_ = x.packets(r, off, func(pid int, start bool, b []byte, _ int64) bool {
		if start && pid == x.lead {
			if p, _, _ := pes(b); p >= 0 {
				t, ok = p, true
			}
		}
		return !ok
	}, 8<<20)
	return
}

func (x *ts) lastTime(r io.ReaderAt, off int64) int64 {
	t := int64(-1)
	_ = x.packets(r, off, func(pid int, start bool, b []byte, _ int64) bool {
		if start && pid == x.lead {
			if p, _, _ := pes(b); p >= 0 {
				t = max(t, x.since(p))
			}
		}
		return true
	}, 1<<40)
	return t
}

func (x *ts) each(r io.ReaderAt, n int, want func(*Track) bool, fn func(frame) error, more func() bool) (err error) {
	defer guard(&err)
	from := x.first + int64(n)*x.step
	if n < 0 || from >= x.size {
		return ErrNothing
	}
	to := from + x.step
	lead := x.pids[x.lead]
	type part struct {
		b    []byte // what came of the packet that is on its way
		mine bool   // it began in this piece
		cut  *cutter
	}
	parts := map[int]*part{}
	begun, past, total := n == 0, false, 0
	var fail error
	var late []frame // of the next piece, for a decoder that has to warm up
	give := func(f frame) bool {
		if total += len(f.data); total > maxPiece && !past {
			fail = ErrFormat
		} else {
			fail = fn(f)
		}
		return fail == nil
	}
	// a packet is whole when the next one begins
	done := func(pid int, p *part) bool {
		pts, dts, body := pes(p.b)
		mine := p.mine
		p.b = nil
		t := x.pids[pid]
		if body == nil || !want(t) || !mine && !past {
			return true
		}
		at, dat := noTime, noTime
		if pts >= 0 {
			at, dat = time.Duration(x.since(pts))*time.Second/90000, time.Duration(x.since(dts))*time.Second/90000
		}
		if t.Kind == Video {
			f := frame{t: t, pts: at, dts: dat, key: true, data: body}
			if t.kind == "h264" || t.kind == "hevc" {
				f.key, f.data = t.isKey(body), lengths(body, t.kind)
			}
			return !mine || at == noTime || len(f.data) == 0 || give(f)
		}
		out := []frame{{t: t, pts: at, dts: dat, key: true, data: body}}
		had := false
		if framed(t.kind) {
			if p.cut == nil {
				p.cut = newCutter(t)
			}
			had = len(p.cut.left) > 0
			out = p.cut.add(at, body)
		}
		for i, f := range out {
			if !mine && !(had && i == 0) { // only the end of its last frame is of this piece
				late = append(late, f)
			} else if !give(f) {
				return false
			}
		}
		return true
	}
	owed := func() bool { // something of this piece is still on its way
		for pid, p := range parts {
			if want(x.pids[pid]) && (p.b != nil && p.mine || p.cut != nil && len(p.cut.left) > 0 && len(late) == 0) {
				return true
			}
		}
		return false
	}
	err = x.packets(r, from, func(pid int, start bool, b []byte, at int64) bool {
		t := x.pids[pid]
		if t == nil {
			return true
		}
		p := parts[pid]
		if p == nil {
			p = &part{}
			parts[pid] = p
		}
		if !start {
			if p.b != nil && len(p.b) < maxFrame {
				p.b = append(p.b, b...)
			}
			return true
		}
		if p.b != nil && !done(pid, p) {
			return false
		}
		if pid == x.lead && !past && (!begun || at >= to) {
			_, _, body := pes(b)
			if lead.kind != "h264" && lead.kind != "hevc" || body != nil && lead.isKey(body) {
				begun, past = true, at >= to
			}
		}
		if past && (at > to+32<<20 || !owed()) {
			for {
				if !more() {
					return false
				}
				if len(late) == 0 {
					break
				}
				if fail = fn(late[0]); fail != nil {
					return false
				}
				late = late[1:]
			}
		}
		p.b, p.mine = append(make([]byte, 0, 4096), b...), begun && !past
		return true
	}, 1<<50)
	if err != nil || fail != nil {
		return cmpErr(fail, err)
	}
	if !past { // the end of the file
		for pid, p := range parts {
			if p.b != nil && !done(pid, p) {
				return fail
			}
		}
	}
	return nil
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
