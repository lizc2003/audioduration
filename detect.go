package audioduration

import (
	"errors"
	"io"
)

// Detect identifies a supported audio container from its leading bytes.
// The reader is rewound to the start before returning, whether or not the
// format was recognized.
func Detect(file io.ReadSeeker) (typ int, err error) {
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	defer func() {
		if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil && err == nil {
			typ, err = 0, seekErr
		}
	}()

	var head [64]byte
	n, err := io.ReadFull(file, head[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return 0, err
	}

	if n >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WAVE" {
		return TypeWav, nil
	}
	if n >= 4 {
		switch string(head[0:4]) {
		case "fLaC":
			return TypeFlac, nil
		case "OggS":
			return TypeOgg, nil
		case "DSD ":
			return TypeDsd, nil
		}
	}
	if n >= 4 && head[0] == 0x1A && head[1] == 0x45 && head[2] == 0xDF && head[3] == 0xA3 {
		return TypeWebM, nil
	}
	if n >= 8 {
		switch string(head[4:8]) {
		case "ftyp", "moov", "mdat", "free", "wide", "skip":
			return TypeMp4, nil
		}
	}

	if n >= 3 && string(head[0:3]) == "ID3" {
		// The tag size lives in the first ten bytes; read the following
		// sync word directly instead of buffering the entire tag.
		if n < 10 {
			return 0, ErrUnsupportedFormat
		}
		offset := parseID3v2Length(head[:10])
		if _, err := file.Seek(int64(10)+offset, io.SeekStart); err != nil {
			return 0, err
		}
		var sync [2]byte
		if _, err := io.ReadFull(file, sync[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return 0, ErrUnsupportedFormat
			}
			return 0, err
		}
		return detectMPEGFrame(sync[:])
	}
	if n >= 2 {
		return detectMPEGFrame(head[:2])
	}
	return 0, ErrUnsupportedFormat
}

func detectMPEGFrame(b []byte) (int, error) {
	if len(b) < 2 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return 0, ErrUnsupportedFormat
	}
	// ADTS uses the MPEG audio sync word with layer bits set to 00.
	if (b[1]>>1)&0x03 == 0 {
		return TypeAac, nil
	}
	return TypeMp3, nil
}
