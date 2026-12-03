# Audio Duration

This is a fork of https://github.com/hcl/audioduration

A naive go module to get a audio file's duration in second.

## Usage

```go
import "github.com/lizc2003/audioduration"
```

For an audio file (eg. `mp3` format)
```go
f, _ := os.Open("audio.mp3")
defer f.Close()
d, err := audioduration.Mp3(f)
if err != nil {
	// handling error
}
```
Or alternatively
```go
f, _ := os.Open("audio.mp3")
defer f.Close()
d, err := audioduration.Duration(f, audioduration.TypeMp3)
if err != nil {
	// handling error
}
```

If the format is not known up front, use `Detect`:

```go
f, _ := os.Open("audio.bin")
defer f.Close()

typ, err := audioduration.Detect(f)
if err != nil {
	// unsupported or unreadable media
}
d, err := audioduration.Duration(f, typ)
```

`Detect` recognizes the format from leading bytes and rewinds the reader to
offset 0 before returning. For ID3v2-prefixed input it reads up to 8 KiB after
skipping the first tag. It covers every format listed under
[Supported formats](#supported-formats).

## Errors

```go
var ErrUnsupportedFormat    = errors.New("audioduration: unsupported format")
var ErrInvalidMedia         = errors.New("audioduration: invalid media")
var ErrInconsistentDuration = errors.New("audioduration: declared duration inconsistent with media")
```

Media-level parse failures wrap one of these sentinels, so callers can classify
them with `errors.Is`. Underlying reader I/O errors are passed through.

When an exported parser (`Duration`, `Detect`, `FLAC`, `Mp4`, `Mp3`, `Ogg`,
`DSD`, `Wav`, `AAC`, `WebM`) returns `err == nil`, the duration is guaranteed to
be finite and strictly positive. A parser never returns `(0, nil)` or a
`NaN`/`Inf` duration.

## Testing

Coverage for the supported formats is owned by this repository: `samples/`
holds the fixtures and `matrix_test.go` is the format matrix. Consumers only
need to test their own transport or storage layer; tests here do not invoke
`ffmpeg` or `ffprobe`.

## Supported formats

- MP3 (ID3v2 and ID3v1, plus APEv2 text and external reference items)
- M4A / MP4 (audio tracks only; fragmented MP4 is rejected)
- FLAC
- DSF
- Ogg (Vorbis and Opus; single logical stream only, chained or multiplexed streams are rejected)
- WAV (PCM and IEEE float, including Ambisonic B-format, plus A-law and mu-law)
- AAC (ADTS; ADIF is rejected)
- WebM with an audio track and cluster data, including audio/video files

MP3 VBR requires a Xing or VBRI header. MP3 with APEv2 binary items, including
embedded cover art stored in such items, returns `ErrUnsupportedFormat`.

When the final 128 bytes of an MP3 start with `TAG`, the parser first checks
any APEv2 tag that extends before that window. A valid tag defines the audio
end. The parser treats the window as ID3v1 when the candidate fits entirely
within it, when the larger candidate is malformed, or when there is no APEv2
candidate.

WAV returns `ErrUnsupportedFormat` for RF64 and other encodings.

WebM returns the declared segment duration, which can include video beyond
the end of the audio. It checks segment-child boundaries and walks the element
headers in unknown-size clusters.

FLAC checks the first frame sync and uses the remaining reader length to bound
the sample count. At offset zero, the minimum-sample check allows a trailing
ID3v1 tag and up to 4 KiB of zero padding. At a nonzero offset it only applies
the maximum-sample bound, since the reader may contain data after the stream.
Coordinated changes to STREAMINFO can still pass these consistency checks.

## License

The code is licensed under GPLv3.

```
    audioduration - audio duration calculation library in go
    Copyright (C) 2021  hcl

    This program is free software: you can redistribute it and/or modify
    it under the terms of the GNU General Public License as published by
    the Free Software Foundation, either version 3 of the License, or
    (at your option) any later version.

    This program is distributed in the hope that it will be useful,
    but WITHOUT ANY WARRANTY; without even the implied warranty of
    MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
    GNU General Public License for more details.

    You should have received a copy of the GNU General Public License
    along with this program.  If not, see <https://www.gnu.org/licenses/>.
```

## Credits

The audio samples (files under `samples`) for package test are from following source:

* MP3 with tag, M4A, MP4, FLAC, DSF: https://github.com/dhowden/tag/tree/master/testdata
* OGG: https://commons.wikimedia.org/wiki/File:Example.ogg
* MP3(CBR, VBR): https://commons.wikimedia.org/w/index.php?title=File%3ABWV_543-prelude.ogg
* Ogg/Opus: generated with ffmpeg for this repository
