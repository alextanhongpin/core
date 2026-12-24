# media

Retrieve, identify, validate and standardize images and audio, for example
before storing an upload or sending it to a multimodal model.

```sh
go get github.com/alextanhongpin/core/media
```

Requires Go 1.26+. `NormalizeAudio` also needs `ffmpeg` at run time; nothing else
does.

## Usage

```go
loader := &media.Loader{
	MaxBytes: 10 << 20, // default 20 MiB
	Policy: media.Policy{
		Types:       []string{"image/*", media.MP3, media.WAV},
		MaxPixels:   40_000_000,
		MaxDuration: 10 * time.Minute,
	},
}

m, err := loader.Load(ctx, ref)        // http(s) URL or data URI
m, err = loader.Read(file)             // any io.Reader, such as a multipart upload
m, err = loader.ReadFile(fsys, "a.png") // any fs.FS

info := m.Info() // Kind, MIMEType, Size, Width, Height, Duration, SampleRate, Channels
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

## Formats

| Kind | Formats |
| --- | --- |
| Image | PNG, JPEG, GIF, WebP |
| Audio | WAV, MP3, AAC (ADTS), FLAC, Ogg (Opus, Vorbis), M4A |

HEIC, AVIF, SVG and video return `ErrUnsupported`.

## Errors and pitfalls

Match errors with `errors.Is`: `ErrUnsupported`, `ErrMalformed`, `ErrTooLarge`,
`ErrRejected` (policy), `ErrInvalidRef`, `ErrBlockedAddress`. A non-200 response is
a `*StatusError`.

- The type always comes from the bytes. File names, `Content-Type` headers and
  the type in a data URI are ignored.
- The default HTTP client refuses private, loopback and link-local addresses, so
  user-supplied URLs cannot reach internal services. Setting `Loader.Client`
  removes that protection unless you start from `media.NewClient()`.
- `Parse` reads headers only. A file can pass and still fail to decode, and
  headers can misstate a duration. `NormalizeAudio` enforces its own
  `MaxDuration` on the decoded samples.
- With `Policy.MaxDuration` set, audio that does not state its duration
  (fragmented MP4, some streamed FLAC) is rejected.
- `Width` and `Height` are as stored. `NormalizeImage` applies JPEG EXIF rotation,
  which may swap them.
- `NormalizeImage` drops color profiles, so wide-gamut colors may shift. It keeps
  only the first frame of a GIF and does not support animated WebP.
- Files are held in memory. Set `MaxBytes` with your concurrency in mind.
- `NormalizeAudio` runs ffmpeg on the input. Keep ffmpeg patched, and sandbox the
  process if the audio is untrusted.
