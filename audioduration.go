package audioduration

import (
	"errors"
	"fmt"
	"io"
	"math"
)

// File Type Constant
const (
	TypeFlac int = 0
	TypeMp4  int = 1
	TypeMp3  int = 2
	TypeOgg  int = 3
	TypeDsd  int = 4
	TypeWav  int = 5
	TypeAac  int = 6
	TypeWebM int = 7
)

// Sentinel errors returned by the parsers. They are always wrapped with %w,
// so callers can use errors.Is to classify a failure.
var (
	ErrUnsupportedFormat    = errors.New("audioduration: unsupported format")
	ErrInvalidMedia         = errors.New("audioduration: invalid media")
	ErrInconsistentDuration = errors.New("audioduration: declared duration inconsistent with media")
)

func invalidMedia(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalidMedia}, args...)...)
}

func unsupportedFormat(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrUnsupportedFormat}, args...)...)
}

func inconsistentDuration(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInconsistentDuration}, args...)...)
}

// checked enforces the package contract that a successful parse always
// returns a finite, strictly positive duration.
func checked(d float64, err error) (float64, error) {
	if err != nil {
		return 0, err
	}
	if !(d > 0) || math.IsNaN(d) || math.IsInf(d, 0) {
		return 0, fmt.Errorf("%w: invalid duration %v", ErrInvalidMedia, d)
	}
	return d, nil
}

// Duration Get duration of specific music file type.
func Duration(file io.ReadSeeker, filetype int) (d float64, err error) {
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	defer func() {
		if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil && err == nil {
			d, err = 0, seekErr
		}
	}()

	switch filetype {
	case TypeFlac:
		d, err = FLAC(file)
	case TypeMp4:
		d, err = Mp4(file)
	case TypeMp3:
		d, err = Mp3(file)
	case TypeOgg:
		d, err = Ogg(file)
	case TypeDsd:
		d, err = DSD(file)
	case TypeWav:
		d, err = Wav(file)
	case TypeAac:
		d, err = AAC(file)
	case TypeWebM:
		d, err = WebM(file)
	default:
		err = fmt.Errorf("%w: type %d", ErrUnsupportedFormat, filetype)
	}
	return checked(d, err)
}
