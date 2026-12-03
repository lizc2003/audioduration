package audioduration

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"testing"
)

func TestOggOpus(t *testing.T) {
	data, err := os.ReadFile("samples/sample.opus")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Ogg(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestOggVorbis(t *testing.T) {
	data, err := os.ReadFile("samples/example.ogg")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Ogg(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-6.104036) > delta {
		t.Fatalf("duration = %v, want 6.104036", d)
	}
}

func oggPageStarts(data []byte) []int {
	var starts []int
	for pos := 0; pos+27 <= len(data); {
		starts = append(starts, pos)
		if string(data[pos:pos+4]) != "OggS" {
			break
		}
		segs := int(data[pos+26])
		if pos+27+segs > len(data) {
			break
		}
		dataSize := 0
		for _, s := range data[pos+27 : pos+27+segs] {
			dataSize += int(s)
		}
		pos += 27 + segs + dataSize
	}
	return starts
}

func TestOggMissingEOS(t *testing.T) {
	data, err := os.ReadFile("samples/example.ogg")
	if err != nil {
		t.Fatal(err)
	}
	starts := oggPageStarts(data)
	if len(starts) < 2 {
		t.Fatal("expected multiple pages")
	}
	last := starts[len(starts)-1]
	if _, err := Ogg(bytes.NewReader(data[:last])); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestOggUnsupportedCodec(t *testing.T) {
	data, err := os.ReadFile("samples/example.ogg")
	if err != nil {
		t.Fatal(err)
	}
	segs := int(data[26])
	dataStart := 27 + segs
	data[dataStart] = 0x02 // no longer \x01vorbis
	if _, err := Ogg(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestOggTruncated(t *testing.T) {
	data, err := os.ReadFile("samples/example.ogg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Ogg(bytes.NewReader(data[:len(data)/2])); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestOggChained(t *testing.T) {
	data, err := os.ReadFile("samples/example.ogg")
	if err != nil {
		t.Fatal(err)
	}
	chained := append(append([]byte{}, data...), data...)
	if _, err := Ogg(bytes.NewReader(chained)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestOggMultipleSerial(t *testing.T) {
	data, err := os.ReadFile("samples/example.ogg")
	if err != nil {
		t.Fatal(err)
	}
	starts := oggPageStarts(data)
	if len(starts) < 2 {
		t.Fatal("expected multiple pages")
	}
	serial := binary.LittleEndian.Uint32(data[starts[1]+14 : starts[1]+18])
	binary.LittleEndian.PutUint32(data[starts[1]+14:starts[1]+18], serial+1)

	if _, err := Ogg(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestOggMissingEOSGranule(t *testing.T) {
	data, err := os.ReadFile("samples/sample.opus")
	if err != nil {
		t.Fatal(err)
	}
	starts := oggPageStarts(data)
	if len(starts) == 0 {
		t.Fatal("expected pages")
	}
	last := starts[len(starts)-1]
	for i := last + 6; i < last+14; i++ {
		data[i] = 0xff
	}

	if _, err := Ogg(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}
