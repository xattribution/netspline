package paper

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readTest(t *testing.T, name string) *Paper {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Read(bytes.NewReader(b), int64(len(b)), name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return p
}

// short writes a document down in a line: each block's kind, level and first words.
func short(p *Paper) string {
	var out []string
	for _, part := range p.Parts {
		for _, b := range part.Blocks {
			s := b.K
			if b.N > 0 {
				s += string(rune('0' + b.N))
			}
			if w := words(b); w != "" {
				s += ":" + strings.Join(strings.Fields(w)[:min(2, len(strings.Fields(w)))], " ")
			}
			out = append(out, s)
		}
	}
	return strings.Join(out, " | ")
}

func TestDocuments(t *testing.T) {
	for name, want := range map[string]string{
		"plan.docx": "h1:Garden plan | h2:Bed 1 | p:The garden | li:Beans | li:Squash | h2:Bed 2",
		"plan.odt":  "h1:Garden plan | h2:Bed 1 | p:The garden | li:Beans | li:Squash | h2:Bed 2",
		"plan.rtf":  "p:Garden plan | p:Bed 1 | p:The garden | li:Beans | li:Squash | p:Bed 2",
		"talk.pptx": "h2:Part 1 | li:First point | li:Second point | li:The garden | h2:Part 2",
		"book.epub": "h1:Chapter 1 | p:The garden | p:It was | img:The garden | p:The garden",
	} {
		p := readTest(t, name)
		if got := short(p); !strings.HasPrefix(got, want) {
			t.Errorf("%s: %.200s", name, got)
		}
		if name == "plan.docx" || name == "plan.odt" {
			bs := p.Parts[0].Blocks
			var table, img bool
			for _, b := range bs {
				table = table || b.K == "table" && len(b.Rows) == 3 && b.Rows[2][1] == "B3"
				img = img || b.K == "img" && b.Src != ""
			}
			if r := bs[2].T; !table || !img || len(r) < 3 || !r[1].B || !r[2].I {
				t.Errorf("%s: table %v, picture %v, %+v", name, table, img, r)
			}
		}
	}
	b := readTest(t, "book.epub")
	if b.Title != "The Garden" || b.By != "A. Sample" || len(b.Parts) != 8 || b.Parts[7].Name != "Chapter 8" {
		t.Error(b.Title, b.By, len(b.Parts))
	}
}

func TestSheets(t *testing.T) {
	for _, name := range []string{"costs.xlsx", "costs.ods"} {
		p := readTest(t, name)
		if len(p.Parts) != 2 || p.Parts[0].Name != "Costs" || len(p.Parts[0].Rows) != 31 {
			t.Fatalf("%s: %+v", name, p)
		}
		if got := strings.Join(p.Parts[0].Rows[3], ", "); got != "2026-01-03, Item 2, 2.74, 25%" {
			t.Errorf("%s: %s", name, got)
		}
	}
	for _, c := range []struct {
		v    string
		id   int
		code string
		want string
	}{{"1234567.891", 4, "", "1,234,567.89"}, {"-1234.5", 0, `#,##0.00 "EUR"`, "-1,234.50"}, {"0.256", 10, "", "25.60%"}, {"46023.5", 22, "", "2026-01-01 12:00"}, {"0.75", 0, "h:mm", "18:00:00"}, {"0.1", 0, "General", "0.1"}, {"12", 0, `[Red]0`, "12"}, {"x", 0, "", "x"}, {"1E+300", 14, "", "1E+300"}} {
		if got := numeral(c.v, c.id, c.code, false); got != c.want {
			t.Errorf("%s as %d %q: %s", c.v, c.id, c.code, got)
		}
	}
}

func TestArchives(t *testing.T) {
	for _, name := range []string{"things.zip", "things.7z", "things.rar", "things.tar.xz", "things.tgz"} {
		p := readTest(t, name)
		if p.Kind != "archive" || p.Count != 4 || p.Size != 6006 || p.Items[2].Name != "garden/pictures/twö.jpg" || p.Items[1].Size != 5000 {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

// Nothing a document says can run or load anything on the page that shows it.
func TestNothingRuns(t *testing.T) {
	b, _ := json.Marshal(readTest(t, "book.epub"))
	for _, bad := range []string{"document.title", "onclick", "outside.png", "color:red", "<script", "javascript:"} {
		if bytes.Contains(b, []byte(bad)) {
			t.Errorf("%q came through", bad)
		}
	}
	for in, want := range map[string]string{"javascript:alert(1)": "", " JavaScript:x": "", "data:text/html,x": "", "file:///etc/passwd": "", "//evil.example": "", "https://example.com/a?b=c": "https://example.com/a?b=c", "http://a\"onx=": ""} {
		if got := link(in); got != want {
			t.Errorf("%q leads to %q", in, got)
		}
	}
	var z bytes.Buffer
	w := zip.NewWriter(&z)
	f, _ := w.Create("word/document.xml")
	_, _ = f.Write([]byte(`<w:document xmlns:w="w" xmlns:r="r"><w:body><w:p><w:hyperlink r:id="a"><w:r><w:t>click</w:t></w:r></w:hyperlink></w:p></w:body></w:document>`))
	f, _ = w.Create("word/_rels/document.xml.rels")
	_, _ = f.Write([]byte(`<Relationships><Relationship Id="a" Target="javascript:alert(1)" TargetMode="External"/></Relationships>`))
	_ = w.Close()
	p, err := Read(bytes.NewReader(z.Bytes()), int64(z.Len()), "x.docx")
	if err != nil || len(p.Parts[0].Blocks) != 1 || p.Parts[0].Blocks[0].T[0].A != "" {
		t.Errorf("%+v %v", p, err)
	}
	if _, err := Picture(bytes.NewReader(z.Bytes()), int64(z.Len()), "word/document.xml", 100); err == nil {
		t.Error("something that isn't a picture was given out as one")
	}
}

// A small file can unpack to any size: only so much of it is read.
func TestBombs(t *testing.T) {
	var z bytes.Buffer
	w := zip.NewWriter(&z)
	f, _ := w.Create("word/document.xml")
	_, _ = f.Write([]byte(`<w:document xmlns:w="w"><w:body>`))
	chunk := []byte(strings.Repeat("<w:p><w:r><w:t>"+strings.Repeat("a", 1000)+"</w:t></w:r></w:p>", 1000))
	for range 300 {
		_, _ = f.Write(chunk)
	}
	_ = w.Close()
	began := time.Now()
	p, err := Read(bytes.NewReader(z.Bytes()), int64(z.Len()), "x.docx")
	if err == nil {
		b, _ := json.Marshal(p)
		if len(b) > 3*maxWords {
			t.Errorf("an answer of %d bytes", len(b))
		}
	}
	if d := time.Since(began); d > 20*time.Second {
		t.Error("it took", d)
	}
	if _, err := Read(bytes.NewReader([]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")), 8, "x.docx"); !errors.Is(err, ErrLocked) {
		t.Error(err)
	}
}

func TestDamagedFiles(t *testing.T) {
	all, _ := filepath.Glob("testdata/*")
	rnd := rand.New(rand.NewSource(3))
	for _, p := range all {
		whole, _ := os.ReadFile(p)
		began := time.Now()
		for i := range 80 {
			b := bytes.Clone(whole)
			for range 1 + rnd.Intn(20) {
				b[rnd.Intn(len(b))] = byte(rnd.Intn(256))
			}
			if i%5 == 0 {
				b = b[:1+rnd.Intn(len(b)-1)]
			}
			_, _ = Read(bytes.NewReader(b), int64(len(b)), p)
		}
		if d := time.Since(began); d > 40*time.Second {
			t.Errorf("%s: %v", p, d)
		}
	}
}
