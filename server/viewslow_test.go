package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Visitors who ask for a part of a film and then take nothing of it don't keep anyone else
// from looking at theirs, however many they are.
func TestVisitorsWhoTakeNothing(t *testing.T) {
	e := setup(t)
	const secs, rate, ch = 5, 96000, 8 // noise, so that a piece of it is larger than what the system holds for a connection
	data := make([]byte, secs*rate*ch*3)
	_, _ = rand.New(rand.NewSource(1)).Read(data)
	h := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(36+len(data)))...)
	h = append(h, "WAVEfmt \x10\x00\x00\x00\x01\x00"...)
	h = binary.LittleEndian.AppendUint16(h, ch)
	h = binary.LittleEndian.AppendUint32(h, rate)
	h = binary.LittleEndian.AppendUint32(h, rate*ch*3)
	h = binary.LittleEndian.AppendUint16(h, ch*3)
	h = binary.LittleEndian.AppendUint16(h, 24)
	h = append(append(h, "data"...), binary.LittleEndian.AppendUint32(nil, uint32(len(data)))...)
	if err := os.WriteFile(filepath.Join(e.data, "PROJECTS", "noise.wav"), append(h, data...), 0o644); err != nil {
		t.Fatal(err)
	}
	s := e.share(map[string]any{"path": "PROJECTS/noise.wav", "mode": "link"})
	u, _ := url.Parse(e.srv.URL)
	for i := range 14 {
		c, err := net.Dial("tcp", u.Host)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.(*net.TCPConn).SetReadBuffer(4096)
		fmt.Fprintf(c, "GET /s/%s/media?what=piece&n=0&a=1&flac=1 HTTP/1.1\r\nHost: %s\r\n\r\n", s.ID, u.Host)
		if i > 10 { // more than one address may have wait for their turn
			continue
		}
		_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
		if l, err := bufio.NewReaderSize(c, 16).ReadString('\n'); err != nil || l != "HTTP/1.1 200 OK\r\n" {
			t.Fatal(i, l, err)
		}
	}
	mine := &http.Client{Jar: e.c.Jar, Timeout: 5 * time.Second}
	r, err := mine.Get(e.srv.URL + "/api/media?path=PROJECTS/noise.wav&what=info")
	if err != nil {
		t.Fatal("the owner waits for strangers:", err)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
}

// unplugged is a file on a disk that goes off after some of it was read.
type unplugged struct {
	io.ReaderAt
	left int
}

func (u *unplugged) ReadAt(b []byte, off int64) (int, error) {
	if u.left -= len(b); u.left < 0 {
		return 0, errors.New("the network name is no longer available")
	}
	return u.ReaderAt.ReadAt(b, off)
}

// A file that couldn't be read once is looked at again the next time, and nobody is told
// that it is damaged.
func TestReadAgainAfterABreak(t *testing.T) {
	e := setup(t)
	for _, c := range []struct {
		kind, name, q string
		serve         func(http.ResponseWriter, *http.Request, lookAt)
		no            int
	}{
		{"picture", "exif-1.jpg", "size=screen", e.app.servePicture, 404},
		{"media", "film.mkv", "what=info", e.app.serveMedia, 503},
		{"media", "h264-aac.mp4", "what=piece&n=0&v=1", e.app.serveMedia, 503},
		{"paper", "plan.docx", "", e.app.servePaper, 503},
	} {
		b := sampleFile(t, c.kind, c.name)
		for _, left := range []int{0, 5000, len(b) / 2, 1 << 30} {
			w := httptest.NewRecorder()
			c.serve(w, httptest.NewRequest("GET", "/x?"+c.q, nil), lookAt{c.name, int64(len(b)), c.name, func() (io.ReaderAt, func(), error) {
				return &unplugged{bytes.NewReader(b), left}, func() {}, nil
			}})
			if left == 1<<30 && w.Code != 200 || left == 0 && w.Code != c.no || w.Code != 200 && w.Code != c.no {
				t.Errorf("%s, read up to %d: %d %.80s", c.name, left, w.Code, w.Body)
			}
		}
	}
}
