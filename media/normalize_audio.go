package media

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"time"
)

// AudioOptions configures [NormalizeAudio]. Zero fields use the defaults.
type AudioOptions struct {
	SampleRate int // Hz; default 16000, common for speech models
	Channels   int // 1 or 2; default 1
	// MaxDuration limits the decoded audio, whatever the file declares.
	// Default 1 hour. The output is held in memory at SampleRate*Channels*2
	// bytes per second.
	MaxDuration time.Duration
	// FFmpegPath is the ffmpeg executable. Default "ffmpeg", found in PATH.
	FFmpegPath string
}

// The demuxer is always named, so ffmpeg cannot probe the input as a playlist
// or another format that refers to other files.
var demuxers = map[string]string{
	WAV: "wav", MP3: "mp3", AAC: "aac", FLAC: "flac", Ogg: "ogg", MP4: "mov",
}

// NormalizeAudio converts m to 16-bit PCM WAV at a fixed sample rate and
// channel count, dropping metadata. It runs ffmpeg, which must be installed;
// if it is missing the error matches [exec.ErrNotFound].
//
// It returns [ErrTooLarge] if the decoded audio exceeds MaxDuration. Cancelling
// ctx stops the conversion.
func NormalizeAudio(ctx context.Context, m *Media, opts AudioOptions) (*Media, error) {
	demuxer, ok := demuxers[m.info.MIMEType]
	if !ok {
		return nil, fmt.Errorf("%w: %s is not audio", ErrUnsupported, m.info.MIMEType)
	}
	rate := cmp.Or(opts.SampleRate, 16000)
	channels := cmp.Or(opts.Channels, 1)
	maxDuration := cmp.Or(opts.MaxDuration, time.Hour)
	if rate < 1000 || rate > 384000 || channels < 1 || channels > 2 || maxDuration < 0 {
		return nil, errors.New("media: invalid audio options: need 1000-384000 Hz, 1-2 channels and a positive duration")
	}
	byteRate := rate * channels * 2
	// WAV sizes are 32-bit.
	limit := int64(min(maxDuration.Seconds()*float64(byteRate), math.MaxUint32-wavHeaderSize))

	// MP4 needs a seekable input, so pass a file rather than stdin.
	in, err := os.CreateTemp("", "media-*")
	if err != nil {
		return nil, fmt.Errorf("media: normalize audio: %w", err)
	}
	defer os.Remove(in.Name())
	_, err = m.WriteTo(in)
	if err := errors.Join(err, in.Close()); err != nil {
		return nil, fmt.Errorf("media: normalize audio: %w", err)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, cmp.Or(opts.FFmpegPath, "ffmpeg"),
		"-nostdin", "-v", "error",
		"-protocol_whitelist", "file", "-f", demuxer, "-i", "file:"+in.Name(),
		"-map", "0:a:0", "-ac", fmt.Sprint(channels), "-ar", fmt.Sprint(rate),
		"-f", "s16le", "pipe:1")
	cmd.WaitDelay = 5 * time.Second
	stderr := &headWriter{max: 1024}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("media: normalize audio: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("media: normalize audio: %w", err)
	}
	var out bytes.Buffer
	out.Write(make([]byte, wavHeaderSize)) // filled in once the size is known
	n, readErr := io.Copy(&out, io.LimitReader(stdout, limit+1))
	if n > limit {
		cancel()
		_ = cmd.Wait()
		return nil, fmt.Errorf("%w: decoded audio is longer than %s", ErrTooLarge, maxDuration)
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("media: normalize audio: %w", ctx.Err())
		}
		return nil, fmt.Errorf("%w: ffmpeg: %w: %s", ErrMalformed, err, bytes.TrimSpace(stderr.buf))
	}
	if readErr != nil {
		return nil, fmt.Errorf("media: normalize audio: %w", readErr)
	}
	if n == 0 {
		return nil, malformed(m.info.MIMEType, "no audio samples")
	}
	putWAVHeader(out.Bytes(), rate, channels)
	return Parse(out.Bytes())
}

const wavHeaderSize = 44

// putWAVHeader fills the first 44 bytes of wav, which holds 16-bit PCM.
func putWAVHeader(wav []byte, rate, channels int) {
	le := binary.LittleEndian
	copy(wav, "RIFF")
	le.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	le.PutUint32(wav[16:], 16)
	le.PutUint16(wav[20:], 1) // PCM
	le.PutUint16(wav[22:], uint16(channels))
	le.PutUint32(wav[24:], uint32(rate))
	le.PutUint32(wav[28:], uint32(rate*channels*2))
	le.PutUint16(wav[32:], uint16(channels*2))
	le.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	le.PutUint32(wav[40:], uint32(len(wav)-wavHeaderSize))
}

// headWriter keeps the first max bytes and discards the rest.
type headWriter struct {
	buf []byte
	max int
}

func (w *headWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p[:min(len(p), w.max-len(w.buf))]...)
	return len(p), nil
}
