package circuitbreaker

import (
	"errors"
	"io"
	"net/http"
)

type Transporter struct {
	rt         http.RoundTripper
	cb         circuitbreaker
	keepFailed bool
}

// TransporterOption configures a Transporter at construction.
type TransporterOption func(*Transporter)

// WithFailedResponse returns 5xx responses to the caller with a nil error, as
// http.RoundTripper specifies, while still counting them as failures. Use it
// under a retrying transport, which needs the status and Retry-After header.
// By default the response is discarded and its status returned as an error.
func WithFailedResponse() TransporterOption {
	return func(t *Transporter) { t.keepFailed = true }
}

// statusError reports a 5xx response to the breaker.
type statusError struct{ status string }

func (e *statusError) Error() string { return e.status }

func NewTransporter(rt http.RoundTripper, cb circuitbreaker, options ...TransporterOption) *Transporter {
	if rt == nil {
		rt = http.DefaultTransport
	}
	t := &Transporter{
		rt: rt,
		cb: cb,
	}
	for _, option := range options {
		option(t)
	}
	return t
}

func (t *Transporter) RoundTrip(r *http.Request) (resp *http.Response, err error) {
	err = t.cb.Do(func() error {
		resp, err = t.rt.RoundTrip(r)
		if err != nil {
			return ignoreCanceled(r.Context(), err)
		}
		if resp != nil && resp.StatusCode >= http.StatusInternalServerError {
			return &statusError{resp.Status}
		}
		return nil
	})
	if err != nil {
		var status *statusError
		if t.keepFailed && resp != nil && errors.As(err, &status) {
			return resp, nil
		}
		if errors.Is(err, ErrOpened) && r.Body != nil {
			// RoundTrip must close the request body even when it never sends.
			r.Body.Close()
		}
		if resp != nil && resp.Body != nil {
			// Drain a bounded amount so the connection can be reused.
			io.CopyN(io.Discard, resp.Body, 4<<10)
			resp.Body.Close()
		}
		return nil, err
	}

	return
}
