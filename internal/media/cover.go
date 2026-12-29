package media

import (
	"bytes"
	"encoding/binary"
	"io"
)

const maxCover = 32 << 20

// Cover is the picture a sound file carries, or nil.
func Cover(r io.ReaderAt, size int64) (b []byte) {
	defer func() {
		if recover() != nil {
			b = nil
		}
	}()
	var h [12]byte
	_, _ = r.ReadAt(h[:], 0)
	switch {
	case string(h[:3]) == "ID3":
		n := syncSafe(h[6:])
		if n > maxCover || n > int(size) {
			return nil
		}
		b, err := read(r, 10, n)
		if err != nil {
			return nil
		}
		if c := id3Cover(b, h[3], h[5]); c != nil {
			return c
		}
		return Cover(io.NewSectionReader(r, int64(10+n), size-int64(10+n)), size-int64(10+n)) // a FLAC may have one in front
	case string(h[:4]) == "fLaC":
		for at := int64(4); at+4 < size; {
			if n, _ := r.ReadAt(h[:4], at); n < 4 {
				return nil
			}
			n := int(h[1])<<16 | int(h[2])<<8 | int(h[3])
			if h[0]&127 == 6 {
				b, err := read(r, at+4, n)
				if err != nil {
					return nil
				}
				return flacPicture(b)
			}
			if h[0]&128 != 0 {
				return nil
			}
			at += 4 + int64(n)
		}
	case string(h[4:8]) == "ftyp":
		boxes(findMoov(r, size), func(k string, x []byte) bool {
			switch k {
			case "udta", "ilst", "covr":
				return true
			case "meta":
				if len(x) > 4 {
					boxes(x[4:], func(k string, x []byte) bool {
						if k == "data" && len(x) > 8 && b == nil {
							b = x[8:]
						}
						return k == "ilst" || k == "covr"
					})
				}
			}
			return false
		})
	}
	return
}

func syncSafe(b []byte) int {
	return int(b[0]&127)<<21 | int(b[1]&127)<<14 | int(b[2]&127)<<7 | int(b[3]&127)
}

func id3Cover(b []byte, version, flags byte) (best []byte) {
	if flags&0x80 != 0 && version < 4 {
		b = bytes.ReplaceAll(b, []byte{0xff, 0}, []byte{0xff})
	}
	if flags&0x40 != 0 && len(b) > 4 { // more head
		n := int(binary.BigEndian.Uint32(b)) + 4
		if version == 4 {
			n = syncSafe(b)
		}
		b = b[min(max(n, 0), len(b)):]
	}
	for len(b) > 10 && b[0] != 0 {
		id, head, n := string(b[:4]), 10, int(binary.BigEndian.Uint32(b[4:]))
		if version == 2 {
			id, head, n = string(b[:3]), 6, int(b[3])<<16|int(b[4])<<8|int(b[5])
		} else if version == 4 {
			n = syncSafe(b[4:])
		}
		if n <= 0 || n > len(b)-head {
			return
		}
		x := b[head : head+n]
		if id == "APIC" || id == "PIC" {
			enc := x[0]
			p := x[1:]
			if id == "PIC" {
				p = p[min(3, len(p)):]
			} else if i := bytes.IndexByte(p, 0); i >= 0 {
				p = p[i+1:]
			}
			if len(p) > 1 {
				kind := p[0]
				p = p[1:]
				if enc == 1 || enc == 2 {
					for i := 0; i+1 < len(p); i += 2 {
						if p[i] == 0 && p[i+1] == 0 {
							p = p[i+2:]
							break
						}
					}
				} else if i := bytes.IndexByte(p, 0); i >= 0 {
					p = p[i+1:]
				}
				if best == nil || kind == 3 {
					best = p
				}
			}
		}
		b = b[head+n:]
	}
	return
}

func flacPicture(b []byte) []byte {
	if len(b) < 8 {
		return nil
	}
	n := int(binary.BigEndian.Uint32(b[4:]))
	b = b[8:]
	if n > len(b)-4 {
		return nil
	}
	b = b[n:]
	n = int(binary.BigEndian.Uint32(b))
	if b = b[4:]; n > len(b)-20 {
		return nil
	}
	b = b[n+16:]
	n = int(binary.BigEndian.Uint32(b))
	if b = b[4:]; n > len(b) {
		return nil
	}
	return b[:n]
}
