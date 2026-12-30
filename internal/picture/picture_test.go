package picture

import (
	"bytes"
	"errors"
	"image/jpeg"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makeTest(t *testing.T, p string, side int) ([]byte, error) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return Make(bytes.NewReader(b), int64(len(b)), p, side)
}

// Every sample has a red sign at its top left. It has to be there whatever the file says
// about which way it is turned.
func TestPictures(t *testing.T) {
	for _, c := range []struct {
		name string
		tall bool
	}{{"exif-1.jpg", false}, {"exif-2.jpg", false}, {"exif-3.jpg", false}, {"exif-4.jpg", false}, {"exif-5.jpg", false}, {"exif-6.jpg", false}, {"exif-7.jpg", false}, {"exif-8.jpg", false},
		{"phone-turned.heic", true}, {"still.jxl", false}, {"layers.psd", false}, {"scan-jpeg.tif", false}, {"moves.webp", false}, {"raw.dng", false}, {"wide-color.jpg", false}} {
		b, err := makeTest(t, "testdata/"+c.name, Small)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		m, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		w, h := m.Bounds().Dx(), m.Bounds().Dy()
		if (h > w) != c.tall || max(w, h) > Small {
			t.Errorf("%s is %d x %d", c.name, w, h)
		}
		s := h / 12
		r, g, bl, _ := m.At(s+s/3, s+s/3).RGBA() // in the corner of the sign, off its letters
		if r>>8 < 150 || g>>8 > 90 || bl>>8 > 90 {
			t.Errorf("%s: %d %d %d where the red sign should be", c.name, r>>8, g>>8, bl>>8)
		}
	}
}

func TestWideColorsStay(t *testing.T) {
	b, err := makeTest(t, "testdata/wide-color.jpg", Small)
	if err != nil {
		t.Fatal(err)
	}
	if icc := readJPEGHead(bytes.NewReader(b), int64(len(b))).icc; len(icc) < 300 || !bytes.Contains(icc, []byte("\x00P\x003")) {
		t.Errorf("a profile of %d bytes", len(icc))
	}
	if p := displayP3(); len(p)%4 != 0 || int(p[2])<<8|int(p[3]) != len(p) || string(p[36:40]) != "acsp" {
		t.Error("the profile made here is broken")
	}
}

func TestFilmsSoundAndModels(t *testing.T) {
	for _, n := range []string{"film.mkv", "camera.mts", "old-divx.avi", "hevc-10bit.mov", "flash.flv", "h264-aac.mp4", "cover.mp3", "cover.flac", "cover.m4a"} {
		if b, err := makeTest(t, "../media/testdata/"+n, Small); err != nil || len(b) < 1500 {
			t.Errorf("%s: %d bytes, %v", n, len(b), err)
		}
	}
	for _, n := range []string{"testdata/part.stl", "../paper/testdata/book.epub", "../paper/testdata/plan.odt"} {
		if b, err := makeTest(t, n, Small); err != nil || len(b) < 1500 {
			t.Errorf("%s: %d bytes, %v", n, len(b), err)
		}
	}
	if _, err := makeTest(t, "../media/testdata/vp9-opus.webm", Small); err == nil {
		t.Error("VP9 has no decoder here; browsers draw it themselves")
	}
}

// A file that says it is enormous costs nothing.
func TestTooLarge(t *testing.T) {
	began := time.Now()
	if _, err := makeTest(t, "testdata/bomb.png", Small); !errors.Is(err, ErrLarge) || time.Since(began) > time.Second {
		t.Error(err, time.Since(began))
	}
	if memory.left != budget {
		t.Error("memory was taken and not given back:", budget-memory.left)
	}
}

func TestDamagedFiles(t *testing.T) {
	all, _ := filepath.Glob("testdata/*")
	more, _ := filepath.Glob("../paper/testdata/*")
	rnd := rand.New(rand.NewSource(2))
	for _, p := range append(all, more...) {
		whole, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		for i := range 40 {
			b := bytes.Clone(whole)
			for range 1 + rnd.Intn(20) {
				at := rnd.Intn(len(b))
				if i%2 == 0 {
					at = rnd.Intn(min(len(b), 1500))
				}
				b[at] = byte(rnd.Intn(256))
			}
			if i%5 == 0 {
				b = b[:1+rnd.Intn(len(b)-1)]
			}
			_, _ = Make(bytes.NewReader(b), int64(len(b)), p, Small)
		}
		if d := time.Since(began); d > 40*time.Second {
			t.Errorf("%s: %v", p, d)
		}
	}
	if memory.left != budget {
		t.Error("memory was taken and not given back:", budget-memory.left)
	}
}
