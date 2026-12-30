package paper

import (
	"archive/zip"
	"bufio"
	"bytes"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/encoding/charmap"
)

// ---- books ----

func (p *Paper) epub(z *zip.Reader) error {
	root := ""
	p.walk(p.open(z, "META-INF/container.xml"), func(n string, a func(string) string) bool {
		if n == "rootfile" && root == "" {
			root = a("full-path")
		}
		return true
	}, nil, nil)
	opf := p.open(z, root)
	if opf == nil {
		return ErrKind
	}
	if b := p.open(z, "META-INF/encryption.xml"); bytes.Contains(b, []byte("EncryptedKey")) {
		return ErrLocked // sold with copy protection
	}
	items, spine, in := map[string]string{}, []string{}, ""
	p.walk(opf, func(n string, a func(string) string) bool {
		switch in = n; n {
		case "item":
			if to, err := url.PathUnescape(a("href")); err == nil {
				items[a("id")] = path.Join(path.Dir(root), to)
			}
		case "itemref":
			spine = append(spine, a("idref"))
		}
		return true
	}, func(string) { in = "" }, func(s string) {
		if in == "title" && p.Title == "" {
			p.Title = s
		} else if in == "creator" && p.By == "" {
			p.By = s
		}
	})
	for _, id := range spine {
		if p.full() {
			break
		}
		name := items[id]
		b := p.open(z, name)
		if b == nil {
			continue
		}
		w := p.write("")
		w.html(b, path.Dir(name))
		w.end()
		for _, x := range w.part.Blocks {
			if x.K == "h" {
				w.part.Name = clean(words(x))
				break
			}
		}
		if len(w.part.Blocks) == 0 {
			p.Parts = p.Parts[:len(p.Parts)-1]
		}
	}
	if len(p.Parts) == 0 {
		return ErrKind
	}
	return nil
}

// html takes the words out of a page. Scripts, styles, forms and frames are left out, and
// so is every picture that isn't in the book.
func (w *writer) html(b []byte, dir string) {
	z := html.NewTokenizer(bytes.NewReader(b))
	z.SetMaxBuf(4 << 20)
	var run Run
	var bold, ital, under, code, pre, lists, quote int
	block := func() {
		switch {
		case pre > 0:
			w.begin("pre", 0)
		case quote > 0:
			w.begin("quote", 0)
		default:
			w.begin("p", 0)
		}
	}
	for !w.p.full() {
		t := z.Next()
		if t == html.ErrorToken {
			return
		}
		tok := z.Token()
		on := 1
		if t == html.EndTagToken {
			on = -1
		} else if t == html.TextToken {
			s := tok.Data
			if pre == 0 {
				s = squeeze(s, !w.open || len(w.b.T) == 0)
			}
			if s != "" {
				if !w.open {
					block()
				}
				run.B, run.I, run.U, run.C, run.S = bold > 0, ital > 0, under > 0, code > 0 && pre == 0, s
				w.text(run)
			}
			continue
		} else if t != html.StartTagToken && t != html.SelfClosingTagToken {
			continue
		}
		get := func(k string) string {
			for _, a := range tok.Attr {
				if a.Key == k || a.Namespace != "" && a.Namespace+":"+a.Key == k {
					return a.Val
				}
			}
			return ""
		}
		void := t == html.SelfClosingTagToken
		switch tok.DataAtom {
		case atom.Script, atom.Style, atom.Head, atom.Iframe, atom.Object, atom.Template, atom.Noscript, atom.Select, atom.Textarea, atom.Button, atom.Video, atom.Audio, atom.Title:
			if on == 1 && !void {
				skipTo(z, tok.DataAtom)
			}
		case atom.B, atom.Strong, atom.Th:
			bold = max(bold+on, 0)
		case atom.I, atom.Em, atom.Cite:
			ital = max(ital+on, 0)
		case atom.U:
			under = max(under+on, 0)
		case atom.Code, atom.Kbd, atom.Tt:
			code = max(code+on, 0)
		case atom.A:
			if run.A = ""; on == 1 {
				run.A = link(get("href"))
			}
		case atom.Br:
			w.text(Run{S: "\n"})
		case atom.Hr:
			w.add(Block{K: "hr"})
		case atom.Img, atom.Image:
			src := get("src")
			if src == "" {
				if src = get("href"); src == "" {
					src = get("xlink:href")
				}
			}
			if u, err := url.PathUnescape(src); err == nil && u != "" && !strings.Contains(u, ":") && !strings.HasPrefix(u, "//") {
				k := w.b
				had := w.open
				w.end()
				w.add(Block{K: "img", Src: path.Join(dir, u), T: []Run{{S: clean(get("alt"))}}})
				if had {
					w.b, w.open = Block{K: k.K, N: k.N}, true
				}
			}
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			if w.end(); on == 1 {
				w.begin("h", int(tok.Data[1]-'0'))
			}
		case atom.Li:
			if w.end(); on == 1 {
				w.begin("li", min(max(lists-1, 0), 8))
			}
		case atom.Ul, atom.Ol:
			w.end()
			lists = max(lists+on, 0)
		case atom.Blockquote:
			w.end()
			quote = max(quote+on, 0)
		case atom.Pre:
			w.end()
			pre = max(pre+on, 0)
		case atom.P, atom.Div, atom.Section, atom.Article, atom.Tr, atom.Table, atom.Figure, atom.Figcaption, atom.Dt, atom.Dd, atom.Header, atom.Footer, atom.Aside:
			if w.b.K != "li" || len(w.b.T) > 0 {
				w.end()
			}
		case atom.Td:
			if on == 1 && w.open && len(w.b.T) > 0 {
				w.text(Run{S: "\t"})
			}
		}
	}
}

func skipTo(z *html.Tokenizer, a atom.Atom) {
	for deep := 1; deep > 0; {
		switch z.Next() {
		case html.ErrorToken:
			return
		case html.StartTagToken:
			if n, _ := z.TagName(); atom.Lookup(n) == a {
				deep++
			}
		case html.EndTagToken:
			if n, _ := z.TagName(); atom.Lookup(n) == a {
				deep--
			}
		}
	}
}

func squeeze(s string, front bool) string {
	var b strings.Builder
	space := front
	for _, r := range s {
		if r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == '\f' {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

// ---- RTF ----

var rtfSkip = map[string]bool{"fonttbl": true, "colortbl": true, "stylesheet": true, "info": true, "header": true, "footer": true, "headerl": true, "headerr": true, "headerf": true, "footerl": true, "footerr": true, "footerf": true, "footnote": true, "pntext": true, "themedata": true, "colorschememapping": true, "latentstyles": true, "datastore": true, "listtable": true, "listoverridetable": true, "rsidtbl": true, "generator": true, "fldinst": true, "xmlnstbl": true, "object": true, "pict": true, "nonshppict": true, "shpinst": true, "bkmkstart": true, "bkmkend": true, "listtext": true}

func (p *Paper) rtf(r io.ReaderAt, size int64) error {
	in := bufio.NewReaderSize(io.NewSectionReader(r, 0, min(size, 200<<20)), 64<<10)
	w := p.write("")
	type state struct {
		run  Run
		skip bool
		uc   int
	}
	s := state{uc: 1}
	var stack []state
	page := charmap.Windows1252
	eat := 0 // stand-ins that follow a character given by number
	level := 0
	list := false
	say := func(t string) {
		if !s.skip {
			if !w.open {
				switch {
				case level > 0:
					w.begin("h", level)
				case list:
					w.begin("li", 0)
				default:
					w.begin("p", 0)
				}
			}
			r := s.run
			r.S = t
			w.text(r)
		}
	}
	for !p.full() {
		c, err := in.ReadByte()
		if err != nil {
			break
		}
		switch c {
		case '{':
			if stack = append(stack, s); len(stack) > 1000 {
				return ErrKind
			}
		case '}':
			if n := len(stack); n > 0 {
				s, stack = stack[n-1], stack[:n-1]
			}
			eat = 0
		case '\r', '\n':
		case '\\':
			c, err := in.ReadByte()
			if err != nil {
				break
			}
			if c == '\'' {
				var h [2]byte
				if _, err := io.ReadFull(in, h[:]); err != nil {
					break
				}
				v, _ := strconv.ParseUint(string(h[:]), 16, 8)
				if eat > 0 {
					eat--
				} else {
					say(string(page.DecodeByte(byte(v))))
				}
				continue
			}
			if c < 'a' || c > 'z' {
				switch c {
				case '*':
					s.skip = true
				case '~':
					say("\u00a0")
				case '\\', '{', '}':
					say(string(c))
				case '_':
					say("-")
				case '\r', '\n':
					w.end()
				}
				continue
			}
			word, num, has := []byte{c}, 0, false
			for len(word) < 40 {
				c, err := in.ReadByte()
				if err != nil {
					break
				}
				if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
					word = append(word, c)
					continue
				}
				neg := c == '-'
				for neg && !has || c >= '0' && c <= '9' {
					if c != '-' {
						num, has = min(num*10+int(c-'0'), 1<<28), true
					}
					if c, err = in.ReadByte(); err != nil || c == '-' {
						break
					}
					if neg && !has && (c < '0' || c > '9') {
						break
					}
				}
				if neg {
					num = -num
				}
				if err == nil && c != ' ' {
					_ = in.UnreadByte()
				}
				break
			}
			k, off := string(word), has && num == 0
			switch k {
			case "bin":
				_, _ = in.Discard(max(num, 0))
			case "ansicpg":
				for _, m := range []struct {
					n int
					c *charmap.Charmap
				}{{1250, charmap.Windows1250}, {1251, charmap.Windows1251}, {1253, charmap.Windows1253}, {1254, charmap.Windows1254}, {1255, charmap.Windows1255}, {1256, charmap.Windows1256}, {1257, charmap.Windows1257}, {1258, charmap.Windows1258}, {10000, charmap.Macintosh}} {
					if m.n == num {
						page = m.c
					}
				}
			case "u":
				if num < 0 {
					num += 65536
				}
				say(string(rune(num)))
				eat = s.uc
				for ; eat > 0; eat-- { // plain letters may stand in as well
					b, err := in.Peek(1)
					if err != nil || b[0] == '\\' || b[0] == '{' || b[0] == '}' {
						break
					}
					_, _ = in.ReadByte()
				}
			case "uc":
				s.uc = min(max(num, 0), 8)
			case "b":
				s.run.B = !off
			case "i":
				s.run.I = !off
			case "ul":
				s.run.U = !off
			case "ulnone":
				s.run.U = false
			case "plain":
				s.run = Run{}
			case "par", "sect", "row":
				w.end()
			case "pard":
				level, list = 0, false
			case "outlinelevel":
				level = min(num+2, 6)
				if w.open && w.b.K == "p" {
					w.b.K, w.b.N = "h", level
				}
			case "ls":
				list = true
			case "line":
				say("\n")
			case "tab", "cell":
				say("\t")
			case "emdash":
				say("\u2014")
			case "endash":
				say("\u2013")
			case "lquote":
				say("\u2018")
			case "rquote":
				say("\u2019")
			case "ldblquote":
				say("\u201c")
			case "rdblquote":
				say("\u201d")
			case "bullet":
				say("\u2022")
			default:
				if rtfSkip[k] {
					s.skip = true
				}
			}
		default:
			if eat > 0 {
				eat--
			} else {
				// all of it up to the next sign at once
				b := []byte{c}
				for len(b) < 4096 {
					n, err := in.Peek(1)
					if err != nil || n[0] == '\\' || n[0] == '{' || n[0] == '}' || n[0] == '\r' || n[0] == '\n' {
						break
					}
					_, _ = in.ReadByte()
					b = append(b, n[0])
				}
				if t, err := page.NewDecoder().Bytes(b); err == nil {
					say(string(t))
				}
			}
		}
	}
	w.end()
	return nil
}
