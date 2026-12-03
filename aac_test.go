package audioduration

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func adtsFrame(sfIndex byte, frameLen int) []byte {
	f := make([]byte, frameLen)
	f[0] = 0xFF
	f[1] = 0xF1 // MPEG-4, layer 00, no CRC
	f[2] = 1<<6 | sfIndex<<2
	f[3] = byte((frameLen >> 11) & 0x03)
	f[4] = byte(frameLen >> 3)
	f[5] = byte((frameLen&0x07)<<5) | 0x1F
	f[6] = 0xFC
	return f
}

func TestAACValid(t *testing.T) {
	var stream []byte
	for i := 0; i < 3; i++ {
		stream = append(stream, adtsFrame(4, 17)...) // 44100 Hz
	}
	d, err := AAC(bytes.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	want := 3 * 1024.0 / 44100
	if math.Abs(d-want) > 1e-9 {
		t.Fatalf("duration = %v, want %v", d, want)
	}
}

func TestAACWithID3(t *testing.T) {
	tag := make([]byte, 10)
	copy(tag, "ID3")
	tag[3] = 4
	stream := append(tag, adtsFrame(4, 17)...)
	d, err := AAC(bytes.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-1024.0/44100) > 1e-9 {
		t.Fatalf("duration = %v", d)
	}
}

func TestAACSyncAcrossBufferBoundary(t *testing.T) {
	stream := make([]byte, 64*1024-1)
	stream = append(stream, adtsFrame(4, 17)...)
	d, err := AAC(bytes.NewReader(stream))
	if err != nil || math.Abs(d-1024.0/44100) > 1e-9 {
		t.Fatalf("duration = (%v, %v), want (%v, nil)", d, err, 1024.0/44100)
	}
}

func TestAACInvalidFrameLength(t *testing.T) {
	frame := adtsFrame(4, 100)
	frame = frame[:20]
	if _, err := AAC(bytes.NewReader(frame)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestAACExplicitSampleRate(t *testing.T) {
	frame := adtsFrame(15, 17)
	if _, err := AAC(bytes.NewReader(frame)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestAACADIF(t *testing.T) {
	if _, err := AAC(bytes.NewReader([]byte("ADIFxxxxxx"))); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestAACID3ExceedsFile(t *testing.T) {
	tag := make([]byte, 10)
	copy(tag, "ID3")
	for i := 6; i < 10; i++ {
		tag[i] = 0x7f
	}
	if _, err := AAC(bytes.NewReader(tag)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestAACNoSync(t *testing.T) {
	if _, err := AAC(bytes.NewReader([]byte("not aac data"))); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestAACShortInput(t *testing.T) {
	for _, n := range []int{0, 1, 6} {
		if _, err := AAC(bytes.NewReader(make([]byte, n))); !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("length %d: error = %v, want ErrInvalidMedia", n, err)
		}
	}

	tag := make([]byte, 10)
	copy(tag, "ID3")
	tag[3] = 4
	if _, err := AAC(bytes.NewReader(tag)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("ID3-only error = %v, want ErrInvalidMedia", err)
	}
}
