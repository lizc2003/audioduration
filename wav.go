package audioduration

import (
	"encoding/binary"
	"io"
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
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, invalidMedia("wav: truncated header")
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

	var bytesPerSec uint32
	var blockAlign uint16
	var dataSize uint32
	var dataStart int64
	haveFmt := false
	haveData := false

	for cur := int64(12); cur+8 <= fileSize; {
		if _, err := r.Seek(cur, io.SeekStart); err != nil {
			return 0, err
		}
		var chunk [8]byte
		if _, err := io.ReadFull(r, chunk[:]); err != nil {
			return 0, invalidMedia("wav: truncated chunk header")
		}
		chunkID := string(chunk[0:4])
		chunkSize := binary.LittleEndian.Uint32(chunk[4:8])
		payloadStart := cur + 8

		if chunkID == "data" && chunkSize == 0xFFFFFFFF {
			return 0, unsupportedFormat("wav: RF64 data chunk is not supported")
		}
		if int64(chunkSize) > fileSize-payloadStart {
			if chunkID == "data" {
				return 0, inconsistentDuration("wav: data chunk size exceeds file length")
			}
			return 0, invalidMedia("wav: chunk %q exceeds file length", chunkID)
		}

		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return 0, invalidMedia("wav: fmt chunk is too short")
			}
			var format [16]byte
			if _, err := io.ReadFull(r, format[:]); err != nil {
				return 0, invalidMedia("wav: truncated fmt chunk")
			}
			bytesPerSec = binary.LittleEndian.Uint32(format[8:12])
			blockAlign = binary.LittleEndian.Uint16(format[12:14])
			if bytesPerSec == 0 || blockAlign == 0 {
				return 0, invalidMedia("wav: invalid byte rate or block alignment")
			}
			haveFmt = true
		case "data":
			if chunkSize == 0 {
				return 0, invalidMedia("wav: empty data chunk")
			}
			dataSize = chunkSize
			dataStart = payloadStart
			haveData = true
		}

		next := payloadStart + int64(chunkSize)
		if chunkSize%2 == 1 {
			next++
		}
		if next > fileSize {
			return 0, invalidMedia("wav: chunk padding exceeds file length")
		}
		cur = next
		if haveFmt && haveData {
			break
		}
	}

	if !haveFmt {
		return 0, invalidMedia("wav: missing fmt chunk")
	}
	if !haveData {
		return 0, invalidMedia("wav: missing data chunk")
	}
	if int64(dataSize) > fileSize-dataStart {
		return 0, inconsistentDuration("wav: data chunk size exceeds file length")
	}
	if dataSize%uint32(blockAlign) != 0 {
		return 0, invalidMedia("wav: data size is not aligned to block alignment")
	}

	return checked(float64(dataSize)/float64(bytesPerSec), nil)
}
