// Package media reads films and sound as they lie in their files, so that a browser can play
// what it has decoders for whatever the file around it is: the same coded pictures and sound,
// put into short pieces of fragmented MP4. No picture is ever coded again. Sound a browser
// has no decoder for (AC-3, E-AC-3, ALAC, PCM) is decoded and sent as FLAC, which costs a
// small part of one processor.
//
// A file is a stranger's: every size in it is checked before memory is taken for it, and a
// fault in one of the readers ends in an error, never in the program.
package media

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"
)

var (
	ErrFormat  = errors.New("not a film or sound this program can read")
	ErrNothing = errors.New("there is nothing of it here")
	ErrCut     = errors.New("the end of the file is missing, and with it the list of what is in it")
)

const (
	maxFrame  = 64 << 20                // one coded picture
	maxPiece  = 192 << 20               // all of one piece
	pieceTime = 4 * time.Second         // what a piece is meant to last
	maxPieces = 40000                   // of one file
	longest   = 400 * 24 * time.Hour    // no film is longer, whatever it says
	noTime    = time.Duration(-1 << 62) // a frame that doesn't say when
)

type Kind string

const (
	Video Kind = "video"
	Audio Kind = "audio"
	Text  Kind = "text"
)

// Track is one of the pictures, sounds or texts of a file.
type Track struct {
	ID      int    `json:"id"`
	Kind    Kind   `json:"kind"`
	Codec   string `json:"codec"`           // as in the codecs= of a MIME type, "" when a browser has no word for it
	Name    string `json:"name"`            // for people: "AC-3"
	As      string `json:"as,omitempty"`    // what its sound can be sent as instead: "flac"
	Lang    string `json:"lang,omitempty"`  // as the file says it
	Title   string `json:"title,omitempty"` // likewise
	W       int    `json:"w,omitempty"`
	H       int    `json:"h,omitempty"`
	Ch      int    `json:"ch,omitempty"`
	Rate    int    `json:"rate,omitempty"`
	Default bool   `json:"default,omitempty"`

	kind   string        // the codec, in this package's words: h264, hevc, aac …
	config []byte        // the decoder's configuration, as MP4 has it
	bits   int           // of a PCM sample
	frame  time.Duration // how long one frame is, when they are all alike
	pcm    pcmForm
}

// Info is what a page needs to know before it plays a file.
type Info struct {
	Secs   float64   `json:"secs"`
	Tracks []*Track  `json:"tracks"`
	Pieces []float64 `json:"pieces"`          // where each begins, in seconds
	Loose  bool      `json:"loose,omitempty"` // where they begin is an estimate
	Turn   int       `json:"turn,omitempty"`  // how far the picture is turned clockwise
	Box    string    `json:"box"`             // the kind of file, for people: "Matroska"
}

// frame is one coded picture, bit of sound or line of text.
type frame struct {
	t        *Track
	pts, dts time.Duration
	dur      time.Duration
	key      bool
	data     []byte
}

// container is a file that was looked through. It keeps no file open: whoever reads a piece
// brings the file along.
type container interface {
	// each calls fn for the frames of piece n that want asks for, in the order of the file.
	// After the last one it goes on into the next piece for as long as more says so.
	each(r io.ReaderAt, n int, want func(*Track) bool, fn func(frame) error, more func() bool) error
}

// File is what is known about one.
type File struct {
	Info
	c    container
	size int64
}

func (f *File) Track(id int) *Track {
	for _, t := range f.Tracks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (f *File) first(k Kind) *Track {
	var got *Track
	for _, t := range f.Tracks {
		if t.Kind == k && (got == nil || t.Default && !got.Default) {
			got = t
		}
	}
	return got
}

// Exts are the endings of the files Open reads.
var Exts = map[string]bool{"mp4": true, "m4v": true, "mov": true, "qt": true, "3gp": true, "3g2": true, "mkv": true, "mka": true, "webm": true, "ts": true, "m2ts": true, "mts": true, "m2t": true,
	"avi": true, "divx": true, "flv": true, "f4v": true, "m4a": true, "m4b": true, "aif": true, "aiff": true, "aifc": true, "ac3": true, "eac3": true, "ec3": true, "wav": true}

// Open looks through a file. name only helps where the contents don't say what it is.
func Open(r io.ReaderAt, size int64, name string) (f *File, err error) {
	defer func() {
		if x := recover(); x != nil {
			f, err = nil, fmt.Errorf("%w: %v", ErrFormat, x)
		}
	}()
	head := make([]byte, 1024)
	n, _ := r.ReadAt(head, 0)
	head = head[:n]
	f = &File{size: size}
	switch at := func(i int, s string) bool { return len(head) >= i+len(s) && string(head[i:i+len(s)]) == s }; {
	case at(4, "ftyp"), at(4, "moov"), at(4, "mdat"), at(4, "wide"), at(4, "free"), at(4, "skip"), at(4, "pnot"):
		err = openMP4(f, r)
	case at(0, "\x1a\x45\xdf\xa3"):
		err = openMKV(f, r)
	case at(0, "RIFF") && at(8, "AVI "):
		err = openAVI(f, r)
	case at(0, "FLV"):
		err = openFLV(f, r)
	case at(0, "FORM") && (at(8, "AIFF") || at(8, "AIFC")):
		err = openAIFF(f, r)
	case at(0, "RIFF") && at(8, "WAVE"):
		err = openWAV(f, r)
	case at(0, "\x0b\x77"):
		err = openAC3(f, r)
	default:
		if packet, first := tsPacket(head); packet > 0 {
			err = openTS(f, r, packet, first)
		} else {
			err = ErrFormat
		}
	}
	if err != nil {
		return nil, err
	}
	if len(f.Tracks) == 0 || len(f.Pieces) == 0 {
		return nil, ErrFormat
	}
	if !(f.Secs > 0) || f.Secs > longest.Seconds() {
		f.Secs = 0
	}
	if t := f.first(Video); t != nil && t.kind == "vp9" && t.config == nil { // it says nowhere but in the pictures
		if s, err := f.Still(r, 0); err == nil {
			if c := vp9Setup(s.Data); c != nil {
				setVideo(t, "vp09", c)
			}
		}
	}
	for _, t := range f.Tracks {
		if (t.kind == "ac3" || t.kind == "eac3") && len(t.config) == 0 { // likewise
			_ = f.c.each(r, 0, func(x *Track) bool { return x == t }, func(x frame) error {
				learnSound(t, x.data)
				return ErrNothing
			}, func() bool { return false })
		}
		if t.Codec != "" && !t.packs() {
			t.Codec = ""
		}
		t.Title, t.Lang = plain(t.Title, 80), plain(t.Lang, 12)
	}
	return f, nil
}

func plain(s string, n int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "")))
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

// guard keeps a fault in a reader from being more than an error.
func guard(err *error) {
	if x := recover(); x != nil {
		*err = fmt.Errorf("%w: %v", ErrFormat, x)
	}
}

// read is n bytes at off, or an error when they aren't all there.
func read(r io.ReaderAt, off int64, n int) ([]byte, error) {
	if n < 0 || n > maxFrame || off < 0 {
		return nil, ErrFormat
	}
	b := make([]byte, n)
	if m, err := r.ReadAt(b, off); m < n {
		return nil, cmp.Or(err, io.ErrUnexpectedEOF)
	}
	return b, nil
}

// secs makes the list of where pieces begin for people's units.
func secs(ts []time.Duration) []float64 {
	out := make([]float64, len(ts))
	for i, t := range ts {
		out[i] = float64(t.Milliseconds()) / 1000
	}
	return out
}

// cuts takes every place a piece could begin and leaves those that make pieces of a good
// length. The first is always one.
func cuts(n int, at func(int) time.Duration) []int {
	var out []int
	step := pieceTime
	if n > 0 {
		if all := at(n-1) - at(0); all/maxPieces > step {
			step = all / maxPieces
		}
	}
	last := time.Duration(0)
	for i := range n {
		if t := at(i); len(out) == 0 || t >= last+step {
			out, last = append(out, i), t
		}
	}
	return out
}

// PieceAt is the piece that holds t.
func (f *File) PieceAt(t time.Duration) int {
	i, ok := slices.BinarySearch(f.Pieces, t.Seconds())
	if !ok {
		i--
	}
	return min(max(i, 0), len(f.Pieces)-1)
}

func ext(name string) string { return strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")) }
