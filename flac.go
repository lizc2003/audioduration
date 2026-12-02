package audioduration

import (
	"io"
)

// https://xiph.org/flac/format.html#metadata_block_streaminfo

// FLAC Calculate flac files duration.
func FLAC(r io.ReadSeeker) (float64, error) {
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return 0, invalidMedia("flac: truncated header")
	}
	if string(magic[:]) != "fLaC" {
		return 0, invalidMedia("flac: expected 'fLaC' at file start")
	}

	var blockHeader [4]byte
	if _, err := io.ReadFull(r, blockHeader[:]); err != nil {
		return 0, invalidMedia("flac: missing STREAMINFO block")
	}
	blockType := blockHeader[0] & 0x7f
	// The low three bytes hold the metadata block length.
	blockSize := uint32(blockHeader[1])<<16 | uint32(blockHeader[2])<<8 | uint32(blockHeader[3])
	if blockType != 0 {
		return 0, invalidMedia("flac: first metadata block is not STREAMINFO")
	}
	if blockSize < 34 {
		return 0, invalidMedia("flac: STREAMINFO block is too short")
	}

	// STREAMINFO is fixed at 34 bytes; never allocate the declared block size.
	var si [34]byte
	if _, err := io.ReadFull(r, si[:]); err != nil {
		return 0, invalidMedia("flac: truncated STREAMINFO block")
	}
	if blockSize > 34 {
		if _, err := r.Seek(int64(blockSize-34), io.SeekCurrent); err != nil {
			return 0, err
		}
	}

	sampleRate := uint32(si[10])<<12 | uint32(si[11])<<4 | uint32(si[12])>>4
	totalSamples := (uint64(si[13])<<32 |
		uint64(si[14])<<24 |
		uint64(si[15])<<16 |
		uint64(si[16])<<8 |
		uint64(si[17])) & 0xFFFFFFFFF
	if sampleRate == 0 || totalSamples == 0 {
		return 0, invalidMedia("flac: invalid sample rate or total samples")
	}

	return checked(float64(totalSamples)/float64(sampleRate), nil)
}
