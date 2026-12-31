# media

Retrieve, identify, validate and standardize images, audio, documents and text,
for example before storing an upload or sending it to a multimodal model.

```sh
go get github.com/alextanhongpin/core/media
```

Requires Go 1.26+. Two functions run external programs, which must be installed:
`NormalizeAudio` needs `ffmpeg`, and `ExtractText` needs `pdftotext` (Poppler) for
PDF only. If one is missing, the error matches `exec.ErrNotFound`.

## Usage

```go
loader := &media.Loader{
	MaxBytes: 10 << 20, // default 20 MiB
	Policy: media.Policy{
		Types:       []string{"image/*", media.MP3, media.WAV},
		MaxPixels:   40_000_000,
		MaxDuration: 10 * time.Minute,
		MaxPages:    100,
	},
}

m, err := loader.Load(ctx, ref)        // http(s) URL or data URI
m, err = loader.Read(file)             // any io.Reader, such as a multipart upload
m, err = loader.ReadNamed(file, name)  // the same, using name to recognize Markdown and CSV
m, err = loader.ReadFile(fsys, "a.png") // any fs.FS

info := m.Info() // Kind, MIMEType, Size, Width, Height, Duration, Pages, ...
m.Base64()       // or m.Bytes(), m.Reader(), m.DataURI()
```

Use `media.Parse(data)` and `Policy.Validate(info)` directly if you already hold
the bytes.

## Standardizing and resizing

```go
// Upright JPEG (or PNG if transparent) of at most 1568x1568, metadata removed.
img, err := media.NormalizeImage(m, media.ImageOptions{MaxWidth: 1568, MaxHeight: 1568})

// 16 kHz mono 16-bit WAV.
wav, err := media.NormalizeAudio(ctx, m, media.AudioOptions{})
```

Resizing keeps the aspect ratio and never enlarges. Both functions return a new
`*Media` and leave the input unchanged.

## Extracting text

```go
text, err := media.ExtractText(ctx, m, media.TextOptions{}) // UTF-8, "\n" line endings
```

| Input | Result |
| --- | --- |
| Text, Markdown, HTML, CSV | The source with its markup, converted from UTF-16 if needed |
| DOCX | Body text; table cells separated by tabs |
| PPTX | Slide text in presentation order; slides separated by `\f` |
| PDF | `pdftotext` output; each page ends with `\f` |

For DOCX and PPTX, headers, footnotes, comments and speaker notes are left out. There is no OCR, so
scanned PDFs yield no text. XLSX is identified but its text is not extracted.

## Formats

| Kind | Formats |
| --- | --- |
| Image | PNG, JPEG, GIF, WebP |
| Audio | WAV, MP3, AAC (ADTS), FLAC, Ogg (Opus, Vorbis), M4A |
| Document | PDF, DOCX, PPTX, XLSX |
| Text | Plain, Markdown, HTML, CSV; UTF-8, or UTF-16 with a byte order mark |

HEIC, AVIF, video, RTF, legacy Office files (`.doc`, `.xls`, `.ppt`), and
macro-enabled or password-protected Office files return `ErrUnsupported`. SVG,
JSON and other text without a type of its own is `text/plain`.

## Errors and pitfalls

Match errors with `errors.Is`: `ErrUnsupported`, `ErrMalformed`, `ErrTooLarge`,
`ErrRejected` (policy), `ErrInvalidRef`, `ErrBlockedAddress`, `ErrEncrypted`. A non-200 response is
a `*StatusError`.

- The zero `Policy` accepts every supported type, including HTML. Set `Types`, and
  never serve uploaded HTML from your own origin.
- The type comes from the bytes. File names, `Content-Type` headers and data URI
  types only choose between text formats, which look alike.
- PDF page counts are the ones the file declares, and are 0 if they cannot be read,
  as in some encrypted PDFs. `MaxPages` rejects those. It does not apply to DOCX
  and XLSX, which have no reliable count.
- The default HTTP client refuses private, loopback and link-local addresses, so
  user-supplied URLs cannot reach internal services. Setting `Loader.Client`
  removes that protection unless you start from `media.NewClient()`.
- `Parse` reads headers only. A file can pass and still fail to decode, and
  headers can misstate a duration. `NormalizeAudio` enforces its own
  `MaxDuration` on the decoded samples.
- Default limits: 1 hour for `NormalizeAudio`, 50 million pixels for
  `NormalizeImage`, and 10 MiB of text for `ExtractText`. DOCX, PPTX and XLSX
  files may expand to 64 MiB, which can't be changed. Beyond these limits you get
  `ErrTooLarge`.
- The default HTTP client connects directly, ignoring `HTTP_PROXY` and similar
  variables, and gives up after 30 seconds.
- With `Policy.MaxDuration` set, audio that does not state its duration
  (fragmented MP4, some streamed FLAC) is rejected.
- `Width` and `Height` are as stored. `NormalizeImage` applies JPEG EXIF rotation,
  which may swap them.
- `NormalizeImage` drops color profiles, so wide-gamut colors may shift. It keeps
  only the first frame of a GIF and does not support animated WebP.
- Files are held in memory. Set `MaxBytes` with your concurrency in mind.
- ffmpeg and pdftotext parse the input themselves. Keep them patched, and sandbox
  the process if the input is untrusted.
