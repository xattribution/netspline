package paper

// Word, Excel and PowerPoint since 2007, and OpenDocument: XML in a zip.

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// walk calls down for each element that begins, up for each that ends, and say for the
// text between them. down says false to leave out all of an element.
func (p *Paper) walk(b []byte, down func(n string, a func(string) string) bool, up func(n string), say func(string)) {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	for i := 0; ; i++ {
		t, err := d.Token()
		if err != nil || i&4095 == 4095 && p.late() {
			return
		}
		switch t := t.(type) {
		case xml.StartElement:
			if !down(t.Name.Local, func(k string) string {
				k, far := strings.CutPrefix(k, "r:") // one that leads to another file, next to a plain one of that name
				for _, a := range t.Attr {
					if a.Name.Local == k && (!far || a.Name.Space != "") {
						return a.Value
					}
				}
				return ""
			}) {
				if d.Skip() != nil {
					return
				}
			}
		case xml.EndElement:
			if up != nil {
				up(t.Name.Local)
			}
		case xml.CharData:
			if say != nil {
				say(string(t[:min(len(t), maxWords)]))
			}
		}
	}
}

func yes(v string) bool { return v != "0" && v != "false" && v != "none" && v != "off" }

// rels is where the names used inside name lead.
func (p *Paper) rels(z *zip.Reader, name string) map[string]string {
	m := map[string]string{}
	p.walk(p.open(z, path.Join(path.Dir(name), "_rels", path.Base(name)+".rels")), func(n string, a func(string) string) bool {
		if n == "Relationship" {
			to := a("Target")
			if a("TargetMode") != "External" {
				if strings.HasPrefix(to, "/") {
					to = to[1:]
				} else {
					to = path.Join(path.Dir(name), to)
				}
			}
			m[a("Id")] = to
		}
		return true
	}, nil, nil)
	return m
}

func (p *Paper) about(z *zip.Reader) {
	in := ""
	var title, by strings.Builder
	p.walk(p.open(z, "docProps/core.xml"), func(n string, _ func(string) string) bool { in = n; return true }, func(string) { in = "" }, func(s string) {
		if in == "title" {
			some(&title, s)
		} else if in == "creator" {
			some(&by, s)
		}
	})
	p.Title, p.By = title.String(), by.String()
}

func (p *Paper) docx(z *zip.Reader) error {
	doc := p.open(z, "word/document.xml")
	if doc == nil {
		return ErrKind
	}
	p.about(z)
	level, id := map[string]int{}, ""
	p.walk(p.open(z, "word/styles.xml"), func(n string, a func(string) string) bool {
		switch n {
		case "style":
			id = a("styleId")
		case "name":
			if s := strings.ToLower(a("val")); strings.HasPrefix(s, "heading ") {
				if v, _ := strconv.Atoi(s[8:]); v > 0 {
					level[id] = min(v+1, 6)
				}
			} else if s == "title" {
				level[id] = 1
			}
		case "outlineLvl":
			if v, err := strconv.Atoi(a("val")); err == nil && v < 9 && level[id] == 0 {
				level[id] = min(v+2, 6)
			}
		}
		return true
	}, nil, nil)
	rel := p.rels(z, "word/document.xml")
	w := p.write("")
	var run Run
	var rows [][]string
	var cell strings.Builder
	deep := 0 // in how many tables
	in := false
	p.walk(doc, func(n string, a func(string) string) bool {
		if p.full() {
			return false
		}
		switch n {
		case "p":
			if deep == 0 {
				w.begin("p", 0)
			}
		case "pStyle":
			if v := level[a("val")]; v > 0 && deep == 0 {
				w.b.K, w.b.N = "h", v
			} else if s := strings.ToLower(a("val")); strings.HasPrefix(s, "list") && w.b.K == "p" && deep == 0 {
				w.b.K = "li"
			} else if strings.Contains(s, "quote") && deep == 0 {
				w.b.K = "quote"
			}
		case "numPr":
			if w.b.K == "p" && deep == 0 {
				w.b.K = "li"
			}
		case "ilvl":
			if v, _ := strconv.Atoi(a("val")); w.b.K == "li" {
				w.b.N = min(v, 8)
			}
		case "r":
			run = Run{A: run.A}
		case "b":
			run.B = yes(a("val"))
		case "i":
			run.I = yes(a("val"))
		case "u":
			run.U = yes(a("val"))
		case "hyperlink":
			run.A = link(rel[a("id")])
		case "t":
			in = true
		case "tab":
			if deep == 0 && w.open && len(w.b.T) > 0 {
				w.text(Run{S: "\t"})
			}
		case "br", "cr":
			if a("type") != "page" {
				if deep == 0 {
					w.text(Run{S: "\n"})
				} else {
					some(&cell, "\n")
				}
			}
		case "blip":
			if to := rel[a("embed")]; to != "" && deep == 0 {
				k := w.b
				w.end()
				w.add(Block{K: "img", Src: to})
				w.b, w.open = Block{K: k.K, N: k.N}, true
			}
		case "tbl":
			if deep++; deep == 1 {
				w.end()
				rows = nil
			}
		case "tr":
			if deep == 1 && len(rows) <= maxRows {
				rows = append(rows, nil)
			}
		case "del", "moveFrom", "Fallback", "instrText", "footnotePr", "pPrChange", "rPrChange", "sectPr":
			return false
		}
		return true
	}, func(n string) {
		switch n {
		case "p":
			if deep == 0 {
				w.end()
			} else {
				some(&cell, "\n")
			}
		case "t":
			in = false
		case "hyperlink":
			run.A = ""
		case "tc":
			if deep == 1 {
				if n := len(rows); n > 0 && n <= maxRows && len(rows[n-1]) < maxCells && p.cell(cell.String()) {
					rows[n-1] = append(rows[n-1], strings.TrimSpace(cell.String()))
				}
				cell.Reset()
			}
		case "tbl":
			if deep--; deep == 0 {
				p.table(w, rows)
			}
		}
	}, func(s string) {
		if in && deep > 0 {
			some(&cell, s)
		} else if in {
			r := run
			r.S = s
			w.text(r)
		}
	})
	w.end()
	return nil
}

func (p *Paper) table(w *writer, rows [][]string) {
	if len(rows) > maxRows {
		rows, p.short = rows[:maxRows], true
	}
	if len(rows) > 0 {
		w.add(Block{K: "table", Rows: rows})
	}
}

func (p *Paper) pptx(z *zip.Reader) error {
	p.Kind = "slides"
	rel := p.rels(z, "ppt/presentation.xml")
	var names []string
	p.walk(p.open(z, "ppt/presentation.xml"), func(n string, a func(string) string) bool {
		if n == "sldId" {
			names = append(names, rel[a("r:id")])
		}
		return true
	}, nil, nil)
	names = slices.DeleteFunc(names, func(s string) bool { return s == "" })
	if len(names) == 0 {
		for i := 1; p.open(z, fmt.Sprintf("ppt/slides/slide%d.xml", i)) != nil && i < 2000; i++ {
			names = append(names, fmt.Sprintf("ppt/slides/slide%d.xml", i))
		}
	}
	if len(names) == 0 {
		return ErrKind
	}
	p.about(z)
	for i, name := range names {
		if p.full() {
			break
		}
		rel := p.rels(z, name)
		w := p.write(strconv.Itoa(i + 1))
		title, body, in, seen := false, false, false, false
		var run Run
		var rows [][]string
		var cell strings.Builder
		table := false
		p.walk(p.open(z, name), func(n string, a func(string) string) bool {
			switch n {
			case "sp":
				title, body = false, false
			case "ph":
				t := a("type")
				title = t == "title" || t == "ctrTitle"
				body = !title && t != "subTitle" && t != "sldNum" && t != "dt" && t != "ftr"
			case "p":
				if table {
					return true
				}
				if title && !seen {
					w.begin("h", 2)
				} else if body {
					w.begin("li", 0)
				} else {
					w.begin("p", 0)
				}
			case "pPr":
				if v, _ := strconv.Atoi(a("lvl")); v > 0 && !title {
					w.b.K, w.b.N = "li", min(v, 8)
				}
			case "buNone":
				if w.b.K == "li" {
					w.b.K, w.b.N = "p", 0
				}
			case "rPr":
				run.B, run.I = a("b") == "1", a("i") == "1"
			case "t":
				in = true
			case "br":
				w.text(Run{S: "\n"})
			case "blip":
				if to := rel[lastAttr(a)]; to != "" {
					w.add(Block{K: "img", Src: to})
				}
			case "tbl":
				w.end()
				table, rows = true, nil
			case "tr":
				if len(rows) <= maxRows {
					rows = append(rows, nil)
				}
			}
			return !p.full()
		}, func(n string) {
			switch n {
			case "p":
				if !table {
					if title && len(w.b.T) > 0 {
						seen = true
					}
					w.end()
				} else {
					some(&cell, "\n")
				}
			case "r":
				run = Run{}
			case "t":
				in = false
			case "tc":
				if n := len(rows); n > 0 && n <= maxRows && len(rows[n-1]) < maxCells && p.cell(cell.String()) {
					rows[n-1] = append(rows[n-1], strings.TrimSpace(cell.String()))
				}
				cell.Reset()
			case "tbl":
				table = false
				p.table(w, rows)
			}
		}, func(s string) {
			if in && table {
				some(&cell, s)
			} else if in {
				r := run
				r.S = s
				w.text(r)
			}
		})
		w.end()
		if len(w.part.Blocks) == 0 {
			w.part.Blocks = []Block{}
		}
	}
	return nil
}

// lastAttr is the name of a relation, whatever the attribute is called.
func lastAttr(a func(string) string) string {
	for _, k := range []string{"embed", "id"} {
		if v := a(k); strings.HasPrefix(v, "rId") || strings.HasPrefix(v, "R") {
			return v
		}
	}
	return ""
}

// ---- tables ----

func (p *Paper) xlsx(z *zip.Reader) error {
	p.Kind = "sheets"
	book := p.open(z, "xl/workbook.xml")
	if book == nil {
		return ErrKind
	}
	p.about(z)
	var shared []string
	{
		var s strings.Builder
		in := false
		p.walk(p.open(z, "xl/sharedStrings.xml"), func(n string, _ func(string) string) bool {
			if n == "si" {
				s.Reset()
			}
			in = n == "t"
			return n != "rPh"
		}, func(n string) {
			if n == "si" && len(shared) < 1<<21 {
				shared = append(shared, s.String())
			}
			in = false
		}, func(t string) {
			if in {
				some(&s, t)
			}
		})
	}
	// how numbers are written
	own, form, cells := map[int]string{}, []int{}, false
	p.walk(p.open(z, "xl/styles.xml"), func(n string, a func(string) string) bool {
		switch n {
		case "numFmt":
			id, _ := strconv.Atoi(a("numFmtId"))
			own[id] = a("formatCode")
		case "cellXfs":
			cells = true
		case "xf":
			if cells {
				id, _ := strconv.Atoi(a("numFmtId"))
				form = append(form, id)
			}
		}
		return true
	}, func(n string) {
		if n == "cellXfs" {
			cells = false
		}
	}, nil)
	rel, from1904 := p.rels(z, "xl/workbook.xml"), false
	type sheet struct{ name, at string }
	var sheets []sheet
	p.walk(book, func(n string, a func(string) string) bool {
		if n == "workbookPr" {
			from1904 = a("date1904") == "1" || a("date1904") == "true"
		}
		if v := a("state"); n == "sheet" && v != "hidden" && v != "veryHidden" {
			sheets = append(sheets, sheet{a("name"), rel[a("id")]})
		}
		return true
	}, nil, nil)
	for _, s := range sheets {
		if p.full() || len(p.Parts) > 100 {
			break
		}
		part := Part{Name: clean(s.name), Rows: [][]string{}}
		var kind string
		var said strings.Builder
		var style, col, row int
		in := false
		p.walk(p.open(z, s.at), func(n string, a func(string) string) bool {
			switch n {
			case "row":
				if v, err := strconv.Atoi(a("r")); err == nil {
					row = v - 1
				}
				if row >= maxRows || p.full() {
					part.More = true
					return false
				}
				for len(part.Rows) <= row {
					part.Rows = append(part.Rows, []string{})
				}
				col = -1
			case "c":
				kind = a("t")
				said.Reset()
				style, _ = strconv.Atoi(a("s"))
				if at := a("r"); at != "" {
					col = column(at)
				} else {
					col++
				}
			case "v", "t":
				in = true
			case "f", "rPh":
				return false
			}
			return true
		}, func(n string) {
			switch n {
			case "v", "t":
				in = false
			case "row":
				row++
			case "c":
				val := said.String()
				if val == "" || col < 0 || col >= maxCells || row >= len(part.Rows) {
					return
				}
				switch kind {
				case "s":
					i, _ := strconv.Atoi(val)
					if val = ""; i >= 0 && i < len(shared) {
						val = shared[i]
					}
				case "b":
					val = map[string]string{"1": "TRUE", "0": "FALSE"}[val]
				case "", "n":
					id := 0
					if style < len(form) {
						id = form[style]
					}
					val = numeral(val, id, own[id], from1904)
				}
				r := part.Rows[row]
				p.cells += max(col-len(r), 0)
				if !p.cell(val) {
					part.More = true
					return
				}
				for len(r) <= col {
					r = append(r, "")
				}
				r[col] = val
				part.Rows[row] = r
			}
		}, func(t string) {
			if in {
				some(&said, t)
			}
		})
		p.Parts = append(p.Parts, part)
	}
	return nil
}

func column(at string) int {
	n := 0
	for _, c := range at {
		if c < 'A' || c > 'Z' || n > 1<<20 {
			break
		}
		n = n*26 + int(c-'A') + 1
	}
	return n - 1
}

// numeral writes a number the way its cell asks for, as far as that is simple.
func numeral(s string, id int, code string, from1904 bool) string {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v != v || math.Abs(v) > 1e15 {
		return s
	}
	code, _, _ = strings.Cut(code, ";")
	low := strings.ToLower(code)
	for _, m := range []string{"general", "@"} {
		if low == m {
			code, low = "", ""
		}
	}
	for { // [Red] and the like
		i, k := strings.IndexByte(low, '['), strings.IndexByte(low, ']')
		if i < 0 || k < i {
			break
		}
		low = low[:i] + low[k+1:]
	}
	date, clock := id >= 14 && id <= 17 || id == 22, id >= 18 && id <= 22 || id >= 45 && id <= 47
	if low != "" {
		bare := strings.Map(func(r rune) rune {
			if strings.ContainsRune("ymdhs", r) {
				return r
			}
			return -1
		}, unquote(low))
		date, clock = strings.ContainsAny(bare, "yd"), strings.ContainsAny(bare, "hs")
	}
	if (date || clock) && v >= 0 && v < 2958466 {
		day := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
		if from1904 {
			day = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		t := day.Add(time.Duration(math.Round(v*86400)) * time.Second)
		if v > 106000 { // too long for a Duration
			t = day.AddDate(0, 0, int(v))
		}
		switch {
		case date && clock:
			return t.Format("2006-01-02 15:04")
		case date:
			return t.Format("2006-01-02")
		}
		return t.Format("15:04:05")
	}
	places, group, share := -1, false, false
	switch id {
	case 1, 3:
		places, group = 0, id == 3
	case 2, 4, 39, 40:
		places, group = 2, id != 2
	case 9:
		places, share = 0, true
	case 10:
		places, share = 2, true
	}
	if low != "" && strings.ContainsAny(low, "0#") && !strings.ContainsAny(unquote(low), "e?/") {
		u := unquote(low)
		places, share, group = 0, strings.Contains(u, "%"), strings.Contains(u, "#,") || strings.Contains(u, "0,")
		if i := strings.LastIndexByte(u, '.'); i >= 0 {
			for _, c := range u[i+1:] {
				if c != '0' && c != '#' {
					break
				}
				places++
			}
		}
	}
	if share {
		v *= 100
	}
	if places < 0 {
		return strconv.FormatFloat(math.Round(v*1e10)/1e10, 'f', -1, 64)
	}
	out := strconv.FormatFloat(v, 'f', min(places, 12), 64)
	if group {
		i := strings.IndexByte(out+".", '.')
		for i -= 3; i > 0 && out[i-1] != '-'; i -= 3 {
			out = out[:i] + "," + out[i:]
		}
	}
	if share {
		out += "%"
	}
	return out
}

func unquote(s string) string {
	var b strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			in = !in
		case c == '\\':
			i++
		case !in:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// ---- OpenDocument ----

func (p *Paper) odf(z *zip.Reader, e string) error {
	b := p.open(z, "content.xml")
	if b == nil {
		return ErrKind
	}
	if bytes.Contains(p.open(z, "META-INF/manifest.xml"), []byte("encryption-data")) {
		return ErrLocked
	}
	in := ""
	var title, by strings.Builder
	p.walk(p.open(z, "meta.xml"), func(n string, _ func(string) string) bool { in = n; return true }, func(string) { in = "" }, func(s string) {
		if in == "title" {
			some(&title, s)
		} else if in == "creator" {
			some(&by, s)
		}
	})
	p.Title, p.By = title.String(), by.String()
	if e == "ods" {
		p.Kind = "sheets"
		p.odfSheets(b)
		return nil
	}
	if e == "odp" {
		p.Kind = "slides"
	}
	look, name := map[string]Run{}, ""
	var w *writer
	if e == "odt" {
		w = p.write("")
	}
	var stack []Run
	var run Run
	lists, tables, body := 0, 0, false
	var rows [][]string
	var cell strings.Builder
	p.walk(b, func(n string, a func(string) string) bool {
		if p.full() {
			return false
		}
		switch n {
		case "style":
			name = a("name")
		case "text-properties":
			look[name] = Run{B: a("font-weight") == "bold", I: a("font-style") == "italic", U: a("text-underline-style") != "" && a("text-underline-style") != "none"}
		case "body":
			body = true
		case "page":
			w = p.write(strconv.Itoa(len(p.Parts) + 1))
		case "notes", "tracked-changes", "annotation":
			return false
		}
		if !body || w == nil {
			return true
		}
		switch n {
		case "h":
			v, _ := strconv.Atoi(a("outline-level"))
			run = Run{}
			if tables == 0 {
				w.begin("h", min(max(v, 1)+1, 6))
			}
		case "p":
			run = look[a("style-name")]
			run.S = ""
			if tables > 0 {
				break
			}
			switch {
			case strings.Contains(strings.ToLower(a("style-name")), "title") && !strings.Contains(strings.ToLower(a("style-name")), "sub"):
				w.begin("h", 1)
			case lists > 0:
				w.begin("li", min(lists-1, 8))
			default:
				w.begin("p", 0)
			}
		case "span":
			stack = append(stack, run)
			l := look[a("style-name")]
			run.B, run.I, run.U = run.B || l.B, run.I || l.I, run.U || l.U
		case "a":
			stack = append(stack, run)
			run.A = link(a("href"))
		case "s":
			w.text(Run{S: " "})
		case "tab":
			w.text(Run{S: "\t"})
		case "line-break":
			w.text(Run{S: "\n"})
		case "list":
			lists++
		case "image":
			if to := a("href"); to != "" && !strings.Contains(to, ":") && tables == 0 {
				k := w.b
				w.end()
				w.add(Block{K: "img", Src: strings.TrimPrefix(to, "./")})
				if k.K != "" {
					w.b, w.open = Block{K: k.K, N: k.N}, true
				}
				return false
			}
		case "table":
			if tables++; tables == 1 {
				w.end()
				rows = nil
			}
		case "table-row":
			if len(rows) <= maxRows {
				rows = append(rows, nil)
			}
		}
		return true
	}, func(n string) {
		if !body || w == nil {
			return
		}
		switch n {
		case "p", "h":
			if tables == 0 {
				w.end()
			} else {
				some(&cell, "\n")
			}
		case "span", "a":
			if k := len(stack); k > 0 {
				run, stack = stack[k-1], stack[:k-1]
			}
		case "list":
			lists--
		case "table-cell":
			if n := len(rows); n > 0 && n <= maxRows && len(rows[n-1]) < maxCells && p.cell(cell.String()) {
				rows[n-1] = append(rows[n-1], strings.TrimSpace(cell.String()))
			}
			cell.Reset()
		case "table":
			if tables--; tables == 0 {
				p.table(w, rows)
			}
		}
	}, func(s string) {
		if !body || w == nil || !w.open && tables == 0 {
			return
		}
		if tables > 0 {
			some(&cell, s)
			return
		}
		r := run
		r.S = s
		w.text(r)
	})
	if w == nil {
		return ErrKind
	}
	w.end()
	return nil
}

func (p *Paper) odfSheets(b []byte) {
	var part *Part
	var row []string
	var cell strings.Builder
	cells, again := 1, 1
	number := func(s string, most int) int { v, _ := strconv.Atoi(s); return min(max(v, 1), most) }
	p.walk(b, func(n string, a func(string) string) bool {
		switch n {
		case "table":
			if len(p.Parts) > 100 || p.full() {
				return false
			}
			p.Parts = append(p.Parts, Part{Name: clean(a("name")), Rows: [][]string{}})
			part = &p.Parts[len(p.Parts)-1]
		case "table-row":
			if part == nil || len(part.Rows) >= maxRows || p.full() {
				if part != nil {
					part.More = true
				}
				return false
			}
			row, again = nil, number(a("number-rows-repeated"), maxRows)
		case "table-cell", "covered-table-cell":
			cells = number(a("number-columns-repeated"), maxCells)
			cell.Reset()
		case "annotation":
			return false
		case "p":
			if cell.Len() > 0 {
				some(&cell, "\n")
			}
		}
		return true
	}, func(n string) {
		switch n {
		case "table-cell", "covered-table-cell":
			s := cell.String()
			cell.Reset()
			for range cells {
				if len(row) < maxCells {
					row = append(row, s)
				}
			}
		case "table-row":
			for len(row) > 0 && row[len(row)-1] == "" {
				row = row[:len(row)-1]
			}
			if row == nil {
				row = []string{}
			}
			size := 0
			for _, s := range row {
				size += len(s)
			}
			for range again {
				if p.words, p.cells = p.words+size, p.cells+len(row); p.cells > maxField || p.full() {
					p.More, part.More = true, true
					break
				}
				if len(part.Rows) < maxRows && (len(row) > 0 || again < 1000) {
					part.Rows = append(part.Rows, row)
				}
			}
		case "table":
			if part != nil {
				for len(part.Rows) > 0 && len(part.Rows[len(part.Rows)-1]) == 0 {
					part.Rows = part.Rows[:len(part.Rows)-1]
				}
			}
			part = nil
		}
	}, func(s string) {
		if part != nil {
			some(&cell, s)
		}
	})
}
