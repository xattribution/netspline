package picture

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// flat is a picture of one color that takes no memory.
type flat struct {
	w, h int
	m    color.Model
}

func (f flat) ColorModel() color.Model { return f.m }
func (f flat) Bounds() image.Rectangle { return image.Rect(0, 0, f.w, f.h) }
func (f flat) At(x, y int) color.Color { return f.m.Convert(color.Gray{Y: 90}) }
func (f flat) Opaque() bool            { return true }

// slab is a model of n sides, each as large as the picture it is drawn in.
func slab(n int) []byte {
	b := binary.LittleEndian.AppendUint32(make([]byte, 80), uint32(n))
	for i := range n {
		b = append(b, make([]byte, 12)...)
		for _, v := range []float32{0, 0, float32(i % 7), 1000, 0, float32(i % 7), 0, 1000, float32(i % 7)} {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
		}
		b = append(b, 0, 0)
	}
	return b
}

// TestSmallFilesThatGrow makes pictures of files that are small and made to be costly.
func TestSmallFilesThatGrow(t *testing.T) {
	if slow {
		t.Skip("time and memory are measured without the race detector, in a step of its own")
	}
	enc := func(m image.Image) []byte {
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, m); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	gray := enc(flat{19000, 19000, color.GrayModel})
	var large bytes.Buffer
	_ = jpeg.Encode(&large, flat{12000, 12000, color.GrayModel}, nil)
	for _, x := range []struct {
		name string
		b    []byte
		side int
	}{
		{"gray.png", gray, Small}, {"gray.png", gray, Whole}, {"large.jpg", large.Bytes(), Whole}, {"slab.stl", slab(60_000), Screen},
	} {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		before, most, over := m.Sys-m.HeapReleased, atomic.Uint64{}, make(chan bool)
		go func() {
			for {
				select {
				case <-over:
					return
				case <-time.After(10 * time.Millisecond):
					var m runtime.MemStats
					runtime.ReadMemStats(&m)
					most.Store(max(most.Load(), m.Sys-m.HeapReleased))
				}
			}
		}()
		began := time.Now()
		out, err := Make(bytes.NewReader(x.b), int64(len(x.b)), x.name, x.side)
		took := time.Since(began)
		close(over)
		grown := max(int64(most.Load())-int64(before), 0) >> 20
		t.Logf("%s, %d: %d KB in, %d KB out, %v, %d MB of memory, %v", x.name, x.side, len(x.b)>>10, len(out)>>10, took.Round(time.Millisecond), grown, err)
		if took > 15*time.Second || grown > 1000 {
			t.Error("too much")
		}
	}
	if memory.left != budget {
		t.Error("memory was taken and not given back")
	}
}

// TestPartsThatLie: a scan is stored in parts, each a JPEG that says its own size.
func TestPartsThatLie(t *testing.T) {
	b, err := os.ReadFile("testdata/scan-jpeg.tif")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for i := 0; i+9 < len(b); i++ {
		if b[i] == 0xff && b[i+1] == 0xc0 && b[i+2] == 0 && b[i+3] == 17 {
			copy(b[i+5:], "\xff\xf0\xff\xf0")
			n++
		}
	}
	if n == 0 {
		t.Fatal("no part was found")
	}
	var was, is runtime.MemStats
	runtime.ReadMemStats(&was)
	_, _ = Make(bytes.NewReader(b), int64(len(b)), "scan.tif", Small)
	if runtime.ReadMemStats(&is); is.TotalAlloc-was.TotalAlloc > 200<<20 {
		t.Errorf("%d MB for a file of %d KB", (is.TotalAlloc-was.TotalAlloc)>>20, len(b)>>10)
	}
}

// TestPicturesMadeOfTheWholeFile: the parts of a HEIC are listed, and nothing keeps the list
// from naming the same bytes again and again.
func TestPicturesMadeOfTheWholeFile(t *testing.T) {
	b, err := os.ReadFile("testdata/phone-turned.heic")
	if err != nil {
		t.Fatal(err)
	}
	if !honest(b) {
		t.Fatal("a real one is refused")
	}
	parts := func(n int) []byte {
		box := func(k string, b ...byte) []byte {
			return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(b)+8)), k...), b...)
		}
		loc := []byte{0, 0, 0, 0, 0x44, 0, 0, 1, 0, 1, 0, 0, byte(n >> 8), byte(n)}
		for range n {
			loc = append(loc, 0, 0, 0, 0, 0, 0, 0, 0)
		}
		return append(box("ftyp", []byte("heic\x00\x00\x00\x00")...), box("meta", append([]byte{0, 0, 0, 0}, box("iloc", loc...)...)...)...)
	}
	if !honest(parts(3)) || honest(parts(60000)) {
		t.Fatal("the parts aren't added up")
	}
}
