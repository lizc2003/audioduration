package audioduration

import (
	"bytes"
	"errors"
	"io"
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

type flacReaderWithoutSeekEnd struct {
	*bytes.Reader
}

func (r flacReaderWithoutSeekEnd) Seek(offset int64, whence int) (int64, error) {
	if whence == io.SeekEnd {
		return 0, errors.ErrUnsupported
	}
	return r.Reader.Seek(offset, whence)
}

func TestFLACFromCurrentPosition(t *testing.T) {
	const prefix = "envelope"
	data := append([]byte(prefix), makeFLAC(0, 34, 44100, 88200)...)
	r := bytes.NewReader(data)
	if _, err := r.Seek(int64(len(prefix)), io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if d, err := FLAC(r); err != nil || d != 2 {
		t.Fatalf("duration = (%v, %v), want (2, nil)", d, err)
	}
}

func TestFLACWithoutSeekEnd(t *testing.T) {
	for _, size := range []uint32{34, 40} {
		data := makeFLAC(0, size, 44100, 88200)
		r := flacReaderWithoutSeekEnd{Reader: bytes.NewReader(data)}
		if d, err := Duration(r, TypeFlac); err != nil || d != 2 {
			t.Fatalf("STREAMINFO size %d: duration = (%v, %v), want (2, nil)", size, d, err)
		}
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
