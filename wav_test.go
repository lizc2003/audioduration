package audioduration

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

func makeWAV(riffID string, byteRate uint32, blockAlign uint16, dataSize uint32, actualData int) []byte {
	var b bytes.Buffer
	b.WriteString(riffID)
	binary.Write(&b, binary.LittleEndian, uint32(0)) // RIFF size is not validated
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1)) // audioFormat
	binary.Write(&b, binary.LittleEndian, uint16(1)) // channels
	binary.Write(&b, binary.LittleEndian, uint32(8000))
	binary.Write(&b, binary.LittleEndian, byteRate)
	binary.Write(&b, binary.LittleEndian, blockAlign)
	binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, dataSize)
	b.Write(make([]byte, actualData))
	if dataSize%2 == 1 {
		b.WriteByte(0)
	}
	return b.Bytes()
}

func TestWavValid(t *testing.T) {
	wav := makeWAV("RIFF", 16000, 2, 1600, 1600)
	d, err := Wav(bytes.NewReader(wav))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-0.1) > 1e-9 {
		t.Fatalf("duration = %v, want 0.1", d)
	}
}

func TestWavInconsistentDeclaredSize(t *testing.T) {
	wav := makeWAV("RIFF", 16000, 2, 2000, 1600)
	if _, err := Wav(bytes.NewReader(wav)); !errors.Is(err, ErrInconsistentDuration) {
		t.Fatalf("error = %v, want ErrInconsistentDuration", err)
	}
}

func TestWavDeclaredSmallerThanActual(t *testing.T) {
	wav := makeWAV("RIFF", 16000, 2, 1600, 2000)
	d, err := Wav(bytes.NewReader(wav))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-0.1) > 1e-9 {
		t.Fatalf("duration = %v, want 0.1", d)
	}
}

func TestWavUnalignedData(t *testing.T) {
	wav := makeWAV("RIFF", 16000, 2, 1601, 1601)
	if _, err := Wav(bytes.NewReader(wav)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestWavRF64(t *testing.T) {
	if _, err := Wav(bytes.NewReader(makeWAV("RF64", 16000, 2, 1600, 1600))); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("RF64 error = %v, want ErrUnsupportedFormat", err)
	}
	if _, err := Wav(bytes.NewReader(makeWAV("RIFF", 16000, 2, 0xFFFFFFFF, 1600))); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("RF64 data error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestWavMissingChunks(t *testing.T) {
	var noData bytes.Buffer
	noData.WriteString("RIFF")
	binary.Write(&noData, binary.LittleEndian, uint32(0))
	noData.WriteString("WAVE")
	noData.WriteString("fmt ")
	binary.Write(&noData, binary.LittleEndian, uint32(16))
	noData.Write(make([]byte, 16))
	if _, err := Wav(bytes.NewReader(noData.Bytes())); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("missing data error = %v, want ErrInvalidMedia", err)
	}

	var noFmt bytes.Buffer
	noFmt.WriteString("RIFF")
	binary.Write(&noFmt, binary.LittleEndian, uint32(0))
	noFmt.WriteString("WAVE")
	noFmt.WriteString("data")
	binary.Write(&noFmt, binary.LittleEndian, uint32(16))
	noFmt.Write(make([]byte, 16))
	if _, err := Wav(bytes.NewReader(noFmt.Bytes())); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("missing fmt error = %v, want ErrInvalidMedia", err)
	}
}
