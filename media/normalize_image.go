package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// DefaultMaxPixels is the decode limit when [ImageOptions.MaxPixels] is not
// positive. Decoding needs roughly 4 to 8 bytes per pixel.
const DefaultMaxPixels = 50_000_000

const defaultQuality = 85

// ImageOptions configures [NormalizeImage]. The zero value keeps the size and
// picks the output type.
type ImageOptions struct {
	// MaxWidth and MaxHeight bound the output, applied after rotation. Zero is
	// unbounded. The aspect ratio is kept and images are never enlarged.
	MaxWidth, MaxHeight int
	// MIMEType is the output type, [JPEG] or [PNG]. Empty selects JPEG for
	// opaque images and PNG for images with transparency. Forcing JPEG places
	// transparent images on white.
	MIMEType string
	// Quality is the JPEG quality from 1 to 100. Zero means 85.
	Quality int
	// MaxPixels limits the input before it is decoded; see [DefaultMaxPixels].
	MaxPixels int64
}

// NormalizeImage decodes m and re-encodes it as an upright 8-bit JPEG or PNG
// that fits the given bounds.
//
// It applies JPEG EXIF orientation and drops all metadata, including location
// and color profiles, so wide-gamut colors may shift. Only the first frame of
// an animated GIF is kept; animated WebP is unsupported.
func NormalizeImage(m *Media, opts ImageOptions) (*Media, error) {
	if m.info.Kind != KindImage {
		return nil, fmt.Errorf("%w: %s is not an image", ErrUnsupported, m.info.MIMEType)
	}
	if opts.MaxWidth < 0 || opts.MaxHeight < 0 || opts.Quality < 0 || opts.Quality > 100 {
		return nil, fmt.Errorf("media: invalid image options: bounds must not be negative and quality must be 0-100")
	}
	switch opts.MIMEType {
	case "", JPEG, PNG:
	default:
		return nil, fmt.Errorf("%w: cannot encode %q", ErrUnsupported, opts.MIMEType)
	}
	limit := opts.MaxPixels
	if limit <= 0 {
		limit = DefaultMaxPixels
	}
	if n := int64(m.info.Width) * int64(m.info.Height); n > limit {
		return nil, fmt.Errorf("%w: %d pixels, limit is %d", ErrTooLarge, n, limit)
	}

	src, err := decodeImage(m)
	if err != nil {
		return nil, err
	}
	orientation := 1
	if m.info.MIMEType == JPEG {
		orientation = jpegOrientation(m.data)
	}
	maxW, maxH := opts.MaxWidth, opts.MaxHeight
	if orientation >= 5 { // the axes are swapped
		maxW, maxH = maxH, maxW
	}
	// The canvas, not src.Bounds(): a GIF frame may cover only part of it.
	canvas := image.Rect(0, 0, m.info.Width, m.info.Height)
	img := orient(resize(src, canvas, maxW, maxH), orientation)
	return encodeImage(img, opts)
}

func decodeImage(m *Media) (image.Image, error) {
	var (
		img image.Image
		err error
	)
	switch m.info.MIMEType {
	case PNG:
		img, err = png.Decode(m.Reader())
	case JPEG:
		img, err = jpeg.Decode(m.Reader())
	case GIF:
		img, err = gif.Decode(m.Reader())
	case WebP:
		if string(m.data[12:16]) == "VP8X" && m.data[20]&2 != 0 {
			return nil, fmt.Errorf("%w: animated WebP", ErrUnsupported)
		}
		img, err = webp.Decode(m.Reader())
	default:
		return nil, fmt.Errorf("%w: cannot decode %s", ErrUnsupported, m.info.MIMEType)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrMalformed, m.info.MIMEType, err)
	}
	return img, nil
}

func resize(src image.Image, canvas image.Rectangle, maxW, maxH int) *image.RGBA {
	w, h := fit(canvas.Dx(), canvas.Dy(), maxW, maxH)
	if src.Bounds() != canvas {
		full := image.NewRGBA(canvas)
		draw.Draw(full, src.Bounds(), src, src.Bounds().Min, draw.Src)
		src = full
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if dst.Rect == canvas {
		draw.Draw(dst, dst.Rect, src, image.Point{}, draw.Src)
	} else {
		draw.CatmullRom.Scale(dst, dst.Rect, src, canvas, draw.Src, nil)
	}
	return dst
}

// fit scales w x h down to the bounds, keeping the aspect ratio.
func fit(w, h, maxW, maxH int) (int, int) {
	scale := 1.0
	if maxW > 0 {
		scale = min(scale, float64(maxW)/float64(w))
	}
	if maxH > 0 {
		scale = min(scale, float64(maxH)/float64(h))
	}
	round := func(n int) int { return max(1, int(math.Round(float64(n)*scale))) }
	return round(w), round(h)
}

// orient applies an EXIF orientation (1-8) so that the image is upright.
func orient(src *image.RGBA, orientation int) *image.RGBA {
	if orientation <= 1 || orientation > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if orientation >= 5 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range dst.Rect.Dy() {
		for x := range dst.Rect.Dx() {
			sx, sy := x, y
			switch orientation {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			dst.SetRGBA(x, y, src.RGBAAt(sx, sy))
		}
	}
	return dst
}

func encodeImage(img *image.RGBA, opts ImageOptions) (*Media, error) {
	opaque := img.Opaque()
	mime := opts.MIMEType
	if mime == "" {
		mime = PNG
		if opaque {
			mime = JPEG
		}
	}
	var (
		buf bytes.Buffer
		err error
	)
	if mime == PNG {
		err = png.Encode(&buf, img)
	} else {
		if !opaque {
			flat := image.NewRGBA(img.Rect)
			draw.Draw(flat, flat.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
			draw.Draw(flat, flat.Rect, img, image.Point{}, draw.Over)
			img = flat
		}
		quality := opts.Quality
		if quality == 0 {
			quality = defaultQuality
		}
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
	}
	if err != nil {
		return nil, fmt.Errorf("media: encode %s: %w", mime, err)
	}
	return Parse(buf.Bytes())
}

// jpegOrientation returns the EXIF orientation, or 1 if absent or invalid.
func jpegOrientation(b []byte) int {
	for b = b[2:]; len(b) >= 4 && b[0] == 0xff; {
		marker := b[1]
		if marker == 0xff { // fill byte
			b = b[1:]
			continue
		}
		n := 2 + int(binary.BigEndian.Uint16(b[2:]))
		if marker == 0xda || n < 4 || n > len(b) { // image data or corrupt
			return 1
		}
		if body := b[4:n]; marker == 0xe1 && hasPrefix(body, "Exif\x00\x00") {
			return tiffOrientation(body[6:])
		}
		b = b[n:]
	}
	return 1
}

func tiffOrientation(b []byte) int {
	if len(b) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if b[0] == 'M' {
		order = binary.BigEndian
	}
	offset := uint64(order.Uint32(b[4:]))
	if offset+2 > uint64(len(b)) {
		return 1
	}
	b = b[offset:]
	count := int(order.Uint16(b))
	for b = b[2:]; count > 0 && len(b) >= 12; count-- {
		if order.Uint16(b) == 0x0112 {
			if v := int(order.Uint16(b[8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
		b = b[12:]
	}
	return 1
}
