package runner

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/sudabon/subcli/internal/childcmd"
	"github.com/sudabon/subcli/internal/event"
	"github.com/sudabon/subcli/internal/logging"
	"github.com/sudabon/subcli/internal/provider"
)

// DefaultGracePeriod is the wait between SIGINT -> SIGTERM -> SIGKILL escalations.
const DefaultGracePeriod = 5 * time.Second

// Options configures a single headless child process execution.
type Options struct {
	BinPath     string
	Provider    provider.Provider
	Request     provider.RunRequest
	Auth        provider.AuthMode
	BaseEnv     []string
	OnEvent     func(event.Event)
	Logger      *logging.Logger
	GracePeriod time.Duration
	StderrCap   int
}

// Result summarizes the outcome of a completed headless execution.
type Result struct {
	Started           bool
	ExitCode          int
	Stderr            string
	StderrTruncated   bool
	SoftDenyCount     int
	SoftDenyActions   []string
	TerminalSessionID string
	TimedOut          bool
	Canceled          bool
}

// Run executes the provider CLI headlessly, streaming stdout line-by-line via
// bufio.Reader.ReadBytes('\n') (handling arbitrarily long lines), buffering the
// trailing 64KB of stderr, forwarding cancellation/timeouts across the child
// process group, and returning the child's exit code.
func Run(ctx context.Context, opts Options) (Result, error) {
	if opts.Provider == nil {
		return Result{ExitCode: 1}, errors.New("runner: provider is required")
	}
	if err := ctx.Err(); err != nil {
		return Result{
			ExitCode: 1,
			TimedOut: errors.Is(err, context.DeadlineExceeded),
			Canceled: errors.Is(err, context.Canceled),
		}, err
	}

	req := opts.Request
	if req.Auth != "" && opts.Auth != "" && req.Auth != opts.Auth {
		return Result{ExitCode: 1}, fmt.Errorf("runner: auth mode mismatch (request=%q, options=%q)", req.Auth, opts.Auth)
	}
	if opts.Auth != "" {
		req.Auth = opts.Auth
	}
	argv, err := opts.Provider.HeadlessArgv(req)
	if err != nil {
		return Result{ExitCode: 1}, err
	}

	binPath := opts.BinPath
	if binPath == "" {
		binPath, err = exec.LookPath(opts.Provider.Binary())
		if err != nil {
			return Result{ExitCode: 1}, fmt.Errorf("%s CLI (%s) が見つかりません: %w", opts.Provider.ID(), opts.Provider.Binary(), err)
		}
	}

	baseEnv := opts.BaseEnv
	if baseEnv == nil {
		baseEnv = os.Environ()
	}

	gracePeriod := opts.GracePeriod
	if gracePeriod <= 0 {
		gracePeriod = DefaultGracePeriod
	}

	stderrCap := opts.StderrCap
	if stderrCap <= 0 {
		stderrCap = DefaultStderrCap
	}
	stderrBuf := NewRingBuffer(stderrCap)
	var softDenyMatcher func(string) bool
	if detector, ok := opts.Provider.(provider.SoftDenyDetector); ok {
		softDenyMatcher = detector.IsSoftDenyNotice
	}
	var softDenyActionExtractor func(string) string
	if extractor, ok := opts.Provider.(provider.SoftDenyActionExtractor); ok {
		softDenyActionExtractor = extractor.ExtractSoftDenyAction
	}
	var softDenyEventDetector provider.SoftDenyEventDetector
	if evDetector, ok := opts.Provider.(provider.SoftDenyEventDetector); ok {
		softDenyEventDetector = evDetector
	}
	stderrMon := newStderrMonitor(stderrBuf, softDenyMatcher, softDenyActionExtractor)

	// exec.CommandContext is anchored on an internal context so our watcher controls
	// graceful SIGINT -> SIGTERM -> SIGKILL escalation across the child process group.
	execCtx, cancelExec := context.WithCancel(context.Background())
	defer cancelExec()

	cmd, err := childcmd.CommandContext(execCtx, binPath, argv...)
	if err != nil {
		return Result{ExitCode: 1}, err
	}
	// Codex treats a lone dash as a request to read the prompt from stdin.
	if opts.Provider.ID() == "codex" && opts.Request.Prompt == "-" {
		cmd.Stdin = strings.NewReader(opts.Request.Prompt)
	}
	cmd.Env = provider.HeadlessChildEnv(opts.Provider, baseEnv, req.Auth)
	if opts.Request.Cwd != "" {
		cmd.Dir = opts.Request.Cwd
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return Result{ExitCode: 1}, fmt.Errorf("stdout パイプの作成に失敗しました: %w", err)
	}
	defer stdoutPipe.Close()
	cmd.Stderr = stderrMon

	group, err := startProcessGroup(cmd)
	if err != nil {
		return Result{ExitCode: 1}, fmt.Errorf("%s CLI の起動に失敗しました: %w", opts.Provider.ID(), err)
	}

	defer group.close()
	procDone := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			group.terminate(procDone, gracePeriod)
		case <-procDone:
		}
	}()

	var streamErr error
	terminalFailure := false
	completedSeen := false
	terminalSessionID := ""
	eventSoftDenyCount := 0
	var eventSoftDenyActions []string
	var eventSeenActions map[string]struct{}
	reader := bufio.NewReader(stdoutPipe)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				events, parseErr := opts.Provider.Parse(trimmed)
				if parseErr != nil {
					// Ordinary diagnostic lines can coexist with JSON events. A malformed
					// structured record can conceal the result of a turn.
					if trimmed[0] == '{' && streamErr == nil {
						streamErr = fmt.Errorf("%s のイベントを解析できませんでした: %w", opts.Provider.ID(), parseErr)
					}
					opts.Logger.Warn("provider parse error",
						logging.Field{Key: "provider", Value: opts.Provider.ID()},
						logging.Field{Key: "error", Value: parseErr.Error()},
					)
					if len(events) == 0 {
						events = []event.Event{event.NewUnknown(opts.Provider.ID(), trimmed, time.Now())}
					}
				}
				for _, ev := range events {
					terminalFailure = terminalFailure || ev.TerminalError
					if ev.Kind == event.Completed {
						completedSeen = true
						terminalSessionID = strings.TrimSpace(ev.SessionID)
					}
					if softDenyEventDetector != nil {
						if action, denied := softDenyEventDetector.SoftDenyFromEvent(ev); denied {
							eventSoftDenyCount++
							if action != "" && len(eventSoftDenyActions) < maxSoftDenyActions {
								if eventSeenActions == nil {
									eventSeenActions = make(map[string]struct{})
								}
								if _, exists := eventSeenActions[action]; !exists {
									eventSeenActions[action] = struct{}{}
									eventSoftDenyActions = append(eventSoftDenyActions, action)
								}
							}
						}
					}
					if opts.OnEvent != nil {
						opts.OnEvent(ev)
					}
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			// Pipe may close or error on signal termination; continue to Wait().
			break
		}
	}

	waitErr := cmd.Wait()
	close(procDone)
	<-watcherDone
	stderrMon.Finish()

	softDenyCount := stderrMon.SoftDenyCount()
	softDenyActions := stderrMon.SoftDenyActions()
	if eventSoftDenyCount > softDenyCount {
		softDenyCount = eventSoftDenyCount
	}
	if len(softDenyActions) == 0 && len(eventSoftDenyActions) > 0 {
		softDenyActions = eventSoftDenyActions
	}

	ctxErr := ctx.Err()
	res := Result{
		Started:           true,
		ExitCode:          ExitCodeFromError(waitErr),
		Stderr:            stderrBuf.String(),
		StderrTruncated:   stderrBuf.Truncated(),
		SoftDenyCount:     softDenyCount,
		SoftDenyActions:   softDenyActions,
		TerminalSessionID: terminalSessionID,
		TimedOut:          errors.Is(ctxErr, context.DeadlineExceeded),
		Canceled:          errors.Is(ctxErr, context.Canceled),
	}

	if ctxErr != nil && res.ExitCode == 0 {
		if res.TimedOut {
			res.ExitCode = 124
		} else {
			res.ExitCode = 130
		}
	}

	if validator, ok := opts.Provider.(provider.TerminalResultValidator); ok && validator.RequireTerminalResult() {
		if waitErr == nil && ctxErr == nil && res.ExitCode == 0 && !terminalFailure && streamErr == nil {
			switch {
			case !completedSeen:
				streamErr = fmt.Errorf("%s の終端 result イベントを受信できませんでした", opts.Provider.ID())
			case terminalSessionID == "":
				streamErr = fmt.Errorf("%s の終端 result イベントに会話 ID が含まれていませんでした", opts.Provider.ID())
			default:
				if reqSess := strings.TrimSpace(opts.Request.ProviderSessionID); reqSess != "" && terminalSessionID != reqSess {
					streamErr = fmt.Errorf("%s の継続応答の会話 ID が要求と一致しません（要求: %s, 応答: %s）", opts.Provider.ID(), reqSess, terminalSessionID)
				}
			}
		}
	}

	if (terminalFailure || streamErr != nil) && res.ExitCode == 0 {
		res.ExitCode = 1
	}

	if (res.ExitCode != 0 || ctxErr != nil) && opts.Logger != nil {
		opts.Logger.Error("headless command failed",
			logging.Field{Key: "provider", Value: opts.Provider.ID()},
			logging.Field{Key: "exit_code", Value: fmt.Sprintf("%d", res.ExitCode)},
			logging.Field{Key: "timed_out", Value: fmt.Sprintf("%t", res.TimedOut)},
			logging.Field{Key: "stderr", Value: res.Stderr},
		)
	}

	if ctxErr != nil {
		return res, ctxErr
	}
	if waitErr == nil && streamErr != nil {
		return res, streamErr
	}
	return res, nil
}
