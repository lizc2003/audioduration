package audioduration

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func fuzzSeeds(f *testing.F) {
	f.Add([]byte{})
	f.Add(bytes.Repeat([]byte{0xA5}, 4096))
	f.Add([]byte("RIFF\x00\x00\x00\x00WAVE"))
	f.Add([]byte("OggS"))

	paths, err := filepath.Glob("samples/*")
	if err != nil {
		return
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if len(data) > 4096 {
			data = data[:4096]
		}
		f.Add(data)
	}
}

func FuzzDuration(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			return
		}
		for typ := TypeFlac; typ <= TypeWebM; typ++ {
			d, err := Duration(bytes.NewReader(data), typ)
			if err != nil {
				if d != 0 {
					t.Fatalf("type %d: error with non-zero duration %v", typ, d)
				}
				continue
			}
			if !(d > 0) || math.IsNaN(d) || math.IsInf(d, 0) {
				t.Fatalf("type %d: invalid successful duration %v", typ, d)
			}
		}
	})
}

func FuzzDetect(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			return
		}
		typ, err := Detect(bytes.NewReader(data))
		if err != nil {
			if !errors.Is(err, ErrUnsupportedFormat) {
				t.Fatalf("unexpected Detect error: %v", err)
			}
			return
		}
		if typ < TypeFlac || typ > TypeWebM {
			t.Fatalf("Detect returned out-of-range type %d", typ)
		}
	})
}
