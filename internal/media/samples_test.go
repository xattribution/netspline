package media

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestSamples compares what the pieces hold with what ffmpeg finds in the file itself, picture
// by picture and sample by sample. NETSPLINE_SAMPLES=<folder of films and sound> has it run;
// ci/view/samples.py makes some.
func TestSamples(t *testing.T) {
	dir := os.Getenv("NETSPLINE_SAMPLES")
	if dir == "" {
		dir = "testdata"
	} else if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Fatal(err)
	}
	all, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, p := range all {
		if !Exts[ext(p)] {
			continue
		}
		t.Run(filepath.Base(p), func(t *testing.T) { compare(t, p) })
	}
}

func ffmpeg(t *testing.T, args ...string) string {
	t.Helper()
	c := exec.Command("ffmpeg", append([]string{"-hide_banner", "-loglevel", "error"}, args...)...)
	var e bytes.Buffer
	c.Stderr = &e
	b, err := c.Output()
	if err != nil {
		t.Fatalf("ffmpeg %v: %v %s", args, err, e.String())
	}
	if e.Len() > 0 {
		t.Logf("ffmpeg says: %.300s", e.String())
	}
	return string(b)
}

func compare(t *testing.T, p string) {
	fh, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	st, _ := fh.Stat()
	began := time.Now()
	f, err := Open(fh, st.Size(), p)
	if err != nil {
		t.Logf("not opened: %v", err)
		return
	}
	line := fmt.Sprintf("%s, %.1f s, %d pieces, opened in %v:", f.Box, f.Secs, len(f.Pieces), time.Since(began).Round(time.Millisecond))
	for _, x := range f.Tracks {
		line += fmt.Sprintf(" [%d %s %s %q as %q %s]", x.ID, x.Kind, x.Name, x.Codec, x.As, x.Lang)
	}
	t.Log(line)
	v, a := f.first(Video), f.first(Audio)
	pick := Pick{}
	if v != nil && v.packs() {
		pick.Video = v
	}
	if a != nil {
		if pick.Flac = a.As != ""; pick.Flac || a.packs() {
			pick.Audio = a
		}
	}
	if pick.Video == nil && pick.Audio == nil {
		return
	}
	out := filepath.Join(t.TempDir(), "out.mp4")
	w, _ := os.Create(out)
	if err := f.Setup(w, fh, pick); err != nil {
		t.Fatal(err)
	}
	began = time.Now()
	n := len(f.Pieces)
	if n > 60 {
		n = 60
	}
	for i := range n {
		if err := f.Piece(w, fh, i, pick); err != nil && err != ErrNothing {
			t.Fatalf("piece %d: %v", i, err)
		}
	}
	w.Close()
	ws, _ := os.Stat(out)
	t.Logf("%s: %d MB of pieces in %v", pick.Type(), ws.Size()>>20, time.Since(began).Round(time.Millisecond))
	if os.Getenv("NETSPLINE_SAMPLES") == "" || n < len(f.Pieces) {
		return
	}
	hashes := func(file, kind string, id int) []string {
		args := []string{"-i", file, "-map", kind, "-fps_mode", "passthrough", "-f", "framemd5"}
		if kind[0] != '0' || strings.Contains(kind, "a") {
			args = append(args, "-c:a", "pcm_s16le", "-ac", "2", "-f", "md5")
		}
		var got []string
		for _, l := range strings.Split(ffmpeg(t, append(args, "-")...), "\n") {
			if l != "" && l[0] != '#' {
				k := strings.Split(l, ",")
				got = append(got, strings.TrimSpace(k[len(k)-1]))
			}
		}
		return got
	}
	if pick.Video != nil {
		x, y := hashes(p, "0:v:0", 0), hashes(out, "0:v:0", 0)
		same := 0
		for i := range min(len(x), len(y)) {
			if x[i] == y[i] {
				same++
			}
		}
		t.Logf("pictures: %d of %d are the same, %d came out", same, len(x), len(y))
		if same != len(x) || len(y) != len(x) {
			t.Errorf("pictures differ")
		}
	}
	if pick.Audio != nil {
		pcm := func(file string) []byte {
			return []byte(ffmpeg(t, "-drc_scale", "0", "-i", file, "-map", "0:a:0", "-ac", "2", "-f", "s16le", "-"))
		}
		x, y := pcm(p), pcm(out)
		// how far apart, at the best small shift
		best, shift := 1e18, 0
		for s := -4096; s <= 4096; s++ {
			if s%16 != 0 && pick.Audio.kind != "pcm" {
				if s > 1200 || s < -1200 {
					continue
				}
			}
			if d := apart(x, y, s, 6000); d < best {
				best, shift = d, s
			}
		}
		full := apart(x, y, shift, 1<<30)
		t.Logf("sound: %d and %d samples, shifted by %d, they differ by %.4f of the signal", len(x)/4, len(y)/4, shift, full)
		if full > .02 {
			t.Errorf("the sound differs")
		}
	}
}

// apart is the energy of the difference of two sounds as a share of the first one's.
func apart(x, y []byte, shift, most int) float64 {
	at := func(b []byte, i int) float64 { return float64(int16(uint16(b[4*i]) | uint16(b[4*i+1])<<8)) }
	d, e := 0.0, 1.0
	// a level of its own is no difference: programs mix one channel into two in two ways
	var xy, yy float64
	from := 0
	if most < 1<<20 {
		from = len(x) / 8
	}
	for i := from; i < len(x)/4 && i < from+most; i++ {
		k := i + shift
		if k < 0 || k >= len(y)/4 {
			continue
		}
		a, b := at(x, i), at(y, k)
		e, xy, yy = e+a*a, xy+a*b, yy+b*b
	}
	if yy == 0 || xy <= 0 {
		return 1
	}
	if g := xy / yy; g < .6 || g > 1.6 {
		return 1
	}
	d = e - xy*xy/yy
	return d / e
}
