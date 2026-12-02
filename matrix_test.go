package audioduration

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// This file owns the supported-format matrix. Per-format tests own the edge
// cases and error paths; this matrix is the coverage checklist.
func TestDurationSamples(t *testing.T) {
	cases := []struct {
		path string
		typ  int
		want float64
	}{
		{"samples/sample_cbr.mp3", TypeMp3, 3.030204},
		{"samples/sample_vbr.mp3", TypeMp3, 3.030204},
		{"samples/sample.mp3", TypeMp3, 3.448125},
		{"samples/sample.id3v24.mp3", TypeMp3, 3.448125},
		{"samples/sample.flac", TypeFlac, 3.399365},
		{"samples/sample.m4a", TypeMp4, 3.413333},
		{"samples/sample.mp4", TypeMp4, 3.413333},
		{"samples/example.ogg", TypeOgg, 6.104036},
		{"samples/sample.opus", TypeOgg, 2.0},
		{"samples/sample.aac", TypeAac, 2.020136},
		{"samples/sample.webm", TypeWebM, 2.028},
		{"samples/sample.dsf", TypeDsd, 1.4685},
	}

	for _, tc := range cases {
		t.Run(filepath.Base(tc.path), func(t *testing.T) {
			f, err := os.Open(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()

			typ, err := Detect(f)
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}
			if typ != tc.typ {
				t.Fatalf("Detect = %d, want %d", typ, tc.typ)
			}

			d, err := Duration(f, typ)
			if err != nil {
				t.Fatalf("Duration: %v", err)
			}
			if !(d > 0) || math.IsNaN(d) || math.IsInf(d, 0) {
				t.Fatalf("Duration = %v, want a finite positive value", d)
			}
			if math.Abs(d-tc.want) > delta {
				t.Fatalf("Duration = %v, want %v (±%v)", d, tc.want, delta)
			}
		})
	}
}
