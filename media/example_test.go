package media_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/alextanhongpin/core/media"
)

// Load an image, check it, and shrink it to a standard format.
func Example() {
	loader := &media.Loader{
		MaxBytes: 5 << 20,
		Policy:   media.Policy{Types: []string{"image/*"}, MaxPixels: 40_000_000},
	}
	// Load takes an http(s) URL or data URI in the same way.
	m, err := loader.ReadFile(os.DirFS("testdata"), "red.png")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(m.Info().MIMEType, m.Info().Width, m.Info().Height)

	small, err := media.NormalizeImage(m, media.ImageOptions{MaxWidth: 10, MaxHeight: 10})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(small.Info().MIMEType, small.Info().Width, small.Info().Height)
	// Output:
	// image/png 31 17
	// image/jpeg 10 5
}

func ExampleLoader_Load_rejected() {
	loader := &media.Loader{Policy: media.Policy{MaxDuration: time.Minute}}
	_, err := loader.Load(context.Background(), "http://169.254.169.254/latest/meta-data")
	fmt.Println(errors.Is(err, media.ErrBlockedAddress))
	// Output: true
}

// Accept a document upload and read its text.
func ExampleExtractText() {
	loader := &media.Loader{
		Policy: media.Policy{Types: []string{media.PDF, media.DOCX, media.Markdown}, MaxPages: 100},
	}
	// The name only tells text formats apart; the type comes from the bytes.
	m, err := loader.ReadNamed(strings.NewReader("# Hello\r\n"), "notes.md")
	if err != nil {
		log.Fatal(err)
	}
	text, err := media.ExtractText(context.Background(), m, media.TextOptions{})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s %q\n", m.Info().MIMEType, text)
	// Output: text/markdown "# Hello\n"
}
