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

func TestWavFixedWidthFormats(t *testing.T) {
	for _, tc := range []struct {
		name       string
		tag        uint16
		bits       uint16
		extensible bool
		validBits  uint16
	}{
		{"PCM", 1, 24, false, 0},
		{"PCM rounded sample width", 1, 12, false, 0},
		{"extensible PCM", 1, 24, true, 20},
		{"IEEE float", 3, 32, false, 0},
		{"extensible IEEE float", 3, 64, true, 64},
		{"A-law", 6, 8, false, 0},
		{"mu-law", 7, 8, false, 0},
		{"extensible A-law", 6, 8, true, 8},
		{"extensible mu-law", 7, 8, true, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const sampleRate = 48000
			const channels = 2
			const frames = 24
			blockAlign := channels * ((tc.bits + 7) / 8)
			byteRate := uint32(blockAlign) * sampleRate
			format := wavFmtPayload(tc.tag, sampleRate, byteRate, blockAlign)
			binary.LittleEndian.PutUint16(format[2:4], channels)
			binary.LittleEndian.PutUint16(format[14:16], tc.bits)
			if tc.extensible {
				binary.LittleEndian.PutUint16(format[:2], 0xfffe)
				format = append(format, 22, 0, 0, 0, 3, 0, 0, 0)
				format = binary.LittleEndian.AppendUint32(format, uint32(tc.tag))
				format = append(format, "\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"...)
				binary.LittleEndian.PutUint16(format[18:20], tc.validBits)
			}

			data := wavChunk("data", make([]byte, frames*int(blockAlign)))
			readDuration := func(format []byte) (float64, error) {
				body := append([]byte("WAVE"), wavChunk("fmt ", format)...)
				return Duration(bytes.NewReader(wavWithBody("RIFF", append(body, data...))), TypeWav)
			}
			const want = float64(frames) / sampleRate
			if d, err := readDuration(format); err != nil || math.Abs(d-want) > 1e-9 {
				t.Fatalf("duration = (%v, %v), want (%v, nil)", d, err, want)
			}

			invalid := bytes.Clone(format)
			binary.LittleEndian.PutUint32(invalid[8:12], byteRate*2)
			if _, err := readDuration(invalid); !errors.Is(err, ErrInvalidMedia) {
				t.Fatalf("inconsistent byte rate error = %v, want ErrInvalidMedia", err)
			}
			binary.LittleEndian.PutUint16(invalid[12:14], blockAlign*2)
			if _, err := readDuration(invalid); !errors.Is(err, ErrInvalidMedia) {
				t.Fatalf("inconsistent block alignment error = %v, want ErrInvalidMedia", err)
			}

			if tc.extensible {
				copy(invalid, format)
				binary.LittleEndian.PutUint16(invalid[18:20], tc.bits+1)
				if _, err := readDuration(invalid); !errors.Is(err, ErrInvalidMedia) {
					t.Fatalf("invalid precision error = %v, want ErrInvalidMedia", err)
				}
				binary.LittleEndian.PutUint16(invalid[18:20], tc.bits-1)
				binary.LittleEndian.PutUint16(invalid[14:16], tc.bits-1)
				if _, err := readDuration(invalid); !errors.Is(err, ErrInvalidMedia) {
					t.Fatalf("unaligned container width error = %v, want ErrInvalidMedia", err)
				}
			}
		})
	}
}

func TestWavAmbisonicBFormat(t *testing.T) {
	for _, tc := range []struct {
		name string
		bits uint16
		guid string
	}{
		{"PCM", 16, "\x01\x00\x00\x00\x21\x07\xd3\x11\x86\x44\xc8\xc1\xca\x00\x00\x00"},
		{"IEEE float", 32, "\x03\x00\x00\x00\x21\x07\xd3\x11\x86\x44\xc8\xc1\xca\x00\x00\x00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const sampleRate = 48000
			const channels = 4
			const frames = 24
			blockAlign := channels * (tc.bits / 8)
			format := wavFmtPayload(0xfffe, sampleRate, sampleRate*uint32(blockAlign), blockAlign)
			binary.LittleEndian.PutUint16(format[2:4], channels)
			binary.LittleEndian.PutUint16(format[14:16], tc.bits)
			format = binary.LittleEndian.AppendUint16(format, 22)
			format = binary.LittleEndian.AppendUint16(format, tc.bits)
			format = binary.LittleEndian.AppendUint32(format, 0) // No speaker mask.
			format = append(format, tc.guid...)

			body := append([]byte("WAVE"), wavChunk("fmt ", format)...)
			body = append(body, wavChunk("data", make([]byte, frames*int(blockAlign)))...)
			r := bytes.NewReader(wavWithBody("RIFF", body))
			const want = float64(frames) / sampleRate
			if d, err := Duration(r, TypeWav); err != nil || math.Abs(d-want) > 1e-9 {
				t.Fatalf("duration = (%v, %v), want (%v, nil)", d, err, want)
			}
		})
	}
}

func TestWavDuplicateFormatChunks(t *testing.T) {
	body := append([]byte("WAVE"), wavChunk("fmt ", wavFmtPayload(1, 8000, 16000, 2))...)
	body = append(body, wavChunk("data", make([]byte, 1600))...)
	body = append(body, wavChunk("fmt ", wavFmtPayload(1, 16000, 32000, 2))...)
	if _, err := Wav(bytes.NewReader(wavWithBody("RIFF", body))); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestWavDataChunksBeforeFormat(t *testing.T) {
	format := wavChunk("fmt ", wavFmtPayload(1, 8000, 16000, 2))
	for _, size := range []int{1600, 1601} {
		body := append([]byte("WAVE"), wavChunk("data", make([]byte, size))...)
		body = append(body, wavChunk("data", make([]byte, size))...)
		body = append(body, format...)
		d, err := Wav(bytes.NewReader(wavWithBody("RIFF", body)))
		if size == 1601 {
			if !errors.Is(err, ErrInvalidMedia) {
				t.Fatalf("unaligned chunks error = %v, want ErrInvalidMedia", err)
			}
		} else if err != nil || math.Abs(d-0.2) > 1e-9 {
			t.Fatalf("aligned chunks duration = (%v, %v), want (0.2, nil)", d, err)
		}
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

func TestWavUnsupportedFormats(t *testing.T) {
	standardSuffix := "\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"
	unknownSuffix := "\x00\x00\x11\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"
	ambisonicSuffix := "\x21\x07\xd3\x11\x86\x44\xc8\xc1\xca\x00\x00\x00"
	extensible := func(tag uint16, suffix string) []byte {
		format := wavFmtPayload(0xfffe, 48000, 48000, 2)
		binary.LittleEndian.PutUint16(format[2:4], 2)
		binary.LittleEndian.PutUint16(format[14:16], 16)
		format = append(format, 22, 0, 0, 0, 3, 0, 0, 0)
		format = binary.LittleEndian.AppendUint32(format, uint32(tag))
		return append(format, suffix...)
	}
	cases := []struct {
		name   string
		format []byte
	}{
		{"ADPCM", wavFmtPayload(0x0002, 8000, 8000, 1)},
		{"IMA ADPCM", wavFmtPayload(0x0011, 8000, 8000, 1)},
		{"unknown tag", wavFmtPayload(0x1234, 8000, 8000, 1)},
		{"extensible ADPCM", extensible(0x0002, standardSuffix)},
		{"unknown extensible GUID", extensible(0x0001, unknownSuffix)},
		{"unknown Ambisonic GUID", extensible(0x0006, ambisonicSuffix)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := append([]byte("WAVE"), wavChunk("fmt ", tc.format)...)
			body = append(body, wavChunk("data", make([]byte, 100))...)
			wav := wavWithBody("RIFF", body)
			if _, err := Wav(bytes.NewReader(wav)); !errors.Is(err, ErrUnsupportedFormat) {
				t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
			}
		})
	}
}

func TestWavExtensibleErrors(t *testing.T) {
	base := func(cbSize uint16) []byte {
		format := wavFmtPayload(0xfffe, 48000, 192000, 4)
		binary.LittleEndian.PutUint16(format[2:4], 2)
		binary.LittleEndian.PutUint16(format[14:16], 16)
		format = append(format, byte(cbSize), byte(cbSize>>8), 16, 0, 3, 0, 0, 0)
		format = binary.LittleEndian.AppendUint32(format, wavFormatPCM)
		return append(format, "\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"...)
	}
	cases := []struct {
		name   string
		format []byte
	}{
		{"short fmt chunk", base(22)[:39]},
		{"cbSize below minimum", base(21)},
		{"cbSize exceeds chunk", base(23)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := append([]byte("WAVE"), wavChunk("fmt ", tc.format)...)
			body = append(body, wavChunk("data", make([]byte, 100))...)
			r := bytes.NewReader(wavWithBody("RIFF", body))
			if _, err := Wav(r); !errors.Is(err, ErrInvalidMedia) {
				t.Fatalf("error = %v, want ErrInvalidMedia", err)
			}
			const fmtStart = 12 + 8 // RIFF header and fmt chunk header.
			if pos := r.Size() - int64(r.Len()); pos > int64(fmtStart+len(tc.format)) {
				t.Fatalf("reader position = %d, past the fmt payload", pos)
			}
		})
	}
}

func TestWavInvalidFixedWidths(t *testing.T) {
	for _, tag := range []uint16{wavFormatIEEEFloat, wavFormatALaw, wavFormatMuLaw} {
		format := wavFmtPayload(tag, 48000, 96000, 2)
		binary.LittleEndian.PutUint16(format[14:16], 16)
		body := append([]byte("WAVE"), wavChunk("fmt ", format)...)
		body = append(body, wavChunk("data", make([]byte, 100))...)
		wav := wavWithBody("RIFF", body)
		if _, err := Wav(bytes.NewReader(wav)); !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("tag %#x: error = %v, want ErrInvalidMedia", tag, err)
		}
	}
}

func TestWavTotalAlignedButChunksNot(t *testing.T) {
	format := wavFmtPayload(wavFormatPCM, 8000, 32000, 4)
	binary.LittleEndian.PutUint16(format[2:4], 2) // stereo, 16-bit -> blockAlign 4
	body := append([]byte("WAVE"), wavChunk("fmt ", format)...)
	body = append(body, wavChunk("data", make([]byte, 2))...)
	body = append(body, wavChunk("data", make([]byte, 2))...)
	wav := wavWithBody("RIFF", body)

	if _, err := Wav(bytes.NewReader(wav)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}
