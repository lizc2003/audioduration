package audioduration

import (
	"encoding/binary"
	"io"
)

// DSD format specification
// https://dsd-guide.com/sites/default/files/white-papers/DSFFileFormatSpec_E.pdf

type dsdChunk struct {
	header        string
	chunkSize     uint64
	totalFileSize uint64
	metadatePtr   uint64
}

type fmtChunk struct {
	header         string
	chunkSize      uint64
	formatVer      uint32
	formatID       uint32
	channelType    uint32
	channelNum     uint32
	sampleFreq     uint32
	bitPerSec      uint32
	sampleCount    uint64
	blockSizePerCh uint32
	// reserved       uint32
}

func readDSD(r io.ReadSeeker, b []byte) error {
	if _, err := io.ReadFull(r, b); err != nil {
		return invalidMedia("dsd: truncated file")
	}
	return nil
}

// DSD Calculate dsd files duration.
func DSD(r io.ReadSeeker) (float64, error) {
	var dc dsdChunk
	var fc fmtChunk
	buf4 := make([]byte, 4)
	buf8 := make([]byte, 8)

	if err := readDSD(r, buf4); err != nil {
		return 0, err
	}
	dc.header = string(buf4)
	if dc.header != "DSD " {
		return 0, invalidMedia("dsd: not a valid DSF file")
	}
	if err := readDSD(r, buf8); err != nil {
		return 0, err
	}
	dc.chunkSize = binary.LittleEndian.Uint64(buf8)
	if dc.chunkSize < 12 {
		return 0, invalidMedia("dsd: invalid chunk size")
	}
	if _, err := r.Seek(int64(dc.chunkSize-12), io.SeekCurrent); err != nil {
		return 0, err
	}

	if err := readDSD(r, buf4); err != nil {
		return 0, err
	}
	fc.header = string(buf4)
	if fc.header != "fmt " {
		return 0, invalidMedia("dsd: not a valid DSF file")
	}
	if err := readDSD(r, buf8); err != nil {
		return 0, err
	}
	for i := 0; i < 4; i++ {
		if err := readDSD(r, buf4); err != nil {
			return 0, err
		}
	}
	if err := readDSD(r, buf4); err != nil {
		return 0, err
	}
	fc.sampleFreq = binary.LittleEndian.Uint32(buf4)
	if err := readDSD(r, buf4); err != nil {
		return 0, err
	}
	if err := readDSD(r, buf8); err != nil {
		return 0, err
	}
	fc.sampleCount = binary.LittleEndian.Uint64(buf8)
	if fc.sampleFreq == 0 {
		return 0, invalidMedia("dsd: zero sample frequency")
	}
	duration := float64(fc.sampleCount) / float64(fc.sampleFreq)
	return checked(duration, nil)
}
