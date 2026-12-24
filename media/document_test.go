package media

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

// classicPDF builds a two-page PDF with a cross-reference table. Both pages
// show the same content stream.
func classicPDF(content, trailer string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	var offsets []int
	for i, body := range []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Contents 5 0 R /Resources << /Font << /F1 6 0 R >> >> >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Contents 5 0 R /Resources << /Font << /F1 6 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	} {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := b.Len()
	b.WriteString("xref\n0 7\n0000000000 65535 f \n")
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size 7 /Root 1 0 R %s>>\nstartxref\n%d\n%%%%EOF\n", trailer, xref)
	return b.Bytes()
}

// compressedPDF keeps the catalog and page tree in an object stream, as PDF 1.5
// writers do. The cross-reference data itself is omitted.
func compressedPDF(t testing.TB) []byte {
	t.Helper()
	catalog, pages := "<< /Type /Catalog /Pages 2 0 R >> ", "<< /Type /Pages /Count 7 >>"
	header := fmt.Sprintf("1 0 2 %d ", len(catalog))
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	fmt.Fprint(w, header, catalog, pages)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return fmt.Appendf(nil, "%%PDF-1.5\n9 0 obj\n<< /Type /ObjStm /N 2 /First %d /Filter /FlateDecode /Length %d >>\nstream\r\n%s\nendstream\nendobj\n"+
		"10 0 obj\n<< /Type /XRef /Root 1 0 R >>\nstream\n\nendstream\nendobj\nstartxref\n0\n%%%%EOF", len(header), z.Len(), z.Bytes())
}

func TestParsePDF(t *testing.T) {
	const content = "BT /F1 24 Tf 20 100 Td (Hi) Tj ET"
	classic := classicPDF(content, "")
	updated := append(bytes.Clone(classic), "2 0 obj\n<< /Type /Pages /Count 5 >>\nendobj\ntrailer\n<< /Root 1 0 R >>\n%%EOF"...)
	for _, tc := range []struct {
		name      string
		data      []byte
		pages     int
		encrypted bool
	}{
		{"classic", classic, 2, false},
		{"object stream", compressedPDF(t), 7, false},
		{"incremental update", updated, 5, false},
		{"endobj inside stream", classicPDF("endobj 2 0 obj << /Count 99 >>", ""), 2, false},
		{"encrypted", classicPDF(content, "/Encrypt 8 0 R "), 2, true},
		{"no page tree", []byte("%PDF-1.4\n%%EOF"), 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := mustParse(t, tc.data).Info()
			if i.Kind != KindDocument || i.MIMEType != PDF || i.Pages != tc.pages || i.Encrypted != tc.encrypted {
				t.Fatalf("got %+v", i)
			}
		})
	}
}

// officeFile builds a minimal package around one main part.
func officeFile(t testing.TB, contentType, main string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, f := range [][2]string{
		{"[Content_Types].xml", `<Types><Override PartName="/x/main.xml" ContentType="` + contentType + `"/></Types>`},
		{"_rels/.rels", `<Relationships><Relationship Id="r1" Type="http://x/relationships/officeDocument" Target="x/main.xml"/></Relationships>`},
		{"x/main.xml", main},
	} {
		p, err := w.Create(f[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Write([]byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestParseOffice(t *testing.T) {
	for _, tc := range []struct {
		name, mime string
		data       []byte
		pages      int
	}{
		{"docx", DOCX, fixture(t, "sample.docx"), 0},
		{"pptx", PPTX, fixture(t, "sample.pptx"), 2},
		{"xlsx", XLSX, officeFile(t, XLSX+".main+xml", "<workbook/>"), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if i := mustParse(t, tc.data).Info(); i.Kind != KindDocument || i.MIMEType != tc.mime || i.Pages != tc.pages {
				t.Fatalf("got %+v", i)
			}
		})
	}
	var plainZip bytes.Buffer
	w := zip.NewWriter(&plainZip)
	w.Create("a.txt")
	w.Close()
	for name, data := range map[string][]byte{
		"plain zip":     plainZip.Bytes(),
		"macro-enabled": officeFile(t, "application/vnd.ms-word.document.macroEnabled.main+xml", "<document/>"),
	} {
		if _, err := Parse(data); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestParseText(t *testing.T) {
	for _, tc := range []struct{ name, data, file, want string }{
		{"plain", "hello", "", Text},
		{"plain name", "hello", "a.txt", Text},
		{"markdown", "# hello", "README.MD", Markdown},
		{"markdown unnamed", "# hello", "", Text},
		{"markdown starting with a tag", "<h1>hello</h1>", "a.md", Markdown},
		{"csv", "a,b\n1,2", "dir/a.csv", CSV},
		{"html", "<!DOCTYPE html><p>hi", "", HTML},
		{"html named txt", "<html><script>alert(1)</script>", "a.txt", HTML},
		{"utf-8 bom", "\xef\xbb\xbfhello", "", Text},
		{"utf-16", "\xff\xfeh\x00i\x00", "", Text},
		{"text with ftyp", "the ftyp box of a file", "", Text},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := ParseNamed([]byte(tc.data), tc.file)
			if err != nil {
				t.Fatal(err)
			}
			if i := m.Info(); i.Kind != KindText || i.MIMEType != tc.want {
				t.Fatalf("got %+v, want %s", i, tc.want)
			}
		})
	}
	m, err := ParseNamed(fixture(t, "red.png"), "a.md")
	if err != nil || m.Info().MIMEType != PNG {
		t.Fatalf("a name must not override the content: %+v, %v", m, err)
	}
}

func TestLoadTextHints(t *testing.T) {
	l := new(Loader)
	for ref, want := range map[string]string{
		"data:text/markdown,%23%20hi":                      Markdown,
		"data:text/markdown;charset=utf-8;base64,IyBoaQ==": Markdown,
		"data:,hi":          Text,
		"data:image/png,hi": Text,
	} {
		m, err := l.Load(t.Context(), ref)
		if err != nil || m.Info().MIMEType != want {
			t.Errorf("%s: got %+v, %v", ref, m, err)
		}
	}
	m, err := l.ReadNamed(strings.NewReader("a,b"), "upload.csv")
	if err != nil || m.Info().MIMEType != CSV {
		t.Fatalf("got %+v, %v", m, err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", r.URL.Query().Get("type"))
		w.Write([]byte("# hi"))
	}))
	defer srv.Close()
	l.Client = srv.Client()
	for path, want := range map[string]string{
		"/a?type=text/markdown%3Bcharset=utf-8": Markdown,
		"/a.md?type=text/plain":                 Markdown,
		"/a.md?type=text/csv":                   CSV,
		"/a?type=text/plain":                    Text,
	} {
		m, err := l.Load(t.Context(), srv.URL+path)
		if err != nil || m.Info().MIMEType != want {
			t.Errorf("%s: got %+v, %v", path, m, err)
		}
	}
}

func TestExtractText(t *testing.T) {
	const body = `<document xmlns:w="w"><w:body>
		<w:p><w:pPr><w:tabs><w:tab/></w:tabs></w:pPr><w:r><w:t>a</w:t><w:tab/><w:t>b</w:t><w:br/><w:t>c</w:t><w:delText>gone</w:delText></w:r></w:p>
		<w:tbl><w:tr><w:tc><w:p><w:r><w:t>1</w:t></w:r></w:p><w:p><w:r><w:t>2</w:t></w:r></w:p></w:tc><w:tc><w:p/></w:tc><w:tc><w:p><w:r><w:t>3</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
		<w:p><AlternateContent><Choice><w:t>x</w:t></Choice><Fallback><w:t>x</w:t></Fallback></AlternateContent></w:p>
	</w:body></document>`
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"text", []byte("\xef\xbb\xbfa\r\nb"), "a\nb"},
		{"utf-16le", []byte("\xff\xfeh\x00\xe9\x00"), "hé"},
		{"utf-16be", []byte("\xfe\xff\x00h\x00\xe9"), "hé"},
		{"docx structure", officeFile(t, DOCX+".main+xml", body), "a\tb\nc\n1 2\t\t3\nx\n"},
		{"docx", fixture(t, "sample.docx"), "Title one\nHello world, café.\nName\tQty\nBolt\t4\nNut\t7\nTitle two\nSecond slide.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractText(t.Context(), mustParse(t, tc.data), TextOptions{})
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v\nwant %q", got, err, tc.want)
			}
		})
	}

	got, err := ExtractText(t.Context(), mustParse(t, fixture(t, "sample.pptx")), TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	slides := strings.Split(got, "\f")
	if len(slides) != 2 || !strings.Contains(slides[0], "Bolt\t4\n") || !strings.Contains(slides[1], "Second slide.") {
		t.Fatalf("got %q", got)
	}

	for _, data := range [][]byte{[]byte("too long"), fixture(t, "sample.docx")} {
		if _, err := ExtractText(t.Context(), mustParse(t, data), TextOptions{MaxBytes: 5}); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("got %v", err)
		}
	}
	for _, data := range [][]byte{fixture(t, "red.png"), officeFile(t, XLSX+".main+xml", "<workbook/>")} {
		if _, err := ExtractText(t.Context(), mustParse(t, data), TextOptions{}); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("got %v", err)
		}
	}
}

// The inflate limit covers all parts together, so that many slides cannot
// multiply it.
func TestOfficeInflateLimit(t *testing.T) {
	o, err := openOffice(officeFile(t, DOCX+".main+xml", "<document>"+strings.Repeat(" ", 6000)+"</document>"))
	if err != nil {
		t.Fatal(err)
	}
	if o.left >= maxInflated || o.left < maxInflated-10000 {
		t.Fatalf("budget not charged correctly: %d", o.left)
	}
	o.left = 10000
	w := &officeWriter{limit: 100}
	if err := o.decode(o.main, w.read); err != nil {
		t.Fatal(err)
	}
	if err := o.decode(o.main, w.read); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
}

func TestExtractTextPDF(t *testing.T) {
	m := mustParse(t, classicPDF("BT /F1 24 Tf 20 100 Td (Hello PDF) Tj ET", ""))
	if _, err := ExtractText(t.Context(), m, TextOptions{PDFToTextPath: "no-such-tool"}); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext is not installed")
	}
	got, err := ExtractText(t.Context(), m, TextOptions{})
	if err != nil || strings.Count(got, "Hello PDF") != 2 || strings.Count(got, "\f") != 2 {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := ExtractText(t.Context(), m, TextOptions{MaxBytes: 5}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
	// A valid encryption dictionary whose password check cannot succeed.
	zero := strings.Repeat("00", 32)
	locked := classicPDF("BT ET", "/ID [<00> <00>] /Encrypt << /Filter /Standard /V 1 /R 2 /P -4 /O <"+zero+"> /U <"+zero+"> >> ")
	if _, err := ExtractText(t.Context(), mustParse(t, locked), TextOptions{}); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("got %v", err)
	}
	if _, err := ExtractText(t.Context(), mustParse(t, []byte("%PDF-1.4\n%%EOF")), TextOptions{}); !errors.Is(err, ErrMalformed) {
		t.Fatalf("got %v", err)
	}
}
