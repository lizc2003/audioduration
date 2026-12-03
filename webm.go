package audioduration

import (
	"encoding/binary"
	"io"
	"math"
)

// Minimal EBML/Matroska/WebM duration reader
// It looks for Segment(0x18538067) → Info(0x1549A966) → Duration(0x4489).
// Duration is a 4/8-byte float expressed in TimecodeScale units.

const (
	ebmlIdEBML          uint64 = 0x1A45DFA3
	ebmlIdSegment       uint64 = 0x18538067
	ebmlIdInfo          uint64 = 0x1549A966
	ebmlIdDur           uint64 = 0x4489
	ebmlIdTimeCodeScale uint64 = 0x2AD7B1
)

// WebM returns the duration in seconds by reading the EBML structure.
func WebM(r io.ReadSeeker) (float64, error) {
	fileSize, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}

	first := true
	sawSegment := false
	for cur := int64(0); cur < fileSize; {
		if _, err := r.Seek(cur, io.SeekStart); err != nil {
			return 0, err
		}
		id, size, unknown, err := readElementHeader(r)
		if err != nil {
			return 0, readError(err, "webm: invalid element header")
		}
		headerEnd, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, err
		}

		if first {
			first = false
			if id != ebmlIdEBML {
				return 0, invalidMedia("webm: not an EBML file")
			}
		}

		if headerEnd > fileSize {
			return 0, invalidMedia("webm: element header exceeds file length")
		}

		switch id {
		case ebmlIdSegment:
			sawSegment = true
			segEnd := fileSize
			if !unknown {
				if size > uint64(fileSize-headerEnd) {
					return 0, invalidMedia("webm: segment exceeds file length")
				}
				segEnd = headerEnd + int64(size)
			}
			d, found, err := readDurationInSegment(r, headerEnd, segEnd)
			if err != nil {
				return 0, err
			}
			if found {
				return checked(d, nil)
			}
			cur = segEnd
		default:
			if unknown {
				return 0, invalidMedia("webm: unknown-size top-level element")
			}
			if size > uint64(fileSize-headerEnd) {
				return 0, invalidMedia("webm: element exceeds file length")
			}
			cur = headerEnd + int64(size)
		}
	}

	if !sawSegment {
		return 0, unsupportedFormat("webm: segment not found")
	}
	return 0, unsupportedFormat("webm: duration not found")
}

func readDurationInSegment(r io.ReadSeeker, start, segEnd int64) (float64, bool, error) {
	for cur := start; cur < segEnd; {
		if _, err := r.Seek(cur, io.SeekStart); err != nil {
			return 0, false, err
		}
		id, size, unknown, err := readElementHeader(r)
		if err != nil {
			return 0, false, readError(err, "webm: invalid segment child header")
		}
		headerEnd, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, false, err
		}

		if headerEnd > segEnd {
			return 0, false, invalidMedia("webm: segment child header exceeds segment")
		}
		childEnd := segEnd
		if !unknown {
			if size > uint64(segEnd-headerEnd) {
				return 0, false, invalidMedia("webm: segment child exceeds segment")
			}
			childEnd = headerEnd + int64(size)
		}

		switch id {
		case ebmlIdInfo:
			d, ok, err := readDurationInInfo(r, headerEnd, childEnd)
			if err != nil {
				return 0, false, err
			}
			if ok {
				return d, true, nil
			}
		}
		cur = childEnd
	}
	return 0, false, nil
}

func readDurationInInfo(r io.ReadSeeker, start, infoEnd int64) (float64, bool, error) {
	var duration float64
	var timeScale uint64 = 1000000
	hasDuration := false

	for cur := start; cur < infoEnd; {
		if _, err := r.Seek(cur, io.SeekStart); err != nil {
			return 0, false, err
		}
		id, size, unknown, err := readElementHeader(r)
		if err != nil {
			return 0, false, readError(err, "webm: invalid info child header")
		}
		headerEnd, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, false, err
		}
		if unknown {
			return 0, false, invalidMedia("webm: unknown-size element inside info")
		}
		if headerEnd > infoEnd || size > uint64(infoEnd-headerEnd) {
			return 0, false, invalidMedia("webm: info child exceeds info")
		}
		childEnd := headerEnd + int64(size)

		switch id {
		case ebmlIdDur:
			if size != 4 && size != 8 {
				return 0, false, invalidMedia("webm: duration has invalid size")
			}
			var b [8]byte
			if err := readFull(r, b[:size], "webm: truncated duration"); err != nil {
				return 0, false, err
			}
			if size == 4 {
				duration = float64(math.Float32frombits(binary.BigEndian.Uint32(b[:4])))
			} else {
				duration = math.Float64frombits(binary.BigEndian.Uint64(b[:8]))
			}
			if math.IsNaN(duration) || math.IsInf(duration, 0) {
				return 0, false, invalidMedia("webm: invalid duration value")
			}
			hasDuration = true
		case ebmlIdTimeCodeScale:
			if size < 1 || size > 8 {
				return 0, false, invalidMedia("webm: invalid timecode scale size")
			}
			var b [8]byte
			if err := readFull(r, b[:size], "webm: truncated timecode scale"); err != nil {
				return 0, false, err
			}
			timeScale = 0
			for i := uint64(0); i < size; i++ {
				timeScale = (timeScale << 8) | uint64(b[i])
			}
			if timeScale == 0 {
				return 0, false, invalidMedia("webm: timecode scale is zero")
			}
		}
		cur = childEnd
	}

	if !hasDuration {
		return 0, false, unsupportedFormat("webm: info has no duration")
	}
	d := duration * float64(timeScale) / 1e9
	if !(d > 0) || math.IsNaN(d) || math.IsInf(d, 0) {
		return 0, false, invalidMedia("webm: invalid duration %v", d)
	}
	return d, true, nil
}

func readElementHeader(r io.Reader) (uint64, uint64, bool, error) {
	id, _, _, err := readVInt(r, false)
	if err != nil {
		return 0, 0, false, err
	}
	size, _, unknown, err := readVInt(r, true)
	if err != nil {
		return 0, 0, false, err
	}
	return id, size, unknown, nil
}

func readVInt(r io.Reader, isMask bool) (uint64, int, bool, error) {
	var firstByte [1]byte
	if _, err := io.ReadFull(r, firstByte[:]); err != nil {
		return 0, 0, false, err
	}

	first := firstByte[0]

	length := 1
	for i := 7; i >= 0; i-- {
		if first&(1<<uint(i)) != 0 {
			break
		}
		length++
	}

	if length > 8 {
		return 0, 0, false, invalidMedia("webm: vint length too long")
	}

	val := uint64(first)
	if isMask {
		val = uint64(first & byte(0xFF>>length))
	}
	if length > 1 {
		buf := make([]byte, length-1)
		if _, err := io.ReadFull(r, buf); err != nil {
			return 0, 0, false, err
		}
		for _, b := range buf {
			val = (val << 8) | uint64(b)
		}
	}

	unknown := false
	if isMask {
		unknown = val == uint64(1)<<(7*length)-1
	}
	return val, length, unknown, nil
}
