package usage

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/sudabon/subcli/internal/childcmd"
)

type rpcRequest struct {
	ID     int            `json:"id,omitempty"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

type rpcReply struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Codex reads the account's Codex limit snapshot over the app server's stdio.
// When reading succeeds, any subsequent child shutdown error is returned alongside
// the parsed windows and an empty reason so callers can log it without discarding data.
func Codex(ctx context.Context, path string, env []string) ([]Window, Reason, error) {
	ctx, cancel := context.WithTimeout(ctx, codexProbeTimeout)
	defer cancel()
	cmdCtx, cmdCancel := context.WithCancel(ctx)
	defer cmdCancel()

	cmd, err := childcmd.CommandContext(cmdCtx, path, "app-server", "--listen", "stdio://")
	if err != nil {
		return nil, processFailure(ctx, err, nil), err
	}
	cmd.Env = env
	cmd.WaitDelay = pipeWait
	stderr := boundedOutput{limit: maxStderr}
	cmd.Stderr = &stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, RequestFailed, err
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, RequestFailed, err
	}
	defer stdout.Close()
	if err := cmd.Start(); err != nil {
		return nil, processFailure(ctx, err, nil), err
	}

	// Unblock an ongoing read even if a launcher descendant inherited stdout.
	stopClosing := context.AfterFunc(ctx, func() {
		_ = stdout.Close()
		_ = stdin.Close()
	})
	defer stopClosing()

	windows, reason, readErr := readCodexUsage(stdin, stdout)
	if reason == "" {
		// Close stdin to request a clean exit, drain stdout to avoid EPIPE on
		// shutdown, and bound wait time before terminating the child.
		_ = stdin.Close()
		drainDone := make(chan struct{})
		go func() {
			defer close(drainDone)
			_, _ = io.Copy(io.Discard, stdout)
		}()
		killTimer := time.AfterFunc(pipeWait, cmdCancel)
		waitErr := cmd.Wait()
		killTimer.Stop()
		_ = stdout.Close()
		<-drainDone
		return windows, "", waitErr
	}

	_ = stdin.Close()
	_ = stdout.Close()
	cmdCancel()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, processFailure(ctx, waitErr, nil), firstErr(ctx.Err(), waitErr, readErr)
	}
	if waitErr != nil && (reason == InvalidResponse || reason == RequestFailed) {
		return nil, processFailure(ctx, waitErr, stderr.data), detailError(waitErr, readErr, stderr.data)
	}
	return nil, reason, detailError(readErr, waitErr, stderr.data)
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func detailError(primary, secondary error, stderr []byte) error {
	base := firstErr(primary, secondary)
	diag := strings.TrimSpace(string(stderr))
	switch {
	case base != nil && diag != "":
		return fmt.Errorf("%w (stderr: %s)", base, diag)
	case base != nil:
		return base
	case diag != "":
		return errors.New(diag)
	default:
		return nil
	}
}

func readCodexUsage(stdin io.Writer, stdout io.Reader) ([]Window, Reason, error) {
	send := json.NewEncoder(stdin)
	recv := bufio.NewScanner(io.LimitReader(stdout, maxPayload))
	recv.Buffer(make([]byte, 4096), maxPayload)

	init := rpcRequest{ID: 1, Method: "initialize", Params: map[string]any{
		"clientInfo": map[string]string{"name": "subcli", "version": "1.0"},
	}}
	if err := send.Encode(init); err != nil {
		return nil, RequestFailed, fmt.Errorf("codex rpc initialize send: %w", err)
	}
	if _, reason, err := readRPCReply(recv, init.ID); reason != "" {
		return nil, reason, err
	}
	if err := send.Encode(rpcRequest{Method: "initialized"}); err != nil {
		return nil, RequestFailed, fmt.Errorf("codex rpc initialized send: %w", err)
	}
	read := rpcRequest{ID: 2, Method: "account/rateLimits/read"}
	if err := send.Encode(read); err != nil {
		return nil, RequestFailed, fmt.Errorf("codex rpc rateLimits/read send: %w", err)
	}
	result, reason, err := readRPCReply(recv, read.ID)
	if reason != "" {
		return nil, reason, err
	}
	return parseCodex(result)
}

func readRPCReply(scanner *bufio.Scanner, id int) (json.RawMessage, Reason, error) {
	wantID := strconv.Itoa(id)
	for scanner.Scan() {
		var reply rpcReply
		if err := json.Unmarshal(scanner.Bytes(), &reply); err != nil {
			return nil, InvalidResponse, fmt.Errorf("codex rpc reply decode: %w", err)
		}
		if string(reply.ID) != wantID {
			continue
		}
		if reply.Error != nil {
			rpcErr := fmt.Errorf("codex rpc error %d: %s", reply.Error.Code, reply.Error.Message)
			if reply.Error.Code == -32601 {
				return nil, UnsupportedCLI, rpcErr
			}
			return nil, processFailure(context.Background(), nil, []byte(reply.Error.Message)), rpcErr
		}
		if len(reply.Result) == 0 || string(reply.Result) == "null" {
			return nil, InvalidResponse, errors.New("codex rpc reply result is empty")
		}
		return reply.Result, "", nil
	}
	if err := scanner.Err(); err != nil {
		return nil, InvalidResponse, fmt.Errorf("codex rpc read: %w", err)
	}
	return nil, InvalidResponse, errors.New("codex rpc stream ended before reply")
}

type codexLimit struct {
	LimitID   string       `json:"limitId"`
	Primary   *codexWindow `json:"primary"`
	Secondary *codexWindow `json:"secondary"`
}

type codexWindow struct {
	UsedPercent json.RawMessage `json:"usedPercent"`
	Minutes     int             `json:"windowDurationMins"`
	ResetsAt    json.RawMessage `json:"resetsAt"`
}

func parseCodex(raw []byte) ([]Window, Reason, error) {
	var result struct {
		RateLimits json.RawMessage            `json:"rateLimits"`
		ByLimitID  map[string]json.RawMessage `json:"rateLimitsByLimitId"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, InvalidResponse, fmt.Errorf("codex rate limits decode: %w", err)
	}
	snapshot := result.ByLimitID["codex"]
	if len(snapshot) == 0 || string(snapshot) == "null" {
		snapshot = result.RateLimits
	}
	var limit codexLimit
	if err := json.Unmarshal(snapshot, &limit); err != nil {
		return nil, InvalidResponse, fmt.Errorf("codex limit snapshot decode: %w", err)
	}
	if limit.LimitID != "" && limit.LimitID != "codex" {
		return nil, InvalidResponse, fmt.Errorf("codex unexpected limitId %q", limit.LimitID)
	}

	var windows []Window
	for _, rawWin := range []*codexWindow{limit.Primary, limit.Secondary} {
		if rawWin == nil {
			continue
		}
		var period Period
		switch rawWin.Minutes {
		case 300:
			period = FiveHours
		case 10080:
			period = Week
		default:
			continue
		}
		used, state := decodeMetric(rawWin.UsedPercent, 100)
		if state != metricValid {
			return nil, InvalidResponse, fmt.Errorf("codex invalid usedPercent for %s: %s", period, strings.TrimSpace(string(rawWin.UsedPercent)))
		}
		resetsAt, err := decodeEpochTime(rawWin.ResetsAt)
		if err != nil {
			return nil, InvalidResponse, fmt.Errorf("codex invalid resetsAt for %s: %w", period, err)
		}
		remaining := roundPercent(100 - used)
		windows = append(windows, Window{Period: period, RemainingPercent: &remaining, ResetsAt: resetsAt})
	}
	if len(windows) == 0 {
		return nil, InvalidResponse, errors.New("codex response contained no supported windows")
	}
	return windows, "", nil
}
