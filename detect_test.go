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
		{"CBR MP3", "samples/sample_cbr.mp3", TypeMp3},
		{"VBR MP3", "samples/sample_vbr.mp3", TypeMp3},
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
			emptyTag := id3TestTag(4, 0, 0)
			largeTag := id3TestTag(4, 0x10, 5000)
			veryLargeTag := id3TestTag(4, 0, 100*1024)
			// A second tag contains bytes that resemble the other format.
			// They must be skipped as tag data.
			tagWithSync := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 2, 0xff, 0xf1}
			if tc.typ == TypeAac {
				tagWithSync[11] = 0xfb
			}
			for _, prefix := range [][]byte{
				append(bytes.Clone(emptyTag), 0),
				bytes.Join([][]byte{emptyTag, make([]byte, 4097), tagWithSync, {0}}, nil),
				bytes.Join([][]byte{emptyTag, largeTag, {0}}, nil),
				bytes.Join([][]byte{veryLargeTag, veryLargeTag, veryLargeTag}, nil),
				bytes.Join([][]byte{emptyTag, largeTag, make([]byte, 4097)}, nil),
				bytes.Join([][]byte{emptyTag, make([]byte, 514), largeTag}, nil),
				id3TestTag(3, 0x10, 0),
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

func id3TestTag(version, flags byte, bodySize int) []byte {
	tag := make([]byte, 10+bodySize)
	copy(tag, "ID3")
	tag[3], tag[5] = version, flags
	tag[6], tag[7] = byte(bodySize>>21&0x7f), byte(bodySize>>14&0x7f)
	tag[8], tag[9] = byte(bodySize>>7&0x7f), byte(bodySize&0x7f)
	if version == 4 && flags&0x10 != 0 {
		tag = append(tag, '3', 'D', 'I')
		tag = append(tag, tag[3:10]...)
	}
	return tag
}

func TestID3MalformedPrefix(t *testing.T) {
	tag := id3TestTag(4, 0, 0)
	audio := adtsFrame(4, 17)
	for _, prefix := range [][]byte{
		[]byte("ID3\xff\x00\x00\x00\x00\x00\x00"),
		[]byte("ID3\x04\xff\x00\x00\x00\x00\x00"),
		[]byte("ID3\x04\x00\x00\x00\x00\x00\x80"),
	} {
		for _, leading := range [][]byte{nil, tag} {
			data := bytes.Join([][]byte{leading, prefix, audio}, nil)
			if _, err := Detect(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedFormat) {
				t.Fatalf("Detect error = %v, want ErrUnsupportedFormat", err)
			}
			for _, typ := range []int{TypeMp3, TypeAac} {
				if _, err := Duration(bytes.NewReader(data), typ); !errors.Is(err, ErrInvalidMedia) {
					t.Fatalf("Duration type %d: error = %v, want ErrInvalidMedia", typ, err)
				}
			}
		}
	}
	for _, suffix := range [][]byte{[]byte("ID3\x04"), {0, 0, 0}} {
		data := append(bytes.Clone(tag), suffix...)
		if _, err := Detect(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedFormat) {
			t.Fatalf("Detect error = %v, want ErrUnsupportedFormat", err)
		}
	}
}

func TestDetectReadsOnlyID3Headers(t *testing.T) {
	firstTag := id3TestTag(4, 0, 100)
	largeTag := id3TestTag(4, 0x10, 100*1024)
	audio := adtsFrame(4, 17)
	for _, tc := range []struct {
		tags []byte
		want int
	}{
		{firstTag, 64 + 3},
		{bytes.Join([][]byte{largeTag, largeTag, largeTag}, nil), 64 + 20 + 3},
	} {
		r := &countingReader{Reader: bytes.NewReader(append(bytes.Clone(tc.tags), audio...))}
		if typ, err := Detect(r); err != nil || typ != TypeAac {
			t.Fatalf("Detect = (%d, %v), want (%d, nil)", typ, err, TypeAac)
		}
		if r.readBytes != tc.want {
			t.Fatalf("Detect read %d bytes, want %d", r.readBytes, tc.want)
		}
	}
}

func TestDetectBoundsID3Reads(t *testing.T) {
	data := id3TestTag(4, 0, 0)
	data = append(data, make([]byte, 1<<20)...)
	r := &countingReader{Reader: bytes.NewReader(data)}
	if _, err := Detect(r); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("Detect error = %v, want ErrUnsupportedFormat", err)
	}
	if r.readBytes > 64+id3v2DetectReadLimit {
		t.Fatalf("Detect read %d bytes, want at most %d", r.readBytes, 64+id3v2DetectReadLimit)
	}
}

type countingReader struct {
	*bytes.Reader
	readBytes int
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.readBytes += n
	return n, err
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
