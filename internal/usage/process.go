package usage

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"
)

const (
	codexProbeTimeout = 5 * time.Second
	agyProbeTimeout   = 10 * time.Second
	pipeWait          = 250 * time.Millisecond
	maxPayload        = 1 << 20
	maxStderr         = 8 << 10
)

// boundedOutput keeps draining the child even after the capture limit is reached.
type boundedOutput struct {
	data     []byte
	limit    int
	overflow bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	retained := min(len(p), b.limit-len(b.data))
	b.data = append(b.data, p[:retained]...)
	b.overflow = b.overflow || retained < len(p)
	return len(p), nil
}

func processFailure(ctx context.Context, err error, diagnostic []byte) Reason {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, exec.ErrWaitDelay):
		return Timeout
	case ctx.Err() != nil:
		return RequestFailed
	}

	message := bytes.ToLower(diagnostic)
	for _, phrase := range []string{"please sign in", "please log in", "not logged in", "not authenticated", "authentication required", "unauthenticated", "requires chatgpt authentication", "requires chatgpt auth", "unauthorized"} {
		if bytes.Contains(message, []byte(phrase)) {
			return LoginRequired
		}
	}
	for _, phrase := range []string{"unknown command", "unrecognized subcommand", "unexpected argument", "unknown flag"} {
		if bytes.Contains(message, []byte(phrase)) {
			return UnsupportedCLI
		}
	}
	return RequestFailed
}
