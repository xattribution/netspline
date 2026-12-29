package main

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleFile(t *testing.T, kind, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "internal", kind, "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (e *tenv) sample(kind, name, to string) {
	e.t.Helper()
	p := filepath.Join(e.data, filepath.FromSlash(to))
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, sampleFile(e.t, kind, name), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func TestViewFiles(t *testing.T) {
	e := setup(t)
	e.sample("picture", "phone-turned.heic", "PROJECTS/see/phone.heic")
	e.sample("media", "film.mkv", "PROJECTS/see/film.mkv")
	e.sample("paper", "plan.docx", "PROJECTS/see/plan.docx")
	e.sample("paper", "things.7z", "PROJECTS/see/things.7z")

	wide := func(b []byte) int {
		m, err := jpeg.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%v: %.60q", err, b)
		}
		return max(m.Width, m.Height)
	}
	if w := wide(e.do("GET", "/api/thumb?path=PROJECTS/see/phone.heic", nil, 200)); w != 360 {
		t.Error("the small one is", w)
	}
	for _, s := range []string{"screen", "whole"} {
		if w := wide(e.do("GET", "/api/thumb?size="+s+"&path=PROJECTS/see/phone.heic", nil, 200)); w != 400 {
			t.Error(s, w)
		}
	}
	wide(e.do("GET", "/api/thumb?path=PROJECTS/see/film.mkv", nil, 200))
	e.do("GET", "/api/thumb?path=PROJECTS/see/things.7z", nil, 404)

	at := "/api/media?path=PROJECTS/see/film.mkv&what="
	var info struct {
		Secs   float64
		Pieces []float64
		Tracks []struct {
			ID              int
			Kind, Codec, As string
		}
	}
	if err := json.Unmarshal(e.do("GET", at+"info", nil, 200), &info); err != nil || len(info.Tracks) != 5 || info.Tracks[1].As != "flac" || len(info.Pieces) < 2 {
		t.Fatalf("%+v %v", info, err)
	}
	if b := e.do("GET", at+"setup&v=1&a=2&flac=1", nil, 200); string(b[4:8]) != "ftyp" || !bytes.Contains(b, []byte("dfLa")) {
		t.Errorf("%.40q", b)
	}
	if b := e.do("GET", at+"piece&n=1&v=1&a=3", nil, 200); string(b[4:8]) != "moof" {
		t.Errorf("%.40q", b)
	}
	e.do("GET", at+"piece&n=99&v=1", nil, 204)
	e.do("GET", at+"piece&n=-1&v=1", nil, 204)
	e.do("GET", at+"piece&n=0", nil, 400)
	e.do("GET", at+"nonsense", nil, 400)
	if b := e.do("GET", at+"lines&n=0&s=4", nil, 200); !strings.Contains(string(b), "Line 1 in English") {
		t.Errorf("%s", b)
	}
	if b := string(e.do("GET", at+"list&v=1&a=3", nil, 200)); !strings.Contains(b, "#EXT-X-MAP") || strings.Count(b, "#EXTINF") != len(info.Pieces) {
		t.Error(b)
	}
	e.do("GET", "/api/media?path=PROJECTS/see/plan.docx", nil, 415)

	if b := e.do("GET", "/api/paper?path=PROJECTS/see/plan.docx", nil, 200); !strings.Contains(string(b), "Garden plan") {
		t.Errorf("%.80s", b)
	}
	wide(e.do("GET", "/api/paper?path=PROJECTS/see/plan.docx&part=word/media/image1.jpg", nil, 200))
	e.do("GET", "/api/paper?path=PROJECTS/see/plan.docx&part=word/document.xml", nil, 404)
	if b := e.do("GET", "/api/paper?path=PROJECTS/see/plan.docx&as=page", nil, 200); !strings.HasPrefix(string(b), "<!doctype html>") || !strings.Contains(string(b), "data:image/jpeg;base64,") {
		t.Errorf("as a page: %.200s", b)
	}
	if b := e.do("GET", "/api/paper?path=PROJECTS/see/things.7z", nil, 200); !strings.Contains(string(b), "garden/readme.txt") {
		t.Errorf("%s", b)
	}
	// nobody sees more of a file this way than by opening it
	for _, p := range []string{"thumb?", "media?", "paper?", "thumb?size=screen&"} {
		req, _ := http.NewRequest("GET", e.srv.URL+"/api/"+p+"path=PROJECTS/see/film.mkv", nil)
		if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode != 401 {
			t.Error(p, r.StatusCode, err)
		}
		for _, bad := range []string{"../../etc/passwd", "PROJECTS/see", "PROJECTS/see/../../x", "NOPE/x.mkv"} {
			req, _ := http.NewRequest("GET", e.srv.URL+"/api/"+p+"path="+url.QueryEscape(bad), nil)
			req.Header = http.Header{}
			for _, c := range e.c.Jar.Cookies(req.URL) {
				req.AddCookie(c)
			}
			if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode != 404 {
				t.Error(p, bad, r.StatusCode, err)
			}
		}
	}
}

// Looking closer at a file behind a link for one download is that download, and everything
// that belongs to it is free for the one who had it.
func TestViewCountsBehindALink(t *testing.T) {
	e := setup(t)
	e.sample("picture", "phone-turned.heic", "PROJECTS/see/phone.heic")
	e.sample("media", "film.mkv", "PROJECTS/see/film.mkv")
	e.sample("paper", "plan.docx", "PROJECTS/see/plan.docx")
	for _, c := range []struct{ file, first, more string }{
		{"phone.heic", "thumb?size=screen", "raw?"},
		{"film.mkv", "media?what=info", "media?what=piece&n=0&v=1"},
		{"plan.docx", "paper?", "paper?part=word/media/image1.jpg"},
	} {
		s := e.share(map[string]any{"path": "PROJECTS/see/" + c.file, "mode": "link", "max_downloads": 1})
		get := func(v *http.Client, what string) int {
			r, err := v.Get(e.srv.URL + "/s/" + s.ID + "/" + what)
			if err != nil {
				t.Fatal(err)
			}
			r.Body.Close()
			return r.StatusCode
		}
		one, two := visitorOf(), visitorOf()
		if c.file != "plan.docx" { // the small picture is part of the page
			for range 3 {
				if got := get(one, "thumb"); got != 200 {
					t.Error(c.file, "small", got)
				}
			}
		}
		for _, what := range []string{c.first, c.more, c.first} {
			if got := get(one, what); got != 200 {
				t.Error(c.file, what, got)
			}
		}
		for _, what := range []string{c.first, c.more, "raw", "dl"} {
			if got := get(two, what); got != 410 {
				t.Error(c.file, what, "for a second visitor:", got)
			}
		}
	}
	// the page the apps get is never served from the address of links
	s := e.share(map[string]any{"path": "PROJECTS/see/plan.docx", "mode": "link"})
	if r, err := visitorOf().Get(e.srv.URL + "/s/" + s.ID + "/paper?as=page"); err != nil || r.Header.Get("Content-Type") != "application/json" {
		t.Error("a page behind a link:", r.Header.Get("Content-Type"), err)
	}
	// a page says how the file is to be shown
	s = e.share(map[string]any{"path": "PROJECTS/see", "mode": "link"})
	for file, kind := range map[string]string{"phone.heic": "made", "film.mkv": "video", "plan.docx": "paper"} {
		r, err := visitorOf().Get(e.srv.URL + "/s/" + s.ID + "?p=" + file)
		if err != nil {
			t.Fatal(err)
		}
		b := new(bytes.Buffer)
		_, _ = b.ReadFrom(r.Body)
		r.Body.Close()
		if !strings.Contains(b.String(), `data-show="`+kind+`"`) {
			t.Error(file, "isn't shown as", kind)
		}
	}
}

func TestKindsAndTypes(t *testing.T) {
	for _, c := range []struct {
		ext  string
		size int64
		want string
	}{{"ts", 4000, "code"}, {"ts", 40 << 20, "video"}, {"mts", 1, "video"}, {"jxl", 1, "image"}, {"m4b", 1, "audio"}} {
		if got := kindOfFile(c.ext, c.size); got != c.want {
			t.Errorf("%s of %d bytes is %s", c.ext, c.size, got)
		}
	}
	for name, want := range map[string]string{"A.MP4": "video/mp4", "b.mkv": "video/x-matroska", "c.m4a": "audio/mp4", "d.HEIC": "image/heic", "e.pdf": "application/pdf"} {
		if got := typeOf(name); got != want {
			t.Errorf("%s is %s", name, got)
		}
	}
}

// A file is only handed to the computer's own programs when it is one to look at.
func TestViewable(t *testing.T) {
	for _, n := range []string{"a.docx", "b.MP4", "c.pdf", "d.stl", "e.zip", "f.log", "g.heic"} {
		if !viewable(n) {
			t.Error(n, "isn't opened")
		}
	}
	for _, n := range []string{"a.exe", "b.bat", "c.ps1", "d.sh", "e.js", "f.app", "g.lnk", "h.html", "i.svg", "j.dmg", "k", "l.msi", "m.docm", "n.jar", "o.py", "photo.jpg.exe", "p.url", "q.desktop", "r.command", "s.iso", "t.scr", "u.hta"} {
		if viewable(n) {
			t.Error(n, "is opened")
		}
	}
}
