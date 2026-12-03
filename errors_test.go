package audioduration

import (
	"bytes"
	"errors"
	"io"
	"math"
	"testing"
)

func TestChecked(t *testing.T) {
	sentinel := errors.New("boom")
	cases := []struct {
		name    string
		d       float64
		err     error
		wantErr error
	}{
		{"valid", 1.5, nil, nil},
		{"zero", 0, nil, ErrInvalidMedia},
		{"negative", -1, nil, ErrInvalidMedia},
		{"nan", math.NaN(), nil, ErrInvalidMedia},
		{"inf", math.Inf(1), nil, ErrInvalidMedia},
		{"passthrough", 0, sentinel, sentinel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := checked(tc.d, tc.err)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("checked() error = %v, want %v", err, tc.wantErr)
				}
				if d != 0 {
					t.Fatalf("checked() duration = %v, want 0 on error", d)
				}
				return
			}
			if err != nil {
				t.Fatalf("checked() error = %v", err)
			}
			if d != tc.d {
				t.Fatalf("checked() = %v, want %v", d, tc.d)
			}
		})
	}
}

func TestDurationErrors(t *testing.T) {
	if _, err := Duration(bytes.NewReader(nil), 99); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("Duration(unknown type) error = %v, want ErrUnsupportedFormat", err)
	}
	// Empty input must never yield (0, nil).
	for typ := TypeFlac; typ <= TypeWebM; typ++ {
		d, err := Duration(bytes.NewReader(nil), typ)
		if err == nil {
			t.Fatalf("Duration(empty, %d) = (%v, nil), want an error", typ, d)
		}
	}
}

func TestDurationResetsPosition(t *testing.T) {
	f := bytes.NewReader([]byte("not audio"))
	if _, err := Duration(f, TypeMp3); err == nil {
		t.Fatal("expected an error")
	}
	pos, _ := f.Seek(0, io.SeekCurrent)
	if pos != 0 {
		t.Fatalf("Duration left reader at %d, want 0", pos)
	}
}

type zeroSeekFailer struct {
	*bytes.Reader
	zeroSeeks int
	failAt    int
	failErr   error
}

func (r *zeroSeekFailer) Seek(offset int64, whence int) (int64, error) {
	if offset == 0 && whence == io.SeekStart {
		r.zeroSeeks++
		if r.zeroSeeks == r.failAt {
			return 0, r.failErr
		}
	}
	return r.Reader.Seek(offset, whence)
}

func TestDurationPropagatesResetError(t *testing.T) {
	resetErr := errors.New("reset failed")
	r := &zeroSeekFailer{
		Reader:  bytes.NewReader(makeFLAC(0, 34, 44100, 88200)),
		failAt:  2,
		failErr: resetErr,
	}
	d, err := Duration(r, TypeFlac)
	if !errors.Is(err, resetErr) {
		t.Fatalf("error = %v, want reset error", err)
	}
	if d != 0 {
		t.Fatalf("duration = %v, want 0 on reset error", d)
	}
}

func TestDetectPropagatesResetError(t *testing.T) {
	resetErr := errors.New("reset failed")
	r := &zeroSeekFailer{
		Reader:  bytes.NewReader([]byte{0xFF, 0xFB, 0x90, 0x00}),
		failAt:  2,
		failErr: resetErr,
	}
	typ, err := Detect(r)
	if !errors.Is(err, resetErr) {
		t.Fatalf("error = %v, want reset error", err)
	}
	if typ != 0 {
		t.Fatalf("type = %d, want 0 on reset error", typ)
	}
}

type id3ReadFailer struct {
	*bytes.Reader
	armed bool
	err   error
}

func (r *id3ReadFailer) Read(p []byte) (int, error) {
	if r.armed {
		return 0, r.err
	}
	return r.Reader.Read(p)
}

func (r *id3ReadFailer) Seek(offset int64, whence int) (int64, error) {
	pos, err := r.Reader.Seek(offset, whence)
	if err == nil && offset == 10 && whence == io.SeekStart {
		r.armed = true
	}
	return pos, err
}

func TestDetectPreservesID3IOError(t *testing.T) {
	ioErr := errors.New("reader failed")
	data := make([]byte, 12)
	copy(data, "ID3")
	data[3], data[4] = 4, 0 // synchsafe tag size is zero
	copy(data[10:], []byte{0xFF, 0xFB})

	r := &id3ReadFailer{Reader: bytes.NewReader(data), err: ioErr}
	typ, err := Detect(r)
	if !errors.Is(err, ioErr) {
		t.Fatalf("error = %v, want underlying reader error", err)
	}
	if typ != 0 {
		t.Fatalf("type = %d, want 0", typ)
	}
}

type zeroStartReadFailer struct {
	*bytes.Reader
	armed bool
	err   error
}

func (r *zeroStartReadFailer) Read(p []byte) (int, error) {
	if r.armed {
		return 0, r.err
	}
	return r.Reader.Read(p)
}

func (r *zeroStartReadFailer) Seek(offset int64, whence int) (int64, error) {
	pos, err := r.Reader.Seek(offset, whence)
	if err == nil && offset == 0 && whence == io.SeekStart {
		r.armed = true
	}
	return pos, err
}

func TestFLACPreservesIOError(t *testing.T) {
	ioErr := errors.New("reader failed")
	r := &zeroStartReadFailer{
		Reader: bytes.NewReader(makeFLAC(0, 34, 44100, 88200)),
		err:    ioErr,
	}
	if _, err := FLAC(r); !errors.Is(err, ioErr) {
		t.Fatalf("error = %v, want underlying reader error", err)
	}
}
