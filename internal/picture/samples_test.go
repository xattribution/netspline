package picture

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestSamples makes a small picture of every file in NETSPLINE_SAMPLES and its folders, and
// leaves them in NETSPLINE_OUT to be looked at.
func TestSamples(t *testing.T) {
	dir, out := os.Getenv("NETSPLINE_SAMPLES"), os.Getenv("NETSPLINE_OUT")
	if dir == "" {
		dir = "testdata"
	}
	all, _ := filepath.Glob(filepath.Join(dir, "*"))
	more, _ := filepath.Glob(filepath.Join(dir, "*", "*"))
	for _, p := range append(all, more...) {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		st, _ := f.Stat()
		if st.IsDir() {
			continue
		}
		for _, side := range []int{Small, Screen} {
			began := time.Now()
			b, err := Make(f, st.Size(), p, side)
			took := time.Since(began).Round(time.Millisecond)
			if err != nil {
				t.Logf("%-28s %4d  %6v  no: %v", filepath.Base(p), side, took, err)
				continue
			}
			t.Logf("%-28s %4d  %6v  %d KB", filepath.Base(p), side, took, len(b)>>10)
			if out != "" {
				if err := os.WriteFile(filepath.Join(out, filepath.Base(p)+map[int]string{Small: ".jpg", Screen: ".large.jpg"}[side]), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		f.Close()
	}
}
