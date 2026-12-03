package audioduration

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"
)

func TestDetectSamples(t *testing.T) {
	cases := []struct {
		path string
		want int
	}{
		{"samples/sample.flac", TypeFlac},
		{"samples/sample.mp4", TypeMp4},
		{"samples/sample.m4a", TypeMp4},
		{"samples/sample.mp3", TypeMp3},
		{"samples/sample_cbr.mp3", TypeMp3},
		{"samples/sample_vbr.mp3", TypeMp3},
		{"samples/sample.id3v24.mp3", TypeMp3},
		{"samples/example.ogg", TypeOgg},
		{"samples/sample.opus", TypeOgg},
		{"samples/sample.aac", TypeAac},
		{"samples/sample.webm", TypeWebM},
		{"samples/sample.dsf", TypeDsd},
	}
	for _, tc := range cases {
		f, err := os.Open(tc.path)
		if err != nil {
			t.Fatalf("open %s: %v", tc.path, err)
		}
		got, err := Detect(f)
		f.Close()
		if err != nil {
			t.Errorf("Detect(%s) error: %v", tc.path, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Detect(%s) = %d, want %d", tc.path, got, tc.want)
		}
	}
}

func TestDetectWav(t *testing.T) {
	wav := makeWAV("RIFF", 16000, 2, 1600, 1600)
	if got, err := Detect(bytes.NewReader(wav)); err != nil || got != TypeWav {
		t.Fatalf("Detect(WAV) = (%d, %v), want TypeWav", got, err)
	}
}

func TestDetectID3Prefix(t *testing.T) {
	id3 := func(audio []byte) []byte {
		b := make([]byte, 10+len(audio))
		copy(b, "ID3")
		b[3], b[4] = 4, 0
		copy(b[10:], audio)
		return b
	}

	mp3 := id3([]byte{0xFF, 0xFB, 0x90, 0x00})
	if got, err := Detect(bytes.NewReader(mp3)); err != nil || got != TypeMp3 {
		t.Errorf("Detect(ID3+MP3) = (%d, %v), want TypeMp3", got, err)
	}

	aac := id3([]byte{0xFF, 0xF1, 0x50, 0x80})
	if got, err := Detect(bytes.NewReader(aac)); err != nil || got != TypeAac {
		t.Errorf("Detect(ID3+AAC) = (%d, %v), want TypeAac", got, err)
	}
}

func TestDetectLargeID3Tag(t *testing.T) {
	const payload = 1000
	b := make([]byte, 10+payload+4)
	copy(b, "ID3")
	b[3], b[4] = 4, 0
	b[6] = byte(payload >> 21 & 0x7f)
	b[7] = byte(payload >> 14 & 0x7f)
	b[8] = byte(payload >> 7 & 0x7f)
	b[9] = byte(payload & 0x7f)
	copy(b[10+payload:], []byte{0xFF, 0xFB, 0x90, 0x00})

	if got, err := Detect(bytes.NewReader(b)); err != nil || got != TypeMp3 {
		t.Errorf("Detect(large ID3) = (%d, %v), want TypeMp3", got, err)
	}
}

func TestDetectAndMeasureWithID3Padding(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		typ  int
	}{
		{"MP3", "samples/sample_cbr.mp3", TypeMp3},
		{"ADTS", "samples/sample.aac", TypeAac},
	} {
		t.Run(tc.name, func(t *testing.T) {
			audio, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			want, err := Duration(bytes.NewReader(audio), tc.typ)
			if err != nil {
				t.Fatal(err)
			}
			emptyTag := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0}
			// A second tag contains bytes that resemble the other format.
			// They must be skipped as tag data.
			tagWithSync := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 2, 0xff, 0xf1}
			if tc.typ == TypeAac {
				tagWithSync[11] = 0xfb
			}
			for _, prefix := range [][]byte{
				append(bytes.Clone(emptyTag), 0),
				bytes.Join([][]byte{emptyTag, make([]byte, 4097), tagWithSync, {0}}, nil),
			} {
				r := bytes.NewReader(append(prefix, audio...))
				typ, err := Detect(r)
				if err != nil || typ != tc.typ {
					t.Fatalf("Detect = (%d, %v), want (%d, nil)", typ, err, tc.typ)
				}
				pos, err := r.Seek(0, io.SeekCurrent)
				if err != nil || pos != 0 {
					t.Fatalf("Detect left reader at (%d, %v), want (0, nil)", pos, err)
				}
				if got, err := Duration(r, typ); err != nil || got != want {
					t.Fatalf("Duration = (%v, %v), want (%v, nil)", got, err, want)
				}
			}
		})
	}
}

func TestDetectGarbage(t *testing.T) {
	cases := [][]byte{
		nil,
		[]byte("hello"),
		[]byte("RIFFxxxxNOPE"),
		[]byte("Ogg"),
		[]byte("fLa"),
		[]byte{0x1A, 0x45, 0xDF},
		[]byte{0x00, 0x00, 0x00, 0x00, 'x', 'x', 'x', 'x'},
	}
	for _, b := range cases {
		got, err := Detect(bytes.NewReader(b))
		if !errors.Is(err, ErrUnsupportedFormat) {
			t.Errorf("Detect(%q) = (%d, %v), want ErrUnsupportedFormat", b, got, err)
		}
	}
}

func TestDetectResetsPosition(t *testing.T) {
	f, err := os.Open("samples/sample.mp3")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := Detect(f); err != nil {
		t.Fatal(err)
	}
	pos, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		t.Fatal(err)
	}
	if pos != 0 {
		t.Fatalf("Detect left reader at %d, want 0", pos)
	}
}
