package audioduration

import (
	"encoding/binary"
	"io"
)

const (
	wavFormatPCM        = 0x0001
	wavFormatIEEEFloat  = 0x0003
	wavFormatALaw       = 0x0006
	wavFormatMuLaw      = 0x0007
	wavFormatExtensible = 0xfffe

	wavSubFormatSuffix         = "\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"
	wavAmbisonicPCMSubFormat   = "\x01\x00\x00\x00\x21\x07\xd3\x11\x86\x44\xc8\xc1\xca\x00\x00\x00"
	wavAmbisonicFloatSubFormat = "\x03\x00\x00\x00\x21\x07\xd3\x11\x86\x44\xc8\xc1\xca\x00\x00\x00"
)

// Wav Calculate wav files duration.
// It parses RIFF/WAVE with fmt and data chunks. Only fixed-width PCM, IEEE
// float, A-law and mu-law (including WAVE_FORMAT_EXTENSIBLE) are supported;
// other format tags return ErrUnsupportedFormat.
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

	var bytesPerSec uint32
	var blockAlign uint16
	var totalData uint64
	var dataSizeGCD uint32
	haveFmt := false

	var chunk [8]byte
	for cur := int64(12); cur < riffEnd; {
		if riffEnd-cur < 8 {
			return 0, invalidMedia("wav: truncated chunk header")
		}
		if _, err := r.Seek(cur, io.SeekStart); err != nil {
			return 0, err
		}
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
			return 0, invalidMedia("wav: chunk %q exceeds RIFF container", chunk[:4])
		}

		switch chunkID {
		case "fmt ":
			if haveFmt {
				return 0, invalidMedia("wav: duplicate fmt chunk")
			}
			if chunkSize < 16 {
				return 0, invalidMedia("wav: fmt chunk is too short")
			}
			var format [16]byte
			if err := readFull(r, format[:], "wav: truncated fmt chunk"); err != nil {
				return 0, err
			}
			audioFormat := binary.LittleEndian.Uint16(format[0:2])
			channels := binary.LittleEndian.Uint16(format[2:4])
			sampleRate := binary.LittleEndian.Uint32(format[4:8])
			bytesPerSec = binary.LittleEndian.Uint32(format[8:12])
			blockAlign = binary.LittleEndian.Uint16(format[12:14])
			bitsPerSample := binary.LittleEndian.Uint16(format[14:16])
			if sampleRate == 0 || bytesPerSec == 0 || blockAlign == 0 {
				return 0, invalidMedia("wav: invalid sample rate, byte rate or block alignment")
			}
			extensible := audioFormat == wavFormatExtensible
			var validBits uint16
			if extensible {
				// cbSize, valid bits, channel mask and the SubFormat GUID.
				var extension [24]byte
				if chunkSize < uint32(len(format)+len(extension)) {
					return 0, invalidMedia("wav: extensible fmt chunk is too short")
				}
				if err := readFull(r, extension[:], "wav: truncated extensible fmt chunk"); err != nil {
					return 0, err
				}
				extensionSize := uint32(binary.LittleEndian.Uint16(extension[:2]))
				if extensionSize < 22 || extensionSize > chunkSize-18 {
					return 0, invalidMedia("wav: invalid fmt extension size")
				}
				validBits = binary.LittleEndian.Uint16(extension[2:4])
				// The standard SubFormat GUID embeds the WAVE format tag.
				switch {
				case string(extension[10:24]) == wavSubFormatSuffix:
					audioFormat = binary.LittleEndian.Uint16(extension[8:10])
				case string(extension[8:24]) == wavAmbisonicPCMSubFormat:
					audioFormat = wavFormatPCM
				case string(extension[8:24]) == wavAmbisonicFloatSubFormat:
					audioFormat = wavFormatIEEEFloat
				}
			}
			switch audioFormat {
			case wavFormatPCM, wavFormatIEEEFloat, wavFormatALaw, wavFormatMuLaw:
				if channels == 0 || bitsPerSample == 0 {
					return 0, invalidMedia("wav: invalid channel count or bits per sample")
				}
				if extensible && (bitsPerSample%8 != 0 || validBits > bitsPerSample) {
					return 0, invalidMedia("wav: invalid extensible sample width")
				}
				if audioFormat == wavFormatIEEEFloat && bitsPerSample != 32 && bitsPerSample != 64 {
					return 0, invalidMedia("wav: invalid IEEE float sample width")
				}
				if (audioFormat == wavFormatALaw || audioFormat == wavFormatMuLaw) && bitsPerSample != 8 {
					return 0, invalidMedia("wav: invalid G.711 sample width")
				}
				bytesPerSample := (uint32(bitsPerSample) + 7) / 8
				if uint32(blockAlign) != uint32(channels)*bytesPerSample {
					return 0, invalidMedia("wav: block alignment does not match channels and sample width")
				}
				if uint64(bytesPerSec) != uint64(sampleRate)*uint64(blockAlign) {
					return 0, invalidMedia("wav: byte rate does not match sample rate and block alignment")
				}
			default:
				return 0, unsupportedFormat("wav: unsupported format tag %d", audioFormat)
			}
			haveFmt = true
		case "data":
			if chunkSize == 0 {
				return 0, invalidMedia("wav: empty data chunk")
			}
			totalData += uint64(chunkSize)
			// Block alignment divides each size exactly when it divides their
			// GCD. This also handles data chunks that appear before fmt.
			for size := chunkSize; size != 0; {
				dataSizeGCD, size = size, dataSizeGCD%size
			}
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
	if totalData == 0 {
		return 0, invalidMedia("wav: missing data chunk")
	}
	if dataSizeGCD%uint32(blockAlign) != 0 {
		return 0, invalidMedia("wav: data size is not aligned to block alignment")
	}

	return checked(float64(totalData)/float64(bytesPerSec), nil)
}
