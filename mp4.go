package audioduration

import (
	"encoding/binary"
	"io"
	"math"
)

// The specification of MP4 file could be get here.
// https://developer.apple.com/library/archive/documentation/QuickTime/QTFF/QTFFChap2/qtff2.html

// MP4 format has a hierarchy structure. The basic unit is Atom. Different type
// of Atom has different structure. And Atom could contain other types of Atom.
// The duration information could be accessed at:
// moov.trak.mdia.mdhd
// which structure is difined at:
// https://developer.apple.com/library/archive/documentation/QuickTime/QTFF/QTFFChap2/qtff2.html#//apple_ref/doc/uid/TP40000939-CH204-SW34

type mp4Track struct {
	isAudio   bool
	hasMdhd   bool
	timescale uint64
	duration  uint64
	haveElst  bool
	elstTotal uint64
}

// Mp4 Calculate mp4 files duration.
func Mp4(r io.ReadSeeker) (float64, error) {
	fileSize, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}

	var durations []float64
	fragHints := false

	for cur := int64(0); cur < fileSize; {
		if _, err := r.Seek(cur, io.SeekStart); err != nil {
			return 0, err
		}
		typ, size, _, err := readAtomHeader(r, fileSize)
		if err != nil {
			return 0, err
		}
		end := cur + int64(size)

		switch typ {
		case "moov":
			ds, frag, err := readMoov(r, end)
			if err != nil {
				return 0, err
			}
			durations = append(durations, ds...)
			fragHints = fragHints || frag
		case "moof":
			return 0, unsupportedFormat("mp4: fragmented MP4 is not supported")
		}

		if _, err := r.Seek(end, io.SeekStart); err != nil {
			return 0, err
		}
		cur = end
	}

	if len(durations) == 0 {
		if fragHints {
			return 0, unsupportedFormat("mp4: fragmented MP4 has no complete audio track")
		}
		return 0, unsupportedFormat("mp4: no audio track found")
	}
	first := durations[0]
	for _, d := range durations[1:] {
		if math.Abs(d-first) > 0.001 {
			return 0, inconsistentDuration("mp4: audio tracks disagree on duration")
		}
	}
	return checked(first, nil)
}

// readMoov parses a moov box. It returns the duration of every audio track.
func readMoov(r io.ReadSeeker, end int64) ([]float64, bool, error) {
	var movieTimescale uint64
	var tracks []mp4Track
	fragHints := false

	for {
		cur, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, false, err
		}
		if cur >= end {
			break
		}
		typ, size, headerLen, err := readAtomHeader(r, end)
		if err != nil {
			return nil, false, err
		}
		childEnd := cur + int64(size)

		switch typ {
		case "mvhd":
			ts, _, err := parseMvhd(r, size-headerLen)
			if err != nil {
				return nil, false, err
			}
			movieTimescale = ts
		case "trak":
			t, err := readTrak(r, childEnd)
			if err != nil {
				return nil, false, err
			}
			if t.isAudio {
				tracks = append(tracks, t)
			}
		case "mehd", "trex", "mvex":
			fragHints = true
		}

		if _, err := r.Seek(childEnd, io.SeekStart); err != nil {
			return nil, false, err
		}
	}

	var durations []float64
	for _, t := range tracks {
		if !t.hasMdhd {
			if fragHints {
				return nil, true, unsupportedFormat("mp4: fragmented audio track has no complete mdhd duration")
			}
			return nil, false, invalidMedia("mp4: audio track has no mdhd")
		}
		if t.timescale == 0 {
			return nil, false, invalidMedia("mp4: mdhd timescale is zero")
		}
		d := float64(t.duration) / float64(t.timescale)
		if t.haveElst && movieTimescale > 0 {
			d = float64(t.elstTotal) / float64(movieTimescale)
		}
		durations = append(durations, d)
	}
	return durations, fragHints, nil
}

// readTrak parses a trak box and reports whether it carries an audio stream.
func readTrak(r io.ReadSeeker, end int64) (mp4Track, error) {
	var t mp4Track
	for {
		cur, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return t, err
		}
		if cur >= end {
			break
		}
		typ, size, _, err := readAtomHeader(r, end)
		if err != nil {
			return t, err
		}
		childEnd := cur + int64(size)

		switch typ {
		case "mdia":
			isAudio, ts, dur, hasMdhd, err := readMdiaInfo(r, childEnd)
			if err != nil {
				return t, err
			}
			t.isAudio = isAudio
			t.timescale = ts
			t.duration = dur
			t.hasMdhd = hasMdhd
		case "edts":
			total, ok, err := readElst(r, childEnd)
			if err != nil {
				return t, err
			}
			t.haveElst = ok
			t.elstTotal = total
		}

		if _, err := r.Seek(childEnd, io.SeekStart); err != nil {
			return t, err
		}
	}
	return t, nil
}

func readMdiaInfo(r io.ReadSeeker, end int64) (isAudio bool, ts, dur uint64, hasMdhd bool, err error) {
	for {
		cur, e := r.Seek(0, io.SeekCurrent)
		if e != nil {
			err = e
			return
		}
		if cur >= end {
			return
		}
		typ, size, headerLen, e := readAtomHeader(r, end)
		if e != nil {
			err = e
			return
		}
		childEnd := cur + int64(size)
		content := size - headerLen

		switch typ {
		case "hdlr":
			if content < 12 {
				err = invalidMedia("mp4: hdlr box is too short")
				return
			}
			if _, e := r.Seek(cur+int64(headerLen), io.SeekStart); e != nil {
				err = e
				return
			}
			var b [12]byte
			if _, e := io.ReadFull(r, b[:]); e != nil {
				err = invalidMedia("mp4: truncated hdlr box")
				return
			}
			if string(b[8:12]) == "soun" {
				isAudio = true
			}
		case "mdhd":
			ts, dur, e = parseMdhd(r, content)
			if e != nil {
				err = e
				return
			}
			hasMdhd = true
		}

		if _, e := r.Seek(childEnd, io.SeekStart); e != nil {
			err = e
			return
		}
	}
}

func parseMdhd(r io.ReadSeeker, content uint64) (uint64, uint64, error) {
	if content < 4 {
		return 0, 0, invalidMedia("mp4: mdhd box is too short")
	}
	var b4 [4]byte
	if _, err := io.ReadFull(r, b4[:]); err != nil {
		return 0, 0, invalidMedia("mp4: truncated mdhd box")
	}
	version := b4[0]
	if version > 1 {
		return 0, 0, invalidMedia("mp4: unsupported mdhd version %d", version)
	}

	if version == 1 {
		// version/flags(4) + creation(8) + modification(8) + timescale(4) + duration(8)
		if content < 32 {
			return 0, 0, invalidMedia("mp4: mdhd box is too short")
		}
		if err := skip(r, 16); err != nil {
			return 0, 0, err
		}
		if _, err := io.ReadFull(r, b4[:]); err != nil {
			return 0, 0, invalidMedia("mp4: truncated mdhd box")
		}
		ts := uint64(binary.BigEndian.Uint32(b4[:]))
		var b8 [8]byte
		if _, err := io.ReadFull(r, b8[:]); err != nil {
			return 0, 0, invalidMedia("mp4: truncated mdhd box")
		}
		return ts, binary.BigEndian.Uint64(b8[:]), nil
	}

	// version/flags(4) + creation(4) + modification(4) + timescale(4) + duration(4)
	if content < 20 {
		return 0, 0, invalidMedia("mp4: mdhd box is too short")
	}
	if err := skip(r, 8); err != nil {
		return 0, 0, err
	}
	if _, err := io.ReadFull(r, b4[:]); err != nil {
		return 0, 0, invalidMedia("mp4: truncated mdhd box")
	}
	ts := uint64(binary.BigEndian.Uint32(b4[:]))
	if _, err := io.ReadFull(r, b4[:]); err != nil {
		return 0, 0, invalidMedia("mp4: truncated mdhd box")
	}
	return ts, uint64(binary.BigEndian.Uint32(b4[:])), nil
}

// readElst sums segment durations of normal-rate edit list entries.
func readElst(r io.ReadSeeker, end int64) (uint64, bool, error) {
	for {
		cur, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, false, err
		}
		if cur >= end {
			break
		}
		typ, size, headerLen, err := readAtomHeader(r, end)
		if err != nil {
			return 0, false, err
		}
		childEnd := cur + int64(size)

		if typ == "elst" {
			content := size - headerLen
			if content < 8 {
				return 0, false, invalidMedia("mp4: elst box is too short")
			}
			if _, err := r.Seek(cur+int64(headerLen), io.SeekStart); err != nil {
				return 0, false, err
			}
			var b4 [4]byte
			if _, err := io.ReadFull(r, b4[:]); err != nil {
				return 0, false, invalidMedia("mp4: truncated elst box")
			}
			version := b4[0]
			if version > 1 {
				return 0, false, invalidMedia("mp4: unsupported elst version %d", version)
			}
			if _, err := io.ReadFull(r, b4[:]); err != nil {
				return 0, false, invalidMedia("mp4: truncated elst box")
			}
			entryCount := binary.BigEndian.Uint32(b4[:])
			entrySize := int64(12)
			if version == 1 {
				entrySize = 20
			}
			entryStart := cur + int64(headerLen) + 8
			if int64(entryCount) > (childEnd-entryStart)/entrySize {
				return 0, false, invalidMedia("mp4: elst entry count exceeds box size")
			}

			var total uint64
			for i := uint32(0); i < entryCount; i++ {
				var segDur uint64
				if version == 1 {
					var b8 [8]byte
					if _, err := io.ReadFull(r, b8[:]); err != nil {
						return 0, false, invalidMedia("mp4: truncated elst entry")
					}
					segDur = binary.BigEndian.Uint64(b8[:])
					if _, err := io.ReadFull(r, b8[:]); err != nil {
						return 0, false, invalidMedia("mp4: truncated elst entry")
					}
				} else {
					if _, err := io.ReadFull(r, b4[:]); err != nil {
						return 0, false, invalidMedia("mp4: truncated elst entry")
					}
					segDur = uint64(binary.BigEndian.Uint32(b4[:]))
					if _, err := io.ReadFull(r, b4[:]); err != nil {
						return 0, false, invalidMedia("mp4: truncated elst entry")
					}
				}
				var rate [4]byte
				if _, err := io.ReadFull(r, rate[:]); err != nil {
					return 0, false, invalidMedia("mp4: truncated elst entry")
				}
				// media_rate is 16.16 fixed point; only normal playback counts.
				if binary.BigEndian.Uint32(rate[:]) == 0x00010000 {
					if total > math.MaxUint64-segDur {
						return 0, false, invalidMedia("mp4: elst duration overflow")
					}
					total += segDur
				}
			}
			if _, err := r.Seek(childEnd, io.SeekStart); err != nil {
				return 0, false, err
			}
			return total, total > 0, nil
		}

		if _, err := r.Seek(childEnd, io.SeekStart); err != nil {
			return 0, false, err
		}
	}
	return 0, false, nil
}

func parseMvhd(r io.ReadSeeker, content uint64) (uint64, uint64, error) {
	if content < 4 {
		return 0, 0, invalidMedia("mp4: mvhd box is too short")
	}
	var b4 [4]byte
	if _, err := io.ReadFull(r, b4[:]); err != nil {
		return 0, 0, invalidMedia("mp4: truncated mvhd box")
	}
	version := b4[0]
	if version > 1 {
		return 0, 0, invalidMedia("mp4: unsupported mvhd version %d", version)
	}
	if version == 1 {
		if content < 32 {
			return 0, 0, invalidMedia("mp4: mvhd box is too short")
		}
		if err := skip(r, 16); err != nil {
			return 0, 0, err
		}
		if _, err := io.ReadFull(r, b4[:]); err != nil {
			return 0, 0, invalidMedia("mp4: truncated mvhd box")
		}
		ts := uint64(binary.BigEndian.Uint32(b4[:]))
		var b8 [8]byte
		if _, err := io.ReadFull(r, b8[:]); err != nil {
			return 0, 0, invalidMedia("mp4: truncated mvhd box")
		}
		return ts, binary.BigEndian.Uint64(b8[:]), nil
	}
	if content < 20 {
		return 0, 0, invalidMedia("mp4: mvhd box is too short")
	}
	if err := skip(r, 8); err != nil {
		return 0, 0, err
	}
	if _, err := io.ReadFull(r, b4[:]); err != nil {
		return 0, 0, invalidMedia("mp4: truncated mvhd box")
	}
	ts := uint64(binary.BigEndian.Uint32(b4[:]))
	if _, err := io.ReadFull(r, b4[:]); err != nil {
		return 0, 0, invalidMedia("mp4: truncated mvhd box")
	}
	return ts, uint64(binary.BigEndian.Uint32(b4[:])), nil
}

// readAtomHeader reads a box header. A size of zero means "to the end of the
// parent container" and is resolved against parentEnd. The returned size is
// always a complete box size (including the header).
func readAtomHeader(r io.ReadSeeker, parentEnd int64) (string, uint64, uint64, error) {
	start, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return "", 0, 0, err
	}
	if start > parentEnd {
		return "", 0, 0, invalidMedia("mp4: atom starts past parent end")
	}
	var b8 [8]byte
	if _, err := io.ReadFull(r, b8[:]); err != nil {
		return "", 0, 0, invalidMedia("mp4: truncated atom header")
	}
	size := uint64(binary.BigEndian.Uint32(b8[0:4]))
	typ := string(b8[4:8])
	headerLen := uint64(8)
	if size == 1 {
		if _, err := io.ReadFull(r, b8[:]); err != nil {
			return "", 0, 0, invalidMedia("mp4: truncated 64-bit atom size")
		}
		size = binary.BigEndian.Uint64(b8[:])
		headerLen = 16
		if size == 0 {
			return "", 0, 0, invalidMedia("mp4: 64-bit atom size is zero")
		}
	} else if size == 0 {
		size = uint64(parentEnd - start)
	}
	if size < headerLen {
		return "", 0, 0, invalidMedia("mp4: atom size smaller than header")
	}
	if size > uint64(parentEnd-start) {
		return "", 0, 0, invalidMedia("mp4: atom extends past parent end")
	}
	return typ, size, headerLen, nil
}

func skip(r io.ReadSeeker, n int64) error {
	if n <= 0 {
		return nil
	}
	_, err := r.Seek(n, io.SeekCurrent)
	return err
}
