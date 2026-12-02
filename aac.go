package audioduration

import (
	"io"
)

// AAC parses raw AAC ADTS streams and returns duration in seconds.
// It scans ADTS frames, accumulating samples and dividing by sample rate.
// Ref: ISO/IEC 13818-7 (ADTS header)
func AAC(r io.ReadSeeker) (float64, error) {
	fileSize, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}

	var head [10]byte
	n, err := io.ReadFull(r, head[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return 0, err
	}
	if n >= 4 && string(head[0:4]) == "ADIF" {
		return 0, unsupportedFormat("aac: ADIF is not supported")
	}

	start := int64(0)
	if n >= 3 && string(head[0:3]) == "ID3" {
		if n < len(head) {
			return 0, invalidMedia("aac: truncated ID3v2 header")
		}
		start = 10 + parseID3v2Length(head[:])
		if start > fileSize {
			return 0, invalidMedia("aac: ID3v2 tag exceeds file length")
		}
	}

	// Sampling frequencies per ADTS sampling_frequency_index
	sampleRates := []int{
		96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050,
		16000, 12000, 11025, 8000, 7350,
	}

	pos, err := findADTSFrame(r, start, fileSize)
	if err != nil {
		return 0, err
	}

	sampleRate := 0
	totalFrame := 0
	for pos < fileSize {
		if fileSize-pos < 7 {
			return 0, invalidMedia("aac: truncated ADTS header")
		}
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return 0, err
		}
		var hdr [7]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return 0, invalidMedia("aac: truncated ADTS header")
		}
		if hdr[0] != 0xFF || hdr[1]&0xF0 != 0xF0 || (hdr[1]>>1)&0x03 != 0 {
			return 0, invalidMedia("aac: lost ADTS sync")
		}

		sfIndex := (hdr[2] >> 2) & 0x0F
		if sfIndex == 15 {
			return 0, unsupportedFormat("aac: explicit sample rate is not supported")
		}
		if int(sfIndex) >= len(sampleRates) {
			return 0, invalidMedia("aac: invalid sampling frequency index")
		}
		if sampleRate == 0 {
			sampleRate = sampleRates[sfIndex]
		}

		// aac_frame_length is 13 bits across hdr[3:6]
		frameLen := int((uint32(hdr[3]&0x03) << 11) | (uint32(hdr[4]) << 3) | (uint32(hdr[5]) >> 5))
		headLen := 7
		if hdr[1]&0x01 == 0 {
			headLen = 9
		}
		if frameLen < headLen {
			return 0, invalidMedia("aac: invalid frame length")
		}
		if int64(frameLen) > fileSize-pos {
			return 0, invalidMedia("aac: frame exceeds file length")
		}

		// number_of_raw_data_blocks_in_frame (2 bits) at hdr[6] low 2 bits
		nrdb := int(hdr[6] & 0x03)
		totalFrame += 1 + nrdb
		pos += int64(frameLen)
	}

	if totalFrame == 0 || sampleRate == 0 {
		return 0, invalidMedia("aac: no frames found")
	}
	return checked(float64(totalFrame)*1024/float64(sampleRate), nil)
}

// findADTSFrame advances the reader to the first ADTS sync word.
func findADTSFrame(r io.ReadSeeker, start, end int64) (int64, error) {
	if start >= end {
		return 0, invalidMedia("aac: no audio data")
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return 0, err
	}

	const chunkSize = 64*1024 - 1
	buf := make([]byte, 64*1024)
	carryN := 0
	pos := start

	for pos < end {
		n := int64(chunkSize)
		if end-pos < n {
			n = end - pos
		}
		if _, err := io.ReadFull(r, buf[carryN:carryN+int(n)]); err != nil {
			return 0, invalidMedia("aac: truncated sync scan")
		}
		data := buf[:carryN+int(n)]
		base := pos - int64(carryN)
		for i := 0; i+1 < len(data); i++ {
			if data[i] == 0xFF && data[i+1]&0xF0 == 0xF0 {
				return base + int64(i), nil
			}
		}

		carryN = 1
		buf[0] = data[len(data)-1]
		pos += n
	}
	return 0, invalidMedia("aac: no ADTS sync found")
}
