package audioduration

import (
	"bufio"
	"errors"
	"io"
)

// skipID3v2 starts after the supplied leading tag and returns the offset and
// first two bytes after any adjacent zero padding and additional ID3v2 tags.
// Tag bodies are skipped by seeking, so sync words within them stay hidden.
func skipID3v2(r io.ReadSeeker, firstHeader []byte) (int64, [2]byte, error) {
	var prefix [2]byte
	offset := id3v2TagSize(firstHeader)
	if _, err := r.Seek(offset, io.SeekStart); err != nil {
		return 0, prefix, err
	}
	br := bufio.NewReader(r)
	for {
		head, err := br.Peek(3)
		if err != nil && (!errors.Is(err, io.EOF) || len(head) < len(prefix)) {
			return 0, prefix, err
		}
		switch {
		case head[0] == 0:
			// Scan the bytes already buffered, including the prefix.
			data, _ := br.Peek(br.Buffered())
			i := 0
			for i < len(data) && data[i] == 0 {
				i++
			}
			br.Discard(i)
			offset += int64(i)
		case string(head) == "ID3":
			tag, err := br.Peek(10)
			if err != nil {
				return 0, prefix, err
			}
			size := id3v2TagSize(tag)
			offset += size
			if size <= int64(br.Buffered()) {
				br.Discard(int(size))
				continue
			}
			if _, err := r.Seek(offset, io.SeekStart); err != nil {
				return 0, prefix, err
			}
			br.Reset(r)
		default:
			copy(prefix[:], head)
			return offset, prefix, nil
		}
	}
}

// ID3v2 stores the body length in four synchsafe bytes. An ID3v2.4 footer
// is a separate ten-byte structure outside the declared body length.
func id3v2TagSize(header []byte) int64 {
	var size int64
	for _, b := range header[6:10] {
		size = size<<7 | int64(b&0x7f)
	}
	if header[3] == 4 && header[5]&0x10 != 0 {
		size += 10
	}
	return 10 + size
}
