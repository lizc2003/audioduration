package audioduration

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

func wavChunk(id string, payload []byte) []byte {
	b := make([]byte, 8, 8+len(payload)+1)
	copy(b[0:4], id)
	binary.LittleEndian.PutUint32(b[4:8], uint32(len(payload)))
	b = append(b, payload...)
	if len(payload)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func wavWithBody(riffID string, body []byte) []byte {
	out := make([]byte, 8, 8+len(body))
	copy(out[0:4], riffID)
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(body)))
	return append(out, body...)
}

func wavFmtPayload(audioFormat uint16, sampleRate, byteRate uint32, blockAlign uint16) []byte {
	p := make([]byte, 16)
	binary.LittleEndian.PutUint16(p[0:2], audioFormat)
	binary.LittleEndian.PutUint16(p[2:4], 1) // channels
	binary.LittleEndian.PutUint32(p[4:8], sampleRate)
	binary.LittleEndian.PutUint32(p[8:12], byteRate)
	binary.LittleEndian.PutUint16(p[12:14], blockAlign)
	binary.LittleEndian.PutUint16(p[14:16], 16)
	return p
}

func makeWAVChunks(riffID string, audioFormat uint16, sampleRate, byteRate uint32, blockAlign uint16, dataChunks ...[]byte) []byte {
	body := append([]byte("WAVE"), wavChunk("fmt ", wavFmtPayload(audioFormat, sampleRate, byteRate, blockAlign))...)
	for _, data := range dataChunks {
		body = append(body, wavChunk("data", data)...)
	}
	return wavWithBody(riffID, body)
}

func makeWAV(riffID string, byteRate uint32, blockAlign uint16, dataSize uint32, actualData int) []byte {
	body := append([]byte("WAVE"), wavChunk("fmt ", wavFmtPayload(1, 8000, byteRate, blockAlign))...)
	data := make([]byte, 8+actualData)
	copy(data[0:4], "data")
	binary.LittleEndian.PutUint32(data[4:8], dataSize)
	body = append(body, data...)
	if dataSize%2 == 1 {
		body = append(body, 0)
	}
	return wavWithBody(riffID, body)
}

func TestWavValid(t *testing.T) {
	wav := makeWAVChunks("RIFF", 1, 8000, 16000, 2, make([]byte, 1600))
	d, err := Wav(bytes.NewReader(wav))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-0.1) > 1e-9 {
		t.Fatalf("duration = %v, want 0.1", d)
	}
}

func TestWavMultipleDataChunks(t *testing.T) {
	wav := makeWAVChunks("RIFF", 1, 8000, 16000, 2,
		make([]byte, 1600),
		make([]byte, 1600),
	)
	d, err := Wav(bytes.NewReader(wav))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-0.2) > 1e-9 {
		t.Fatalf("duration = %v, want 0.2", d)
	}
}

func TestWavInconsistentDeclaredSize(t *testing.T) {
	wav := makeWAV("RIFF", 16000, 2, 2000, 1600)
	if _, err := Wav(bytes.NewReader(wav)); !errors.Is(err, ErrInconsistentDuration) {
		t.Fatalf("error = %v, want ErrInconsistentDuration", err)
	}
}

func TestWavRIFFSizeExceedsFile(t *testing.T) {
	wav := makeWAVChunks("RIFF", 1, 8000, 16000, 2, make([]byte, 1600))
	binary.LittleEndian.PutUint32(wav[4:8], uint32(len(wav)))
	if _, err := Wav(bytes.NewReader(wav)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestWavTrailingBytesOutsideRIFF(t *testing.T) {
	wav := makeWAVChunks("RIFF", 1, 8000, 16000, 2, make([]byte, 1600))
	wav = append(wav, make([]byte, 32)...)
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

func TestWavPCMByteRateMismatch(t *testing.T) {
	wav := makeWAVChunks("RIFF", 1, 8000, 16001, 2, make([]byte, 1600))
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
	noData := wavWithBody("RIFF", append([]byte("WAVE"), wavChunk("fmt ", wavFmtPayload(1, 8000, 16000, 2))...))
	if _, err := Wav(bytes.NewReader(noData)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("missing data error = %v, want ErrInvalidMedia", err)
	}

	noFmt := wavWithBody("RIFF", append([]byte("WAVE"), wavChunk("data", make([]byte, 16))...))
	if _, err := Wav(bytes.NewReader(noFmt)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("missing fmt error = %v, want ErrInvalidMedia", err)
	}
}

func TestWavSmallFirstDataChunk(t *testing.T) {
	wav := makeWAVChunks("RIFF", 1, 8000, 16000, 2,
		make([]byte, 160),   // 0.01 s
		make([]byte, 15840), // 0.99 s
	)
	d, err := Wav(bytes.NewReader(wav))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-1.0) > 1e-9 {
		t.Fatalf("duration = %v, want 1.0", d)
	}
}
