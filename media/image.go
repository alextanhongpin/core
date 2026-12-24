package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
)

func imageInfo(mime string, width, height int) (Info, error) {
	if width <= 0 || height <= 0 {
		return Info{}, fmt.Errorf("%w: %s: empty dimensions", ErrMalformed, mime)
	}
	return Info{Kind: KindImage, MIMEType: mime, Width: width, Height: height}, nil
}

func fromConfig(mime string, cfg image.Config, err error) (Info, error) {
	if err != nil {
		return Info{}, fmt.Errorf("%w: %s: %w", ErrMalformed, mime, err)
	}
	return imageInfo(mime, cfg.Width, cfg.Height)
}

func parsePNG(data []byte) (Info, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	return fromConfig(PNG, cfg, err)
}

func parseJPEG(data []byte) (Info, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	return fromConfig(JPEG, cfg, err)
}

func parseGIF(data []byte) (Info, error) {
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	return fromConfig(GIF, cfg, err)
}

// parseWebP reads the canvas size (RFC 9649). In the extended format it also
// checks that the canvas matches the image, because decoders allocate the
// latter: a small canvas must not disguise a large image.
func parseWebP(data []byte) (Info, error) {
	var canvas Info
	for b := data[12:]; len(b) >= 8; {
		id, size := string(b[:4]), uint64(binary.LittleEndian.Uint32(b[4:]))
		b = b[8:]
		if size > uint64(len(b)) {
			return Info{}, malformed(WebP, "truncated chunk")
		}
		w, h, err := webpSize(id, b[:size])
		if err != nil {
			return Info{}, err
		}
		extended := canvas.Width > 0
		switch {
		case w == 0 && !extended:
			return Info{}, malformed(WebP, "unknown first chunk")
		case w == 0: // metadata or animation frames
		case !extended:
			if canvas, err = imageInfo(WebP, w, h); err != nil || id != "VP8X" {
				return canvas, err
			}
		case w != canvas.Width || h != canvas.Height:
			return Info{}, malformed(WebP, "image does not match canvas")
		}
		b = b[min(size+size%2, uint64(len(b))):] // chunks are padded to even sizes
	}
	if canvas.Width == 0 {
		return Info{}, malformed(WebP, "no image")
	}
	return canvas, nil
}

// webpSize returns the dimensions stated by a chunk, or zeros if it has none.
func webpSize(id string, b []byte) (w, h int, err error) {
	switch id {
	case "VP8 ":
		if len(b) < 10 || string(b[3:6]) != "\x9d\x01\x2a" {
			return 0, 0, malformed(WebP, "bad VP8 header")
		}
		w = int(binary.LittleEndian.Uint16(b[6:]) & 0x3fff)
		h = int(binary.LittleEndian.Uint16(b[8:]) & 0x3fff)
		if w == 0 || h == 0 {
			return 0, 0, malformed(WebP, "empty dimensions")
		}
	case "VP8L":
		if len(b) < 5 || b[0] != 0x2f {
			return 0, 0, malformed(WebP, "bad VP8L header")
		}
		bits := binary.LittleEndian.Uint32(b[1:])
		w, h = int(bits&0x3fff)+1, int(bits>>14&0x3fff)+1
	case "VP8X":
		if len(b) < 10 {
			return 0, 0, malformed(WebP, "bad VP8X header")
		}
		w, h = uint24(b[4:])+1, uint24(b[7:])+1
	}
	return w, h, nil
}

func uint24(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
