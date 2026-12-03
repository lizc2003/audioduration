package audioduration

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
)

func makeMP3Frame(bitRateIndex byte) []byte {
	const (
		sampleRate      = 44100
		samplesPerFrame = 1152
	)
	bitRate := getBitRate(mpeg1, layerIII, bitRateIndex)
	frameLen := samplesPerFrame / 8 * bitRate * 1000 / sampleRate
	frame := make([]byte, frameLen)
	frame[0] = 0xFF
	frame[1] = 0xFB // MPEG-1, Layer III, no CRC
	frame[2] = bitRateIndex << 4
	frame[3] = 0
	return frame
}

func TestMp3VBRWithoutXing(t *testing.T) {
	var stream []byte
	for i := 0; i < 3; i++ {
		stream = append(stream, makeMP3Frame(9)...) // 128 kbps
	}
	for i := 0; i < 3; i++ {
		stream = append(stream, makeMP3Frame(5)...) // 64 kbps
	}
	if _, err := Mp3(bytes.NewReader(stream)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestMp3InconsistentXing(t *testing.T) {
	data, err := os.ReadFile("samples/sample_vbr.mp3")
	if err != nil {
		t.Fatal(err)
	}
	idx := bytes.Index(data[45:], []byte("Info"))
	if idx < 0 {
		t.Fatal("Info header not found")
	}
	idx += 45
	binary.BigEndian.PutUint32(data[idx+4:idx+8], 0x1) // frame count only
	binary.BigEndian.PutUint32(data[idx+8:idx+12], 10) // wrong frame count

	if _, err := Mp3(bytes.NewReader(data)); !errors.Is(err, ErrInconsistentDuration) {
		t.Fatalf("error = %v, want ErrInconsistentDuration", err)
	}
}

func TestMp3ID3v1Tail(t *testing.T) {
	data, err := os.ReadFile("samples/sample.mp3")
	if err != nil {
		t.Fatal(err)
	}
	want, err := Mp3(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	tag := make([]byte, 128)
	copy(tag, "TAG")
	withTag := append(append([]byte{}, data...), tag...)

	got, err := Mp3(bytes.NewReader(withTag))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("duration with ID3v1 = %v, want %v", got, want)
	}
}

func apev2TestItem(key, value string, flags uint32) []byte {
	item := binary.LittleEndian.AppendUint32(nil, uint32(len(value)))
	item = binary.LittleEndian.AppendUint32(item, flags)
	item = append(item, key...)
	item = append(item, 0)
	return append(item, value...)
}

func apev2TestFooter(bodySize int, count, flags uint32) [32]byte {
	var footer [32]byte
	copy(footer[:8], "APETAGEX")
	binary.LittleEndian.PutUint32(footer[8:12], 2000)
	binary.LittleEndian.PutUint32(footer[12:16], uint32(bodySize+len(footer)))
	binary.LittleEndian.PutUint32(footer[16:20], count)
	binary.LittleEndian.PutUint32(footer[20:24], flags)
	return footer
}

func TestMp3APEv2Tail(t *testing.T) {
	data, err := os.ReadFile("samples/sample_vbr.mp3")
	if err != nil {
		t.Fatal(err)
	}
	want, err := Mp3(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	// Place "TAG" exactly 128 bytes from the end of the APEv2 tag.
	item := apev2TestItem("Comment", "Comment with TAG"+strings.Repeat("x", 93), 0)
	footer := apev2TestFooter(len(item), 1, 0)

	t.Run("footer only", func(t *testing.T) {
		tagged := append(bytes.Clone(data), item...)
		tagged = append(tagged, footer[:]...)
		got, err := Mp3(bytes.NewReader(tagged))
		if err != nil || got != want {
			t.Fatalf("duration = (%v, %v), want (%v, nil)", got, err, want)
		}
	})
	t.Run("header and footer before ID3v1", func(t *testing.T) {
		header := footer
		binary.LittleEndian.PutUint32(header[20:24], 0xa0000000)
		tagFooter := footer
		binary.LittleEndian.PutUint32(tagFooter[20:24], 0x80000000)
		var id3 [128]byte
		copy(id3[:], "TAG")
		tagged := append(bytes.Clone(data), header[:]...)
		tagged = append(tagged, item...)
		tagged = append(tagged, tagFooter[:]...)
		tagged = append(tagged, id3[:]...)
		got, err := Duration(bytes.NewReader(tagged), TypeMp3)
		if err != nil || got != want {
			t.Fatalf("duration = (%v, %v), want (%v, nil)", got, err, want)
		}
	})
}

func TestMp3TailPrefersID3v1OverContainedAPEv2Footer(t *testing.T) {
	const metadataStart = 64
	for _, bodySize := range []int{0, 128} {
		var id3 [128]byte
		copy(id3[:], "TAG")
		footer := apev2TestFooter(bodySize, 0, 0)
		copy(id3[len(id3)-len(footer):], footer[:])

		data := append(make([]byte, metadataStart), id3[:]...)
		end, err := mp3AudioEnd(bytes.NewReader(data), 0, int64(len(data)))
		if err != nil || end != metadataStart {
			t.Fatalf("audio end with apparent APEv2 body size %d = (%d, %v), want (%d, nil)", bodySize, end, err, metadataStart)
		}
	}
}

func TestMp3TailTAGWindowWinsOverSmallAPEv2(t *testing.T) {
	// Product decision: when the final 128 bytes start with TAG, ID3v1 wins.
	// A small APEv2 tag (size <= 128) at the end is therefore not recognized,
	// even when the implementation cannot tell it from an ID3v1 tail.
	const prefix = 64
	tail := make([]byte, id3v1TagSize)
	copy(tail, "TAG")
	footer := apev2TestFooter(0, 0, 0) // empty APEv2 tag, size 32
	copy(tail[len(tail)-len(footer):], footer[:])

	data := append(make([]byte, prefix), tail...)
	end, err := mp3AudioEnd(bytes.NewReader(data), 0, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if end != prefix {
		t.Fatalf("audio end = %d, want %d (ID3v1 wins in the TAG window)", end, prefix)
	}
}

func TestMp3APEv2Structure(t *testing.T) {
	title := apev2TestItem("Title", "标题", 0)
	valueTooLong := bytes.Clone(title)
	binary.LittleEndian.PutUint32(valueTooLong, 32)
	unterminatedKey := apev2TestItem("Title", "", 0)
	unterminatedKey = unterminatedKey[:len(unterminatedKey)-1]
	for _, tc := range []struct {
		name     string
		items    []byte
		count    uint32
		flags    uint32
		reserved byte
		wantErr  error
	}{
		{name: "empty tag"},
		{name: "UTF-8 item", items: title, count: 1},
		{name: "external item", items: apev2TestItem("Reference", "file://example", 4), count: 1},
		{name: "maximum key length", items: apev2TestItem(strings.Repeat("k", 255), "value", 0), count: 1},
		{name: "body without items", items: []byte("unused"), wantErr: ErrInvalidMedia},
		{name: "too many items", items: title, count: 2, wantErr: ErrInvalidMedia},
		{name: "trailing byte", items: append(bytes.Clone(title), 0), count: 1, wantErr: ErrInvalidMedia},
		{name: "reserved footer flag", items: title, count: 1, flags: 8, wantErr: ErrInvalidMedia},
		{name: "reserved footer byte", items: title, count: 1, reserved: 1, wantErr: ErrInvalidMedia},
		{name: "reserved item flag", items: apev2TestItem("Title", "value", 8), count: 1, wantErr: ErrInvalidMedia},
		{name: "item exceeds body", items: valueTooLong, count: 1, wantErr: ErrInvalidMedia},
		{name: "unterminated key", items: unterminatedKey, count: 1, wantErr: ErrInvalidMedia},
		{name: "short key", items: apev2TestItem("A", "value", 0), count: 1, wantErr: ErrInvalidMedia},
		{name: "long key", items: apev2TestItem(strings.Repeat("k", 256), "value", 0), count: 1, wantErr: ErrInvalidMedia},
		{name: "non-ASCII key", items: apev2TestItem("标题", "value", 0), count: 1, wantErr: ErrInvalidMedia},
		{name: "invalid UTF-8 value", items: apev2TestItem("Title", "\xc3", 0), count: 1, wantErr: ErrInvalidMedia},
		{name: "binary item", items: apev2TestItem("Cover Art", "\x00\x01\x02", 2), count: 1, wantErr: ErrUnsupportedFormat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			footer := apev2TestFooter(len(tc.items), tc.count, tc.flags)
			footer[24] = tc.reserved
			const metadataStart = 64
			data := append(make([]byte, metadataStart), tc.items...)
			data = append(data, footer[:]...)
			end, err := mp3AudioEnd(bytes.NewReader(data), 0, int64(len(data)))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && end != metadataStart {
				t.Fatalf("audio end = %d, want %d", end, metadataStart)
			}
		})
	}
}

func TestMp3ID3v2ExceedsFile(t *testing.T) {
	b := make([]byte, 10)
	copy(b, "ID3")
	b[3] = 4
	for i := 6; i < 10; i++ {
		b[i] = 0x7f
	}
	if _, err := Mp3(bytes.NewReader(b)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestMp3ZeroFrameXing(t *testing.T) {
	data, err := os.ReadFile("samples/sample_vbr.mp3")
	if err != nil {
		t.Fatal(err)
	}
	idx := bytes.Index(data[45:], []byte("Info"))
	if idx < 0 {
		t.Fatal("Info header not found")
	}
	idx += 45
	binary.BigEndian.PutUint32(data[idx+4:idx+8], 0x1)
	binary.BigEndian.PutUint32(data[idx+8:idx+12], 0)

	if _, err := Mp3(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestMp3XingWithoutByteCount(t *testing.T) {
	data, err := os.ReadFile("samples/sample_vbr.mp3")
	if err != nil {
		t.Fatal(err)
	}
	idx := bytes.Index(data[45:], []byte("Info"))
	if idx < 0 {
		t.Fatal("Info header not found")
	}
	idx += 45
	binary.BigEndian.PutUint32(data[idx+4:idx+8], 0x1) // frame count only
	// The bytes field remains in the payload but is no longer announced.

	d, err := Mp3(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-3.030204) > delta {
		t.Fatalf("duration = %v, want 3.030204", d)
	}
}

func TestMp3ManyCBRFrames(t *testing.T) {
	const frames = 5000
	stream := bytes.Repeat(makeMP3Frame(9), frames)

	d, err := Mp3(bytes.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	want := float64(frames) * 1152 / 44100
	if math.Abs(d-want) > 1e-9 {
		t.Fatalf("duration = %v, want %v", d, want)
	}
}

func makeMP3XingFrame(totalFrames uint32) []byte {
	frame := makeMP3Frame(9)
	const xingOffset = 4 + 32 // MPEG-1 Layer III stereo side info
	copy(frame[xingOffset:], "Xing")
	binary.BigEndian.PutUint32(frame[xingOffset+4:], 0x1) // frame count only
	binary.BigEndian.PutUint32(frame[xingOffset+8:], totalFrames)
	return frame
}

func TestMp3XingFrameCountMismatchWithBytes(t *testing.T) {
	data, err := os.ReadFile("samples/sample_vbr.mp3")
	if err != nil {
		t.Fatal(err)
	}
	idx := bytes.Index(data[45:], []byte("Info"))
	if idx < 0 {
		t.Fatal("Info header not found")
	}
	idx += 45
	// Keep the original bytes field, which matches the file length, but lie
	// about the frame count.
	binary.BigEndian.PutUint32(data[idx+8:idx+12], 1)

	if _, err := Mp3(bytes.NewReader(data)); !errors.Is(err, ErrInconsistentDuration) {
		t.Fatalf("error = %v, want ErrInconsistentDuration", err)
	}
}

func TestMp3VBRWithoutByteCount(t *testing.T) {
	const frames = 100
	stream := makeMP3XingFrame(frames)
	for i := 0; i < frames; i++ {
		if i%2 == 0 {
			stream = append(stream, makeMP3Frame(5)...) // 64 kbps
		} else {
			stream = append(stream, makeMP3Frame(9)...) // 128 kbps
		}
	}

	d, err := Mp3(bytes.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	want := float64(frames) * 1152 / 44100
	if math.Abs(d-want) > 1e-9 {
		t.Fatalf("duration = %v, want %v", d, want)
	}
}

func TestMp3ScanAcrossBufferBoundary(t *testing.T) {
	const chunk = 64*1024 - 3
	for _, offset := range []int{chunk - 3, chunk - 2, chunk - 1} {
		stream := make([]byte, offset)
		stream = append(stream, makeMP3Frame(9)...)

		d, err := Mp3(bytes.NewReader(stream))
		if err != nil {
			t.Fatalf("offset %d: %v", offset, err)
		}
		want := 1152.0 / 44100
		if math.Abs(d-want) > 1e-9 {
			t.Fatalf("offset %d: duration = %v, want %v", offset, d, want)
		}
	}
}

func mp3APEv2Data(items []byte, header *[32]byte, footer [32]byte) []byte {
	const metadataStart = 64
	data := make([]byte, metadataStart)
	if header != nil {
		data = append(data, header[:]...)
	}
	data = append(data, items...)
	return append(data, footer[:]...)
}

func TestMp3APEv2Negative(t *testing.T) {
	title := apev2TestItem("Title", "value", 0)
	footerOnly := func(items []byte, count uint32) []byte {
		footer := apev2TestFooter(len(items), count, 0)
		return mp3APEv2Data(items, nil, footer)
	}

	// A valid header/footer pair, then corrupt the header.
	headerFooter := apev2TestFooter(len(title), 1, apev2HasHeader)
	var header [32]byte
	copy(header[:], headerFooter[:])
	binary.LittleEndian.PutUint32(header[20:24], apev2HasHeader|apev2IsHeader)
	badHeader := header
	badHeader[24] = 1

	smallFooter := apev2TestFooter(0, 0, 0)
	binary.LittleEndian.PutUint32(smallFooter[12:16], 31)

	bigFooter := apev2TestFooter(0, 0, 0)
	binary.LittleEndian.PutUint32(bigFooter[12:16], uint32(64+len(bigFooter)+1))

	lacksFooter := apev2TestFooter(0, 0, 0)
	binary.LittleEndian.PutUint32(lacksFooter[20:24], 1<<30)
	isHeader := apev2TestFooter(0, 0, 0)
	binary.LittleEndian.PutUint32(isHeader[20:24], 1<<29)

	crossing := apev2TestItem("Title", "中", 0)
	binary.LittleEndian.PutUint32(crossing[:4], 1) // declared value size 1, actual 3 bytes

	cases := []struct {
		name string
		data []byte
	}{
		{"header mismatch", mp3APEv2Data(title, &badHeader, headerFooter)},
		{"footer size below minimum", mp3APEv2Data(nil, nil, smallFooter)},
		{"footer size exceeds file", mp3APEv2Data(nil, nil, bigFooter)},
		{"lacks footer flag", mp3APEv2Data(nil, nil, lacksFooter)},
		{"is header flag", mp3APEv2Data(nil, nil, isHeader)},
		{"multibyte UTF-8 crosses value", footerOnly(crossing, 1)},
	}
	for _, key := range []string{"ID3", "TAG", "OggS", "MP+"} {
		items := apev2TestItem(key, "value", 0)
		cases = append(cases, struct {
			name string
			data []byte
		}{"reserved key " + key, footerOnly(items, 1)})
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mp3AudioEnd(bytes.NewReader(tc.data), 0, int64(len(tc.data))); !errors.Is(err, ErrInvalidMedia) {
				t.Fatalf("error = %v, want ErrInvalidMedia", err)
			}
		})
	}
}
