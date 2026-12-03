package audioduration

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

// A minimal frame needs a header, one subframe and a CRC-16.
const flacMinFrameSize = 10

// FLAC calculates the duration of a FLAC stream at the reader's current position.
// It checks the sample count against size bounds in STREAMINFO and the reader.
// At a nonzero start offset, the reader may contain data after the FLAC stream,
// so only the upper bound on the sample count is used.
func FLAC(r io.ReadSeeker) (float64, error) {
	start, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	var magic [4]byte
	if err := readFull(r, magic[:], "flac: truncated header"); err != nil {
		return 0, err
	}
	if string(magic[:]) != "fLaC" {
		return 0, invalidMedia("flac: expected 'fLaC' at current position")
	}

	var blockHeader [4]byte
	if err := readFull(r, blockHeader[:], "flac: missing STREAMINFO block"); err != nil {
		return 0, err
	}
	if blockHeader[0]&0x7f != 0 {
		return 0, invalidMedia("flac: first metadata block is not STREAMINFO")
	}
	var si [34]byte
	blockSize := flacSize(blockHeader[1:])
	if blockSize < int64(len(si)) {
		return 0, invalidMedia("flac: STREAMINFO block is too short")
	}

	if err := readFull(r, si[:], "flac: truncated STREAMINFO block"); err != nil {
		return 0, err
	}

	audioInfo := binary.BigEndian.Uint64(si[10:18])
	sampleRate := audioInfo >> 44
	totalSamples := audioInfo & (1<<36 - 1)
	if sampleRate == 0 || totalSamples == 0 {
		return 0, invalidMedia("flac: invalid sample rate or total samples")
	}

	minBlock := uint64(binary.BigEndian.Uint16(si[0:2]))
	maxBlock := uint64(binary.BigEndian.Uint16(si[2:4]))
	minFrame := flacSize(si[4:7])
	maxFrame := flacSize(si[7:10])
	if minBlock < 16 || maxBlock < minBlock ||
		(minFrame != 0 && minFrame < flacMinFrameSize) ||
		(maxFrame != 0 && (maxFrame < flacMinFrameSize || minFrame > maxFrame)) {
		return 0, invalidMedia("flac: invalid STREAMINFO size bounds")
	}

	skip := blockSize - int64(len(si))
	for {
		if skip > 0 {
			if _, err := r.Seek(skip, io.SeekCurrent); err != nil {
				return 0, err
			}
		}
		if blockHeader[0]&0x80 != 0 {
			break
		}
		if err := readFull(r, blockHeader[:], "flac: truncated metadata"); err != nil {
			return 0, err
		}
		if typ := blockHeader[0] & 0x7f; typ == 0 || typ == 127 {
			return 0, invalidMedia("flac: invalid metadata block type %d", typ)
		}
		skip = flacSize(blockHeader[1:])
	}

	audioStart, end, err := flacAudioExtent(r)
	if err != nil {
		return 0, err
	}
	remaining := end - audioStart
	minFrame = max(minFrame, flacMinFrameSize)
	if remaining < minFrame {
		return 0, invalidMedia("flac: audio is shorter than the minimum frame size")
	}
	// The remaining bytes are an upper bound on how much audio is present.
	if (totalSamples-1)/maxBlock+1 > uint64(remaining/minFrame) {
		return 0, inconsistentDuration("flac: too many declared samples for %d remaining bytes", remaining)
	}
	if start == 0 && maxFrame > 0 {
		// At most the last frame may have fewer than minBlock samples.
		maxAudioBytes := int64((totalSamples-1)/minBlock+1) * maxFrame
		if remaining > maxAudioBytes {
			excess := remaining - maxAudioBytes
			ok, err := flacHasTrailingData(r, audioStart, end, excess)
			if err != nil {
				return 0, err
			}
			if !ok {
				return 0, inconsistentDuration("flac: too few declared samples for %d remaining bytes", remaining)
			}
		}
	}
	return checked(float64(totalSamples)/float64(sampleRate), nil)
}

func flacSize(b []byte) int64 {
	return int64(b[0])<<16 | int64(b[1])<<8 | int64(b[2])
}

func flacAudioExtent(r io.ReadSeeker) (int64, int64, error) {
	var prefix [flacMinFrameSize]byte
	if err := readFull(r, prefix[:], "flac: missing or truncated audio data"); err != nil {
		return 0, 0, err
	}
	if prefix[0] != 0xff || prefix[1]&0xfe != 0xf8 {
		return 0, 0, invalidMedia("flac: missing first frame sync")
	}

	pos, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, 0, err
	}
	end, err := r.Seek(0, io.SeekEnd)
	if errors.Is(err, errors.ErrUnsupported) {
		var remaining int64
		remaining, err = io.Copy(io.Discard, r)
		end = pos + remaining
	}
	if err != nil {
		return 0, 0, err
	}
	if end < pos {
		return 0, 0, invalidMedia("flac: truncated audio data")
	}
	return pos - int64(len(prefix)), end, nil
}

// The minimum-sample check can discount an ID3v1 tag and a bounded amount of
// zero padding. This only relaxes the check, since audio can end in zero bytes.
func flacHasTrailingData(r io.ReadSeeker, audioStart, end, excess int64) (bool, error) {
	const maxPadding = 4096
	var tail [maxPadding + id3v1TagSize]byte
	if excess > int64(len(tail)) {
		return false, nil
	}
	size := min(end-audioStart-flacMinFrameSize, int64(len(tail)))
	if _, err := r.Seek(end-size, io.SeekStart); err != nil {
		return false, err
	}
	data := tail[:size]
	if err := readFull(r, data, "flac: truncated file tail"); err != nil {
		return false, err
	}
	if tag := len(data) - id3v1TagSize; tag >= 0 && string(data[tag:tag+3]) == "TAG" {
		data = data[:tag]
	}
	padding := min(maxPadding, len(data)-len(bytes.TrimRight(data, "\x00")))
	trailing := size - int64(len(data)) + int64(padding)
	return trailing >= excess, nil
}
