package audioduration

import (
	"encoding/binary"
	"errors"
	"io"
)

// FLAC calculates the duration of a FLAC stream at the reader's current position.
// It checks the declared sample count against bounds from the audio byte length
// and the STREAMINFO block and frame sizes when those sizes are available.
func FLAC(r io.ReadSeeker) (float64, error) {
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
	if minBlock < 16 || maxBlock < minBlock || (maxFrame > 0 && minFrame > maxFrame) {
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

	audioBytes, err := flacAudioSize(r)
	if err != nil {
		return 0, err
	}
	if minFrame > 0 && audioBytes < minFrame {
		return 0, invalidMedia("flac: audio is shorter than the minimum frame size")
	}
	// At most the last frame may have fewer than minBlock samples. A zero
	// frame size in STREAMINFO means the corresponding bound is unknown.
	if maxFrame > 0 && uint64((audioBytes-1)/maxFrame) > (totalSamples-1)/minBlock {
		return 0, inconsistentDuration("flac: too few declared samples for %d audio bytes", audioBytes)
	}
	if minFrame > 0 && (totalSamples-1)/maxBlock+1 > uint64(audioBytes/minFrame) {
		return 0, inconsistentDuration("flac: too many declared samples for %d audio bytes", audioBytes)
	}
	return checked(float64(totalSamples)/float64(sampleRate), nil)
}

func flacSize(b []byte) int64 {
	return int64(b[0])<<16 | int64(b[1])<<8 | int64(b[2])
}

func flacAudioSize(r io.ReadSeeker) (int64, error) {
	// Even a mono constant frame needs a header, a subframe and a CRC-16.
	var prefix [10]byte
	if err := readFull(r, prefix[:], "flac: missing or truncated audio data"); err != nil {
		return 0, err
	}
	if prefix[0] != 0xff || prefix[1]&0xfe != 0xf8 {
		return 0, invalidMedia("flac: missing first frame sync")
	}

	pos, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	end, err := r.Seek(0, io.SeekEnd)
	if errors.Is(err, errors.ErrUnsupported) {
		remaining, err := io.Copy(io.Discard, r)
		return int64(len(prefix)) + remaining, err
	}
	if err != nil {
		return 0, err
	}
	if end < pos {
		return 0, invalidMedia("flac: truncated audio data")
	}
	return int64(len(prefix)) + (end - pos), nil
}
