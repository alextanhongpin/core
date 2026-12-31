package media

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"iter"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// maxInflated bounds the total decompressed size read from one document, so that
// a small file cannot expand without limit.
const maxInflated = 64 << 20

// maxPDFObjects bounds the objects taken from compressed object streams, whose
// entries can be a few bytes each.
const maxPDFObjects = 1 << 20

var (
	pdfRoot    = regexp.MustCompile(`^/Root\s+(\d+)\s+\d+\s+R`)
	pdfPages   = regexp.MustCompile(`/Pages\s+(\d+)\s+\d+\s+R`)
	pdfCount   = regexp.MustCompile(`/Count\s+(\d+)(\s+\d+\s+R)?`)
	pdfEncrypt = regexp.MustCompile(`/Encrypt(\s+\d+\s+\d+\s+R|\s*<<)`)
	pdfObjStm  = regexp.MustCompile(`/Type\s*/ObjStm`)
	pdfN       = regexp.MustCompile(`/N\s+(\d+)`)
	pdfFirst   = regexp.MustCompile(`/First\s+(\d+)`)
)

func parsePDF(data []byte) (Info, error) {
	if !bytes.Contains(data, []byte("%%EOF")) {
		return Info{}, malformed(PDF, "truncated")
	}
	return Info{
		Kind:      KindDocument,
		MIMEType:  PDF,
		Pages:     pdfPageCount(data),
		Encrypted: pdfEncrypt.Match(data),
	}, nil
}

// pdfPageCount follows trailer, catalog and page tree root to the declared
// page count. It returns 0 if any step fails, for example when the catalog is
// encrypted.
func pdfPageCount(data []byte) int {
	root := 0
	// The last trailer is the current one.
	for b := data; root == 0; {
		i := bytes.LastIndex(b, []byte("/Root"))
		if i < 0 {
			return 0
		}
		root = submatchInt(pdfRoot, data[i:min(len(data), i+64)])
		b = b[:i]
	}
	objects := pdfObjects(data)
	pages := objects[submatchInt(pdfPages, objects[root])]
	m := pdfCount.FindSubmatch(pages)
	if m == nil || m[2] != nil { // absent, or an indirect reference
		return 0
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

func submatchInt(re *regexp.Regexp, b []byte) int {
	if m := re.FindSubmatch(b); m != nil {
		n, _ := strconv.Atoi(string(m[1]))
		return n
	}
	return 0
}

// pdfObjects indexes objects by number, without their streams. It scans the
// file instead of trusting the cross-reference table, which is often damaged.
// Later definitions replace earlier ones, as in incremental updates.
func pdfObjects(data []byte) map[int][]byte {
	objects := make(map[int][]byte)
	budget := int64(maxInflated)
	for {
		i := bytes.Index(data, []byte(" obj"))
		if i < 0 {
			return objects
		}
		num, ok := pdfObjectNumber(data[:i])
		data = data[i+4:]
		if !ok {
			continue
		}
		end := bytes.Index(data, []byte("endobj"))
		if end < 0 {
			return objects
		}
		body := data[:end]
		if start := pdfStreamStart(body); start >= 0 {
			// Search from the stream: its bytes may contain "endobj".
			n := bytes.Index(data[start:], []byte("endstream"))
			if n < 0 {
				return objects
			}
			body, end = data[:start], start+n
			if pdfObjStm.Match(body) {
				budget -= pdfObjectStream(objects, body, data[start:end], budget)
			}
		}
		objects[num] = body
		data = data[end:]
	}
}

// pdfObjectNumber reads N from b, which ends in "N G".
func pdfObjectNumber(b []byte) (int, bool) {
	b = b[max(0, len(b)-24):]
	digits := func() string {
		i := len(b)
		for i > 0 && b[i-1] >= '0' && b[i-1] <= '9' {
			i--
		}
		s := string(b[i:])
		b = bytes.TrimRight(b[:i], " \r\n\t")
		return s
	}
	if digits() == "" { // generation
		return 0, false
	}
	n, err := strconv.Atoi(digits())
	return n, err == nil
}

// pdfStreamStart returns the offset after the "stream" keyword that follows
// the dictionary in an object body, or -1.
func pdfStreamStart(body []byte) int {
	const keyword = "stream"
	for from := 0; ; {
		i := bytes.Index(body[from:], []byte(keyword))
		if i < 0 {
			return -1
		}
		start := from + i
		from = start + len(keyword)
		dict := bytes.TrimRight(body[max(0, start-16):start], " \r\n\t")
		if bytes.HasSuffix(dict, []byte(">>")) && from < len(body) && (body[from] == '\n' || body[from] == '\r') {
			return from
		}
	}
}

// pdfObjectStream adds the objects packed in a compressed object stream and
// returns how many bytes it inflated.
func pdfObjectStream(objects map[int][]byte, dict, stream []byte, budget int64) int64 {
	r, err := zlib.NewReader(bytes.NewReader(bytes.TrimLeft(stream, "\r\n")))
	if err != nil {
		return 0
	}
	defer r.Close()
	// Keep what was read on error: a missing checksum is harmless.
	b, _ := io.ReadAll(io.LimitReader(r, budget))
	first := submatchInt(pdfFirst, dict)
	if first > len(b) {
		return int64(len(b))
	}
	// The header lists "number offset" pairs, relative to First.
	// Read it pair by pair: splitting it at once takes far more memory than the
	// header itself.
	next, stop := iter.Pull(bytes.FieldsSeq(b[:first]))
	defer stop()
	pair := func() (num, offset []byte, ok bool) {
		num, _ = next()
		offset, ok = next()
		return num, offset, ok
	}
	n := submatchInt(pdfN, dict)
	body := b[first:]
	number, offset, ok := pair()
	for i := 0; i < n && ok && len(objects) < maxPDFObjects; i++ {
		num, err1 := strconv.Atoi(string(number))
		start, err2 := strconv.Atoi(string(offset))
		number, offset, ok = pair()
		end := len(body)
		if i+1 < n && ok {
			if next, err := strconv.Atoi(string(offset)); err == nil {
				end = next
			}
		}
		if err1 == nil && err2 == nil && 0 <= start && start <= end && end <= len(body) {
			objects[num] = body[start:end]
		}
	}
	return int64(len(b))
}

// office is an opened Office Open XML package.
type office struct {
	parts map[string]*zip.File // by lower-case name
	mime  string
	main  string // part name of the main document
	left  int64  // remaining bytes that may be inflated
}

type officeRels struct {
	Relationship []struct {
		ID     string `xml:"Id,attr"`
		Type   string `xml:"Type,attr"`
		Target string `xml:"Target,attr"`
	}
}

// openOffice identifies a package from its declared main part, whose name is
// not fixed.
func openOffice(data []byte) (*office, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: zip: %w", ErrMalformed, err)
	}
	o := &office{parts: make(map[string]*zip.File, len(r.File)), left: maxInflated}
	for _, f := range r.File {
		name := strings.ToLower(f.Name)
		if o.parts[name] == nil {
			o.parts[name] = f
		}
	}
	const relsPart, typesPart = "_rels/.rels", "[Content_Types].xml"
	if o.find(relsPart) == nil || o.find(typesPart) == nil {
		return nil, fmt.Errorf("%w: zip archive", ErrUnsupported)
	}
	var rels officeRels
	if err := o.unmarshal(relsPart, &rels); err != nil {
		return nil, err
	}
	for _, rel := range rels.Relationship {
		if strings.HasSuffix(rel.Type, "/officeDocument") {
			o.main = resolvePart("", rel.Target)
		}
	}
	var types struct {
		Override []struct {
			PartName    string `xml:"PartName,attr"`
			ContentType string `xml:"ContentType,attr"`
		}
	}
	if err := o.unmarshal(typesPart, &types); err != nil {
		return nil, err
	}
	var contentType string
	for _, t := range types.Override {
		if strings.EqualFold(t.PartName, "/"+o.main) {
			contentType = t.ContentType
		}
	}
	// Templates and macro-enabled files have other content types.
	switch contentType {
	case DOCX + ".main+xml":
		o.mime = DOCX
	case PPTX + ".main+xml":
		o.mime = PPTX
	case XLSX + ".main+xml":
		o.mime = XLSX
	default:
		return nil, fmt.Errorf("%w: office document type %q", ErrUnsupported, contentType)
	}
	if o.find(o.main) == nil {
		return nil, malformed(o.mime, "main part is missing")
	}
	return o, nil
}

func parseOffice(data []byte) (Info, error) {
	o, err := openOffice(data)
	if err != nil {
		return Info{}, err
	}
	info := Info{Kind: KindDocument, MIMEType: o.mime}
	if o.mime == PPTX {
		slides, err := o.slides()
		if err != nil {
			return Info{}, err
		}
		info.Pages = len(slides)
	}
	return info, nil
}

// resolvePart resolves a relationship target against the directory of its
// source part.
func resolvePart(dir, target string) string {
	if !strings.HasPrefix(target, "/") {
		target = path.Join("/", dir, target)
	}
	return strings.TrimPrefix(path.Clean(target), "/")
}

// find returns a part, or nil. Part names are case-insensitive.
func (o *office) find(name string) *zip.File { return o.parts[strings.ToLower(name)] }

var errInflated = fmt.Errorf("%w: document expands beyond %d bytes", ErrTooLarge, maxInflated)

// decode opens a part as XML and passes it to fn.
func (o *office) decode(name string, fn func(*xml.Decoder) error) error {
	f := o.find(name)
	if f == nil {
		return malformed(o.mime, "missing part "+strconv.Quote(name))
	}
	r, err := f.Open()
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrMalformed, name, err)
	}
	defer r.Close()
	limited := &io.LimitedReader{R: r, N: o.left}
	err = fn(xml.NewDecoder(limited))
	o.left = limited.N
	if err != nil {
		switch {
		case o.left <= 0:
			return errInflated
		case errors.Is(err, ErrTooLarge):
			return err
		}
		return fmt.Errorf("%w: %s: %w", ErrMalformed, name, err)
	}
	return nil
}

func (o *office) unmarshal(name string, v any) error {
	return o.decode(name, func(d *xml.Decoder) error { return d.Decode(v) })
}

// slides returns the slide part names in presentation order, which can differ
// from the order of their file names.
func (o *office) slides() ([]string, error) {
	var pres struct {
		Slides []struct {
			// Also has an unprefixed "id", so match on any namespace below.
			Attrs []xml.Attr `xml:",any,attr"`
		} `xml:"sldIdLst>sldId"`
	}
	if err := o.unmarshal(o.main, &pres); err != nil {
		return nil, err
	}
	if len(pres.Slides) == 0 {
		return nil, nil
	}
	dir, file := path.Split(o.main)
	var rels officeRels
	if err := o.unmarshal(dir+"_rels/"+file+".rels", &rels); err != nil {
		return nil, err
	}
	targets := make(map[string]string, len(rels.Relationship))
	for _, rel := range rels.Relationship {
		targets[rel.ID] = resolvePart(dir, rel.Target)
	}
	names := make([]string, 0, len(pres.Slides))
	for _, s := range pres.Slides {
		var name string
		for _, a := range s.Attrs {
			if a.Name.Local == "id" && a.Name.Space != "" {
				name = targets[a.Value]
			}
		}
		if name == "" {
			return nil, malformed(o.mime, "slide without a part")
		}
		names = append(names, name)
	}
	return names, nil
}
