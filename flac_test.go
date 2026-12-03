package audioduration

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func makeFLAC(blockType byte, blockSize uint32, sampleRate uint32, totalSamples uint64) []byte {
	b := []byte("fLaC")
	b = append(b, blockType,
		byte(blockSize>>16), byte(blockSize>>8), byte(blockSize))
	si := make([]byte, 34)
	si[10] = byte(sampleRate >> 12)
	si[11] = byte(sampleRate >> 4)
	si[12] = byte((sampleRate & 0x0F) << 4)
	si[13] = byte(totalSamples >> 32)
	si[14] = byte(totalSamples >> 24)
	si[15] = byte(totalSamples >> 16)
	si[16] = byte(totalSamples >> 8)
	si[17] = byte(totalSamples)
	b = append(b, si...)
	for uint32(len(b)-4-4) < blockSize {
		b = append(b, 0)
	}
	return b
}

func TestFLACValidSynthetic(t *testing.T) {
	d, err := FLAC(bytes.NewReader(makeFLAC(0, 34, 44100, 88200)))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestFLACLargerStreamInfo(t *testing.T) {
	d, err := FLAC(bytes.NewReader(makeFLAC(0, 40, 44100, 88200)))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestFLACInvalidFacts(t *testing.T) {
	cases := [][]byte{
		makeFLAC(1, 34, 44100, 88200), // first block is not STREAMINFO
		makeFLAC(0, 33, 44100, 88200), // block too short
		makeFLAC(0, 34, 0, 88200),     // zero sample rate
		makeFLAC(0, 34, 44100, 0),     // zero total samples
	}
	for i, data := range cases {
		if _, err := FLAC(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("case %d: error = %v, want ErrInvalidMedia", i, err)
		}
	}
}

func TestFLACTruncatedStreamInfo(t *testing.T) {
	data := makeFLAC(0, 40, 44100, 88200)
	data = data[:len(data)-6]
	if _, err := FLAC(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}
