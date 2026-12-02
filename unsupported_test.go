package audioduration

import (
	"bytes"
	"errors"
	"testing"
)

func TestDetectMPEGTSUnsupported(t *testing.T) {
	// A minimal MPEG-TS-looking fragment: sync byte every 188 bytes. The
	// payload does not need to be decodable; Detect only has to reject it.
	ts := make([]byte, 188*2)
	ts[0] = 0x47
	ts[188] = 0x47

	typ, err := Detect(bytes.NewReader(ts))
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("Detect(MPEG-TS) = (%d, %v), want ErrUnsupportedFormat", typ, err)
	}
}
