package media

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// DefaultMaxBytes is the input limit when [Loader.MaxBytes] is not positive.
const DefaultMaxBytes = 20 << 20

// StatusError reports a non-200 response to a retrieval.
type StatusError struct{ Code int }

func (e *StatusError) Error() string {
	return fmt.Sprintf("media: unexpected status %d %s", e.Code, http.StatusText(e.Code))
}

// Loader retrieves media, identifies it and applies a policy. The zero value
// is ready to use. It is safe for concurrent use if its fields are not changed.
type Loader struct {
	// MaxBytes limits the size of an input; see [DefaultMaxBytes].
	MaxBytes int64
	// Policy is applied to everything loaded.
	Policy Policy
	// Client fetches HTTP URLs. Nil uses a shared [NewClient], which refuses
	// non-public addresses. A custom client is responsible for its own timeout
	// and address restrictions.
	Client *http.Client
}

var defaultClient = sync.OnceValue(NewClient)

// Load retrieves ref, which is an http, https or data URI. It never opens
// local files, so ref may come from an untrusted caller; use [Loader.ReadFile]
// for files.
//
// The type comes from the actual bytes. The declared content type, then the
// URL's extension, only tell text formats apart, as in [ParseNamed].
func (l *Loader) Load(ctx context.Context, ref string) (*Media, error) {
	scheme, rest, _ := strings.Cut(ref, ":")
	switch strings.ToLower(scheme) {
	case "data":
		return l.loadData(rest)
	case "http", "https":
		return l.loadHTTP(ctx, ref)
	}
	return nil, fmt.Errorf("%w: scheme must be http, https or data", ErrInvalidRef)
}

// Read loads media from r, such as an uploaded multipart file. It does not
// close r.
func (l *Loader) Read(r io.Reader) (*Media, error) { return l.read(r, "") }

// ReadNamed is like [Loader.Read], but uses the extension of name, such as the
// file name of an upload, to tell text formats apart as in [ParseNamed]. The
// name is not opened.
func (l *Loader) ReadNamed(r io.Reader, name string) (*Media, error) {
	return l.read(r, textHintFromName(name))
}

func (l *Loader) read(r io.Reader, textHint string) (*Media, error) {
	limit := l.maxBytes()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("media: read: %w", err)
	}
	return l.parse(data, textHint)
}

// ReadFile loads the named file from fsys. For names from untrusted callers,
// use the FS of an [os.Root], which also confines symbolic links.
func (l *Loader) ReadFile(fsys fs.FS, name string) (*Media, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, fmt.Errorf("media: open: %w", err)
	}
	defer f.Close()
	return l.ReadNamed(f, name)
}

func (l *Loader) maxBytes() int64 {
	if l.MaxBytes <= 0 {
		return DefaultMaxBytes
	}
	return min(l.MaxBytes, math.MaxInt64-1) // leave room to detect overflow
}

func (l *Loader) tooLarge() error {
	return fmt.Errorf("%w: limit is %d bytes", ErrTooLarge, l.maxBytes())
}

func (l *Loader) parse(data []byte, textHint string) (*Media, error) {
	if int64(len(data)) > l.maxBytes() {
		return nil, l.tooLarge()
	}
	m, err := parse(data, textHint)
	if err != nil {
		return nil, err
	}
	if err := l.Policy.Validate(m.info); err != nil {
		return nil, err
	}
	return m, nil
}

// loadData decodes the part of a data URI after "data:" (RFC 2397).
func (l *Loader) loadData(rest string) (*Media, error) {
	meta, payload, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, fmt.Errorf("%w: data URI has no comma", ErrInvalidRef)
	}
	// Fully percent-encoded base64, the least compact form, takes 4 characters
	// per byte. Reject anything longer before allocating.
	if int64(len(payload))/4 > l.maxBytes() {
		return nil, l.tooLarge()
	}
	payload, err := url.PathUnescape(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: bad percent-encoding", ErrInvalidRef)
	}
	data := []byte(payload)
	if i := strings.LastIndex(meta, ";"); i >= 0 && strings.EqualFold(strings.TrimSpace(meta[i+1:]), "base64") {
		// Padding is often omitted.
		data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(payload, "=\r\n"))
		if err != nil {
			return nil, fmt.Errorf("%w: bad base64: %w", ErrInvalidRef, err)
		}
	}
	return l.parse(data, textHintFromType(meta))
}

func (l *Loader) loadHTTP(ctx context.Context, ref string) (*Media, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed URL", ErrInvalidRef)
	}
	if req.URL.Host == "" {
		return nil, fmt.Errorf("%w: URL has no host", ErrInvalidRef)
	}
	client := l.Client
	if client == nil {
		client = defaultClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			// The dial error names the address, which may be internal.
			return nil, fmt.Errorf("media: fetch: %w", ErrBlockedAddress)
		}
		// url.Error prints the whole URL, which may be pre-signed.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return nil, fmt.Errorf("media: fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &StatusError{Code: resp.StatusCode}
	}
	if resp.ContentLength > l.maxBytes() {
		return nil, l.tooLarge()
	}
	hint := cmp.Or(textHintFromType(resp.Header.Get("Content-Type")), textHintFromName(req.URL.Path))
	return l.read(resp.Body, hint)
}
