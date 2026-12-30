package main

// Looking at files: small pictures of them, films and sound in pieces a browser can play, and
// what stands in documents. internal/picture, internal/media and internal/paper do the work;
// here is who may ask, what is kept, and how much is done at one time.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"netspline/internal/media"
	"netspline/internal/paper"
	"netspline/internal/picture"
)

// lookAt is a file that someone looks at: one here, or one on a connected NAS.
type lookAt struct {
	name string
	size int64
	key  string // changes with the file
	open func() (io.ReaderAt, func(), error)
}

func (a *App) lookHere(abs string, info os.FileInfo) lookAt {
	return lookAt{info.Name(), info.Size(), fmt.Sprintf("%s|%d|%d", abs, info.Size(), info.ModTime().UnixNano()), func() (io.ReaderAt, func(), error) {
		f, err := a.openNoFollow(abs)
		if err != nil {
			return nil, nil, err
		}
		return f, func() { f.Close() }, nil
	}}
}

// lookThere is for a file on a connected NAS. The user's right to read it has been checked.
func (a *App) lookThere(l *remoteLib, inner string, info os.FileInfo) lookAt {
	return lookAt{info.Name(), info.Size(), fmt.Sprintf("remote|%d|%s|%d|%d", l.ID, inner, info.Size(), info.ModTime().UnixNano()), func() (io.ReaderAt, func(), error) {
		var f io.ReadSeekCloser
		err := l.do(func(c remoteFS) (err error) { f, _, err = c.Open(inner); return })
		if err != nil {
			return nil, nil, err
		}
		return &seekAt{f: f}, func() { f.Close() }, nil
	}}
}

// lookFor finds the file a signed-in user asks for.
func (a *App) lookFor(r *http.Request) (at lookAt, ok bool) {
	u, p := userOf(r), r.URL.Query().Get("path")
	if _, _, far := a.remoteOf(p); far {
		l, rel, inner, info, err := a.remoteStat(u, p)
		if err != nil || !u.can(rel, permRead) || info.IsDir() {
			return at, false
		}
		return a.lookThere(l, inner, info), true
	}
	abs, _, err := a.resolveFor(u, p, permRead)
	if err != nil {
		return at, false
	}
	info, err := os.Stat(abs)
	if err != nil || !info.Mode().IsRegular() {
		return at, false
	}
	return a.lookHere(abs, info), true
}

// seekAt reads anywhere in something that only knows one place at a time.
type seekAt struct {
	mu sync.Mutex
	f  io.ReadSeeker
	at int64
}

func (s *seekAt) ReadAt(b []byte, off int64) (n int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at != off {
		if _, err := s.f.Seek(off, io.SeekStart); err != nil {
			return 0, err
		}
	}
	n, err = io.ReadFull(s.f, b)
	s.at = off + int64(n)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	if err != nil {
		s.at = -1
	}
	return
}

// watched notes whether a file could be read. What a device that is just going off didn't
// send says nothing about the file, and mustn't be remembered as if it did.
type watched struct {
	io.ReaderAt
	broke atomic.Bool
}

func (x *watched) ReadAt(b []byte, off int64) (int, error) {
	n, err := x.ReaderAt.ReadAt(b, off)
	if err != nil && !errors.Is(err, io.EOF) {
		x.broke.Store(true)
	}
	return n, err
}

// give sends what was made. done gives the place for making back before that, and whoever
// takes nothing or next to nothing of it is let go: what is made lies in memory until then.
func give(w http.ResponseWriter, r *http.Request, b []byte, done func()) {
	done()
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(giveStall + time.Duration(len(b))*time.Second/giveSlow))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	_ = rc.SetWriteDeadline(time.Time{})
}

const (
	giveStall = time.Minute
	giveSlow  = 16 << 10 // bytes a second
	lookEach  = 12       // things one address has made and sent at a time; more wait
)

// crowd has each address wait for its own.
type crowd struct {
	mu sync.Mutex
	at map[string]*queue
}

type queue struct {
	places chan struct{}
	users  int
}

func (c *crowd) turn(ctx context.Context, addr string) (func(), bool) {
	c.mu.Lock()
	if c.at == nil {
		c.at = map[string]*queue{}
	}
	q := c.at[addr]
	if q == nil {
		q = &queue{places: make(chan struct{}, lookEach)}
		c.at[addr] = q
	}
	q.users++
	c.mu.Unlock()
	leave := func() {
		c.mu.Lock()
		if q.users--; q.users == 0 {
			delete(c.at, addr)
		}
		c.mu.Unlock()
	}
	free, ok := turn(ctx, q.places)
	if !ok {
		leave()
		return nil, false
	}
	return func() { free(); leave() }, true
}

// turn waits for one of few places, as long as whoever asked is still there.
func turn(ctx context.Context, places chan struct{}) (func(), bool) {
	select {
	case places <- struct{}{}:
		return sync.OnceFunc(func() { <-places }), true
	case <-ctx.Done():
		return nil, false
	}
}

// ---- small pictures, and larger ones of what a browser can't show itself ----

// pictureSide is how large a picture is asked for: small for lists, about as large as a
// screen, or whole.
func pictureSide(r *http.Request) int {
	switch r.URL.Query().Get("size") {
	case "screen":
		return picture.Screen
	case "whole":
		return picture.Whole
	}
	return picture.Small
}

// thumbMade names how pictures are made. Another number makes all of them anew.
const thumbMade = "2"

func (a *App) servePicture(w http.ResponseWriter, r *http.Request, f lookAt) {
	side := pictureSide(r)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if !picture.Exts[extOf(f.name)] {
		http.NotFound(w, r)
		return
	}
	key := sha(fmt.Sprintf("%s|%d|%s", thumbMade, side, f.key))
	cache := filepath.Join(a.cfg.StateDir, "thumbs", key[:2], key+".jpg")
	w.Header().Set("ETag", `"`+key[:32]+`"`)
	if serveCachedThumb(w, r, cache) {
		return
	}
	no := func() {
		w.Header().Del("ETag")
		http.NotFound(w, r)
	}
	if t, ok := a.noPicture.Load(key); ok && time.Since(t.(time.Time)) < time.Hour { // found out before
		no()
		return
	}
	done, ok := turn(r.Context(), a.thumbSem)
	if !ok {
		return
	}
	defer done()
	if serveCachedThumb(w, r, cache) { // another request made it while this one waited
		return
	}
	in, shut, err := f.open()
	if err != nil {
		no()
		return
	}
	defer shut()
	from := &watched{ReaderAt: in}
	b, err := picture.Make(from, f.size, f.name, side)
	if err != nil {
		if !from.broke.Load() {
			a.noPicture.Store(key, time.Now())
		}
		no()
		return
	}
	if side != picture.Whole { // those are as large as the files themselves
		a.saveThumb(cache, b)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	give(w, r, b, done)
}

// ---- films and sound ----

// films are the ones looked through last: what is in a file is needed again for every piece
// of it, and finding it out means reading its list of frames.
type films struct {
	mu  sync.Mutex
	all []*film
}

type film struct {
	key  string
	once sync.Once
	f    *media.File
	err  error
	used time.Time
}

const keepFilms = 6

func (x *films) get(key string) *film {
	x.mu.Lock()
	defer x.mu.Unlock()
	now := time.Now()
	oldest := -1
	keep := x.all[:0]
	for _, f := range x.all {
		if now.Sub(f.used) < 10*time.Minute || f.key == key {
			keep = append(keep, f)
		}
	}
	clear(x.all[len(keep):])
	x.all = keep
	for i, f := range x.all {
		if f.key == key {
			f.used = now
			return f
		}
		if oldest < 0 || f.used.Before(x.all[oldest].used) {
			oldest = i
		}
	}
	f := &film{key: key, used: now}
	if len(x.all) < keepFilms {
		x.all = append(x.all, f)
	} else {
		x.all[oldest] = f
	}
	return f
}

// forget has the file looked through again the next time.
func (x *films) forget(f *film) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.all = slices.DeleteFunc(x.all, func(o *film) bool { return o == f })
}

// serveMedia answers what a player asks about a film or a sound: info (what is in it),
// setup and piece (a part of it), lines (the subtitles of a part), list (all of it for a
// player that takes HLS) and still (one picture, for whoever has a decoder for it).
func (a *App) serveMedia(w http.ResponseWriter, r *http.Request, f lookAt) {
	q := r.URL.Query()
	fail := func(code int, what string) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": what, "code": "kind"})
	}
	if !media.Exts[extOf(f.name)] {
		fail(http.StatusUnsupportedMediaType, "This kind of file can't be taken apart.")
		return
	}
	done, ok := turn(r.Context(), a.mediaSem)
	if !ok {
		return
	}
	defer done()
	in, shut, err := f.open()
	if err != nil {
		fail(http.StatusNotFound, "The file isn't there any more.")
		return
	}
	defer shut()
	from := &watched{ReaderAt: in}
	in = from
	const away = "The file can't be read right now."
	m := a.films.get(f.key)
	m.once.Do(func() {
		if m.f, m.err = media.Open(in, f.size, f.name); from.broke.Load() {
			if a.films.forget(m); m.err != nil {
				m.err = errPeerOffline
			}
		}
	})
	if errors.Is(m.err, errPeerOffline) {
		fail(http.StatusServiceUnavailable, away)
		return
	}
	if errors.Is(m.err, media.ErrCut) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnsupportedMediaType)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "The end of this file is missing.", "code": "cut"})
		return
	}
	if m.err != nil {
		fail(http.StatusUnsupportedMediaType, "This file can't be taken apart.")
		return
	}
	num := func(k string) int { v, _ := strconv.Atoi(q.Get(k)); return v }
	pick := media.Pick{Video: m.f.Track(num("v")), Audio: m.f.Track(num("a")), Flac: q.Get("flac") == "1"}
	if pick.Video != nil && pick.Video.Kind != media.Video {
		pick.Video = nil
	}
	if pick.Audio != nil && pick.Audio.Kind != media.Audio {
		pick.Audio = nil
	}
	var out bytes.Buffer
	kind := "video/mp4"
	switch what := q.Get("what"); what {
	case "", "info":
		kind = "application/json"
		err = json.NewEncoder(&out).Encode(m.f.Info)
	case "setup", "piece":
		if pick.Video == nil && pick.Audio == nil {
			fail(http.StatusBadRequest, "Say which picture or sound.")
			return
		}
		if pick.Video == nil {
			kind = "audio/mp4"
		}
		if what == "setup" {
			err = m.f.Setup(&out, in, pick)
		} else {
			err = m.f.Piece(&out, in, num("n"), pick)
		}
	case "lines":
		t := m.f.Track(num("s"))
		if t == nil || t.Kind != media.Text {
			fail(http.StatusBadRequest, "Say which subtitles.")
			return
		}
		kind = "application/json"
		var l []media.Line
		if l, err = m.f.Lines(in, num("n"), t); err == nil {
			err = json.NewEncoder(&out).Encode(l)
		}
	case "still":
		var s media.Still
		if s, err = m.f.Still(in, .1); err == nil {
			err = m.f.Film(&out, s)
		}
	case "list":
		kind = "application/vnd.apple.mpegurl"
		out.WriteString(m.f.Playlist(func(n int) string {
			v := url.Values{}
			for k := range q {
				v.Set(k, q.Get(k))
			}
			if v.Set("what", "setup"); n >= 0 {
				v.Set("what", "piece")
				v.Set("n", strconv.Itoa(n))
			}
			return "?" + v.Encode()
		}))
	default:
		fail(http.StatusBadRequest, "That can't be asked.")
		return
	}
	if errors.Is(err, media.ErrNothing) { // past where a broken file ends
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil && from.broke.Load() {
		fail(http.StatusServiceUnavailable, away)
		return
	}
	if err != nil {
		fail(http.StatusUnsupportedMediaType, "This part of the file can't be read.")
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("ETag", `"`+sha(f.key + "|" + r.URL.RawQuery)[:32]+`"`)
	give(w, r, out.Bytes(), done)
}

// ---- documents and archives ----

// openPaper opens a document that is to be read and waits for its turn, or says why it can't.
func (a *App) openPaper(w http.ResponseWriter, r *http.Request, f lookAt) (in io.ReaderAt, done func(), ok bool) {
	if !paper.Exts[extOf(f.name)] {
		paperNo(w, http.StatusUnsupportedMediaType, "This kind of document can't be shown here.", "kind")
		return nil, nil, false
	}
	free, ok := turn(r.Context(), a.paperSem)
	if !ok {
		return nil, nil, false
	}
	in, shut, err := f.open()
	if err != nil {
		free()
		paperNo(w, http.StatusNotFound, "The file isn't there any more.", "gone")
		return nil, nil, false
	}
	return in, sync.OnceFunc(func() { shut(); free() }), true
}

func paperNo(w http.ResponseWriter, code int, what, why string) {
	w.Header().Del("ETag")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": what, "code": why})
}

func (a *App) paperHead(w http.ResponseWriter, r *http.Request, f lookAt) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("ETag", `"`+sha(f.key + "|" + r.URL.RawQuery)[:32]+`"`)
}

func readPaper(w http.ResponseWriter, in io.ReaderAt, f lookAt) *paper.Paper {
	from := &watched{ReaderAt: in}
	p, err := paper.Read(from, f.size, f.name)
	if from.broke.Load() { // half of it would look like all of it
		paperNo(w, http.StatusServiceUnavailable, "The file can't be read right now.", "away")
	} else if errors.Is(err, paper.ErrLocked) {
		paperNo(w, http.StatusUnsupportedMediaType, "This document is protected with a password.", "locked")
	} else if err != nil {
		paperNo(w, http.StatusUnsupportedMediaType, "This document can't be read.", "kind")
	} else {
		return p
	}
	return nil
}

func (a *App) servePaper(w http.ResponseWriter, r *http.Request, f lookAt) {
	in, done, ok := a.openPaper(w, r, f)
	if !ok {
		return
	}
	defer done()
	a.paperHead(w, r, f)
	if p := r.URL.Query().Get("part"); p != "" {
		b, err := paper.Picture(in, f.size, p, 1600)
		if err != nil {
			paperNo(w, http.StatusNotFound, "There is no such picture.", "gone")
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		give(w, r, b, done)
		return
	}
	p := readPaper(w, in, f)
	if p == nil {
		return
	}
	b, err := json.Marshal(p)
	if err != nil {
		paperNo(w, http.StatusInternalServerError, "This document can't be read.", "kind")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	give(w, r, b, done)
}

// servePage is the same as one HTML file with its pictures in it, for the apps on phones and
// on the Mac. They keep it as a file and let the system show it. A browser that is led here
// gets it in a sandbox, where it can't do anything as this site.
func (a *App) servePage(w http.ResponseWriter, r *http.Request, f lookAt) {
	in, done, ok := a.openPaper(w, r, f)
	if !ok {
		return
	}
	defer done()
	a.paperHead(w, r, f)
	p := readPaper(w, in, f)
	if p == nil {
		return
	}
	b := paper.Page(p, func(src string) []byte {
		if r.Context().Err() != nil {
			return nil
		}
		d, _ := paper.Picture(in, f.size, src, 1200)
		return d
	})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	give(w, r, b, done)
}

func (a *App) apiThumb(w http.ResponseWriter, r *http.Request) { a.looks(w, r, a.servePicture) }
func (a *App) apiMedia(w http.ResponseWriter, r *http.Request) { a.looks(w, r, a.serveMedia) }
func (a *App) apiPaper(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("as") == "page" { // only for the account's own apps, never behind a link
		a.looks(w, r, a.servePage)
		return
	}
	a.looks(w, r, a.servePaper)
}

func (a *App) looks(w http.ResponseWriter, r *http.Request, serve func(http.ResponseWriter, *http.Request, lookAt)) {
	f, ok := a.lookFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	serve(w, r, f)
}

// ---- the same behind a link ----

// lookMore are the questions behind a link that show more of a file than the small picture
// in a list does. They count as the file itself does: gateDownload.
func lookMore(action string, r *http.Request) bool {
	return action == "media" || action == "paper" || action == "thumb" && pictureSide(r) != picture.Small
}

// serveLook answers them, for the file abs. It returns false for anything else.
func (a *App) serveLook(w http.ResponseWriter, r *http.Request, s Share, sub, action, abs string, info os.FileInfo) bool {
	if action != "thumb" && action != "media" && action != "paper" {
		return false
	}
	if !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return true
	}
	if lookMore(action, r) {
		done, ok := a.lookers.turn(r.Context(), limitIP(a.clientIP(r)))
		if !ok {
			return true
		}
		defer done()
		if !a.gateDownload(w, r, s, cleanRel(sub), false) {
			return true
		}
	}
	a.look(w, r, action, a.lookHere(abs, info))
	return true
}

func (a *App) look(w http.ResponseWriter, r *http.Request, action string, f lookAt) {
	map[string]func(http.ResponseWriter, *http.Request, lookAt){"thumb": a.servePicture, "media": a.serveMedia, "paper": a.servePaper}[action](w, r, f)
}

// showKind is how the page behind a link shows a file: the kinds of web/app/show.js, except
// that a picture no browser shows itself is "made", for it needs one made here.
func showKind(e Entry) string {
	in := func(l string) bool { return strings.Contains(" "+l+" ", " "+e.Ext+" ") }
	switch {
	case picture.Plain[e.Ext]:
		return "image"
	case e.Kind == "image" && picture.Exts[e.Ext]:
		return "made"
	case e.Kind == "video":
		return "video"
	case e.Kind == "audio":
		return "audio"
	case e.Ext == "pdf":
		return "pdf"
	case paper.Exts[e.Ext] && !in("gz bz2 xz") || strings.HasSuffix(strings.ToLower(strings.TrimSuffix(e.Name, "."+e.Ext)), ".tar"):
		return "paper"
	case in("pages numbers key"):
		return "cover"
	case in("ttf otf woff woff2"):
		return "font"
	case in("stl obj 3mf") && e.Size < 200<<20:
		return "model"
	case e.Kind == "code" || in("txt md csv tsv log srt vtt ass"):
		return "text"
	}
	return ""
}

// lookKeys are what such a question may say, and nothing else of it goes on to a device.
var lookKeys = []string{"size", "what", "n", "v", "a", "s", "flac", "part"}

func lookQuery(r *http.Request) string {
	out := url.Values{}
	for _, k := range lookKeys {
		if v := r.URL.Query().Get(k); v != "" && len(v) < 1000 {
			out.Set(k, v)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "&" + out.Encode()
}

// lookNo is why a device can't show a file, or "" when it said something else.
func lookNo(resp *peerResp) string {
	switch resp.Status {
	case http.StatusNoContent:
		return "end"
	case http.StatusUnsupportedMediaType, http.StatusBadRequest:
		b, _ := readAllLimited(resp.Body, 4096)
		var e struct{ Code string }
		if _ = json.Unmarshal(b, &e); e.Code == "locked" || e.Code == "cut" {
			return e.Code
		}
		return "kind"
	}
	return ""
}

// lookType is the type of an answer that came from a device, or "" for one that never comes.
func lookType(s string) string {
	t, _, _ := mime.ParseMediaType(s)
	switch t {
	case "video/mp4", "audio/mp4", "application/json", "image/jpeg", "application/vnd.apple.mpegurl":
		return t
	}
	return ""
}

// ---- what kinds of files are ----

// mediaTypes are the types browsers and players go by. The computer this runs on may have
// other ideas or none: the container has no list at all, and Windows takes what some program
// wrote into its registry.
var mediaTypes = map[string]string{
	"mp4": "video/mp4", "m4v": "video/mp4", "mov": "video/quicktime", "qt": "video/quicktime", "webm": "video/webm", "mkv": "video/x-matroska", "avi": "video/x-msvideo", "3gp": "video/3gpp", "3g2": "video/3gpp2",
	"ts": "video/mp2t", "mts": "video/mp2t", "m2ts": "video/mp2t", "mpg": "video/mpeg", "mpeg": "video/mpeg", "ogv": "video/ogg", "wmv": "video/x-ms-wmv", "flv": "video/x-flv",
	"mp3": "audio/mpeg", "m4a": "audio/mp4", "m4b": "audio/mp4", "aac": "audio/aac", "ogg": "audio/ogg", "oga": "audio/ogg", "opus": "audio/ogg", "wav": "audio/wav", "flac": "audio/flac", "weba": "audio/webm", "mka": "audio/x-matroska", "aif": "audio/aiff", "aiff": "audio/aiff", "ac3": "audio/ac3", "wma": "audio/x-ms-wma",
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "jfif": "image/jpeg", "png": "image/png", "apng": "image/apng", "gif": "image/gif", "webp": "image/webp", "avif": "image/avif", "bmp": "image/bmp", "ico": "image/x-icon", "svg": "image/svg+xml", "tif": "image/tiff", "tiff": "image/tiff", "heic": "image/heic", "heif": "image/heif", "jxl": "image/jxl",
	"pdf": "application/pdf",
}

func typeOf(name string) string {
	e := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if t := mediaTypes[e]; t != "" {
		return t
	}
	return mime.TypeByExtension("." + e)
}
