package media

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"
)

func malformed(mime, reason string) error {
	return fmt.Errorf("%w: %s: %s", ErrMalformed, mime, reason)
}

// seconds converts s to a Duration, saturating instead of overflowing on
// absurd values from hostile headers.
func seconds(s float64) time.Duration {
	if ns := s * float64(time.Second); ns < math.MaxInt64 {
		return time.Duration(ns)
	}
	return math.MaxInt64
}

func parseWAV(data []byte) (Info, error) {
	info := Info{Kind: KindAudio, MIMEType: WAV}
	var byteRate uint32
	for b := data[12:]; len(b) >= 8; {
		id, size := string(b[:4]), uint64(binary.LittleEndian.Uint32(b[4:]))
		b = b[8:]
		// Streaming encoders leave a placeholder size, so clamp to the data.
		n := min(size, uint64(len(b)))
		switch id {
		case "fmt ":
			if n < 16 {
				return Info{}, malformed(WAV, "short fmt chunk")
			}
			info.Channels = int(binary.LittleEndian.Uint16(b[2:]))
			info.SampleRate = int(binary.LittleEndian.Uint32(b[4:]))
			byteRate = binary.LittleEndian.Uint32(b[8:])
			if info.Channels == 0 || info.SampleRate == 0 || byteRate == 0 {
				return Info{}, malformed(WAV, "zero channels or rate")
			}
		case "data":
			if byteRate == 0 {
				return Info{}, malformed(WAV, "data before fmt chunk")
			}
			info.Duration = seconds(float64(n) / float64(byteRate))
			return info, nil
		}
		b = b[min(n+size%2, uint64(len(b))):] // chunks are padded to even sizes
	}
	return Info{}, malformed(WAV, "no data chunk")
}

func parseFLAC(b []byte) (Info, error) {
	// "fLaC", then a STREAMINFO block: 4-byte header and 34-byte body.
	if len(b) < 42 || b[4]&0x7f != 0 {
		return Info{}, malformed(FLAC, "no STREAMINFO")
	}
	// 20 bits rate, 3 bits channels-1, 5 bits depth-1, 36 bits total samples.
	v := binary.BigEndian.Uint64(b[18:])
	rate, samples := int(v>>44), v&(1<<36-1)
	if rate == 0 {
		return Info{}, malformed(FLAC, "zero sample rate")
	}
	return Info{
		Kind:       KindAudio,
		MIMEType:   FLAC,
		SampleRate: rate,
		Channels:   int(v>>41&7) + 1,
		Duration:   seconds(float64(samples) / float64(rate)),
	}, nil
}

type oggStream struct {
	rate    int
	preSkip int64
	granule int64 // position of the last completed packet, in samples
}

// parseOgg walks every page, because the duration is the granule position of
// each stream's final page. Chained streams are summed.
func parseOgg(b []byte) (Info, error) {
	info := Info{Kind: KindAudio, MIMEType: Ogg}
	streams := make(map[uint32]*oggStream)
	var total float64
	flush := func(s *oggStream) {
		total += float64(max(0, s.granule-s.preSkip)) / float64(s.rate)
	}
	for len(b) > 0 {
		if len(b) < 27 || !hasPrefix(b, "OggS") {
			return Info{}, malformed(Ogg, "bad page header")
		}
		first := b[5]&2 != 0
		granule := int64(binary.LittleEndian.Uint64(b[6:]))
		serial := binary.LittleEndian.Uint32(b[14:])
		end := 27 + int(b[26])
		if len(b) < end {
			return Info{}, malformed(Ogg, "truncated page")
		}
		start := end
		for _, n := range b[27:start] {
			end += int(n)
		}
		if len(b) < end {
			return Info{}, malformed(Ogg, "truncated page")
		}
		body := b[start:end]
		b = b[end:]

		if first {
			if old := streams[serial]; old != nil {
				flush(old)
			}
			s, channels, err := parseOggHead(body)
			if err != nil {
				return Info{}, err
			}
			streams[serial] = s
			if info.SampleRate == 0 {
				info.SampleRate, info.Channels = s.rate, channels
			}
			continue
		}
		s := streams[serial]
		if s == nil {
			return Info{}, malformed(Ogg, "page for unknown stream")
		}
		s.granule = max(s.granule, granule) // -1 means no packet ends here
	}
	if len(streams) == 0 {
		return Info{}, malformed(Ogg, "no streams")
	}
	for _, s := range streams {
		flush(s)
	}
	info.Duration = seconds(total)
	return info, nil
}

func parseOggHead(b []byte) (*oggStream, int, error) {
	switch {
	case hasPrefix(b, "OpusHead") && len(b) >= 19:
		if b[9] == 0 {
			return nil, 0, malformed(Ogg, "zero channels")
		}
		// Opus granules always count 48 kHz samples (RFC 7845).
		skip := int64(binary.LittleEndian.Uint16(b[10:]))
		return &oggStream{rate: 48000, preSkip: skip}, int(b[9]), nil
	case hasPrefix(b, "\x01vorbis") && len(b) >= 30:
		rate := binary.LittleEndian.Uint32(b[12:])
		if b[11] == 0 || rate == 0 {
			return nil, 0, malformed(Ogg, "zero channels or rate")
		}
		return &oggStream{rate: int(rate)}, int(b[11]), nil
	}
	return nil, 0, fmt.Errorf("%w: ogg codec is not Opus or Vorbis", ErrUnsupported)
}

// eachBox calls fn for every ISO BMFF box in b.
func eachBox(b []byte, fn func(typ string, body []byte) error) error {
	for len(b) > 0 {
		if len(b) < 8 {
			return malformed(MP4, "truncated box")
		}
		size, header := uint64(binary.BigEndian.Uint32(b)), uint64(8)
		switch size {
		case 0: // extends to the end
			size = uint64(len(b))
		case 1:
			if len(b) < 16 {
				return malformed(MP4, "truncated box")
			}
			size, header = binary.BigEndian.Uint64(b[8:]), 16
		}
		if size < header || size > uint64(len(b)) {
			return malformed(MP4, "bad box size")
		}
		if err := fn(string(b[4:8]), b[header:size]); err != nil {
			return err
		}
		b = b[size:]
	}
	return nil
}

func parseMP4(data []byte) (Info, error) {
	switch brand := string(data[8:12]); brand {
	case "heic", "heix", "hevc", "heim", "heis", "mif1", "msf1", "avif", "avis":
		return Info{}, fmt.Errorf("%w: HEIF/AVIF image (%s)", ErrUnsupported, brand)
	}
	info := Info{Kind: KindAudio, MIMEType: MP4}
	err := eachBox(data, func(typ string, moov []byte) error {
		if typ != "moov" {
			return nil
		}
		return eachBox(moov, func(typ string, trak []byte) error {
			if typ != "trak" {
				return nil
			}
			return parseTrack(trak, &info)
		})
	})
	if err != nil {
		return Info{}, err
	}
	if info.SampleRate == 0 {
		return Info{}, malformed(MP4, "no audio track")
	}
	return info, nil
}

func parseTrack(trak []byte, info *Info) error {
	var (
		handler   string
		timescale uint32
		units     uint64
		rate      int
		channels  int
	)
	var visit func(typ string, b []byte) error
	visit = func(typ string, b []byte) error {
		switch typ {
		case "mdia", "minf", "stbl":
			return eachBox(b, visit)
		case "hdlr":
			if len(b) < 12 {
				return malformed(MP4, "short hdlr box")
			}
			handler = string(b[8:12])
		case "mdhd":
			switch {
			case len(b) >= 20 && b[0] == 0:
				timescale = binary.BigEndian.Uint32(b[12:])
				units = uint64(binary.BigEndian.Uint32(b[16:]))
				if units == math.MaxUint32 {
					units = 0 // unknown
				}
			case len(b) >= 32 && b[0] == 1:
				timescale = binary.BigEndian.Uint32(b[20:])
				units = binary.BigEndian.Uint64(b[24:])
				if units == math.MaxUint64 {
					units = 0
				}
			default:
				return malformed(MP4, "bad mdhd box")
			}
		case "stsd":
			// Full-box header and count (8), then an AudioSampleEntry.
			if len(b) >= 8+36 {
				channels = int(binary.BigEndian.Uint16(b[8+24:]))
				rate = int(binary.BigEndian.Uint16(b[8+32:])) // 16.16 fixed point
			}
		}
		return nil
	}
	if err := eachBox(trak, visit); err != nil {
		return err
	}
	switch handler {
	case "vide":
		return fmt.Errorf("%w: MP4 with a video track", ErrUnsupported)
	case "soun":
	default:
		return nil // chapters, timed metadata
	}
	if timescale == 0 {
		return malformed(MP4, "zero timescale")
	}
	if rate == 0 {
		rate = int(timescale) // rates above 65535 do not fit the sample entry
	}
	if info.SampleRate == 0 {
		info.SampleRate, info.Channels = rate, channels
	}
	info.Duration = max(info.Duration, seconds(float64(units)/float64(timescale)))
	return nil
}

func skipID3(b []byte) []byte {
	for len(b) >= 10 && hasPrefix(b, "ID3") {
		// The size is "synchsafe": 7 bits per byte.
		n := 10 + (int(b[6]&0x7f)<<21 | int(b[7]&0x7f)<<14 | int(b[8]&0x7f)<<7 | int(b[9]&0x7f))
		if b[5]&0x10 != 0 {
			n += 10 // footer
		}
		b = b[min(n, len(b)):]
	}
	return b
}

// frame is a parsed MP3 or ADTS frame header.
type frame struct {
	size     int // bytes, header included
	samples  int
	rate     int
	channels int
}

// parseFrames handles MP3 and ADTS, which have no file header. Two consecutive
// frame headers, or one frame spanning the input, are required to tell them
// from arbitrary data.
func parseFrames(b []byte) (Info, error) {
	for _, f := range []struct {
		mime   string
		header func([]byte) (frame, bool)
	}{{MP3, mp3Header}, {AAC, adtsHeader}} {
		first, ok := f.header(b)
		if !ok || !confirmed(b, first, f.header) {
			continue
		}
		return Info{
			Kind:       KindAudio,
			MIMEType:   f.mime,
			SampleRate: first.rate,
			Channels:   first.channels,
			Duration:   frameDuration(b, f.header),
		}, nil
	}
	return Info{}, ErrUnsupported
}

func confirmed(b []byte, f frame, header func([]byte) (frame, bool)) bool {
	if f.size >= len(b) {
		return f.size == len(b)
	}
	_, ok := header(b[f.size:])
	return ok
}

// frameDuration sums all frames. It resynchronizes after junk so that inserted
// bytes cannot hide the rest of the audio from a duration limit.
func frameDuration(b []byte, header func([]byte) (frame, bool)) time.Duration {
	var total float64
	synced := true
	for len(b) > 0 {
		f, ok := header(b)
		if !ok || f.size > len(b) || !synced && !confirmed(b, f, header) {
			synced = false
			b = b[1:]
			continue
		}
		synced = true
		total += float64(f.samples) / float64(f.rate)
		b = b[f.size:]
	}
	return seconds(total)
}

var (
	mp3Bitrates1 = [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320} // MPEG-1
	mp3Bitrates2 = [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}     // MPEG-2, 2.5
	mp3Rates     = [...]int{44100, 48000, 32000}
	adtsRates    = [...]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
)

func mp3Header(b []byte) (frame, bool) {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe0 != 0xe0 {
		return frame{}, false
	}
	version, layer := b[1]>>3&3, b[1]>>1&3
	bitrate, rate := int(b[2]>>4), int(b[2]>>2&3)
	// Layer 1 is Layer III. Version 1, bitrate 15 and rate 3 are reserved;
	// bitrate 0 is "free format", whose frame size is not in the header.
	if version == 1 || layer != 1 || bitrate == 0 || bitrate == 15 || rate == 3 {
		return frame{}, false
	}
	f := frame{samples: 1152, rate: mp3Rates[rate], channels: 2}
	kbps := mp3Bitrates1[bitrate]
	if version != 3 {
		f.samples, kbps = 576, mp3Bitrates2[bitrate]
		f.rate /= 2
		if version == 0 { // MPEG-2.5
			f.rate /= 2
		}
	}
	if b[3]>>6 == 3 {
		f.channels = 1
	}
	f.size = f.samples/8*kbps*1000/f.rate + int(b[2]>>1&1)
	return f, true
}

func adtsHeader(b []byte) (frame, bool) {
	if len(b) < 7 || b[0] != 0xff || b[1]&0xf6 != 0xf0 {
		return frame{}, false
	}
	rate := int(b[2] >> 2 & 0xf)
	size := int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5]>>5)
	if rate >= len(adtsRates) || size < 7 {
		return frame{}, false
	}
	channels := int(b[2]&1)<<2 | int(b[3]>>6)
	if channels == 7 {
		channels = 8 // configuration 7 is 7.1
	}
	return frame{size, 1024 * (int(b[6]&3) + 1), adtsRates[rate], channels}, true
}
