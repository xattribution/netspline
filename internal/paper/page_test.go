package paper

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPage(t *testing.T) {
	for name, want := range map[string][]string{
		"plan.docx":     {"<h2>Garden plan</h2>", "<ul><li", "<td>B3</td>", "data:image/jpeg;base64,", "Pages and fonts of the original aren’t shown."},
		"talk.pptx":     {"Slide 1", "<li", "Their design isn’t shown."},
		"costs.xlsx":    {`class="wide"`, "<h2>Costs</h2>", `<td class="n">`},
		"book.epub":     {"<h1>The Garden</h1>", "A. Sample", "Chapter 8", "data:image/jpeg;base64,"},
		"things.zip":    {"files, ", " unpacked", `<ul class="a">`},
		"things.tar.xz": {" unpacked"},
	} {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		page := string(Page(readTest(t, name), func(src string) []byte {
			d, _ := Picture(bytes.NewReader(b), int64(len(b)), src, 800)
			return d
		}))
		for _, w := range want {
			if !strings.Contains(page, w) {
				t.Errorf("%s: no %q in %.600s", name, w, page[strings.Index(page, "<body"):])
			}
		}
		if !strings.Contains(page, `default-src 'none'`) || !strings.HasSuffix(page, "</body></html>") {
			t.Error(name, "has no policy or no end")
		}
	}
}

// What is in a document stays text, whatever it is.
func TestPageRunsNothing(t *testing.T) {
	x := `"><script>alert(1)</script><img src=http://x onerror=a()>`
	r := []Run{{S: x, B: true}, {S: "go", A: "javascript:alert(1)"}, {S: "out", A: `http://e.example/"onclick="a()`}}
	p := &Paper{Kind: "text", Title: x, By: x, Parts: []Part{{Name: x, Blocks: []Block{{K: "p", T: r}, {K: "h", N: 1, T: r}, {K: "li", T: r}, {K: "pre", T: r}, {K: "quote", T: r}, {K: x, T: r}, {K: "img", Src: x, T: r}, {K: "table", Rows: [][]string{{x}}}}}}}
	all := []*Paper{p, {Kind: "slides", Title: x, Parts: p.Parts}, {Kind: "sheets", Title: x, Parts: []Part{{Name: x, Rows: [][]string{{x}}}, {Name: x}}}, {Kind: "archive", Title: x, Count: 1, Items: []Item{{Name: x + "/" + x}}}}
	for _, p := range all {
		page := string(Page(p, func(string) []byte { return []byte("jpeg") }))
		bare := regexp.MustCompile(`"[^"]*"`).ReplaceAllString(page, "") // the tags without what stands in quotes
		if m := regexp.MustCompile(`(?i)<script|<img src=h|<[^>]+\son\w+=`).FindString(bare) + regexp.MustCompile(`javascript:alert|href="http://e`).FindString(page); m != "" {
			t.Errorf("%s: %q got through", p.Kind, m)
		}
	}
}

func TestPageKeepsToASize(t *testing.T) {
	p := &Paper{Kind: "text", Parts: []Part{{}}}
	for range 100 {
		p.Parts[0].Blocks = append(p.Parts[0].Blocks, Block{K: "img", Src: "a"})
	}
	if n := len(Page(p, func(string) []byte { return make([]byte, 1<<20) })); n > 17<<20 {
		t.Error(n)
	}
}
