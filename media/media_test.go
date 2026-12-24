package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const (
	webpLossy    = "UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA"
	webpLossless = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="
)

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func unbase64(t testing.TB, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustParse(t testing.TB, b []byte) *Media {
	t.Helper()
	m, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestParseImage(t *testing.T) {
	for _, tc := range []struct {
		name, mime string
		data       []byte
		w, h       int
	}{
		{"png", PNG, fixture(t, "red.png"), 31, 17},
		{"jpeg", JPEG, fixture(t, "red.jpg"), 31, 17},
		{"gif", GIF, fixture(t, "red.gif"), 31, 17},
		{"webp lossy", WebP, unbase64(t, webpLossy), 1, 1},
		{"webp lossless", WebP, unbase64(t, webpLossless), 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := Info{Kind: KindImage, MIMEType: tc.mime, Size: int64(len(tc.data)), Width: tc.w, Height: tc.h}
			if got := mustParse(t, tc.data).Info(); got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestParseAudio(t *testing.T) {
	const half = 500 * time.Millisecond
	id3 := "ID3\x04\x00\x00\x00\x00\x01\x00" + strings.Repeat("\x00", 128)
	mp3 := fixture(t, "tone.mp3")
	for _, tc := range []struct {
		name, mime     string
		data           []byte
		rate, channels int
		duration       time.Duration
	}{
		{"wav", WAV, fixture(t, "tone.wav"), 8000, 1, half},
		{"mp3", MP3, mp3, 44100, 1, half},
		{"mp3 with extra ID3", MP3, append([]byte(id3), mp3...), 44100, 1, half},
		{"mp3 with junk inside", MP3, append(append(bytes.Clone(mp3), "junk junk"...), mp3[45:]...), 44100, 1, 1150 * time.Millisecond},
		{"aac", AAC, fixture(t, "tone.aac"), 44100, 1, half},
		{"flac", FLAC, fixture(t, "tone.flac"), 44100, 2, half},
		{"m4a", MP4, fixture(t, "tone.m4a"), 44100, 1, half},
		{"fragmented m4a", MP4, fixture(t, "fragmented.m4a"), 44100, 1, 0},
		{"opus", Ogg, fixture(t, "opus.ogg"), 48000, 1, half},
		{"vorbis", Ogg, fixture(t, "vorbis.ogg"), 44100, 2, half},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mustParse(t, tc.data).Info()
			if got.Kind != KindAudio || got.MIMEType != tc.mime || got.SampleRate != tc.rate || got.Channels != tc.channels {
				t.Fatalf("got %+v", got)
			}
			// Encoder delay and padding add up to a few frames.
			if d := (got.Duration - tc.duration).Abs(); d > 110*time.Millisecond {
				t.Fatalf("duration %s, want about %s", got.Duration, tc.duration)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	webpX := func(w byte) []byte {
		// A VP8X canvas of w x 1 in front of a 1 x 1 image.
		b := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00"), w-1, 0, 0, 0, 0, 0)
		return append(b, unbase64(t, webpLossless)[12:]...)
	}
	mustParse(t, webpX(1))
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, ErrUnsupported},
		{"binary", []byte("text\x00with a zero byte"), ErrUnsupported},
		{"latin-1", []byte("caf\xe9"), ErrUnsupported},
		{"escape codes", []byte("\x1b[31mred"), ErrUnsupported},
		{"rtf", []byte(`{\rtf1 hi}`), ErrUnsupported},
		{"legacy doc", []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1 rest"), ErrUnsupported},
		{"truncated pdf", []byte("%PDF-1.7\n1 0 obj"), ErrMalformed},
		{"truncated docx", fixture(t, "sample.docx")[:5000], ErrMalformed},
		{"video", fixture(t, "video.mp4"), ErrUnsupported},
		{"heic", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00heic"), ErrUnsupported},
		{"truncated png", fixture(t, "red.png")[:12], ErrMalformed},
		{"truncated jpeg", fixture(t, "red.jpg")[:12], ErrMalformed},
		{"truncated flac", fixture(t, "tone.flac")[:20], ErrMalformed},
		{"truncated ogg", fixture(t, "opus.ogg")[:1000], ErrMalformed},
		{"truncated m4a", fixture(t, "tone.m4a")[:1000], ErrMalformed},
		{"wav without data", fixture(t, "tone.wav")[:36], ErrMalformed},
		{"webp canvas mismatch", webpX(2), ErrMalformed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(tc.data); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		f.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			f.Add(fixture(f, e.Name()))
		}
	}
	f.Add(unbase64(f, webpLossy))
	f.Add(unbase64(f, webpLossless))
	f.Add(classicPDF("BT (hi) Tj ET", ""))
	f.Add(compressedPDF(f))
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := Parse(b)
		if err != nil {
			if !errors.Is(err, ErrMalformed) && !errors.Is(err, ErrUnsupported) {
				t.Fatalf("unclassified error: %v", err)
			}
			return
		}
		info := m.Info()
		switch info.Kind {
		case KindImage:
			if info.Width <= 0 || info.Height <= 0 {
				t.Fatalf("bad dimensions: %+v", info)
			}
			if _, err := NormalizeImage(m, ImageOptions{MaxWidth: 8, MaxHeight: 8, MaxPixels: 1 << 16}); err != nil &&
				!errors.Is(err, ErrMalformed) && !errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrTooLarge) {
				t.Fatalf("unclassified error: %v", err)
			}
		case KindAudio:
			if info.SampleRate <= 0 || info.Duration < 0 {
				t.Fatalf("bad audio info: %+v", info)
			}
		case KindDocument, KindText:
			if info.Pages < 0 {
				t.Fatalf("bad document info: %+v", info)
			}
			if info.MIMEType == PDF {
				return // do not start a process per input
			}
			if _, err := ExtractText(t.Context(), m, TextOptions{}); err != nil &&
				!errors.Is(err, ErrMalformed) && !errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrTooLarge) {
				t.Fatalf("unclassified error: %v", err)
			}
		default:
			t.Fatalf("bad kind: %+v", info)
		}
	})
}

func TestPolicy(t *testing.T) {
	img := Info{Kind: KindImage, MIMEType: PNG, Width: 100, Height: 50}
	audio := Info{Kind: KindAudio, MIMEType: MP3, Duration: time.Minute}
	for _, tc := range []struct {
		name   string
		policy Policy
		info   Info
		ok     bool
	}{
		{"zero", Policy{}, img, true},
		{"exact type", Policy{Types: []string{"image/png"}}, img, true},
		{"wildcard", Policy{Types: []string{"image/*"}}, img, true},
		{"wrong kind", Policy{Types: []string{"image/*"}}, audio, false},
		{"at limits", Policy{MaxWidth: 100, MaxHeight: 50, MaxPixels: 5000}, img, true},
		{"width", Policy{MaxWidth: 99}, img, false},
		{"height", Policy{MaxHeight: 49}, img, false},
		{"pixels", Policy{MaxPixels: 4999}, img, false},
		{"duration", Policy{MaxDuration: time.Second}, audio, false},
		{"at duration", Policy{MaxDuration: time.Minute}, audio, true},
		{"pages", Policy{MaxPages: 2}, Info{Kind: KindDocument, MIMEType: PDF, Pages: 3}, false},
		{"at pages", Policy{MaxPages: 3}, Info{Kind: KindDocument, MIMEType: PDF, Pages: 3}, true},
		{"unknown pages", Policy{MaxPages: 3}, Info{Kind: KindDocument, MIMEType: PDF}, false},
		{"docx has no pages", Policy{MaxPages: 3}, Info{Kind: KindDocument, MIMEType: DOCX}, true},
		{"document wildcard", Policy{Types: []string{"document/*"}}, Info{Kind: KindDocument, MIMEType: PDF}, true},
		{"unknown duration", Policy{MaxDuration: time.Minute}, Info{Kind: KindAudio, MIMEType: MP4}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.policy.Validate(tc.info)
			if (err == nil) != tc.ok || err != nil && !errors.Is(err, ErrRejected) {
				t.Fatalf("got %v, want ok=%v", err, tc.ok)
			}
		})
	}
}

func TestLoadData(t *testing.T) {
	raw := fixture(t, "red.png")
	b64 := base64.StdEncoding.EncodeToString(raw)
	for name, ref := range map[string]string{
		"base64":          "data:image/png;base64," + b64,
		"no padding":      "data:image/png;base64," + strings.TrimRight(b64, "="),
		"uppercase":       "DATA:image/png;BASE64," + b64,
		"parameters":      "data:image/png;name=a.png;base64," + b64,
		"wrong type":      "data:text/plain;base64," + b64,
		"percent-encoded": "data:image/png," + url.PathEscape(string(raw)),
		"escaped base64":  "data:image/png;base64," + url.QueryEscape(b64),
		"round trip":      mustParse(t, raw).DataURI(),
	} {
		t.Run(name, func(t *testing.T) {
			// The exact size must be accepted.
			m, err := (&Loader{MaxBytes: int64(len(raw))}).Load(t.Context(), ref)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(m.Bytes(), raw) {
				t.Fatal("contents differ")
			}
		})
	}
	for ref, want := range map[string]error{
		"data:image/png;base64":             ErrInvalidRef,
		"data:image/png;base64,!!!":         ErrInvalidRef,
		"data:image/png,%zz":                ErrInvalidRef,
		"file:///etc/passwd":                ErrInvalidRef,
		"/etc/passwd":                       ErrInvalidRef,
		"http://":                           ErrInvalidRef,
		"":                                  ErrInvalidRef,
		"data:image/png;base64," + b64:      ErrTooLarge,
		"data:," + strings.Repeat("a", 999): ErrTooLarge,
	} {
		if _, err := (&Loader{MaxBytes: 50}).Load(t.Context(), ref); !errors.Is(err, want) {
			t.Errorf("%.30s: got %v, want %v", ref, err, want)
		}
	}
}

func TestReadFile(t *testing.T) {
	l := &Loader{MaxBytes: math.MaxInt64, Policy: Policy{Types: []string{"image/*"}}}
	if _, err := l.ReadFile(os.DirFS("testdata"), "red.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ReadFile(os.DirFS("testdata"), "tone.mp3"); !errors.Is(err, ErrRejected) {
		t.Fatalf("got %v", err)
	}
	if _, err := l.ReadFile(os.DirFS("testdata"), "missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("got %v", err)
	}
}

func TestLoadHTTP(t *testing.T) {
	raw := fixture(t, "red.png")
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) { w.Write(raw) })
	mux.HandleFunc("/chunked", func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush() // no Content-Length
		w.Write(raw)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	l := &Loader{Client: srv.Client()}
	m, err := l.Load(t.Context(), srv.URL+"/ok")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(m.Bytes(), raw) {
		t.Fatal("contents differ")
	}
	_, err = l.Load(t.Context(), srv.URL+"/missing")
	if se, ok := errors.AsType[*StatusError](err); !ok || se.Code != http.StatusNotFound {
		t.Fatalf("got %v", err)
	}
	l.MaxBytes = 10
	for _, path := range []string{"/ok", "/chunked"} {
		if _, err := l.Load(t.Context(), srv.URL+path); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("%s: got %v", path, err)
		}
	}

	// The default client must refuse the loopback server and not leak the URL.
	_, err = new(Loader).Load(t.Context(), srv.URL+"/ok?signature=secret")
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("error leaks the URL or address: %v", err)
	}
}

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700:4700::1111": true, "::ffff:8.8.8.8": true,
		"127.0.0.1": false, "::1": false, "10.0.0.1": false, "192.168.1.1": false,
		"172.16.0.1": false, "169.254.169.254": false, "::ffff:169.254.169.254": false,
		"100.64.0.1": false, "0.0.0.0": false, "0.1.2.3": false, "::": false,
		"fe80::1%en0": false, "fd00:ec2::254": false, "64:ff9b::a9fe:a9fe": false,
		"2002:7f00:1::": false, "224.0.0.1": false, "255.255.255.255": false,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: got %v, want %v", addr, got, want)
		}
	}
}

func TestCheckRedirect(t *testing.T) {
	secure := httptest.NewRequest("GET", "https://example.com", nil)
	plain := httptest.NewRequest("GET", "http://example.com", nil)
	if err := checkRedirect(secure, []*http.Request{plain}); err != nil {
		t.Fatal(err)
	}
	if err := checkRedirect(plain, []*http.Request{secure}); err == nil {
		t.Fatal("downgrade allowed")
	}
	via := []*http.Request{secure, secure, secure, secure, secure}
	if err := checkRedirect(secure, via); err != nil {
		t.Fatal(err)
	}
	if err := checkRedirect(secure, append(via, secure)); err == nil {
		t.Fatal("sixth redirect allowed")
	}
}

func encodePNG(t testing.TB, img image.Image) *Media {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return mustParse(t, buf.Bytes())
}

func TestNormalizeImageSize(t *testing.T) {
	src := encodePNG(t, image.NewGray(image.Rect(0, 0, 400, 200)))
	for _, tc := range []struct{ maxW, maxH, w, h int }{
		{0, 0, 400, 200},
		{100, 0, 100, 50},
		{0, 100, 200, 100},
		{100, 100, 100, 50},
		{300, 50, 100, 50},
		{1000, 1000, 400, 200}, // never enlarged
		{1, 0, 1, 1},
	} {
		m, err := NormalizeImage(src, ImageOptions{MaxWidth: tc.maxW, MaxHeight: tc.maxH})
		if err != nil {
			t.Fatal(err)
		}
		if i := m.Info(); i.Width != tc.w || i.Height != tc.h || i.MIMEType != JPEG {
			t.Errorf("%+v: got %+v", tc, i)
		}
	}
	if _, err := NormalizeImage(src, ImageOptions{MaxPixels: 400*200 - 1}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
}

func TestNormalizeImageFormats(t *testing.T) {
	for name, data := range map[string][]byte{
		"png": fixture(t, "red.png"), "jpeg": fixture(t, "red.jpg"), "gif": fixture(t, "red.gif"),
		"webp lossy": unbase64(t, webpLossy), "webp lossless": unbase64(t, webpLossless),
	} {
		for _, mime := range []string{JPEG, PNG} {
			m, err := NormalizeImage(mustParse(t, data), ImageOptions{MIMEType: mime})
			if err != nil || m.Info().MIMEType != mime {
				t.Errorf("%s to %s: %v", name, mime, err)
			}
		}
	}
	if _, err := NormalizeImage(mustParse(t, fixture(t, "red.png")), ImageOptions{MIMEType: WebP}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
	if _, err := NormalizeImage(mustParse(t, fixture(t, "tone.wav")), ImageOptions{}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestNormalizeImageTransparency(t *testing.T) {
	src := encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 8, 8))) // fully transparent
	m, err := NormalizeImage(src, ImageOptions{MaxWidth: 4})
	if err != nil || m.Info().MIMEType != PNG {
		t.Fatalf("got %+v, %v", m, err)
	}
	m, err = NormalizeImage(src, ImageOptions{MIMEType: JPEG})
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(m.Reader())
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, _ := img.At(4, 4).RGBA(); r < 0xf000 {
		t.Fatalf("background is not white: %x", r)
	}
}

// Store an image whose upright form has a white top-left quadrant, for each
// orientation, and check that it is restored.
func TestNormalizeImageOrientation(t *testing.T) {
	// The stored corner that must be displayed top-left.
	corners := map[int]image.Point{
		1: {0, 0}, 2: {1, 0}, 3: {1, 1}, 4: {0, 1},
		5: {0, 0}, 6: {0, 1}, 7: {1, 1}, 8: {1, 0},
	}
	for o, c := range corners {
		img := image.NewGray(image.Rect(0, 0, 64, 32))
		for y := range 16 {
			for x := range 32 {
				img.SetGray(c.X*32+x, c.Y*16+y, color.Gray{Y: 255})
			}
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			t.Fatal(err)
		}
		tiff := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00")
		tiff[19] = byte(o)
		app1 := append([]byte("\xff\xe1\x00\x00Exif\x00\x00"), tiff...)
		binary.BigEndian.PutUint16(app1[2:], uint16(len(app1)-2))
		data := append(append([]byte("\xff\xd8"), app1...), buf.Bytes()[2:]...)

		wantW, wantH := 32, 16
		if o >= 5 {
			wantW, wantH = 16, 32
		}
		m, err := NormalizeImage(mustParse(t, data), ImageOptions{MaxWidth: wantW, MIMEType: PNG})
		if err != nil {
			t.Fatal(err)
		}
		if i := m.Info(); i.Width != wantW || i.Height != wantH {
			t.Fatalf("orientation %d: got %dx%d", o, i.Width, i.Height)
		}
		out, err := png.Decode(m.Reader())
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []image.Point{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
			r, _, _, _ := out.At(wantW/4+p.X*wantW/2, wantH/4+p.Y*wantH/2).RGBA()
			if white := r > 0x8000; white != (p == image.Point{}) {
				t.Errorf("orientation %d: quadrant %v white=%v", o, p, white)
			}
		}
		if bytes.Contains(m.Bytes(), []byte("Exif")) {
			t.Error("metadata kept")
		}
	}
}

func TestNormalizeAudio(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	for _, name := range []string{"tone.wav", "tone.mp3", "tone.aac", "tone.flac", "tone.m4a", "fragmented.m4a", "opus.ogg", "vorbis.ogg"} {
		t.Run(name, func(t *testing.T) {
			m, err := NormalizeAudio(t.Context(), mustParse(t, fixture(t, name)), AudioOptions{})
			if err != nil {
				t.Fatal(err)
			}
			i := m.Info()
			if i.MIMEType != WAV || i.SampleRate != 16000 || i.Channels != 1 || (i.Duration-500*time.Millisecond).Abs() > 110*time.Millisecond {
				t.Fatalf("got %+v", i)
			}
		})
	}
	src := mustParse(t, fixture(t, "tone.mp3"))
	m, err := NormalizeAudio(t.Context(), src, AudioOptions{SampleRate: 48000, Channels: 2})
	if err != nil || m.Info().SampleRate != 48000 || m.Info().Channels != 2 {
		t.Fatalf("got %+v, %v", m, err)
	}
	if _, err := NormalizeAudio(t.Context(), src, AudioOptions{MaxDuration: 100 * time.Millisecond}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NormalizeAudio(ctx, src, AudioOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestNormalizeAudioErrors(t *testing.T) {
	src := mustParse(t, fixture(t, "tone.mp3"))
	if _, err := NormalizeAudio(t.Context(), src, AudioOptions{FFmpegPath: "no-such-ffmpeg"}); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err := NormalizeAudio(t.Context(), src, AudioOptions{Channels: 3}); err == nil {
		t.Fatal("invalid options accepted")
	}
	if _, err := NormalizeAudio(t.Context(), mustParse(t, fixture(t, "red.png")), AudioOptions{}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}
