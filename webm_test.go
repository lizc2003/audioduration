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
	tracksID   = []byte{0x16, 0x54, 0xAE, 0x6B}
	clusterID  = []byte{0x1F, 0x43, 0xB6, 0x75}
)

func webmInfo(durationBits uint64, scale []byte) []byte {
	var info []byte
	if scale != nil {
		info = append(info, ebmlElem(scaleID, scale)...)
	}
	var dur [8]byte
	binary.BigEndian.PutUint64(dur[:], durationBits)
	info = append(info, ebmlElem(durationID, dur[:])...)
	return ebmlElem(infoID, info)
}

func webmTracks(types ...byte) []byte {
	var tracks []byte
	for _, typ := range types {
		trackType := ebmlElem([]byte{0x83}, []byte{typ})
		tracks = append(tracks, ebmlElem([]byte{0xAE}, trackType)...)
	}
	return ebmlElem(tracksID, tracks)
}

func makeWebM(durationBits uint64, scale []byte) []byte {
	timestamp := ebmlElem([]byte{0xE7}, []byte{0})
	body := bytes.Join([][]byte{webmInfo(durationBits, scale), webmTracks(2), ebmlElem(clusterID, timestamp)}, nil)
	return append(ebmlElem(ebmlID, nil), ebmlElem(segmentID, body)...)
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

func TestWebMAudioTracksAndClusterBounds(t *testing.T) {
	info := webmInfo(math.Float64bits(5000), nil)
	timestamp := ebmlElem([]byte{0xE7}, []byte{0})
	cluster := ebmlElem(clusterID, timestamp)
	unknownCluster := append(bytes.Clone(clusterID), 0xff)
	blockID := []byte{0xA3}
	cues := ebmlElem([]byte{0x1C, 0x53, 0xBB, 0x6B}, nil)
	for _, tc := range []struct {
		name    string
		tracks  []byte
		payload []byte
		wantErr error
	}{
		{"mixed", webmTracks(1, 2), cluster, nil},
		{"video only", webmTracks(1), cluster, ErrUnsupportedFormat},
		{"missing tracks", nil, cluster, ErrUnsupportedFormat},
		{"missing cluster", webmTracks(2), nil, ErrInvalidMedia},
		{"truncated cluster header", webmTracks(2), clusterID, ErrInvalidMedia},
		{"truncated cluster payload", webmTracks(2), cluster[:len(cluster)-1], ErrInvalidMedia},
		{"unknown cluster followed by cues", webmTracks(1, 2), bytes.Join([][]byte{unknownCluster, timestamp, cues}, nil), nil},
		{"truncated block in unknown cluster", webmTracks(2), bytes.Join([][]byte{unknownCluster, timestamp, ebmlElemSized(blockID, 8, []byte{0x81})}, nil), ErrInvalidMedia},
	} {
		t.Run(tc.name, func(t *testing.T) {
			unknownSegment := append(bytes.Clone(segmentID), 0xff)
			data := bytes.Join([][]byte{ebmlElem(ebmlID, nil), unknownSegment, info, tc.tracks, tc.payload}, nil)
			got, err := Duration(bytes.NewReader(data), TypeWebM)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && got != 5 {
				t.Fatalf("duration = %v, want segment duration 5", got)
			}
		})
	}
}

func TestWebMSkipsClusterPayload(t *testing.T) {
	block := ebmlElem([]byte{0xA3}, make([]byte, 1<<20))
	info := webmInfo(math.Float64bits(2000), nil)
	timestamp := ebmlElem([]byte{0xE7}, []byte{0})
	payload := append(timestamp, block...)
	for _, cluster := range [][]byte{
		ebmlElem(clusterID, payload),
		bytes.Join([][]byte{clusterID, {0xff}, payload}, nil),
	} {
		body := bytes.Join([][]byte{info, webmTracks(2), cluster}, nil)
		data := append(ebmlElem(ebmlID, nil), ebmlElem(segmentID, body)...)
		r := &countingReader{Reader: bytes.NewReader(data)}
		if got, err := WebM(r); err != nil || got != 2 {
			t.Fatalf("duration = (%v, %v), want (2, nil)", got, err)
		}
		if r.readBytes > 128 {
			t.Fatalf("read %d bytes of a %d-byte file", r.readBytes, len(data))
		}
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
