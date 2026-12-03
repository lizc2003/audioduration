package audioduration

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"testing"
)

func makeFLAC(blockType byte, blockSize uint32, sampleRate uint32, totalSamples uint64) []byte {
	b := []byte("fLaC")
	b = append(b, blockType,
		byte(blockSize>>16), byte(blockSize>>8), byte(blockSize))
	si := make([]byte, 34)
	binary.BigEndian.PutUint16(si[0:2], 16)
	binary.BigEndian.PutUint16(si[2:4], 16)
	si[6], si[9] = 12, 12 // Frame size in bytes.
	si[10] = byte(sampleRate >> 12)
	si[11] = byte(sampleRate >> 4)
	si[12] = byte((sampleRate & 0x0F) << 4)
	si[13] = 0xf0 | byte(totalSamples>>32) // 16 bits per sample.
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

func makeFLACWithAudio(streamInfoSize uint32) []byte {
	// One FLAC frame containing 16 silent mono samples at 44.1 kHz.
	frame := []byte{0xff, 0xf8, 0x69, 0x08, 0x00, 0x0f, 0x30, 0x00, 0x00, 0x00, 0x46, 0x80}
	return append(makeFLAC(0x80, streamInfoSize, 44100, 16), frame...)
}

const syntheticFLACDuration = 16.0 / 44100

func TestFLACStreamInfoSizes(t *testing.T) {
	for _, size := range []uint32{34, 40} {
		if d, err := FLAC(bytes.NewReader(makeFLACWithAudio(size))); err != nil || d != syntheticFLACDuration {
			t.Fatalf("STREAMINFO size %d: duration = (%v, %v), want (%v, nil)", size, d, err, syntheticFLACDuration)
		}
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
	data := append([]byte(prefix), makeFLACWithAudio(34)...)
	data = append(data, 'X') // The enclosing reader can outlast the embedded stream.
	r := bytes.NewReader(data)
	if _, err := r.Seek(int64(len(prefix)), io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if d, err := FLAC(r); err != nil || d != syntheticFLACDuration {
		t.Fatalf("duration = (%v, %v), want (%v, nil)", d, err, syntheticFLACDuration)
	}
}

func TestFLACWithoutSeekEnd(t *testing.T) {
	for _, size := range []uint32{34, 40} {
		data := makeFLACWithAudio(size)
		r := flacReaderWithoutSeekEnd{Reader: bytes.NewReader(data)}
		if d, err := Duration(r, TypeFlac); err != nil || d != syntheticFLACDuration {
			t.Fatalf("STREAMINFO size %d: duration = (%v, %v), want (%v, nil)", size, d, err, syntheticFLACDuration)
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
	data := makeFLACWithAudio(40)
	data = data[:47] // STREAMINFO starts at offset 8 and declares 40 bytes.
	if _, err := FLAC(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestFLACTrailingData(t *testing.T) {
	tag := make([]byte, id3v1TagSize)
	copy(tag, "TAG")
	for _, tail := range [][]byte{{0}, tag, append([]byte{0}, tag...)} {
		data := append(makeFLACWithAudio(34), tail...)
		if d, err := FLAC(bytes.NewReader(data)); err != nil || d != syntheticFLACDuration {
			t.Fatalf("suffix length %d: duration = (%v, %v), want (%v, nil)", len(tail), d, err, syntheticFLACDuration)
		}
	}
}

func TestFLACMalformedStructure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		index int
		value byte
	}{
		{"min block too small", 9, 15},
		{"max block below min block", 9, 17},
		{"min frame too small", 14, 9},
		{"max frame too small", 17, 9},
		{"max frame below min frame", 14, 13},
		{"missing frame sync", 42, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := makeFLACWithAudio(34)
			data[tc.index] = tc.value
			if _, err := FLAC(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
				t.Fatalf("error = %v, want ErrInvalidMedia", err)
			}
		})
	}
	for _, blockType := range []byte{0, 127} {
		data := makeFLAC(0, 34, 44100, 16)
		data = append(data, blockType|0x80, 0, 0, 0)
		data = append(data, makeFLACWithAudio(34)[42:]...)
		if _, err := FLAC(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("metadata type %d: error = %v, want ErrInvalidMedia", blockType, err)
		}
	}
}

func TestFLACUnknownFrameSizes(t *testing.T) {
	data := makeFLACWithAudio(34)
	clear(data[12:18])
	if d, err := FLAC(bytes.NewReader(data)); err != nil || d != syntheticFLACDuration {
		t.Fatalf("duration = (%v, %v), want (%v, nil)", d, err, syntheticFLACDuration)
	}
	data[25] = 17 // The 12-byte audio region can hold at most one 16-sample frame.
	if _, err := FLAC(bytes.NewReader(data)); !errors.Is(err, ErrInconsistentDuration) {
		t.Fatalf("error = %v, want ErrInconsistentDuration", err)
	}
}

func TestFLACTruncatedAudio(t *testing.T) {
	data := makeFLACWithAudio(34)
	for _, size := range []int{42, len(data) - 1} {
		if _, err := Duration(bytes.NewReader(data[:size]), TypeFlac); !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("with %d bytes: error = %v, want ErrInvalidMedia", size, err)
		}
	}
}

func TestFLACSampleCountBounds(t *testing.T) {
	fixture, err := os.ReadFile("samples/sample.flac")
	if err != nil {
		t.Fatal(err)
	}
	for _, total := range []uint64{16, 1 << 31} {
		data := bytes.Clone(fixture)
		const totalMask = 1<<36 - 1
		packed := binary.BigEndian.Uint64(data[18:26])
		binary.BigEndian.PutUint64(data[18:26], packed&^totalMask|total)
		if _, err := Duration(bytes.NewReader(data), TypeFlac); !errors.Is(err, ErrInconsistentDuration) {
			t.Fatalf("with %d declared samples: error = %v, want ErrInconsistentDuration", total, err)
		}
	}
}
