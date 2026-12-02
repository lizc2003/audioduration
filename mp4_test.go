package audioduration

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

func mp4Box(typ string, parts ...[]byte) []byte {
	size := 8
	for _, p := range parts {
		size += len(p)
	}
	b := make([]byte, 8, size)
	binary.BigEndian.PutUint32(b[0:4], uint32(size))
	copy(b[4:8], typ)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func mp4Box64(typ string, parts ...[]byte) []byte {
	size := 16
	for _, p := range parts {
		size += len(p)
	}
	b := make([]byte, 16, size)
	binary.BigEndian.PutUint32(b[0:4], 1)
	copy(b[4:8], typ)
	binary.BigEndian.PutUint64(b[8:16], uint64(size))
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func mp4Mvhd(timescale uint32) []byte {
	p := make([]byte, 20)
	binary.BigEndian.PutUint32(p[12:16], timescale)
	return mp4Box("mvhd", p)
}

func mp4Mdhd(version byte, timescale uint32, duration uint64) []byte {
	if version == 1 {
		p := make([]byte, 32)
		p[0] = 1
		binary.BigEndian.PutUint32(p[20:24], timescale)
		binary.BigEndian.PutUint64(p[24:32], duration)
		return mp4Box("mdhd", p)
	}
	p := make([]byte, 20)
	binary.BigEndian.PutUint32(p[12:16], timescale)
	binary.BigEndian.PutUint32(p[16:20], uint32(duration))
	return mp4Box("mdhd", p)
}

func mp4Hdlr(handler string) []byte {
	p := make([]byte, 12)
	copy(p[8:12], handler)
	return mp4Box("hdlr", p)
}

func mp4Trak(handler string, version byte, timescale uint32, duration uint64, extra ...[]byte) []byte {
	mdia := mp4Box("mdia", mp4Mdhd(version, timescale, duration), mp4Hdlr(handler))
	parts := make([][]byte, 0, 1+len(extra))
	parts = append(parts, mdia)
	parts = append(parts, extra...)
	return mp4Box("trak", parts...)
}

func mp4Elst(segDur uint64, rate uint32) []byte {
	p := make([]byte, 20)
	binary.BigEndian.PutUint32(p[4:8], 1) // entry count
	binary.BigEndian.PutUint32(p[8:12], uint32(segDur))
	binary.BigEndian.PutUint32(p[16:20], rate)
	return mp4Box("elst", p)
}

func mp4Edts(segDur uint64, rate uint32) []byte {
	return mp4Box("edts", mp4Elst(segDur, rate))
}

func mp4Moov(movieTimescale uint32, traks ...[]byte) []byte {
	parts := make([][]byte, 0, 1+len(traks))
	parts = append(parts, mp4Mvhd(movieTimescale))
	parts = append(parts, traks...)
	return mp4Box("moov", parts...)
}

func TestMp4SingleTrack(t *testing.T) {
	data := mp4Moov(1000, mp4Trak("soun", 0, 44100, 88200))
	d, err := Mp4(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestMp4MultipleAudioTracksSameDuration(t *testing.T) {
	data := mp4Moov(1000,
		mp4Trak("soun", 0, 44100, 88200),
		mp4Trak("soun", 1, 48000, 96000),
	)
	d, err := Mp4(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestMp4MultipleAudioTracksDiffer(t *testing.T) {
	data := mp4Moov(1000,
		mp4Trak("soun", 0, 44100, 88200),
		mp4Trak("soun", 0, 44100, 132300),
	)
	if _, err := Mp4(bytes.NewReader(data)); !errors.Is(err, ErrInconsistentDuration) {
		t.Fatalf("error = %v, want ErrInconsistentDuration", err)
	}
}

func TestMp4IgnoresVideoTrack(t *testing.T) {
	data := mp4Moov(1000,
		mp4Trak("vide", 0, 1000, 10000),
		mp4Trak("soun", 0, 44100, 88200),
	)
	d, err := Mp4(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestMp4ZeroTimescale(t *testing.T) {
	data := mp4Moov(1000, mp4Trak("soun", 0, 0, 88200))
	if _, err := Mp4(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestMp4NoAudioTrack(t *testing.T) {
	data := mp4Moov(1000, mp4Trak("vide", 0, 1000, 10000))
	if _, err := Mp4(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestMp4Fragmented(t *testing.T) {
	data := append(mp4Moov(1000, mp4Trak("soun", 0, 44100, 88200)), mp4Box("moof")...)
	if _, err := Mp4(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestMp4ZeroSizeAtoms(t *testing.T) {
	// moov with size 0 extends to end of file.
	moov := mp4Moov(1000, mp4Trak("soun", 0, 44100, 88200))
	binary.BigEndian.PutUint32(moov[0:4], 0)
	d, err := Mp4(bytes.NewReader(moov))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}

	// A trailing mdat with size 0 must be skipped to EOF.
	data := append(mp4Moov(1000, mp4Trak("soun", 0, 44100, 88200)), []byte{0, 0, 0, 0, 'm', 'd', 'a', 't'}...)
	data = append(data, make([]byte, 32)...)
	d, err = Mp4(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestMp4EditListPreferred(t *testing.T) {
	trak := mp4Trak("soun", 0, 44100, 44100, mp4Edts(2000, 0x00010000))
	data := mp4Moov(1000, trak)
	d, err := Mp4(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestMp4AbnormalEditRateIgnored(t *testing.T) {
	trak := mp4Trak("soun", 0, 44100, 44100, mp4Edts(2000, 0x00020000))
	data := mp4Moov(1000, trak)
	d, err := Mp4(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-1.0) > 1e-9 {
		t.Fatalf("duration = %v, want 1.0", d)
	}
}

func TestMp4EditListCountOverflow(t *testing.T) {
	p := make([]byte, 20)
	binary.BigEndian.PutUint32(p[4:8], 0xFFFFFFFF)
	elst := mp4Box("elst", p)
	trak := mp4Trak("soun", 0, 44100, 88200, mp4Box("edts", elst))
	data := mp4Moov(1000, trak)
	if _, err := Mp4(bytes.NewReader(data)); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("error = %v, want ErrInvalidMedia", err)
	}
}

func TestMp4SixtyFourBitAtom(t *testing.T) {
	moov := mp4Moov(1000, mp4Trak("soun", 0, 44100, 88200))
	payload := moov[8:]
	data := mp4Box64("moov", payload)
	d, err := Mp4(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}

func TestMp4TrackBeforeMovieHeader(t *testing.T) {
	// Box order inside moov is not guaranteed; elst resolution must still use
	// mvhd even when trak is parsed first.
	trak := mp4Trak("soun", 0, 44100, 44100, mp4Edts(2000, 0x00010000))
	moov := mp4Box("moov", trak, mp4Mvhd(1000))

	d, err := Mp4(bytes.NewReader(moov))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d-2.0) > 1e-9 {
		t.Fatalf("duration = %v, want 2.0", d)
	}
}
