package audioduration

import (
	"bytes"
	"encoding/binary"
	"io"
)

// Ogg page header constants.
// https://xiph.org/ogg/doc/framing.html#page_header
const (
	oggPageHeaderSize = 27
	opusGranuleRate   = 48000
)

const identHdr = "\x01vorbis"

// vorbisIdentHdr The struct for vorbis identification header.
// https://xiph.org/vorbis/doc/Vorbis_I_spec.html#x1-610004.2
type vorbisIdentHdr struct {
	vorbisVersion   uint32
	audioChannels   uint8
	audioSampleRate uint32
	bitrateMax      int32
	bitrateNom      int32
	bitrateMin      int32
	blocksize0      uint8
	blocksize1      uint8
	framingFlag     uint8
}

func parseIdentHdr(r io.ReadSeeker) (vorbisIdentHdr, error) {
	var vih vorbisIdentHdr
	buf := make([]byte, 23)
	_, err := io.ReadFull(r, buf)
	if err != nil {
		return vih, err
	}
	vih.vorbisVersion = binary.LittleEndian.Uint32(buf[0:4])
	vih.audioChannels = buf[4]
	vih.audioSampleRate = binary.LittleEndian.Uint32(buf[5:9])
	binary.Read(bytes.NewReader(buf[9:13]), binary.LittleEndian, &vih.bitrateMax)
	binary.Read(bytes.NewReader(buf[13:17]), binary.LittleEndian, &vih.bitrateNom)
	binary.Read(bytes.NewReader(buf[17:21]), binary.LittleEndian, &vih.bitrateMin)
	// Confused while reading sepecification whether blocksize_0 and blocksize_1
	// is little endian or not, and which one occurs first. So just assume it
	// according to the sample file's situation. It is processed as pattern below.
	// [blocksize_1] [blocksize_0]
	// |   4-bits   |   4-bits   |
	// Both is treated as big endian. Then the condition that [blocksize_0] must
	// less than or equal to [blocksize_1] can be satisfied.
	// Anyway, this won't affect what we really need (just samplerate) here.
	vih.blocksize0 = buf[21] & 0x0F
	vih.blocksize1 = (buf[21] & 0xF0) >> 4
	vih.framingFlag = buf[22]
	if _, err := r.Seek(-23, io.SeekCurrent); err != nil {
		return vih, err
	}
	return vih, nil
}

type oggCodec uint8

const (
	oggCodecUnknown oggCodec = iota
	oggCodecVorbis
	oggCodecOpus
)

const opusHeadMagic = "OpusHead"

// Ogg Calculate ogg files duration.
func Ogg(r io.ReadSeeker) (float64, error) {
	fileSize, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	if fileSize < oggPageHeaderSize {
		return 0, invalidMedia("ogg: file shorter than a page header")
	}

	var codec oggCodec
	var vorbisRate uint32
	var opusPreSkip uint16
	var lastGranule uint64
	sawEOS := false
	// This reader supports a single logical bitstream. Chained or multiplexed
	// Ogg files would make one page's granule position describe another
	// stream, so reject them instead of guessing.
	var streamSerial uint32
	haveSerial := false
	firstPage := true

	var head [oggPageHeaderSize]byte
	var lacing [255]byte
	for pos := int64(0); pos < fileSize; {
		if fileSize-pos < oggPageHeaderSize {
			return 0, invalidMedia("ogg: truncated page header")
		}
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return 0, err
		}
		if err := readFull(r, head[:], "ogg: truncated page header"); err != nil {
			return 0, err
		}
		if string(head[0:4]) != "OggS" {
			return 0, invalidMedia("ogg: missing OggS capture pattern")
		}
		headerType := head[5]
		granulePos := binary.LittleEndian.Uint64(head[6:14])
		pageSerial := binary.LittleEndian.Uint32(head[14:18])
		pageSegs := int(head[26])

		if !haveSerial {
			streamSerial = pageSerial
			haveSerial = true
		} else if pageSerial != streamSerial {
			return 0, unsupportedFormat("ogg: multiple logical streams are not supported")
		}
		if headerType&0x02 != 0 && !firstPage {
			return 0, unsupportedFormat("ogg: chained streams are not supported")
		}
		firstPage = false

		tableEnd := pos + int64(oggPageHeaderSize+pageSegs)
		if tableEnd > fileSize {
			return 0, invalidMedia("ogg: truncated segment table")
		}
		segTable := lacing[:pageSegs]
		if err := readFull(r, segTable, "ogg: truncated segment table"); err != nil {
			return 0, err
		}
		var dataSize int64
		for _, seg := range segTable {
			dataSize += int64(seg)
		}
		dataStart := tableEnd
		pageEnd := dataStart + dataSize
		if pageEnd > fileSize {
			return 0, invalidMedia("ogg: page extends past end of file")
		}

		if headerType&0x04 != 0 {
			if granulePos == ^uint64(0) {
				return 0, invalidMedia("ogg: EOS page has no granule position")
			}
			lastGranule = granulePos
			sawEOS = true
		}

		if codec == oggCodecUnknown && dataSize > 0 {
			magicLen := dataSize
			if magicLen > int64(len(opusHeadMagic)) {
				magicLen = int64(len(opusHeadMagic))
			}
			magic := make([]byte, magicLen)
			if _, err := r.Seek(dataStart, io.SeekStart); err != nil {
				return 0, err
			}
			if err := readFull(r, magic, "ogg: truncated codec header"); err != nil {
				return 0, err
			}

			switch {
			case dataSize >= int64(len(identHdr)) && string(magic[:len(identHdr)]) == identHdr:
				if dataSize < int64(len(identHdr)+23) {
					return 0, invalidMedia("ogg: truncated vorbis identification header")
				}
				if _, err := r.Seek(dataStart+int64(len(identHdr)), io.SeekStart); err != nil {
					return 0, err
				}
				vih, err := parseIdentHdr(r)
				if err != nil {
					return 0, readError(err, "ogg: invalid vorbis identification header")
				}
				if vih.audioSampleRate == 0 {
					return 0, invalidMedia("ogg: zero vorbis sample rate")
				}
				vorbisRate = vih.audioSampleRate
				codec = oggCodecVorbis
			case dataSize >= int64(len(opusHeadMagic)) && string(magic[:len(opusHeadMagic)]) == opusHeadMagic:
				if dataSize < 16 {
					return 0, invalidMedia("ogg: truncated opus head")
				}
				var rest [8]byte
				if err := readFull(r, rest[:], "ogg: truncated opus head"); err != nil {
					return 0, err
				}
				// version(1), channels(1), preSkip(uint16 LE), inputSampleRate(uint32 LE)
				opusPreSkip = binary.LittleEndian.Uint16(rest[2:4])
				codec = oggCodecOpus
			default:
				return 0, unsupportedFormat("ogg: unsupported codec")
			}
		}

		pos = pageEnd
	}

	if !sawEOS {
		return 0, invalidMedia("ogg: missing end-of-stream page")
	}
	switch codec {
	case oggCodecVorbis:
		return checked(float64(lastGranule)/float64(vorbisRate), nil)
	case oggCodecOpus:
		if lastGranule <= uint64(opusPreSkip) {
			return 0, invalidMedia("ogg: opus granule position not after pre-skip")
		}
		return checked(float64(lastGranule-uint64(opusPreSkip))/float64(opusGranuleRate), nil)
	default:
		return 0, unsupportedFormat("ogg: no supported codec found")
	}
}
