package paper

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"math"
	"strings"
)

// Pages are for the apps on phones and on the Mac, whose system shows an HTML file as it is.
// Everything is in the page itself, and its policy lets it run nothing and load nothing.
const (
	pageHead = `<!doctype html><html lang="und"><head><meta charset="utf-8">` +
		`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">` +
		`<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="referrer" content="no-referrer"><title>`
	pageStyle = `</title><style>
:root{color-scheme:light dark;--ink:#1c2230;--soft:#5d6675;--rule:#dfe3ea;--fill:#f3f5f8;--link:#2b5cad;--page:#fff}
@media(prefers-color-scheme:dark){:root{--ink:#e6e8ec;--soft:#a6adb9;--rule:#30343c;--fill:#212429;--link:#9cbcf4;--page:#16181c}}
body{margin:0 auto;padding:20px 18px 40px;max-width:46rem;font:17px/1.55 -apple-system,system-ui,Roboto,sans-serif;color:var(--ink);background:var(--page);overflow-wrap:break-word;-webkit-text-size-adjust:100%}
body.wide{max-width:none}h1,h2,h3,h4,h5,h6{line-height:1.25;margin:1.4em 0 .5em}h1{font-size:1.6em;margin-top:.2em}h2{font-size:1.35em}h3{font-size:1.15em}h4,h5,h6{font-size:1em}
p{margin:.6em 0;white-space:pre-line}a{color:var(--link)}img{display:block;max-width:100%;height:auto;margin:1em auto;border-radius:6px}
blockquote{margin:1em 0;padding:0 1.4em;color:var(--soft)}pre,code{font:.88em/1.5 ui-monospace,Menlo,monospace}pre{background:var(--fill);padding:12px;border-radius:8px;overflow-x:auto}
ul{margin:0;padding-left:1.4em}hr{border:0;border-top:1px solid var(--rule);margin:1.6em 0}.t{overflow-x:auto;margin:1em 0}
table{border-collapse:collapse;font-size:.88em;line-height:1.4}td{border:1px solid var(--rule);padding:5px 9px;vertical-align:top;min-width:2.5em}td.n{text-align:right;font-variant-numeric:tabular-nums}
.note{color:var(--soft);font-size:.88em}section.s{border:1px solid var(--rule);border-radius:12px;padding:6px 18px 14px;margin:14px 0}
.a{list-style:none;padding:0}.a li{display:flex;gap:16px;padding:9px 0;border-top:1px solid var(--rule)}.a span{flex:1;min-width:0;overflow-wrap:anywhere}.a i,.a b{font-style:normal;font-weight:400;color:var(--soft)}
</style></head><body`
	maxPagePictures = 12 << 20
)

// Page writes p as one HTML file. pic gives the picture called src as a JPEG, or nil.
func Page(p *Paper, pic func(src string) []byte) []byte {
	var b bytes.Buffer
	e := html.EscapeString
	b.WriteString(pageHead + e(p.Title) + pageStyle)
	if p.Kind == "sheets" {
		b.WriteString(` class="wide"`)
	}
	b.WriteString(">")
	note := func(s string) { fmt.Fprintf(&b, `<p class="note">%s</p>`, e(s)) }
	if p.Kind == "archive" {
		pageArchive(&b, p, note)
		b.WriteString("</body></html>")
		return b.Bytes()
	}
	slides, sheets := p.Kind == "slides", p.Kind == "sheets"
	if !slides && !sheets && p.Title != "" && !headed(p) {
		fmt.Fprintf(&b, "<h1>%s</h1>", e(p.Title))
		if p.By != "" {
			note(p.By)
		}
	}
	left := maxPagePictures
	for i, part := range p.Parts {
		switch {
		case sheets:
			name := part.Name
			if name == "" {
				name = fmt.Sprintf("Sheet %d", i+1)
			}
			if len(p.Parts) > 1 {
				fmt.Fprintf(&b, "<h2>%s</h2>", e(name))
			}
			if len(part.Rows) == 0 {
				note("This sheet is empty.")
			} else {
				pageTable(&b, part.Rows)
			}
			if part.More && len(part.Rows) > 0 {
				note(fmt.Sprintf("The first %s rows. Open the file in its own program to see all of it.", count(len(part.Rows))))
			}
		case slides:
			fmt.Fprintf(&b, `<section class="s"><p class="note">Slide %s</p>`, e(part.Name))
			pageBlocks(&b, part.Blocks, pic, &left)
			b.WriteString("</section>")
		default:
			pageBlocks(&b, part.Blocks, pic, &left)
		}
	}
	switch {
	case len(p.Parts) == 0:
		note("There is nothing in this file.")
	case p.More && !sheets:
		note("There is more in this document. Open it in its own program to see all of it.")
	}
	switch {
	case slides:
		note("These are the words and pictures of the slides. Their design isn’t shown.")
	case !sheets:
		note("This is the text and the pictures. Pages and fonts of the original aren’t shown.")
	}
	b.WriteString("</body></html>")
	return b.Bytes()
}

// headed says whether the document begins with its own title.
func headed(p *Paper) bool {
	if len(p.Parts) == 0 {
		return false
	}
	for _, x := range p.Parts[0].Blocks {
		if x.K == "h" && x.N <= 1 && strings.TrimSpace(words(x)) == p.Title {
			return true
		}
	}
	return false
}

func pageBlocks(b *bytes.Buffer, all []Block, pic func(string) []byte, left *int) {
	for i, x := range all {
		switch x.K {
		case "h":
			n := min(max(x.N, 1)+1, 6)
			fmt.Fprintf(b, "<h%d>", n)
			pageRuns(b, x.T)
			fmt.Fprintf(b, "</h%d>", n)
		case "li":
			if i == 0 || all[i-1].K != "li" {
				b.WriteString("<ul>")
			}
			fmt.Fprintf(b, `<li style="margin-left:%dem">`, min(max(x.N, 0), 8))
			pageRuns(b, x.T)
			b.WriteString("</li>")
			if i+1 == len(all) || all[i+1].K != "li" {
				b.WriteString("</ul>")
			}
		case "quote", "pre":
			tag := map[string]string{"quote": "blockquote", "pre": "pre"}[x.K]
			b.WriteString("<" + tag + ">")
			pageRuns(b, x.T)
			b.WriteString("</" + tag + ">")
		case "hr":
			b.WriteString("<hr>")
		case "table":
			pageTable(b, x.Rows)
		case "img":
			if pic == nil || *left <= 0 {
				continue
			}
			d := pic(x.Src)
			if len(d) == 0 || len(d) > *left {
				continue
			}
			*left -= len(d)
			fmt.Fprintf(b, `<img alt="%s" src="data:image/jpeg;base64,%s">`, html.EscapeString(words(x)), base64.StdEncoding.EncodeToString(d))
		default:
			b.WriteString("<p>")
			pageRuns(b, x.T)
			b.WriteString("</p>")
		}
	}
}

func pageRuns(b *bytes.Buffer, all []Run) {
	for _, r := range all {
		var end string
		tag := func(on bool, name string) {
			if on {
				b.WriteString("<" + name + ">")
				end = "</" + name + ">" + end
			}
		}
		if a := link(r.A); a != "" {
			fmt.Fprintf(b, `<a href="%s" rel="noreferrer">`, html.EscapeString(a))
			end = "</a>"
		}
		tag(r.B, "b")
		tag(r.I, "i")
		tag(r.U, "u")
		tag(r.C, "code")
		b.WriteString(html.EscapeString(r.S) + end)
	}
}

func pageTable(b *bytes.Buffer, rows [][]string) {
	b.WriteString(`<div class="t"><table>`)
	for _, r := range rows {
		b.WriteString("<tr>")
		for _, c := range r {
			if numeric(c) {
				b.WriteString(`<td class="n">`)
			} else {
				b.WriteString("<td>")
			}
			b.WriteString(html.EscapeString(c) + "</td>")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</table></div>")
}

func numeric(s string) bool {
	return s != "" && strings.ContainsAny(s, "0123456789") && strings.Trim(s, "0123456789.,-+%() \u00a0\u202f$€£¥") == ""
}

func pageArchive(b *bytes.Buffer, p *Paper, note func(string)) {
	if p.Count == 0 && len(p.Items) == 0 {
		note("This archive is empty.")
		return
	}
	files := count(p.Count) + " files"
	if p.Count == 1 {
		files = "1 file"
	}
	fmt.Fprintf(b, "<p>%s, %s unpacked</p>", files, bytesOf(p.Size))
	b.WriteString(`<ul class="a">`)
	const most = 2000
	for i, x := range p.Items {
		if i == most {
			break
		}
		at := strings.LastIndexByte(strings.TrimSuffix(x.Name, "/"), '/') + 1
		fmt.Fprintf(b, "<li><span><i>%s</i>%s</span><b>", html.EscapeString(x.Name[:at]), html.EscapeString(x.Name[at:]))
		if !x.Dir {
			b.WriteString(bytesOf(x.Size))
		}
		b.WriteString("</b></li>")
	}
	b.WriteString("</ul>")
	if len(p.Items) > most {
		note(fmt.Sprintf("Only the first %s are listed.", count(most)))
	} else if p.More {
		note("There are more files in this archive. Only the first ones are listed.")
	}
}

func count(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// bytesOf writes a size as the apps do.
func bytesOf(n int64) string {
	if n == 1 {
		return "1 byte"
	} else if n < 1000 {
		return fmt.Sprintf("%d bytes", n)
	}
	v, i := float64(n), -1
	for v >= 999.5 && i < 3 || i < 0 {
		v /= 1000
		i++
	}
	s := count(int(math.Round(v)))
	if v < 9.95 {
		s = fmt.Sprintf("%.1f", v)
	}
	return s + " " + []string{"KB", "MB", "GB", "TB"}[i]
}
