package audioduration

import (
	"encoding/binary"
	"io"
	"math"
)

// Wav Calculate wav files duration.
// It parses RIFF/WAVE with fmt and data chunks. PCM and non-PCM
// with block alignment are supported via byteRate/blockAlign.
func Wav(r io.ReadSeeker) (float64, error) {
	fileSize, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}

	var head [12]byte
	if err := readFull(r, head[:], "wav: truncated header"); err != nil {
		return 0, err
	}
	// RF64 uses the same layout but 64-bit sizes in a ds64 chunk. Guessing at
	// those sizes would break the fail-closed contract, so reject it.
	if string(head[0:4]) == "RF64" {
		return 0, unsupportedFormat("wav: RF64 is not supported")
	}
	if string(head[0:4]) != "RIFF" {
		return 0, invalidMedia("wav: missing RIFF signature")
	}
	if string(head[8:12]) != "WAVE" {
		return 0, invalidMedia("wav: missing WAVE signature")
	}

	// The RIFF size covers everything after the size field. A smaller value
	// may leave trailing metadata outside the container; a larger one means
	// the file is truncated.
	riffEnd := int64(8) + int64(binary.LittleEndian.Uint32(head[4:8]))
	if riffEnd > fileSize {
		return 0, invalidMedia("wav: RIFF size exceeds file length")
	}
	if riffEnd < 12 {
		return 0, invalidMedia("wav: invalid RIFF size")
	}

	var audioFormat uint16
	var sampleRate uint32
	var bytesPerSec uint32
	var blockAlign uint16
	var dataSizes []uint32
	haveFmt := false

	for cur := int64(12); cur < riffEnd; {
		if riffEnd-cur < 8 {
			return 0, invalidMedia("wav: truncated chunk header")
		}
		if _, err := r.Seek(cur, io.SeekStart); err != nil {
			return 0, err
		}
		var chunk [8]byte
		if err := readFull(r, chunk[:], "wav: truncated chunk header"); err != nil {
			return 0, err
		}
		chunkID := string(chunk[0:4])
		chunkSize := binary.LittleEndian.Uint32(chunk[4:8])
		payloadStart := cur + 8

		if chunkID == "data" && chunkSize == 0xFFFFFFFF {
			return 0, unsupportedFormat("wav: RF64 data chunk is not supported")
		}
		remaining := riffEnd - payloadStart
		if remaining < 0 || int64(chunkSize) > remaining {
			if chunkID == "data" {
				return 0, inconsistentDuration("wav: data chunk size exceeds RIFF container")
			}
			return 0, invalidMedia("wav: chunk %q exceeds RIFF container", chunkID)
		}

		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return 0, invalidMedia("wav: fmt chunk is too short")
			}
			var format [16]byte
			if err := readFull(r, format[:], "wav: truncated fmt chunk"); err != nil {
				return 0, err
			}
			audioFormat = binary.LittleEndian.Uint16(format[0:2])
			sampleRate = binary.LittleEndian.Uint32(format[4:8])
			bytesPerSec = binary.LittleEndian.Uint32(format[8:12])
			blockAlign = binary.LittleEndian.Uint16(format[12:14])
			if sampleRate == 0 || bytesPerSec == 0 || blockAlign == 0 {
				return 0, invalidMedia("wav: invalid sample rate, byte rate or block alignment")
			}
			// For PCM these fields are redundant and independently checkable.
			if audioFormat == 1 && uint64(bytesPerSec) != uint64(sampleRate)*uint64(blockAlign) {
				return 0, invalidMedia("wav: PCM byte rate does not match sample rate and block alignment")
			}
			haveFmt = true
		case "data":
			if chunkSize == 0 {
				return 0, invalidMedia("wav: empty data chunk")
			}
			dataSizes = append(dataSizes, chunkSize)
		}

		next := payloadStart + int64(chunkSize)
		if chunkSize%2 == 1 {
			next++
		}
		if next > riffEnd {
			return 0, invalidMedia("wav: chunk padding exceeds RIFF container")
		}
		cur = next
	}

	if !haveFmt {
		return 0, invalidMedia("wav: missing fmt chunk")
	}
	if len(dataSizes) == 0 {
		return 0, invalidMedia("wav: missing data chunk")
	}

	var totalData uint64
	for _, size := range dataSizes {
		if size%uint32(blockAlign) != 0 {
			return 0, invalidMedia("wav: data size is not aligned to block alignment")
		}
		if totalData > math.MaxUint64-uint64(size) {
			return 0, invalidMedia("wav: total data size overflow")
		}
		totalData += uint64(size)
	}

	return checked(float64(totalData)/float64(bytesPerSec), nil)
}
