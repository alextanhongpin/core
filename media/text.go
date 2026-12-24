package media

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	bomUTF8    = "\xef\xbb\xbf"
	bomUTF16LE = "\xff\xfe"
	bomUTF16BE = "\xfe\xff"
)

// DefaultMaxTextBytes is the output limit when [TextOptions.MaxBytes] is not
// positive.
const DefaultMaxTextBytes = 10 << 20

// parseText accepts UTF-8, or UTF-16 with a byte order mark, without control
// characters. hint is a MIME type that selects the text format.
func parseText(data []byte, hint string) (Info, error) {
	text, ok := decodeText(data)
	if !ok || text == "" || strings.HasPrefix(text, `{\rtf`) {
		return Info{}, ErrUnsupported
	}
	for i := range len(text) {
		if c := text[i]; c < ' ' && (c < '\t' || c > '\r') || c == 0x7f {
			return Info{}, ErrUnsupported
		}
	}
	if hint == "" {
		hint = Text
		if sniffed := http.DetectContentType([]byte(text[:min(len(text), 512)])); strings.HasPrefix(sniffed, HTML) {
			hint = HTML
		}
	}
	return Info{Kind: KindText, MIMEType: hint}, nil
}

// decodeText converts data to UTF-8 without a byte order mark.
func decodeText(data []byte) (string, bool) {
	var order binary.ByteOrder
	switch {
	case hasPrefix(data, bomUTF16LE):
		order = binary.LittleEndian
	case hasPrefix(data, bomUTF16BE):
		order = binary.BigEndian
	default:
		data = bytes.TrimPrefix(data, []byte(bomUTF8))
		return string(data), utf8.Valid(data)
	}
	data = data[2:]
	if len(data)%2 != 0 {
		return "", false
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = order.Uint16(data[2*i:])
	}
	return string(utf16.Decode(units)), true
}

// textHintFromName returns the text MIME type for a file name, or "" if the
// extension does not name a specific text format.
func textHintFromName(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown":
		return Markdown
	case ".csv":
		return CSV
	case ".html", ".htm":
		return HTML
	}
	return ""
}

// textHintFromType is like textHintFromName for a declared content type.
func textHintFromType(contentType string) string {
	t, _, _ := mime.ParseMediaType(contentType) // lower-cases t
	switch t {
	case Markdown, "text/x-markdown":
		return Markdown
	case CSV, HTML:
		return t
	}
	return "" // text/plain is too generic to trust
}

// TextOptions configures [ExtractText]. Zero fields use the defaults.
type TextOptions struct {
	// MaxBytes limits the extracted text; see [DefaultMaxTextBytes].
	MaxBytes int64
	// PDFToTextPath is Poppler's pdftotext executable. Default "pdftotext",
	// found in PATH.
	PDFToTextPath string
}

// ExtractText returns the text of a document or text file as UTF-8 with "\n"
// line endings.
//
//   - Text formats, including Markdown and HTML, are returned with their markup.
//   - DOCX and PPTX yield body text only: no headers, footnotes, comments or
//     speaker notes. Table cells are separated by tabs, and slides by form
//     feeds ("\f").
//   - PDF runs pdftotext, which must be installed; if it is missing the error
//     matches [exec.ErrNotFound]. Pages end with a form feed. Scanned pages
//     yield no text, since there is no OCR.
//
// It returns [ErrUnsupported] for XLSX, images and audio, [ErrEncrypted] for a
// PDF that needs a password, and [ErrTooLarge] if the text exceeds MaxBytes.
func ExtractText(ctx context.Context, m *Media, opts TextOptions) (string, error) {
	limit := opts.MaxBytes
	if limit <= 0 {
		limit = DefaultMaxTextBytes
	}
	var (
		text string
		err  error
	)
	switch {
	case m.info.Kind == KindText:
		text, _ = decodeText(m.data) // validated by Parse
	case m.info.MIMEType == PDF:
		text, err = pdfText(ctx, m, cmp.Or(opts.PDFToTextPath, "pdftotext"), limit)
	case m.info.MIMEType == DOCX, m.info.MIMEType == PPTX:
		text, err = officeText(ctx, m, limit)
	default:
		err = fmt.Errorf("%w: cannot extract text from %s", ErrUnsupported, m.info.MIMEType)
	}
	if err != nil {
		return "", err
	}
	if int64(len(text)) > limit {
		return "", textTooLarge(limit)
	}
	return strings.ReplaceAll(text, "\r\n", "\n"), nil
}

func textTooLarge(limit int64) error {
	return fmt.Errorf("%w: text exceeds %d bytes", ErrTooLarge, limit)
}

func pdfText(ctx context.Context, m *Media, tool string, limit int64) (string, error) {
	var out bytes.Buffer
	err := runTool(ctx, m.Reader(), &out, limit, tool, "-enc", "UTF-8", "-", "-")
	if err == nil {
		return out.String(), nil
	}
	if te, ok := errors.AsType[*toolError](err); ok {
		if strings.Contains(te.stderr, "Incorrect password") {
			return "", ErrEncrypted
		}
		return "", fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if errors.Is(err, errOutputLimit) {
		return "", textTooLarge(limit)
	}
	return "", fmt.Errorf("media: extract text: %w", err)
}

func officeText(ctx context.Context, m *Media, limit int64) (string, error) {
	o, err := openOffice(m.data)
	if err != nil {
		return "", err
	}
	parts := []string{o.main}
	if o.mime == PPTX {
		if parts, err = o.slides(); err != nil {
			return "", err
		}
	}
	w := &officeWriter{limit: limit}
	for i, name := range parts {
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("media: extract text: %w", err)
		}
		if i > 0 {
			w.buf = append(w.buf, '\f')
		}
		if err := o.decode(name, w.read); err != nil {
			return "", err
		}
	}
	return string(w.buf), nil
}

// officeWriter collects text from WordprocessingML and DrawingML, which use
// the same local names for paragraphs, runs and tables.
type officeWriter struct {
	buf   []byte
	limit int64
}

func (w *officeWriter) read(d *xml.Decoder) error {
	var (
		inText bool
		cells  int  // depth of nested table cells
		gap    bool // a paragraph ended inside the current cell
	)
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "pPr", "rPr", "Fallback":
				// Properties define tab stops with the same element as a tab
				// character. Fallback repeats the content next to it.
				if err := d.Skip(); err != nil {
					return err
				}
			case "t":
				inText = true
			case "tab":
				w.buf = append(w.buf, '\t')
			case "br", "cr":
				w.buf = append(w.buf, '\n')
			case "tc":
				cells++
				gap = false
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if cells > 0 {
					gap = true // keep a row on one line
				} else {
					w.buf = append(w.buf, '\n')
				}
			case "tc":
				cells--
				gap = false
				w.buf = append(w.buf, '\t')
			case "tr":
				w.buf = append(bytes.TrimSuffix(w.buf, []byte("\t")), '\n')
			}
		case xml.CharData:
			if !inText {
				continue
			}
			if gap {
				w.buf = append(w.buf, ' ')
				gap = false
			}
			w.buf = append(w.buf, t...)
		}
		if int64(len(w.buf)) > w.limit {
			return textTooLarge(w.limit)
		}
	}
}
