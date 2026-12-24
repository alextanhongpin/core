package media

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Policy limits which media is acceptable. Zero fields impose no limit, so the
// zero Policy accepts every supported format.
type Policy struct {
	// Types lists accepted MIME types, exactly ("image/png") or by kind
	// ("image/*", "audio/*", "document/*", "text/*"). Empty accepts all
	// supported types, including HTML.
	Types []string

	// Image limits. MaxPixels bounds Width*Height, and so the memory needed to
	// decode one frame; set it before decoding untrusted images.
	MaxWidth, MaxHeight int
	MaxPixels           int64

	// MaxDuration limits audio. Audio of unknown duration is rejected when set.
	MaxDuration time.Duration

	// MaxPages limits PDF pages and PPTX slides. A PDF whose page count is
	// unknown is rejected when set. It does not apply to DOCX and XLSX.
	MaxPages int
}

// Validate returns nil if info satisfies the policy. Otherwise the error
// matches [ErrRejected] and lists every violation.
func (p Policy) Validate(info Info) error {
	var errs []error
	reject := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%w: "+format, append([]any{ErrRejected}, args...)...))
	}
	if !p.accepts(info) {
		reject("type %s is not allowed", info.MIMEType)
	}
	switch info.Kind {
	case KindImage:
		if p.MaxWidth > 0 && info.Width > p.MaxWidth {
			reject("width %d exceeds %d", info.Width, p.MaxWidth)
		}
		if p.MaxHeight > 0 && info.Height > p.MaxHeight {
			reject("height %d exceeds %d", info.Height, p.MaxHeight)
		}
		if n := int64(info.Width) * int64(info.Height); p.MaxPixels > 0 && n > p.MaxPixels {
			reject("%d pixels exceeds %d", n, p.MaxPixels)
		}
	case KindAudio:
		if p.MaxDuration > 0 && info.Duration == 0 {
			reject("duration is unknown")
		}
		if p.MaxDuration > 0 && info.Duration > p.MaxDuration {
			reject("duration %s exceeds %s", info.Duration, p.MaxDuration)
		}
	case KindDocument:
		if p.MaxPages > 0 && info.Pages == 0 && info.MIMEType == PDF {
			reject("page count is unknown")
		}
		if p.MaxPages > 0 && info.Pages > p.MaxPages {
			reject("%d pages exceeds %d", info.Pages, p.MaxPages)
		}
	}
	return errors.Join(errs...)
}

func (p Policy) accepts(info Info) bool {
	if len(p.Types) == 0 {
		return true
	}
	for _, t := range p.Types {
		if strings.EqualFold(t, info.MIMEType) || strings.EqualFold(t, string(info.Kind)+"/*") {
			return true
		}
	}
	return false
}
