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
