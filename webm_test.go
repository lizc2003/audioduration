package audioduration

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"testing"
)

func ebmlSize(n int) []byte {
	if n < 0x7f {
		return []byte{0x80 | byte(n)}
	}
	b := []byte{0x01, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint64(b, uint64(n)|0x0100000000000000)
	return b
}

func ebmlElem(id []byte, payload []byte) []byte {
	b := append([]byte{}, id...)
	b = append(b, ebmlSize(len(payload))...)
	b = append(b, payload...)
	return b
}

var (
	ebmlID     = []byte{0x1A, 0x45, 0xDF, 0xA3}
	segmentID  = []byte{0x18, 0x53, 0x80, 0x67}
	infoID     = []byte{0x15, 0x49, 0xA9, 0x66}
	durationID = []byte{0x44, 0x89}
	scaleID    = []byte{0x2A, 0xD7, 0xB1}
)

// makeWebM builds a minimal WebM. durationBits is in segment ticks (default
// timecode scale is 1 ms).
func makeWebM(durationBits uint64, scale []byte) []byte {
	var info []byte
	if scale != nil {
		info = append(info, ebmlElem(scaleID, scale)...)
	}
	var dur [8]byte
	binary.BigEndian.PutUint64(dur[:], durationBits)
	info = append(info, ebmlElem(durationID, dur[:])...)
	segment := ebmlElem(segmentID, ebmlElem(infoID, info))
	return append(ebmlElem(ebmlID, nil), segment...)
}

func TestWebMValidSynthetic(t *testing.T) {
	data := makeWebM(math.Float64bits(2000.0), nil)
	d, err := WebM(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestWebMUnknownSizeSegment(t *testing.T) {
	data, err := os.ReadFile("samples/sample.webm")
	if err != nil {
		t.Fatal(err)
	}
	idx := bytes.Index(data, segmentID)
	if idx < 0 {
		t.Fatal("segment not found")
	}
	first := data[idx+4]
	length := 1
	for i := 7; i >= 0; i-- {
		if first&(1<<uint(i)) != 0 {
			break
		}
		length++
	}
	out := append([]byte{}, data[:idx+4]...)
	out = append(out, 0x01, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)
	out = append(out, data[idx+4+length:]...)

	d, err := WebM(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.028) > delta {
		t.Fatalf("duration = %v, want 2.028", d)
	}
}

func TestWebMInvalidDuration(t *testing.T) {
	for _, bits := range []uint64{
		math.Float64bits(math.NaN()),
		math.Float64bits(math.Inf(1)),
		math.Float64bits(-1),
	} {
		if _, err := WebM(bytes.NewReader(makeWebM(bits, nil))); !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("duration bits %x: error = %v, want ErrInvalidMedia", bits, err)
		}
	}
}

func TestWebMZeroTimecodeScale(t *testing.T) {
	data := makeWebM(math.Float64bits(2.0), []byte{0})
	if _, err := WebM(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestWebMMissingInfo(t *testing.T) {
	data := append(ebmlElem(ebmlID, nil), ebmlElem(segmentID, nil)...)
	if _, err := WebM(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestWebMMissingDuration(t *testing.T) {
	info := ebmlElem(scaleID, []byte{0x0F, 0x42, 0x40})
	data := append(ebmlElem(ebmlID, nil), ebmlElem(segmentID, ebmlElem(infoID, info))...)
	if _, err := WebM(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestWebMTruncated(t *testing.T) {
	data, err := os.ReadFile("samples/sample.webm")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WebM(bytes.NewReader(data[:20])); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func ebmlElemSized(id []byte, declared int, payload []byte) []byte {
	b := append([]byte{}, id...)
	b = append(b, ebmlSize(declared)...)
	return append(b, payload...)
}

func TestWebMInfoChildCrossesParent(t *testing.T) {
	var dur [8]byte
	binary.BigEndian.PutUint64(dur[:], math.Float64bits(2000.0))
	duration := ebmlElem(durationID, dur[:])
	// Info declares one byte but actually contains a Duration element.
	info := ebmlElemSized(infoID, 1, duration)
	segment := ebmlElem(segmentID, info)
	data := append(ebmlElem(ebmlID, nil), segment...)

	if _, err := WebM(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestWebMSegmentChildCrossesParent(t *testing.T) {
	body := append([]byte{}, infoID...)
	body = append(body, 0x8b) // Info size 11
	body = append(body, make([]byte, 11)...)

	segment := append([]byte{}, segmentID...)
	segment = append(segment, ebmlSize(3)...) // declares only 3 payload bytes
	segment = append(segment, body...)
	data := append(ebmlElem(ebmlID, nil), segment...)

	if _, err := WebM(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}
