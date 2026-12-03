package audioduration

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"unicode/utf8"
)

type mp3Hdr uint32

const (
	mpeg1  = 0b11
	mpeg2  = 0b10
	mpeg25 = 0b00
)

const (
	layerI   = 0b11
	layerII  = 0b10
	layerIII = 0b01
)

const (
	stereo        = 0b00
	jointStereo   = 0b01
	dualChannel   = 0b10
	singleChannel = 0b11
)

// getSampleRate Lookup sample rate.
// https://www.codeproject.com/Articles/8295/MPEG-Audio-Frame-Header#SamplingRate
func getSampleRate(mpegVer, sampleRateIndex uint8) int {
	if sampleRateIndex > 2 {
		return 0
	}

	var sampleRate int
	switch mpegVer {
	case mpeg2:
		sampleRate = []int{22050, 24000, 16000}[sampleRateIndex]
	case mpeg25:
		sampleRate = []int{11025, 12000, 8000}[sampleRateIndex]
	default:
		sampleRate = []int{44100, 48000, 32000}[sampleRateIndex]
	}
	return sampleRate
}

// getBitRate Lookup bit rate.
// https://www.codeproject.com/Articles/8295/MPEG-Audio-Frame-Header#Bitrate
func getBitRate(mpegVer, layer, bitRateIndex uint8) int {
	// Validate bitRateIndex to prevent array out of bounds
	if bitRateIndex > 15 {
		return 0
	}

	layerIdx := 0
	switch layer {
	case layerI:
		layerIdx = 0
	case layerII:
		layerIdx = 1
	case layerIII:
		layerIdx = 2
	default:
		return 0
	}

	mpeg1BitRateTable := [][]int{
		{0, 32, 64, 96, 128, 160, 192,
			224, 256, 288, 320, 352, 384, 416, 448, 0}, // Layer I
		{0, 32, 48, 56, 64, 80, 96, 112,
			128, 160, 192, 224, 256, 320, 384, 0}, // Layer II
		{0, 32, 40, 48, 56, 64, 80, 96,
			112, 128, 160, 192, 224, 256, 320, 0}, // Layer III
	}
	mpeg2BitRateTable := [][]int{
		{0, 32, 48, 56, 64, 80, 96, 112,
			128, 144, 160, 176, 192, 224, 256, 0}, // Layer I
		{0, 8, 16, 24, 32, 40, 48, 56,
			64, 80, 96, 112, 128, 144, 160, 0}, // Layer II
		{0, 8, 16, 24, 32, 40, 48, 56,
			64, 80, 96, 112, 128, 144, 160, 0}, // Layer III
	}
	switch mpegVer {
	case mpeg1:
		return mpeg1BitRateTable[layerIdx][bitRateIndex]
	case mpeg2, mpeg25:
		return mpeg2BitRateTable[layerIdx][bitRateIndex]
	default:
		return 0
	}
}

// getSamples Lookup samples per frame.
// https://www.codeproject.com/Articles/8295/MPEG-Audio-Frame-Header#SamplesPerFrame
func getSamplesPerFrame(mpegVer, layer uint8) int {
	var samples int
	switch layer {
	case layerI:
		samples = 384
	case layerII:
		samples = 1152
	case layerIII:
		switch mpegVer {
		case mpeg1:
			samples = 1152
		case mpeg2, mpeg25:
			samples = 576
		}
	}
	return samples
}

func mpegVerStr(mpegVer uint8) string {
	mpegVerTable := map[uint8]string{
		mpeg1:  "MPEG-1",
		mpeg2:  "MPEG-2",
		mpeg25: "MPEG-2.5",
	}
	return mpegVerTable[mpegVer]
}

func layerStr(layer uint8) string {
	layerTable := map[uint8]string{
		layerI:   "Layer I",
		layerII:  "Layer II",
		layerIII: "Layer III",
	}
	return layerTable[layer]
}

func modeStr(mode uint8) string {
	var modeStr string
	switch mode {
	case 0b00:
		modeStr = "Stereo"
	case 0b01:
		modeStr = "Joint stereo"
	case 0b10:
		modeStr = "Dual channel"
	case 0b11:
		modeStr = "Single channel"
	}
	return modeStr
}

// frameLength Calculate how many bytes in a frame. Notice the unit of bitRateK
// is Kbps(= 1000bps).
func frameLength(layer, padding uint8, samples, bitRateK, sampleRate int) int {
	var frameLen float64
	switch layer {
	case layerI:
		frameLen = (12*float64(bitRateK*1000)/float64(sampleRate) + float64(padding)) * 4
	case layerII, layerIII:
		frameLen = float64(samples/8)*float64(bitRateK*1000)/float64(sampleRate) + float64(padding)
	}
	return int(frameLen)
}

// getSideInfoLen Lookup side info length
// https://www.codeproject.com/Articles/8295/MPEG-Audio-Frame-Header#SideInfo
func getSideInfoLen(mpegVer, mode uint8) int64 {
	var sideInfoLen int64
	switch mode {
	case stereo, jointStereo, dualChannel:
		switch mpegVer {
		case mpeg1:
			sideInfoLen = 32
		case mpeg2, mpeg25:
			sideInfoLen = 17
		}
	case singleChannel:
		switch mpegVer {
		case mpeg1:
			sideInfoLen = 17
		case mpeg2, mpeg25:
			sideInfoLen = 9
		}
	}
	return sideInfoLen
}

// VBRI VBRI Header
type VBRI struct {
	totalSize  uint32
	totalFrame uint32
}

// Xing Xing Header
type Xing struct {
	flags      uint32
	totalFrame uint32
	totalBytes uint32
}

// parseVBRI Extract total frames in VBRI header.
// https://www.codeproject.com/Articles/8295/MPEG-Audio-Frame-Header#VBRIHeader
func parseVBRI(r io.ReadSeeker) (VBRI, error) {
	var vbri VBRI
	// ID(4) is already consumed: version(2) + delay(2) + quality(2)
	if _, err := r.Seek(6, io.SeekCurrent); err != nil {
		return vbri, err
	}
	buf4 := make([]byte, 4)
	if _, err := io.ReadFull(r, buf4); err != nil {
		return vbri, err
	}
	vbri.totalSize = binary.BigEndian.Uint32(buf4)
	if _, err := io.ReadFull(r, buf4); err != nil {
		return vbri, err
	}
	vbri.totalFrame = binary.BigEndian.Uint32(buf4)
	return vbri, nil
}

// parseXing Extract total frames in Xing header.
// https://www.codeproject.com/Articles/8295/MPEG-Audio-Frame-Header#XINGHeader
func parseXing(r io.ReadSeeker) (Xing, error) {
	var xing Xing
	buf4 := make([]byte, 4)
	if _, err := io.ReadFull(r, buf4); err != nil {
		return xing, err
	}
	xing.flags = binary.BigEndian.Uint32(buf4)
	if xing.flags&0x1 != 0 {
		if _, err := io.ReadFull(r, buf4); err != nil {
			return xing, err
		}
		xing.totalFrame = binary.BigEndian.Uint32(buf4)
	}
	if xing.flags&0x2 != 0 {
		if _, err := io.ReadFull(r, buf4); err != nil {
			return xing, err
		}
		xing.totalBytes = binary.BigEndian.Uint32(buf4)
	}
	return xing, nil
}

// parseID3v2Length Parse ID3v2 tag length in ID3v2 tag header.
// https://id3.org/id3v2.4.0-structure
// http://fileformats.archiveteam.org/wiki/ID3#How_to_skip_past_an_ID3v2_segment
func parseID3v2Length(headbuf []byte) (offset int64) {
	// ID3v2 header must be at least 10 bytes
	if len(headbuf) < 10 {
		return 0
	}
	offset = 0
	for i := 6; i < 10; i++ {
		offset <<= 7
		// synchsafe: only low 7 bits are used per byte
		offset |= int64(headbuf[i] & 0x7F)
	}
	if (headbuf[5]>>4)&0b0001 == 1 {
		offset += 10
	}
	return
}

type mp3FrameHeader struct {
	mpegVer         uint8
	layer           uint8
	protection      uint8
	bitRateIndex    uint8
	bitRate         int
	sampleRateIndex uint8
	sampleRate      int
	padding         uint8
	mode            uint8
	samplesPerFrame int
	frameLen        int
}

// parseMP3FrameHeader validates a four-byte MPEG audio frame header.
func parseMP3FrameHeader(b []byte) (mp3FrameHeader, bool) {
	var h mp3FrameHeader
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return h, false
	}
	h.mpegVer = (b[1] >> 3) & 0x03
	h.layer = (b[1] >> 1) & 0x03
	h.protection = b[1] & 0x01
	if h.mpegVer == 0x01 || h.layer == 0x00 {
		return h, false
	}
	h.bitRateIndex = b[2] >> 4
	h.sampleRateIndex = (b[2] >> 2) & 0x03
	h.padding = (b[2] >> 1) & 0x01
	h.mode = b[3] >> 6
	if h.bitRateIndex == 0 || h.bitRateIndex == 15 || h.sampleRateIndex == 3 {
		return h, false
	}
	h.bitRate = getBitRate(h.mpegVer, h.layer, h.bitRateIndex)
	h.sampleRate = getSampleRate(h.mpegVer, h.sampleRateIndex)
	h.samplesPerFrame = getSamplesPerFrame(h.mpegVer, h.layer)
	h.frameLen = frameLength(h.layer, h.padding, h.samplesPerFrame, h.bitRate, h.sampleRate)
	if h.bitRate <= 0 || h.sampleRate <= 0 || h.samplesPerFrame <= 0 || h.frameLen < 4 {
		return h, false
	}
	return h, true
}

// findMP3Frame scans [start, end) in bounded chunks for the first valid frame.
func findMP3Frame(r io.ReadSeeker, start, end int64) (int64, mp3FrameHeader, error) {
	if start >= end {
		return 0, mp3FrameHeader{}, invalidMedia("mp3: no audio data")
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return 0, mp3FrameHeader{}, err
	}

	if end-start >= 4 {
		var header [4]byte
		if err := readFull(r, header[:], "mp3: truncated frame scan"); err != nil {
			return 0, mp3FrameHeader{}, err
		}
		if h, ok := parseMP3FrameHeader(header[:]); ok {
			return start, h, nil
		}
		if _, err := r.Seek(start, io.SeekStart); err != nil {
			return 0, mp3FrameHeader{}, err
		}
	}

	const chunkSize = 64*1024 - 3
	buf := make([]byte, 64*1024)
	var carry [3]byte
	carryN := 0
	pos := start

	for pos < end {
		n := int64(chunkSize)
		if end-pos < n {
			n = end - pos
		}
		if carryN > 0 {
			copy(buf[:carryN], carry[:carryN])
		}
		if _, err := io.ReadFull(r, buf[carryN:carryN+int(n)]); err != nil {
			return 0, mp3FrameHeader{}, readError(err, "mp3: truncated frame scan")
		}
		data := buf[:carryN+int(n)]
		base := pos - int64(carryN)
		for i := 0; i+4 <= len(data); i++ {
			if data[i] != 0xFF {
				continue
			}
			if h, ok := parseMP3FrameHeader(data[i : i+4]); ok {
				return base + int64(i), h, nil
			}
		}

		keep := len(data)
		if keep > 3 {
			keep = 3
		}
		copy(carry[:], data[len(data)-keep:])
		carryN = keep
		pos += n
	}
	return 0, mp3FrameHeader{}, invalidMedia("mp3: no valid frame found")
}

const (
	id3v1TagSize   = 128
	apev2BlockSize = 32
	apev2HasHeader = 1 << 31
	apev2IsHeader  = 1 << 29
)

func mp3AudioEnd(r io.ReadSeeker, start, end int64) (int64, error) {
	var tail [id3v1TagSize]byte
	n := int(min(int64(len(tail)), end-start))
	if n < apev2BlockSize {
		return end, nil
	}
	if _, err := r.Seek(end-int64(n), io.SeekStart); err != nil {
		return 0, err
	}
	if err := readFull(r, tail[:n], "mp3: truncated tail"); err != nil {
		return 0, err
	}

	footer := tail[n-apev2BlockSize : n]
	size, hasAPEv2 := apev2TagSize(footer)
	hasID3v1 := n == id3v1TagSize && string(tail[:3]) == "TAG"
	// A footer inside an ID3v1 block belongs to that block. An APEv2
	// tag extending before the TAG marker can contain it in a valid item.
	if hasAPEv2 && (!hasID3v1 || size > id3v1TagSize) {
		tagStart, err := validateMP3APEv2(r, start, end, size, footer)
		if !hasID3v1 || !errors.Is(err, ErrInvalidMedia) {
			return tagStart, err
		}
	}
	if !hasID3v1 {
		return end, nil
	}

	end -= id3v1TagSize
	if end-start < apev2BlockSize {
		return end, nil
	}
	if _, err := r.Seek(end-apev2BlockSize, io.SeekStart); err != nil {
		return 0, err
	}
	if err := readFull(r, footer, "mp3: truncated APEv2 footer"); err != nil {
		return 0, err
	}
	size, hasAPEv2 = apev2TagSize(footer)
	if !hasAPEv2 {
		return end, nil
	}
	return validateMP3APEv2(r, start, end, size, footer)
}

func apev2TagSize(footer []byte) (int64, bool) {
	if string(footer[:8]) != "APETAGEX" || binary.LittleEndian.Uint32(footer[8:12]) != 2000 {
		return 0, false
	}
	// The stored size includes the footer and excludes the optional header.
	size := int64(binary.LittleEndian.Uint32(footer[12:16]))
	if binary.LittleEndian.Uint32(footer[20:24])&apev2HasHeader != 0 {
		size += apev2BlockSize
	}
	return size, true
}

func validateMP3APEv2(r io.ReadSeeker, start, end, size int64, footer []byte) (int64, error) {
	flags := binary.LittleEndian.Uint32(footer[20:24])
	if flags&^(apev2HasHeader|1) != 0 || binary.LittleEndian.Uint64(footer[24:32]) != 0 {
		return 0, invalidMedia("mp3: invalid APEv2 footer flags or reserved bytes")
	}
	itemsSize := int64(binary.LittleEndian.Uint32(footer[12:16])) - apev2BlockSize
	if itemsSize < 0 || size > end-start {
		return 0, invalidMedia("mp3: invalid APEv2 tag size")
	}
	itemCount := binary.LittleEndian.Uint32(footer[16:20])
	// Each item needs an 8-byte header and at least 3 bytes for its key and NUL.
	if (itemCount == 0 && itemsSize != 0) || int64(itemCount) > itemsSize/11 {
		return 0, invalidMedia("mp3: APEv2 item count does not fit tag size")
	}

	tagStart := end - size
	if itemCount == 0 && flags&apev2HasHeader == 0 {
		return tagStart, nil
	}
	if _, err := r.Seek(tagStart, io.SeekStart); err != nil {
		return 0, err
	}
	if flags&apev2HasHeader != 0 {
		var header, expectedHeader [apev2BlockSize]byte
		if err := readFull(r, header[:], "mp3: truncated APEv2 header"); err != nil {
			return 0, err
		}
		copy(expectedHeader[:], footer)
		binary.LittleEndian.PutUint32(expectedHeader[20:24], flags|apev2IsHeader)
		if header != expectedHeader {
			return 0, invalidMedia("mp3: APEv2 header does not match footer")
		}
	}
	if itemCount > 0 {
		if err := validateAPEv2Items(r, itemsSize, itemCount); err != nil {
			return 0, err
		}
	}
	return tagStart, nil
}

func validateAPEv2Items(r io.Reader, remaining int64, count uint32) error {
	const (
		itemFlagMask = 0x7 // Read-only bit and two type bits.
		itemTypeMask = 0x6
		binaryItem   = 0x2
		reservedItem = 0x6
	)
	br := bufio.NewReader(io.LimitReader(r, remaining))
	var item [8]byte
	for i := uint32(0); i < count; i++ {
		if err := readFull(br, item[:], "mp3: truncated APEv2 item header"); err != nil {
			return err
		}
		valueSize := int64(binary.LittleEndian.Uint32(item[:4]))
		flags := binary.LittleEndian.Uint32(item[4:8])
		if flags&^itemFlagMask != 0 || flags&itemTypeMask == reservedItem {
			return invalidMedia("mp3: invalid APEv2 item flags")
		}

		key, err := br.ReadSlice(0)
		if err == bufio.ErrBufferFull {
			return invalidMedia("mp3: APEv2 item key is too long")
		}
		if err != nil {
			return readError(err, "mp3: unterminated APEv2 item key")
		}
		remaining -= int64(len(item) + len(key))
		key = key[:len(key)-1]
		if len(key) < 2 || len(key) > 255 {
			return invalidMedia("mp3: invalid APEv2 item key length")
		}
		for _, c := range key {
			if c < 0x20 || c > 0x7e {
				return invalidMedia("mp3: invalid APEv2 item key")
			}
		}
		switch string(key) {
		case "ID3", "TAG", "OggS", "MP+":
			return invalidMedia("mp3: reserved APEv2 item key")
		}
		if valueSize > remaining {
			return invalidMedia("mp3: APEv2 item value exceeds tag size")
		}
		if flags&itemTypeMask == binaryItem {
			return unsupportedFormat("mp3: APEv2 binary items are not supported")
		}

		// Text and external references are UTF-8. Validate them in place so
		// arbitrary binary data cannot be skipped as textual metadata.
		for unread := valueSize; unread > 0; {
			c, width, err := br.ReadRune()
			if err != nil {
				return readError(err, "mp3: truncated APEv2 item value")
			}
			if (c == utf8.RuneError && width == 1) || int64(width) > unread {
				return invalidMedia("mp3: invalid UTF-8 in APEv2 item value")
			}
			unread -= int64(width)
		}
		remaining -= valueSize
	}
	if remaining != 0 {
		return invalidMedia("mp3: APEv2 items do not fill tag")
	}
	return nil
}

// Mp3 Calculate mp3 files duration.
func Mp3(r io.ReadSeeker) (float64, error) {
	fileSize, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}

	audioStart := int64(0)
	var id3 [10]byte
	n, err := io.ReadFull(r, id3[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return 0, err
	}
	if n == len(id3) && string(id3[0:3]) == "ID3" {
		audioStart = 10 + parseID3v2Length(id3[:])
		if audioStart > fileSize {
			return 0, invalidMedia("mp3: ID3v2 tag exceeds file length")
		}
	}

	audioEnd, err := mp3AudioEnd(r, audioStart, fileSize)
	if err != nil {
		return 0, err
	}
	if audioEnd <= audioStart {
		return 0, invalidMedia("mp3: no audio data")
	}

	firstPos, hdr, err := findMP3Frame(r, audioStart, audioEnd)
	if err != nil {
		return 0, err
	}
	if int64(hdr.frameLen) > audioEnd-firstPos {
		return 0, invalidMedia("mp3: first frame exceeds file length")
	}

	// Xing/Info/VBRI metadata lives after the frame header, CRC and side info.
	metaPos := firstPos + 4
	if hdr.protection == 0 {
		metaPos += 2
	}
	if hdr.layer == layerIII {
		metaPos += getSideInfoLen(hdr.mpegVer, hdr.mode)
	}

	var totalFrame uint64
	var declaredBytes uint64
	haveMeta := false
	if metaPos+4 <= audioEnd {
		if _, err := r.Seek(metaPos, io.SeekStart); err != nil {
			return 0, err
		}
		var magic [4]byte
		if err := readFull(r, magic[:], "mp3: truncated frame metadata"); err != nil {
			return 0, err
		}
		switch string(magic[:]) {
		case "VBRI":
			v, err := parseVBRI(r)
			if err != nil {
				return 0, readError(err, "mp3: invalid VBRI header")
			}
			totalFrame = uint64(v.totalFrame)
			declaredBytes = uint64(v.totalSize)
			haveMeta = true
		case "Xing", "Info":
			x, err := parseXing(r)
			if err != nil {
				return 0, readError(err, "mp3: invalid Xing header")
			}
			totalFrame = uint64(x.totalFrame)
			declaredBytes = uint64(x.totalBytes)
			haveMeta = true
		}
	}

	audioBytes := uint64(audioEnd - audioStart)
	if haveMeta {
		if totalFrame == 0 {
			return 0, invalidMedia("mp3: Xing/VBRI frame count is zero")
		}

		// The first frame carries the Xing/VBRI header, not audio. Count the
		// real frames after it so the returned duration does not depend on
		// the header's declared count alone.
		scanned, err := walkMP3Frames(r, firstPos+int64(hdr.frameLen), audioEnd, nil)
		if err != nil {
			return 0, err
		}
		if scanned == 0 {
			return 0, invalidMedia("mp3: no audio frames after metadata")
		}
		// Some encoders include the metadata frame in their count, so the
		// declared value may be one larger. A count smaller than the scanned
		// audio frames would under-report the duration.
		if diff := int64(scanned) - int64(totalFrame); diff < -1 || diff > 0 {
			return 0, inconsistentDuration("mp3: header declares %d frames, scanned %d", totalFrame, scanned)
		}

		if declaredBytes > 0 {
			tolerance := uint64(2 * hdr.frameLen)
			if pct := audioBytes / 50; pct > tolerance {
				tolerance = pct
			}
			var diff uint64
			if declaredBytes > audioBytes {
				diff = declaredBytes - audioBytes
			} else {
				diff = audioBytes - declaredBytes
			}
			if diff > tolerance {
				return 0, inconsistentDuration("mp3: header declares %d bytes, file has %d", declaredBytes, audioBytes)
			}
		}
		return checked(float64(scanned)*float64(hdr.samplesPerFrame)/float64(hdr.sampleRate), nil)
	}

	// Without a Xing/VBRI index, only constant-bitrate streams are safe to
	// measure: a mid-stream bitrate change means the frame count is unknown.
	count, err := walkMP3Frames(r, firstPos, audioEnd, &hdr)
	if err != nil {
		return 0, err
	}
	return checked(float64(count)*float64(hdr.samplesPerFrame)/float64(hdr.sampleRate), nil)
}

// walkMP3Frames counts frame headers sequentially from start to end. When cbr
// is non-nil it also rejects any frame whose bitrate, layer or sample rate
// differs from the reference frame. It reads in bounded chunks instead of
// issuing one Seek per frame.
func walkMP3Frames(r io.ReadSeeker, start, end int64, cbr *mp3FrameHeader) (uint64, error) {
	if start > end {
		return 0, invalidMedia("mp3: frame start is past end of audio")
	}
	if start == end {
		return 0, nil
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return 0, err
	}

	br := bufio.NewReaderSize(io.LimitReader(r, end-start), 64*1024)
	var count uint64
	for pos := start; pos < end; {
		if end-pos < 4 {
			return 0, invalidMedia("mp3: truncated frame header")
		}
		header, err := br.Peek(4)
		if err != nil {
			return 0, readError(err, "mp3: truncated frame header")
		}
		h, ok := parseMP3FrameHeader(header)
		if !ok {
			return 0, invalidMedia("mp3: invalid frame header")
		}
		if cbr != nil && (h.bitRate != cbr.bitRate || h.layer != cbr.layer || h.sampleRate != cbr.sampleRate) {
			return 0, unsupportedFormat("mp3: variable bitrate without Xing/VBRI header")
		}
		if int64(h.frameLen) > end-pos {
			return 0, invalidMedia("mp3: truncated frame at offset %d", pos)
		}
		if _, err := br.Discard(h.frameLen); err != nil {
			return 0, readError(err, "mp3: truncated frame at offset %d", pos)
		}
		pos += int64(h.frameLen)
		count++
	}
	return count, nil
}
