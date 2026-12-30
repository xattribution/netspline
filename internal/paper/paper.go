// Package paper reads what stands in documents, books and tables, and what lies in archives,
// so that a page can show it. What comes out is words, a few marks (bold, a heading, a list)
// and the names of pictures: nothing in it can run or load anything, whatever the file holds.
// It is for reading, and doesn't look the way the program that made the file shows it.
package paper

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
	"unicode"

	"netspline/internal/picture"
)

var ErrKind = errors.New("this kind of document can't be shown here")
var ErrLocked = errors.New("the document is protected with a password")

const (
	maxPart  = 96 << 20 // of one file inside another, unpacked
	maxWords = 4 << 20  // bytes of text in an answer
	maxRuns  = 80000
	maxRows  = 2000 // of one table at a time
	maxCells = 200
	maxItems = 10000 // of an archive

	maxAll   = 256 << 20 // of everything that is unpacked for one document
	maxCell  = 32 << 10  // of the words in one cell; no program writes more
	maxField = 1 << 20   // cells of all its tables together
	maxTime  = 20 * time.Second
)

// Run is a piece of text that looks the same from end to end.
type Run struct {
	S string `json:"s"`
	B bool   `json:"b,omitempty"`
	I bool   `json:"i,omitempty"`
	U bool   `json:"u,omitempty"`
	C bool   `json:"c,omitempty"` // as code
	A string `json:"a,omitempty"` // where it leads, http and https only
}

// Block is a paragraph or what stands in the place of one.
type Block struct {
	K    string     `json:"k"` // p, h, li, quote, pre, img, table, hr
	N    int        `json:"n,omitempty"`
	T    []Run      `json:"t,omitempty"`
	Src  string     `json:"src,omitempty"` // of a picture in the file
	Rows [][]string `json:"rows,omitempty"`
}

// Part is a chapter, a slide or a table with a name.
type Part struct {
	Name   string     `json:"name,omitempty"`
	Blocks []Block    `json:"blocks,omitempty"`
	Rows   [][]string `json:"rows,omitempty"`
	More   bool       `json:"more,omitempty"` // it goes on
}

// Item is one file in an archive.
type Item struct {
	Name string `json:"n"`
	Size int64  `json:"s"`
	Time int64  `json:"t,omitempty"`
	Dir  bool   `json:"d,omitempty"`
}

type Paper struct {
	Kind  string `json:"kind"` // text, slides, sheets, archive
	Title string `json:"title,omitempty"`
	By    string `json:"by,omitempty"`
	Parts []Part `json:"parts,omitempty"`
	Items []Item `json:"items,omitempty"`
	Count int    `json:"count,omitempty"` // files in an archive
	Size  int64  `json:"size,omitempty"`  // of all of them
	More  bool   `json:"more,omitempty"`

	words, runs, cells int

	files  map[string]*zip.File // in small letters
	opened int64
	until  time.Time
	short  bool // a table was cut, and the rest goes on
}

// Exts are the endings of what Read reads.
var Exts = map[string]bool{"docx": true, "docm": true, "dotx": true, "odt": true, "rtf": true, "epub": true, "xlsx": true, "xlsm": true, "ods": true, "pptx": true, "ppsx": true, "odp": true,
	"zip": true, "cbz": true, "jar": true, "apk": true, "ipa": true, "tar": true, "tgz": true, "gz": true, "tbz": true, "tbz2": true, "bz2": true, "txz": true, "xz": true, "zst": false, "7z": true, "rar": true}

func ext(name string) string { return strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")) }

// Read reads the file called name.
func Read(r io.ReaderAt, size int64, name string) (p *Paper, err error) {
	defer func() {
		if x := recover(); x != nil {
			p, err = nil, fmt.Errorf("%w: %v", ErrKind, x)
		}
	}()
	head := make([]byte, 8)
	n, _ := r.ReadAt(head, 0)
	head = head[:n]
	p = &Paper{Kind: "text", until: time.Now().Add(maxTime)}
	switch e := ext(name); {
	case string(head) == "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1":
		if e == "docx" || e == "xlsx" || e == "pptx" { // only ones with a password lie in this
			return nil, ErrLocked
		}
		return nil, ErrKind
	case strings.HasPrefix(string(head), "{\\rtf"):
		err = p.rtf(r, size)
	case e == "7z" || strings.HasPrefix(string(head), "7z\xbc\xaf"):
		err = p.sevenZip(r, size)
	case strings.HasPrefix(string(head), "Rar!"):
		err = p.rar(r, size)
	case strings.HasPrefix(string(head), "PK"):
		z, zerr := zip.NewReader(r, size)
		if zerr != nil {
			return nil, zerr
		}
		switch e {
		case "docx", "docm", "dotx":
			err = p.docx(z)
		case "xlsx", "xlsm":
			err = p.xlsx(z)
		case "pptx", "ppsx":
			err = p.pptx(z)
		case "odt", "ods", "odp":
			err = p.odf(z, e)
		case "epub":
			err = p.epub(z)
		default:
			p.zip(z)
		}
	default:
		err = p.tar(r, size, e)
	}
	if err != nil {
		return nil, err
	}
	p.Title, p.By, p.More = clean(p.Title), clean(p.By), p.More || p.short
	return p, nil
}

// Picture is a picture inside the document, as a JPEG no longer than side.
func Picture(r io.ReaderAt, size int64, name string, side int) ([]byte, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, err
	}
	for _, f := range z.File {
		if f.Name == name {
			b, err := picture.Unzip(f, 64<<20)
			if err != nil {
				return nil, err
			}
			return picture.Inner(b, side)
		}
	}
	return nil, picture.ErrNone
}

// open unpacks one file of the document. A small file can hold much, and name the same thing
// a thousand times: all of it together has a limit.
func (p *Paper) open(z *zip.Reader, name string) []byte {
	if p.files == nil {
		p.files = make(map[string]*zip.File, len(z.File))
		for _, f := range z.File {
			if k := strings.ToLower(f.Name); p.files[k] == nil {
				p.files[k] = f
			}
		}
	}
	f := p.files[strings.ToLower(name)]
	if f == nil {
		return nil
	}
	if p.opened >= maxAll || p.late() {
		p.More = true
		return nil
	}
	b, err := picture.Unzip(f, maxPart)
	if p.opened += int64(len(b)); errors.Is(err, picture.ErrLarge) {
		p.opened += maxPart
	}
	return b
}

// late says that enough time went into this document.
func (p *Paper) late() bool {
	if time.Now().After(p.until) {
		p.More = true
		return true
	}
	return false
}

// some adds s to the words of a cell, a title or the like, as far as one has room for it.
func some(b *strings.Builder, s string) {
	if n := maxCell - b.Len(); n > 0 {
		if len(s) > n {
			s = strings.ToValidUTF8(s[:n], "")
		}
		b.WriteString(s)
	}
}

// cell counts a cell with s in it, and says whether there is room for it.
func (p *Paper) cell(s string) bool {
	if p.cells++; p.cells > maxField {
		p.More = true
	}
	p.words += len(s)
	return !p.full()
}

func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' {
			return ' '
		}
		if unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD")))
}

// link lets only addresses of pages through.
func link(s string) string {
	s = strings.TrimSpace(s)
	if l := strings.ToLower(s); (strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")) && len(s) < 2000 && !strings.ContainsAny(s, "\r\n\t \"<>") {
		return s
	}
	return ""
}

// full says that there is enough for one page.
func (p *Paper) full() bool {
	if p.words > maxWords || p.runs > maxRuns {
		p.More = true
	}
	return p.More
}

// writer gathers a part.
type writer struct {
	p    *Paper
	part *Part
	b    Block
	open bool
	last []byte // what the last run of b says so far
}

func (p *Paper) write(name string) *writer {
	p.Parts = append(p.Parts, Part{Name: clean(name)})
	return &writer{p: p, part: &p.Parts[len(p.Parts)-1]}
}

func (w *writer) begin(k string, n int) { w.end(); w.b, w.open = Block{K: k, N: n}, true }

func (w *writer) text(r Run) {
	if r.S == "" || w.p.full() {
		return
	}
	if !w.open {
		w.b, w.open = Block{K: "p"}, true
	}
	r.S = strings.Map(func(c rune) rune {
		if c < 32 && c != '\n' && c != '\t' {
			return -1
		}
		return c
	}, r.S)
	w.p.words += len(r.S)
	if n := len(w.b.T); n > 0 {
		if l := &w.b.T[n-1]; l.B == r.B && l.I == r.I && l.U == r.U && l.C == r.C && l.A == r.A {
			w.last = append(w.last, r.S...)
			return
		}
	}
	w.said()
	w.last = append(w.last, r.S...)
	w.p.runs++
	w.b.T = append(w.b.T, r)
}

// said puts the words that were gathered into their run.
func (w *writer) said() {
	if n := len(w.b.T); n > 0 && len(w.last) > 0 {
		w.b.T[n-1].S = string(w.last)
	}
	w.last = w.last[:0]
}

func (w *writer) end() {
	w.said()
	if w.open && (len(w.b.T) > 0 || w.b.K == "img" || w.b.K == "table" || w.b.K == "hr") {
		w.part.Blocks = append(w.part.Blocks, w.b)
	}
	w.b, w.open = Block{}, false
}

func (w *writer) add(b Block) { w.end(); w.part.Blocks = append(w.part.Blocks, b); w.p.runs++ }

func words(b Block) string {
	var s strings.Builder
	for _, r := range b.T {
		s.WriteString(r.S)
	}
	return s.String()
}
