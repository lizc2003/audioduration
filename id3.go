package audioduration

import (
	"bytes"
	"errors"
	"io"
)

const id3v2DetectReadLimit = 8 * 1024

// skipID3v2 starts after the supplied leading tag and returns the offset and
// first two bytes after any adjacent zero padding and additional ID3v2 tags.
// A positive readLimit bounds all reads after the first tag.
func skipID3v2(r io.ReadSeeker, firstHeader []byte, readLimit int64) (int64, [2]byte, error) {
	var prefix [2]byte
	offset, err := id3v2TagSize(firstHeader)
	if err != nil {
		return 0, prefix, err
	}
	var source io.Reader = r
	if readLimit > 0 {
		source = io.LimitReader(r, readLimit)
	}
	var header [10]byte
	for {
		if _, err := r.Seek(offset, io.SeekStart); err != nil {
			return 0, prefix, err
		}
		n, err := io.ReadFull(source, header[:3])
		if err == nil && header[0] == 0 {
			var skipped int64
			skipped, n, err = readAfterID3Padding(source, &header, n)
			offset += skipped
		}
		if err != nil {
			// An MPEG sync word can still be present at a short EOF.
			atEnd := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
			if !atEnd || n != len(prefix) || header[0] == 0 {
				return 0, prefix, err
			}
		}
		if n < 3 || string(header[:3]) != "ID3" {
			copy(prefix[:], header[:])
			return offset, prefix, nil
		}
		if _, err := io.ReadFull(source, header[n:]); err != nil {
			return 0, prefix, err
		}
		size, err := id3v2TagSize(header[:])
		if err != nil {
			return 0, prefix, err
		}
		offset += size
	}
}

// readAfterID3Padding reads in chunks only after encountering a zero. It
// reuses bytes already read when the padding ends in the middle of a chunk.
func readAfterID3Padding(r io.Reader, header *[10]byte, n int) (int64, int, error) {
	var chunk [512]byte
	data := header[:n]
	var skipped int64
	for {
		nonzero := bytes.TrimLeft(data, "\x00")
		skipped += int64(len(data) - len(nonzero))
		if len(nonzero) > 0 {
			n := copy(header[:], nonzero)
			if n >= 3 {
				return skipped, n, nil
			}
			more, err := io.ReadFull(r, header[n:3])
			return skipped, n + more, err
		}
		n, err := io.ReadFull(r, chunk[:])
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			return 0, 0, err
		}
		data = chunk[:n]
	}
}

// ID3v2 stores the body length in four synchsafe bytes. An ID3v2.4 footer
// is a separate ten-byte structure outside the declared body length.
func id3v2TagSize(header []byte) (int64, error) {
	if header[3] == 0xff || header[4] == 0xff {
		return 0, invalidMedia("id3v2: invalid version")
	}
	var size int64
	for _, b := range header[6:10] {
		if b&0x80 != 0 {
			return 0, invalidMedia("id3v2: invalid synchsafe size")
		}
		size = size<<7 | int64(b)
	}
	if header[3] == 4 && header[5]&0x10 != 0 {
		size += 10
	}
	return 10 + size, nil
}
