package audioduration

import (
	"bufio"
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
		start, _, err = skipID3v2(r, head[:], 0)
		if err != nil {
			return 0, readError(err, "aac: truncated ID3v2 tag or missing audio data")
		}
	}

	if fileSize-start < 7 {
		return 0, invalidMedia("aac: no audio data")
	}

	// Sampling frequencies per ADTS sampling_frequency_index
	sampleRates := []int{
		96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050,
		16000, 12000, 11025, 8000, 7350,
	}

	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return 0, err
	}
	br := bufio.NewReaderSize(io.LimitReader(r, fileSize-start), 64*1024)
	pos, err := findADTSFrame(br, start, fileSize)
	if err != nil {
		return 0, err
	}

	sampleRate := 0
	var totalBlocks uint64
	for pos < fileSize {
		if fileSize-pos < 7 {
			return 0, invalidMedia("aac: truncated ADTS header")
		}
		hdr, err := br.Peek(7)
		if err != nil {
			return 0, readError(err, "aac: truncated ADTS header")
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
		totalBlocks += 1 + uint64(hdr[6]&0x03)
		if _, err := br.Discard(frameLen); err != nil {
			return 0, readError(err, "aac: truncated ADTS frame")
		}
		pos += int64(frameLen)
	}

	if totalBlocks == 0 || sampleRate == 0 {
		return 0, invalidMedia("aac: no frames found")
	}
	return checked(float64(totalBlocks)*1024/float64(sampleRate), nil)
}

// findADTSFrame advances the reader to the first ADTS sync word.
func findADTSFrame(br *bufio.Reader, start, end int64) (int64, error) {
	for pos := start; end-pos >= 2; {
		n := int(min(int64(br.Size()), end-pos))
		data, err := br.Peek(n)
		if err != nil {
			return 0, readError(err, "aac: truncated sync scan")
		}
		for i := 0; i+1 < len(data); i++ {
			if data[i] == 0xFF && data[i+1]&0xF0 == 0xF0 {
				br.Discard(i) // Already buffered.
				return pos + int64(i), nil
			}
		}

		// Keep the last byte so a sync word can cross the buffer boundary.
		br.Discard(n - 1)
		pos += int64(n - 1)
	}
	return 0, invalidMedia("aac: no ADTS sync found")
}
