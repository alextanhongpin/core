// Package media retrieves, identifies and validates images, audio, documents
// and text, for example before storing an upload or sending it to a multimodal
// model.
//
// [Parse] identifies a file from its bytes, not its name or declared content
// type, and extracts dimensions, duration or page count without decoding the
// content. Names and declared types only tell text formats such as Markdown and
// CSV apart; see [ParseNamed]. A [Policy] checks that information against limits. A [Loader]
// combines both with size-bounded retrieval from readers, file systems, data
// URIs and HTTP URLs.
//
// [NormalizeImage] and [NormalizeAudio] convert accepted media to a standard
// format, size, orientation or sample rate. [ExtractText] returns the text of
// documents.
package media

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"time"
)

// Errors returned by this package. Match them with [errors.Is].
var (
	// ErrUnsupported means the bytes are not a supported format.
	ErrUnsupported = errors.New("media: unsupported format")
	// ErrMalformed means the format was recognized but its structure is invalid.
	ErrMalformed = errors.New("media: malformed data")
	// ErrTooLarge means the input exceeds the byte limit.
	ErrTooLarge = errors.New("media: too large")
	// ErrRejected means the media is well formed but violates a [Policy].
	ErrRejected = errors.New("media: rejected by policy")
	// ErrEncrypted means a password is needed to read the document.
	ErrEncrypted = errors.New("media: document is encrypted")
	// ErrInvalidRef means a reference is not a valid data URI or HTTP(S) URL.
	ErrInvalidRef = errors.New("media: invalid reference")
	// ErrBlockedAddress means a URL resolved to a non-public address.
	ErrBlockedAddress = errors.New("media: blocked address")
)

// Kind is the modality of a media file.
type Kind string

// Supported kinds.
const (
	KindImage Kind = "image"
	KindAudio Kind = "audio"

	KindDocument Kind = "document" // PDF and Office files
	KindText     Kind = "text"
)

// MIME types reported in [Info.MIMEType].
const (
	PNG  = "image/png"
	JPEG = "image/jpeg"
	GIF  = "image/gif"
	WebP = "image/webp"

	WAV  = "audio/wav"
	MP3  = "audio/mpeg"
	AAC  = "audio/aac" // ADTS stream
	FLAC = "audio/flac"
	Ogg  = "audio/ogg" // Opus or Vorbis
	MP4  = "audio/mp4" // M4A; files with a video track are unsupported

	PDF  = "application/pdf"
	DOCX = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	PPTX = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	XLSX = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

	Text     = "text/plain"
	Markdown = "text/markdown"
	HTML     = "text/html"
	CSV      = "text/csv"
)

// Info describes a media file. Fields that do not apply to the kind are zero.
type Info struct {
	Kind     Kind
	MIMEType string
	Size     int64 // bytes

	// Width and Height are in pixels as stored, before any EXIF rotation.
	Width, Height int

	// Duration is zero when the file does not state it, for example in
	// fragmented MP4 or streamed FLAC.
	Duration   time.Duration
	SampleRate int // Hz
	Channels   int // zero if unknown

	// Pages is the declared number of PDF pages or PPTX slides. It is zero if
	// unknown, and always for DOCX and XLSX, which do not store it reliably.
	Pages int
	// Encrypted reports a PDF with encryption. It may still open without a
	// password, with restrictions on use. Encrypted Office files are
	// unsupported.
	Encrypted bool
}

// Media is an identified file held in memory. It is safe for concurrent use as
// long as the slice returned by [Media.Bytes] is not modified.
type Media struct {
	info Info
	data []byte
}

// Info returns the file's metadata.
func (m *Media) Info() Info { return m.info }

// Bytes returns the file contents without copying. Do not modify them.
func (m *Media) Bytes() []byte { return m.data }

// Reader returns a new reader over the file contents.
func (m *Media) Reader() *bytes.Reader { return bytes.NewReader(m.data) }

// WriteTo writes the file contents to w.
func (m *Media) WriteTo(w io.Writer) (int64, error) { return m.Reader().WriteTo(w) }

// Base64 returns the contents in standard base64, as most model APIs expect.
func (m *Media) Base64() string { return base64.StdEncoding.EncodeToString(m.data) }

// DataURI returns the contents as a base64 data URI.
func (m *Media) DataURI() string { return "data:" + m.info.MIMEType + ";base64," + m.Base64() }

// Parse identifies data and extracts its metadata. The result retains data, so
// the caller must not modify it afterwards.
//
// Only headers and framing are checked. A successful parse does not prove that
// every pixel or sample decodes.
//
// Any UTF-8 text is accepted, as [HTML] if it looks like it and otherwise as
// [Text]. Use a [Policy] to accept only the types you expect.
func Parse(data []byte) (*Media, error) { return parse(data, "") }

// ParseNamed is like [Parse], but uses the extension of name to recognize
// [Markdown], [CSV] and [HTML], which cannot be told apart by content. The name
// has no effect on other formats: a PNG named "a.md" is still a PNG.
func ParseNamed(data []byte, name string) (*Media, error) {
	return parse(data, textHintFromName(name))
}

func parse(data []byte, textHint string) (*Media, error) {
	info, err := identify(data, textHint)
	if err != nil {
		return nil, err
	}
	info.Size = int64(len(data))
	return &Media{info: info, data: data}, nil
}

func identify(data []byte, textHint string) (Info, error) {
	switch {
	case hasPrefix(data, "\x89PNG\r\n\x1a\n"):
		return parsePNG(data)
	case hasPrefix(data, "\xff\xd8\xff"):
		return parseJPEG(data)
	case hasPrefix(data, "GIF87a"), hasPrefix(data, "GIF89a"):
		return parseGIF(data)
	case hasPrefix(data, "RIFF") && len(data) >= 12:
		switch string(data[8:12]) {
		case "WEBP":
			return parseWebP(data)
		case "WAVE":
			return parseWAV(data)
		}
	case hasPrefix(data, "OggS"):
		return parseOgg(data)
	case len(data) >= 12 && data[0] == 0 && string(data[4:8]) == "ftyp":
		return parseMP4(data)
	case hasPrefix(data, "%PDF-"):
		return parsePDF(data)
	case hasPrefix(data, "PK\x03\x04"):
		return parseOffice(data)
	case hasPrefix(data, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"):
		return Info{}, fmt.Errorf("%w: legacy or encrypted Office file", ErrUnsupported)
	default:
		// These formats may follow an ID3v2 tag.
		body := skipID3(data)
		if hasPrefix(body, "fLaC") {
			return parseFLAC(body)
		}
		if info, err := parseFrames(body); err == nil {
			return info, nil
		}
		return parseText(data, textHint)
	}
	return Info{}, ErrUnsupported
}

func hasPrefix(b []byte, prefix string) bool {
	return len(b) >= len(prefix) && string(b[:len(prefix)]) == prefix
}
