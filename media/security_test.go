package media

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"runtime"
	"testing"
)

// Regression: the header of a compressed object stream was split into fields
// in one go. A 64 KiB PDF could make that slice take hundreds of megabytes.
func TestParsePDFObjectStreamHeader(t *testing.T) {
	const size = 60 << 20
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	line := bytes.Repeat([]byte("1 "), 512<<10)
	for range size / len(line) {
		if _, err := w.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	pdf := fmt.Appendf(nil, "%%PDF-1.5\n9 0 obj\n<< /Type /ObjStm /N 99999999 /First %d >>\nstream\n%s\nendstream\nendobj\ntrailer\n<< /Root 1 0 R >>\n%%%%EOF", size, z.Bytes())

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	mustParse(t, pdf)
	runtime.ReadMemStats(&after)
	// Reading 60 MiB with a growing buffer allocates a few times that size.
	if got := (after.TotalAlloc - before.TotalAlloc) >> 20; got > 600 {
		t.Fatalf("allocated %d MiB for a %d KiB file", got, len(pdf)>>10)
	} else {
		t.Logf("allocated %d MiB for a %d KiB file", got, len(pdf)>>10)
	}
}

// Regression: the number of objects taken from object streams was unlimited.
func TestPDFObjectLimit(t *testing.T) {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	first := 0
	for i := range maxPDFObjects + 1000 {
		n, err := fmt.Fprintf(w, "%d 0 ", i)
		if err != nil {
			t.Fatal(err)
		}
		first += n
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	objects := make(map[int][]byte)
	pdfObjectStream(objects, fmt.Appendf(nil, "/N %d /First %d", maxPDFObjects+1000, first), z.Bytes(), maxInflated)
	if len(objects) != maxPDFObjects {
		t.Fatalf("got %d objects, want %d", len(objects), maxPDFObjects)
	}
}
