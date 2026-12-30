package paper

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// packs makes a zip of small files that unpack to large ones. names and contents alternate.
func packs(t *testing.T, all ...any) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(all); i += 2 {
		w, err := z.Create(all[i].(string))
		if err != nil {
			t.Fatal(err)
		}
		switch c := all[i+1].(type) {
		case string:
			_, _ = io.WriteString(w, c)
		case func(io.Writer):
			c(w)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func again(s string, n int) func(io.Writer) {
	return func(w io.Writer) {
		b := []byte(strings.Repeat(s, max(1, min(n, 1<<16/len(s)))))
		for left := n * len(s); left > 0; left -= len(b) {
			_, _ = w.Write(b[:min(left, len(b))])
		}
	}
}

func inOrder(all ...any) func(io.Writer) {
	return func(w io.Writer) {
		for _, x := range all {
			if s, ok := x.(string); ok {
				_, _ = io.WriteString(w, s)
			} else {
				x.(func(io.Writer))(w)
			}
		}
	}
}

// TestSmallFilesThatGrow reads documents made to take all the memory or time of the machine.
// Each is a small file, as someone may send it to a link that takes files.
func TestSmallFilesThatGrow(t *testing.T) {
	if slow {
		t.Skip("time and memory are measured without the race detector, in a step of its own")
	}
	const book = `<workbook xmlns:r="r"><sheets>%s</sheets></workbook>`
	sheets := func(n int) (tabs, rels string) {
		for i := range n {
			tabs += fmt.Sprintf(`<sheet name="S%d" r:id="rId%d"/>`, i, i)
			rels += fmt.Sprintf(`<Relationship Id="rId%d" Target="worksheets/sheet1.xml"/>`, i)
		}
		return fmt.Sprintf(book, tabs), "<Relationships>" + rels + "</Relationships>"
	}
	one, oneRel := sheets(1)
	hundred, hundredRel := sheets(100)
	var wide strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&wide, `<row r="%d"><c r="GQ%d"><v>1</v></c></row>`, i+1, i+1)
	}
	var stream bytes.Buffer
	{
		g, _ := gzip.NewWriterLevel(&stream, 1)
		w := tar.NewWriter(g)
		_ = w.WriteHeader(&tar.Header{Name: "zeros", Size: 6 << 30, Mode: 0o600, Format: tar.FormatPAX})
		again("\x00", 6<<30)(w)
		_ = g.Close()
	}
	seven := func(head ...byte) []byte {
		b := append([]byte("7z\xbc\xaf\x27\x1c\x00\x04"), make([]byte, 24)...)
		binary.LittleEndian.PutUint64(b[20:], uint64(len(head)))
		return append(b, head...)
	}
	folders := []byte{4, 7, 11, 0xc0, 0x20, 0x4e, 0} // twenty thousand of them, each with one coder
	folders = append(folders, bytes.Repeat([]byte{1, 1, 0}, 20000)...)
	folders = append(folders, 12)
	folders = append(folders, bytes.Repeat([]byte{1}, 20000)...)
	folders = append(folders, 0, 8, 13)
	folders = append(folders, bytes.Repeat([]byte{0xe0, 0, 0, 0x20}, 20000)...) // and each with two million files
	folders = append(folders, 9)
	var slides, slideRels strings.Builder
	for i := range 20000 {
		fmt.Fprintf(&slides, `<sldId id="%d" r:id="rId1"/>`, i)
	}
	slideRels.WriteString(`<Relationships><Relationship Id="rId1" Target="slides/slide1.xml"/></Relationships>`)

	for name, b := range map[string][]byte{
		"a word shown in every cell.xlsx": packs(t, "xl/workbook.xml", one, "xl/_rels/workbook.xml.rels", oneRel,
			"xl/sharedStrings.xml", inOrder("<sst><si><t>", again("a", 60<<20), "</t></si></sst>"),
			"xl/worksheets/sheet1.xml", inOrder(`<worksheet><row r="1">`, again(`<c t="s"><v>0</v></c>`, 200), "</row></worksheet>")),
		"one sheet a hundred times.xlsx": packs(t, "xl/workbook.xml", hundred, "xl/_rels/workbook.xml.rels", hundredRel,
			"xl/worksheets/sheet1.xml", "<worksheet>"+wide.String()+"</worksheet>"),
		"repeated cells.ods": packs(t, "content.xml", inOrder(`<doc><body><table name="a"><table-row number-rows-repeated="1000"><table-cell number-columns-repeated="200"><p>`, again("a", 8<<20), `</p></table-cell></table-row></table></body></doc>`)),
		"empty rows.docx":    packs(t, "word/document.xml", inOrder("<document><tbl>", again("<tr><tc/><tc/></tr>", 5<<20), "</tbl></document>")),
		"one long row.pptx": packs(t, "ppt/presentation.xml", "<p>"+strings.Repeat(`<sldId r:id="rId1" xmlns:r="r"/>`, 1)+"</p>", "ppt/_rels/presentation.xml.rels", slideRels.String(),
			"ppt/slides/slide1.xml", inOrder("<sld><tbl><tr>", again("<tc/>", 16<<20), "</tr></tbl></sld>")),
		"one slide many times.pptx": packs(t, "ppt/presentation.xml", "<p>"+slides.String()+"</p>", "ppt/_rels/presentation.xml.rels", slideRels.String(),
			"ppt/slides/slide1.xml", inOrder("<sld>", again(" ", 90<<20), "</sld>")),
		"one chapter many times.epub": packs(t, "META-INF/container.xml", `<container><rootfile full-path="a.opf"/></container>`,
			"a.opf", inOrder(`<package><item id="a" href="a.html"/>`, again(`<itemref idref="a"/>`, 50000), "</package>"), "a.html", again("<!-- -->", 11<<20)),
		"letters one by one.docx": packs(t, "word/document.xml", inOrder("<document><p>", again("<r><t>a</t></r>", 3<<20), "</p></document>")),
		"letters one by one.rtf":  []byte(`{\rtf1 ` + strings.Repeat(`\'61`, 4<<20) + "}"),
		"comments in a cell.xlsx": packs(t, "xl/workbook.xml", one, "xl/_rels/workbook.xml.rels", oneRel,
			"xl/worksheets/sheet1.xml", inOrder(`<worksheet><row r="1"><c t="str"><v>`, again("a<!---->", 11<<20), "</v></c></row></worksheet>")),
		"a long title.docx": packs(t, "word/document.xml", "<document><p><r><t>a</t></r></p></document>", "docProps/core.xml", inOrder("<a><title>", again("a<!---->", 11<<20), "</title></a>")),
		"zeros.tgz":         stream.Bytes(),
		"folders.7z":        seven(folders...),
	} {
		t.Run(name, func(t *testing.T) {
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			before, most, over := m.HeapAlloc, atomic.Uint64{}, make(chan bool)
			go func() {
				for {
					select {
					case <-over:
						return
					case <-time.After(20 * time.Millisecond):
						var m runtime.MemStats
						runtime.ReadMemStats(&m)
						most.Store(max(most.Load(), m.HeapAlloc))
						if m.HeapAlloc > before+3<<30 {
							panic("it takes more than 3 GB: " + name)
						}
					}
				}
			}()
			began := time.Now()
			p, err := Read(bytes.NewReader(b), int64(len(b)), name)
			var out []byte
			if err == nil {
				out, _ = json.Marshal(p)
				_ = Page(p, nil)
			}
			took := time.Since(began)
			close(over)
			grown := max(int64(most.Load())-int64(before), 0) >> 20
			t.Logf("%d KB in, %d KB out, %v, %d MB of memory, %v", len(b)>>10, len(out)>>10, took.Round(time.Millisecond), grown, err)
			if len(out) > 32<<20 || took > 30*time.Second || grown > 500 {
				t.Error("too much")
			}
		})
	}
}

// TestSlidesInOrder: a talk whose slides were moved around keeps their files' names.
func TestSlidesInOrder(t *testing.T) {
	slide := func(s string) string { return "<sld><sp><p><r><t>" + s + "</t></r></p></sp></sld>" }
	b := packs(t, "ppt/presentation.xml", `<p:presentation xmlns:p="http://p" xmlns:r="http://r"><p:sldIdLst><p:sldId id="256" r:id="rId3"/><p:sldId id="257" r:id="rId2"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels", `<Relationships><Relationship Id="rId2" Target="slides/slide1.xml"/><Relationship Id="rId3" Target="slides/slide2.xml"/></Relationships>`,
		"ppt/slides/slide1.xml", slide("the last"), "ppt/slides/slide2.xml", slide("the first"), "ppt/slides/slide3.xml", slide("taken out"))
	p, err := Read(bytes.NewReader(b), int64(len(b)), "talk.pptx")
	if err != nil || len(p.Parts) != 2 || words(p.Parts[0].Blocks[0]) != "the first" || words(p.Parts[1].Blocks[0]) != "the last" {
		t.Fatalf("%v %+v", err, p)
	}
}

// TestLongTable: a table that is cut doesn't end the document.
func TestLongTable(t *testing.T) {
	b := packs(t, "word/document.xml", inOrder("<document><tbl>", again("<tr><tc><p><r><t>x</t></r></p></tc></tr>", maxRows+5), "</tbl><p><r><t>after it</t></r></p></document>"))
	p, err := Read(bytes.NewReader(b), int64(len(b)), "a.docx")
	if err != nil || !p.More || len(p.Parts[0].Blocks) != 2 || len(p.Parts[0].Blocks[0].Rows) != maxRows || words(p.Parts[0].Blocks[1]) != "after it" {
		t.Fatal(err, p.More, len(p.Parts[0].Blocks))
	}
}
