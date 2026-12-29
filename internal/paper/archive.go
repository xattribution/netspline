package paper

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"encoding/binary"
	"io"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ulikunitz/xz"
	"github.com/ulikunitz/xz/lzma"
	"golang.org/x/text/encoding/charmap"
)

const (
	maxWalk = 2 << 30          // of an archive that has to be unpacked to be listed
	maxLook = 20 * time.Second // and for how long

	maxParts = 1 << 20 // of what a 7z counts
)

func (p *Paper) item(x Item) {
	x.Name = strings.TrimPrefix(clean(strings.ReplaceAll(x.Name, "\\", "/")), "./")
	x.Dir = x.Dir || strings.HasSuffix(x.Name, "/")
	if x.Name = strings.Trim(x.Name, "/"); x.Name == "" {
		return
	}
	if x.Size < 0 {
		x.Size = 0
	}
	if !x.Dir {
		p.Count++
		p.Size += x.Size
	}
	if len(p.Items) < maxItems {
		p.Items = append(p.Items, x)
	} else {
		p.More = true
	}
}

func (p *Paper) zip(z *zip.Reader) {
	p.Kind, p.Items = "archive", []Item{}
	for _, f := range z.File {
		name := f.Name
		if f.NonUTF8 && !utf8.ValidString(name) {
			name, _ = charmap.CodePage437.NewDecoder().String(name)
		}
		x := Item{Name: name, Size: int64(min(f.UncompressedSize64, 1<<62)), Dir: f.FileInfo().IsDir()}
		if y := f.Modified.Year(); y > 1980 && y < 2200 {
			x.Time = f.Modified.Unix()
		}
		p.item(x)
	}
}

func (p *Paper) tar(r io.ReaderAt, size int64, e string) error {
	p.Kind, p.Items = "archive", []Item{}
	in := io.Reader(bufio.NewReaderSize(io.NewSectionReader(r, 0, size), 256<<10))
	head := make([]byte, 6)
	_, _ = r.ReadAt(head, 0)
	packed := true
	var err error
	switch {
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		in, err = gzip.NewReader(in)
	case bytes.HasPrefix(head, []byte("BZh")):
		in = bzip2.NewReader(in)
	case string(head) == "\xfd7zXZ\x00":
		in, err = xz.ReaderConfig{DictCap: 64 << 20}.NewReader(in)
	default:
		if packed = false; e != "tar" {
			return ErrKind
		}
	}
	if err != nil {
		return err
	}
	if packed {
		in = bufio.NewReaderSize(io.LimitReader(until{in, time.Now().Add(maxLook)}, maxWalk), 64<<10)
		if b, _ := in.(*bufio.Reader).Peek(512); len(b) < 512 || string(b[257:262]) != "ustar" {
			return ErrKind // one packed file and no archive
		}
	}
	t := tar.NewReader(in)
	if !packed { // what isn't asked for is jumped over instead of read
		t = tar.NewReader(io.NewSectionReader(r, 0, size))
	}
	for {
		h, err := t.Next()
		if err != nil {
			if err != io.EOF {
				if p.More = true; len(p.Items) == 0 {
					return err
				}
			}
			return nil
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeSymlink && h.Typeflag != tar.TypeLink {
			continue
		}
		p.item(Item{Name: h.Name, Size: h.Size, Time: max(h.ModTime.Unix(), 0), Dir: h.Typeflag == tar.TypeDir})
		if p.More {
			return nil
		}
	}
}

// until reads for as long as there is time.
type until struct {
	r io.Reader
	t time.Time
}

func (u until) Read(b []byte) (int, error) {
	if time.Now().After(u.t) {
		return 0, io.ErrUnexpectedEOF
	}
	return u.r.Read(b)
}

// ---- 7z: only its table of contents, which may be packed itself ----

type sevens struct {
	b   []byte
	bad bool
	all int // things it says there are
}

func (s *sevens) byte() byte {
	if len(s.b) == 0 {
		s.bad = true
		return 0
	}
	c := s.b[0]
	s.b = s.b[1:]
	return c
}

func (s *sevens) take(n uint64) []byte {
	if n > uint64(len(s.b)) {
		s.bad = true
		s.b = nil
		return nil
	}
	b := s.b[:n]
	s.b = s.b[n:]
	return b
}

func (s *sevens) num() uint64 {
	c := s.byte()
	v := uint64(0)
	for i, m := 0, byte(0x80); i < 8; i, m = i+1, m>>1 {
		if c&m == 0 {
			return v | uint64(c&(m-1))<<(8*i)
		}
		v |= uint64(s.byte()) << (8 * i)
	}
	return v
}

func (s *sevens) count() int {
	n := s.num()
	if n > maxParts || s.bad {
		s.bad = true
		return 0
	}
	if s.all += int(n); s.all > 8*maxParts { // each a number that is small, and together more than there is memory
		s.bad = true
		return 0
	}
	return int(n)
}

func (s *sevens) bits(n int) []bool {
	out := make([]bool, n)
	c, m := byte(0), byte(0)
	for i := range out {
		if m == 0 {
			c, m = s.byte(), 0x80
		}
		out[i] = c&m != 0
		m >>= 1
	}
	return out
}

func (s *sevens) maybe(n int) []bool {
	if s.byte() == 0 {
		return s.bits(n)
	}
	out := make([]bool, n)
	for i := range out {
		out[i] = true
	}
	return out
}

type coder struct {
	id    string
	props []byte
	outs  int
}

type packed struct {
	at     uint64
	sizes  []uint64
	coders [][]coder  // of each folder
	unpack [][]uint64 // likewise
	files  []uint64
}

func (s *sevens) streams() (p packed) {
	digests := func(n int) {
		for _, on := range s.maybe(n) {
			if on {
				s.take(4)
			}
		}
	}
	per := []int{}
	for !s.bad {
		switch s.byte() {
		case 0:
			if p.files == nil {
				for _, u := range p.unpack {
					p.files = append(p.files, last(u))
				}
			}
			return
		case 6: // where the packed streams are
			p.at = s.num()
			n := s.count()
			for !s.bad {
				k := s.byte()
				if k == 0 {
					break
				} else if k == 9 {
					for range n {
						p.sizes = append(p.sizes, s.num())
					}
				} else if k == 10 {
					digests(n)
				}
			}
		case 7: // how they were packed
			if s.byte() != 11 {
				s.bad = true
				return
			}
			n := s.count()
			if s.byte() != 0 {
				s.bad = true
				return
			}
			for range n {
				if s.bad {
					return
				}
				var cs []coder
				ins, outs := 0, 0
				for range min(s.count(), 32) {
					f := s.byte()
					c := coder{id: string(s.take(uint64(f & 15))), outs: 1}
					in := 1
					if f&16 != 0 {
						in, c.outs = s.count(), s.count()
					}
					if f&32 != 0 {
						c.props = s.take(s.num())
					}
					ins, outs = ins+in, outs+c.outs
					cs = append(cs, c)
				}
				for range outs - 1 {
					s.num()
					s.num()
				}
				if k := ins - (outs - 1); k > 1 {
					for range k {
						s.num()
					}
				}
				p.coders = append(p.coders, cs)
			}
			for !s.bad {
				k := s.byte()
				if k == 0 {
					break
				} else if k == 12 {
					for _, cs := range p.coders {
						if s.all++; s.bad || s.all > 8*maxParts {
							s.bad = true
							return
						}
						var u []uint64
						for _, c := range cs {
							for range c.outs {
								u = append(u, s.num())
							}
						}
						p.unpack = append(p.unpack, u)
					}
				} else if k == 10 {
					digests(n)
				}
			}
		case 8: // how each folds out into files
			for range p.coders {
				per = append(per, 1)
			}
			for !s.bad {
				k := s.byte()
				if k == 0 {
					break
				} else if k == 13 {
					for i := range per {
						per[i] = s.count()
					}
				} else if k == 9 {
					for i, n := range per {
						if s.all += n; s.bad || s.all > 8*maxParts {
							s.bad = true
							return
						}
						left := uint64(0)
						if i < len(p.unpack) {
							left = last(p.unpack[i])
						}
						for range n - 1 {
							v := s.num()
							p.files = append(p.files, v)
							left -= min(v, left)
						}
						if n > 0 {
							p.files = append(p.files, left)
						}
					}
				} else if k == 10 {
					n := 0
					for _, v := range per {
						n += v
					}
					digests(n)
				}
			}
			if p.files == nil {
				for i, u := range p.unpack {
					if i < len(per) && per[i] > 0 {
						p.files = append(p.files, last(u))
					}
				}
			}
		default:
			s.bad = true
		}
	}
	return
}

func last(u []uint64) uint64 {
	if len(u) == 0 {
		return 0
	}
	return u[len(u)-1]
}

func (p *Paper) sevenZip(r io.ReaderAt, size int64) error {
	p.Kind, p.Items = "archive", []Item{}
	var h [32]byte
	if n, _ := r.ReadAt(h[:], 0); n < 32 || string(h[:6]) != "7z\xbc\xaf\x27\x1c" {
		return ErrKind
	}
	at, n := binary.LittleEndian.Uint64(h[12:]), binary.LittleEndian.Uint64(h[20:])
	if n == 0 {
		return nil
	}
	if n > 64<<20 || at > uint64(size) || at+n+32 > uint64(size) {
		return ErrKind
	}
	b := make([]byte, n)
	if _, err := r.ReadAt(b, int64(at)+32); err != nil {
		return err
	}
	for range 4 {
		s := &sevens{b: b}
		switch s.byte() {
		case 1:
			return p.sevenList(s)
		case 23:
			k := s.streams()
			if s.bad || len(k.coders) != 1 || len(k.sizes) == 0 || len(k.unpack) != 1 {
				return ErrKind
			}
			out := last(k.unpack[0])
			if out > 64<<20 {
				return ErrKind
			}
			c := k.coders[0][len(k.coders[0])-1]
			src := io.NewSectionReader(r, int64(k.at)+32, int64(min(k.sizes[0], 1<<40)))
			var in io.Reader
			var err error
			switch c.id {
			case "\x00":
				in = src
			case "\x03\x01\x01":
				if len(c.props) != 5 {
					return ErrKind
				}
				head := binary.LittleEndian.AppendUint64(bytes.Clone(c.props), out)
				if binary.LittleEndian.Uint32(head[1:]) > 64<<20 {
					binary.LittleEndian.PutUint32(head[1:], 64<<20)
				}
				in, err = lzma.NewReader(bufio.NewReader(io.MultiReader(bytes.NewReader(head), src)))
			case "\x21":
				in, err = lzma.Reader2Config{DictCap: 16 << 20}.NewReader2(bufio.NewReader(src))
			case "\x06\xf1\x07\x01":
				return ErrLocked
			default:
				return ErrKind
			}
			if err != nil {
				return err
			}
			b = make([]byte, out)
			if _, err := io.ReadFull(in, b); err != nil {
				return err
			}
		default:
			return ErrKind
		}
	}
	return ErrKind
}

func (p *Paper) sevenList(s *sevens) error {
	var k packed
	for !s.bad {
		switch s.byte() {
		case 0:
			return nil
		case 2: // about the archive
			for !s.bad && s.byte() != 0 {
				s.take(s.num())
			}
		case 3:
			s.streams()
		case 4:
			k = s.streams()
		case 5:
			n := s.count()
			names, empty, file := make([]string, n), make([]bool, n), []bool(nil)
			times := make([]int64, n)
			for !s.bad {
				t := s.byte()
				if t == 0 {
					break
				}
				x := &sevens{b: s.take(s.num())}
				switch t {
				case 14:
					empty = x.bits(n)
				case 15:
					k := 0
					for _, e := range empty {
						if e {
							k++
						}
					}
					file = x.bits(k)
				case 17:
					if x.byte() != 0 {
						return ErrKind
					}
					for i := range names {
						var u []uint16
						for len(x.b) >= 2 {
							c := binary.LittleEndian.Uint16(x.take(2))
							if c == 0 {
								break
							}
							u = append(u, c)
						}
						names[i] = string(utf16.Decode(u))
					}
				case 20:
					on := x.maybe(n)
					x.byte()
					for i := range on {
						if on[i] {
							if b := x.take(8); b != nil {
								times[i] = int64(binary.LittleEndian.Uint64(b)/10_000_000) - 11644473600
							}
						}
					}
				}
			}
			next, e := 0, 0
			for i, name := range names {
				x := Item{Name: name, Time: max(times[i], 0)}
				if empty[i] {
					x.Dir = e >= len(file) || !file[e]
					e++
				} else if next < len(k.files) {
					x.Size = int64(min(k.files[next], 1<<62))
					next++
				}
				p.item(x)
			}
			return nil
		}
	}
	return ErrKind
}

// ---- RAR, both kinds: the heads of its files, one after the other ----

func (p *Paper) rar(r io.ReaderAt, size int64) error {
	p.Kind, p.Items = "archive", []Item{}
	var h [8]byte
	_, _ = r.ReadAt(h[:], 0)
	if string(h[:7]) == "Rar!\x1a\x07\x00" {
		return p.rar4(r, size)
	} else if string(h[:]) != "Rar!\x1a\x07\x01\x00" {
		return ErrKind
	}
	b := make([]byte, 70000)
	for at, n := int64(8), 0; at < size && n < 1<<20; n++ {
		m, _ := r.ReadAt(b[:64], at)
		if m < 8 {
			break
		}
		x := rar5{b: b[4:m]}
		full := len(x.b)
		hs := x.num()
		start := int64(4 + full - len(x.b))
		if hs == 0 || hs > 2<<20 || x.bad {
			break
		}
		end := at + start + int64(hs)
		m, _ = r.ReadAt(b[:min(int64(len(b)), start+int64(hs))], at)
		x = rar5{b: b[min(start, int64(m)):m]}
		kind, flags := x.num(), x.num()
		var data uint64
		if flags&1 != 0 {
			x.num()
		}
		if flags&2 != 0 {
			data = x.num()
		}
		switch kind {
		case 4:
			return ErrLocked
		case 5:
			return nil
		case 2:
			ff, un := x.num(), x.num()
			x.num()
			it := Item{Size: int64(min(un, 1<<62)), Dir: ff&1 != 0}
			if ff&2 != 0 {
				if t := x.take(4); t != nil {
					it.Time = int64(binary.LittleEndian.Uint32(t))
				}
			}
			if ff&4 != 0 {
				x.take(4)
			}
			x.num()
			x.num()
			if it.Name = string(x.take(x.num())); !x.bad && flags&8 == 0 { // the rest of one from the part before was listed there
				p.item(it)
			}
		}
		if data > uint64(size) {
			p.More = true
			break
		}
		at = end + int64(data)
	}
	return nil
}

type rar5 struct {
	b   []byte
	bad bool
}

func (x *rar5) num() (v uint64) {
	for i := 0; i < 10; i++ {
		if len(x.b) == 0 {
			break
		}
		c := x.b[0]
		x.b = x.b[1:]
		if v |= uint64(c&127) << (7 * i); c < 128 {
			return v
		}
	}
	x.bad = true
	return 0
}

func (x *rar5) take(n uint64) []byte {
	if n > uint64(len(x.b)) {
		x.bad = true
		return nil
	}
	b := x.b[:n]
	x.b = x.b[n:]
	return b
}

func (p *Paper) rar4(r io.ReaderAt, size int64) error {
	b := make([]byte, 1<<16)
	for at, n := int64(7), 0; at < size && n < 1<<20; n++ {
		m, _ := r.ReadAt(b[:7], at)
		if m < 7 {
			break
		}
		kind, flags, hs := b[2], binary.LittleEndian.Uint16(b[3:]), int64(binary.LittleEndian.Uint16(b[5:]))
		if hs < 7 {
			break
		}
		if m, _ := r.ReadAt(b[:hs], at); int64(m) < hs {
			break
		}
		data := int64(0)
		switch kind {
		case 0x73:
			if flags&0x80 != 0 {
				return ErrLocked
			}
		case 0x7b:
			return nil
		case 0x74, 0x7a:
			if hs < 32 {
				return ErrKind
			}
			data = int64(binary.LittleEndian.Uint32(b[7:]))
			un, name := int64(binary.LittleEndian.Uint32(b[11:])), 32
			if flags&0x100 != 0 && hs >= 40 {
				data |= int64(binary.LittleEndian.Uint32(b[32:])&0x7fffffff) << 32
				un |= int64(binary.LittleEndian.Uint32(b[36:])&0x7fffffff) << 32
				name = 40
			}
			if kind == 0x74 && flags&1 == 0 {
				s := b[name:min(int64(name)+int64(binary.LittleEndian.Uint16(b[26:])), hs)]
				if i := bytes.IndexByte(s, 0); i >= 0 {
					s = s[:i]
				}
				d := binary.LittleEndian.Uint32(b[20:])
				t := time.Date(1980+int(d>>25), time.Month(d>>21&15), int(d>>16&31), int(d>>11&31), int(d>>5&63), int(d&31)*2, 0, time.UTC)
				p.item(Item{Name: string(s), Size: un, Time: max(t.Unix(), 0), Dir: flags&0xe0 == 0xe0})
			}
		default:
			if flags&0x8000 != 0 && hs >= 11 {
				data = int64(binary.LittleEndian.Uint32(b[7:]))
			}
		}
		at += hs + data
	}
	return nil
}
