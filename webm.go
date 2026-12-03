package audioduration

import (
	"encoding/binary"
	"io"
	"math"
	"math/bits"
)

const (
	ebmlIdEBML          uint64 = 0x1A45DFA3
	ebmlIdSegment       uint64 = 0x18538067
	ebmlIdInfo          uint64 = 0x1549A966
	ebmlIdDur           uint64 = 0x4489
	ebmlIdTimeCodeScale uint64 = 0x2AD7B1
	ebmlIdTracks        uint64 = 0x1654AE6B
	ebmlIdTrackEntry    uint64 = 0xAE
	ebmlIdTrackType     uint64 = 0x83
	ebmlIdCluster       uint64 = 0x1F43B675
	ebmlAudioTrack      uint64 = 2
)

// WebM validates the segment boundaries and presence of an audio track.
// It returns the declared segment duration, which can include other tracks.
func WebM(r io.ReadSeeker) (float64, error) {
	fileSize, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	for pos := int64(0); pos < fileSize; {
		elem, err := readWebMElement(r, pos, fileSize)
		if err != nil {
			return 0, err
		}
		if pos == 0 && elem.id != ebmlIdEBML {
			return 0, invalidMedia("webm: not an EBML file")
		}
		if elem.id == ebmlIdSegment {
			return readWebMSegment(r, elem)
		}
		if elem.unknown {
			return 0, invalidMedia("webm: unknown-size top-level element")
		}
		pos = elem.end
	}
	return 0, unsupportedFormat("webm: segment not found")
}

func readWebMSegment(r io.ReadSeeker, segment webmElement) (float64, error) {
	var duration float64
	var hasAudio, hasCluster bool
	for pos := segment.start; pos < segment.end; {
		elem, err := readWebMElement(r, pos, segment.end)
		if err != nil {
			return 0, err
		}
		if elem.unknown && elem.id != ebmlIdCluster {
			return 0, invalidMedia("webm: unknown-size segment child")
		}
		switch elem.id {
		case ebmlIdInfo:
			if duration == 0 {
				duration, err = readDurationInInfo(r, elem)
			}
		case ebmlIdTracks:
			var audio bool
			audio, err = readWebMTracks(r, elem)
			hasAudio = hasAudio || audio
		case ebmlIdCluster:
			if elem.unknown {
				elem.end, err = readUnknownClusterEnd(r, elem)
			}
			hasCluster = hasCluster || elem.start < elem.end
		}
		if err != nil {
			return 0, err
		}
		pos = elem.end
	}
	if duration == 0 {
		return 0, unsupportedFormat("webm: duration not found")
	}
	if !hasAudio {
		return 0, unsupportedFormat("webm: no audio track found")
	}
	if !hasCluster {
		return 0, invalidMedia("webm: no cluster data")
	}
	return duration, nil
}

// An unknown-size Cluster ends at the next Segment child or the end of the
// Segment. Global elements such as Void and CRC-32 can occur inside a Cluster.
func readUnknownClusterEnd(r io.ReadSeeker, cluster webmElement) (int64, error) {
	for pos := cluster.start; pos < cluster.end; {
		elem, err := readWebMElement(r, pos, cluster.end)
		if err != nil {
			return 0, err
		}
		switch elem.id {
		case ebmlIdCluster, ebmlIdInfo, ebmlIdTracks,
			0x114D9B74, // SeekHead
			0x1C53BB6B, // Cues
			0x1941A469, // Attachments
			0x1043A770, // Chapters
			0x1254C367: // Tags
			return pos, nil
		}
		if elem.unknown {
			return 0, invalidMedia("webm: unknown-size cluster child")
		}
		pos = elem.end
	}
	return cluster.end, nil
}

func readWebMTracks(r io.ReadSeeker, tracks webmElement) (bool, error) {
	var hasAudio bool
	for pos := tracks.start; pos < tracks.end; {
		elem, err := readWebMElement(r, pos, tracks.end)
		if err != nil {
			return false, err
		}
		if elem.unknown {
			return false, invalidMedia("webm: unknown-size tracks child")
		}
		if elem.id == ebmlIdTrackEntry && !hasAudio {
			typ, err := readWebMTrackType(r, elem)
			if err != nil {
				return false, err
			}
			hasAudio = typ == ebmlAudioTrack
		}
		pos = elem.end
	}
	return hasAudio, nil
}

func readWebMTrackType(r io.ReadSeeker, track webmElement) (uint64, error) {
	for pos := track.start; pos < track.end; {
		elem, err := readWebMElement(r, pos, track.end)
		if err != nil {
			return 0, err
		}
		if elem.unknown {
			return 0, invalidMedia("webm: unknown-size track child")
		}
		if elem.id == ebmlIdTrackType {
			return readWebMUint(r, elem.end-elem.start)
		}
		pos = elem.end
	}
	return 0, invalidMedia("webm: track type not found")
}

func readDurationInInfo(r io.ReadSeeker, info webmElement) (float64, error) {
	var duration float64
	timeScale := uint64(1000000)
	hasDuration := false

	for pos := info.start; pos < info.end; {
		elem, err := readWebMElement(r, pos, info.end)
		if err != nil {
			return 0, err
		}
		if elem.unknown {
			return 0, invalidMedia("webm: unknown-size info child")
		}
		size := elem.end - elem.start
		switch elem.id {
		case ebmlIdDur:
			var b [8]byte
			if size != 4 && size != 8 {
				return 0, invalidMedia("webm: duration has invalid size")
			}
			if err := readFull(r, b[:size], "webm: truncated duration"); err != nil {
				return 0, err
			}
			if size == 4 {
				duration = float64(math.Float32frombits(binary.BigEndian.Uint32(b[:4])))
			} else {
				duration = math.Float64frombits(binary.BigEndian.Uint64(b[:]))
			}
			hasDuration = true
		case ebmlIdTimeCodeScale:
			timeScale, err = readWebMUint(r, size)
			if err != nil {
				return 0, err
			}
			if timeScale == 0 {
				return 0, invalidMedia("webm: timecode scale is zero")
			}
		}
		pos = elem.end
	}

	if !hasDuration {
		return 0, unsupportedFormat("webm: info has no duration")
	}
	return checked(duration*float64(timeScale)/1e9, nil)
}

func readWebMUint(r io.Reader, size int64) (uint64, error) {
	var b [8]byte
	if size < 1 || size > int64(len(b)) {
		return 0, invalidMedia("webm: invalid unsigned integer size")
	}
	if err := readFull(r, b[int64(len(b))-size:], "webm: truncated unsigned integer"); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(b[:]), nil
}

type webmElement struct {
	id         uint64
	start, end int64
	unknown    bool
}

// readWebMElement leaves r at the element's payload.
func readWebMElement(r io.ReadSeeker, pos, parentEnd int64) (webmElement, error) {
	var elem webmElement
	if _, err := r.Seek(pos, io.SeekStart); err != nil {
		return elem, err
	}
	id, idLen, _, err := readVInt(r, false)
	if err != nil {
		return elem, readError(err, "webm: truncated element ID")
	}
	size, sizeLen, unknown, err := readVInt(r, true)
	if err != nil {
		return elem, readError(err, "webm: truncated element size")
	}
	headerLen := int64(idLen + sizeLen)
	if headerLen > parentEnd-pos {
		return elem, invalidMedia("webm: element header exceeds its parent")
	}
	start := pos + headerLen
	end := parentEnd
	if !unknown {
		if size > uint64(parentEnd-start) {
			return elem, invalidMedia("webm: element exceeds its parent")
		}
		end = start + int64(size)
	}
	return webmElement{id: id, start: start, end: end, unknown: unknown}, nil
}

func readVInt(r io.Reader, isMask bool) (uint64, int, bool, error) {
	var buf [8]byte
	if _, err := io.ReadFull(r, buf[:1]); err != nil {
		return 0, 0, false, err
	}

	first := buf[0]
	length := bits.LeadingZeros8(first) + 1
	if length > len(buf) {
		return 0, 0, false, invalidMedia("webm: vint length too long")
	}

	val := uint64(first)
	if isMask {
		val = uint64(first & byte(0xFF>>length))
	}
	if length > 1 {
		if _, err := io.ReadFull(r, buf[1:length]); err != nil {
			return 0, 0, false, err
		}
		for _, b := range buf[1:length] {
			val = (val << 8) | uint64(b)
		}
	}

	unknown := false
	if isMask {
		unknown = val == uint64(1)<<(7*length)-1
	}
	return val, length, unknown, nil
}
