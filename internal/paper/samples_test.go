package paper

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestSamples reads every document and archive in NETSPLINE_SAMPLES and says what it found.
func TestSamples(t *testing.T) {
	dir := os.Getenv("NETSPLINE_SAMPLES")
	if dir == "" {
		dir = "testdata"
	}
	all, _ := filepath.Glob(filepath.Join(dir, "*", "*"))
	for _, p := range all {
		if !Exts[ext(p)] {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		st, _ := f.Stat()
		began := time.Now()
		x, err := Read(f, st.Size(), p)
		if err != nil {
			t.Logf("%-20s %v", filepath.Base(p), err)
			continue
		}
		b, _ := json.Marshal(x)
		t.Logf("%-20s %6v %7d bytes: %.900s", filepath.Base(p), time.Since(began).Round(time.Millisecond), len(b), b)
		f.Close()
	}
}
