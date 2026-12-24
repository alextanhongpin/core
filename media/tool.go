package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"
)

var errOutputLimit = errors.New("output limit exceeded")

// toolError reports that an external tool ran but failed.
type toolError struct {
	name   string
	err    error
	stderr string
}

func (e *toolError) Error() string { return fmt.Sprintf("%s: %v: %s", e.name, e.err, e.stderr) }
func (e *toolError) Unwrap() error { return e.err }

// runTool runs an external program and appends its standard output to out. It
// stops the program and returns errOutputLimit after limit bytes.
func runTool(ctx context.Context, stdin io.Reader, out *bytes.Buffer, limit int64, name string, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdin = stdin
	stderr := &headWriter{max: 1024}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	n, readErr := io.Copy(out, io.LimitReader(stdout, limit+1))
	if n > limit {
		cancel()
		_ = cmd.Wait()
		return errOutputLimit
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &toolError{name, err, string(bytes.TrimSpace(stderr.buf))}
	}
	return readErr
}

// headWriter keeps the first max bytes and discards the rest.
type headWriter struct {
	buf []byte
	max int
}

func (w *headWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p[:min(len(p), w.max-len(w.buf))]...)
	return len(p), nil
}
