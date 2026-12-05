package usage

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strconv"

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
func Codex(ctx context.Context, path string, env []string) ([]Window, Reason) {
	ctx, cancel := context.WithTimeout(ctx, codexProbeTimeout)
	defer cancel()
	cmd, err := childcmd.CommandContext(ctx, path, "app-server", "--listen", "stdio://")
	if err != nil {
		return nil, processFailure(ctx, err, nil)
	}
	cmd.Env = env
	cmd.WaitDelay = pipeWait
	stderr := boundedOutput{limit: maxStderr}
	cmd.Stderr = &stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, RequestFailed
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, RequestFailed
	}
	defer stdout.Close()
	if err := cmd.Start(); err != nil {
		return nil, processFailure(ctx, err, nil)
	}

	// Unblock an ongoing read even if a launcher descendant inherited stdout.
	stopClosing := context.AfterFunc(ctx, func() {
		_ = stdout.Close()
		_ = stdin.Close()
	})
	defer stopClosing()

	windows, reason := readCodexUsage(stdin, stdout)
	_ = stdin.Close()
	_ = stdout.Close()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, processFailure(ctx, waitErr, nil)
	}
	if waitErr != nil && (reason == "" || reason == InvalidResponse || reason == RequestFailed) {
		return nil, processFailure(ctx, waitErr, stderr.data)
	}
	return windows, reason
}

func readCodexUsage(stdin io.Writer, stdout io.Reader) ([]Window, Reason) {
	send := json.NewEncoder(stdin)
	recv := bufio.NewScanner(io.LimitReader(stdout, maxPayload))
	recv.Buffer(make([]byte, 4096), maxPayload)

	init := rpcRequest{ID: 1, Method: "initialize", Params: map[string]any{
		"clientInfo": map[string]string{"name": "subcli", "version": "1.0"},
	}}
	if err := send.Encode(init); err != nil {
		return nil, RequestFailed
	}
	if _, reason := readRPCReply(recv, init.ID); reason != "" {
		return nil, reason
	}
	if err := send.Encode(rpcRequest{Method: "initialized"}); err != nil {
		return nil, RequestFailed
	}
	read := rpcRequest{ID: 2, Method: "account/rateLimits/read"}
	if err := send.Encode(read); err != nil {
		return nil, RequestFailed
	}
	result, reason := readRPCReply(recv, read.ID)
	if reason != "" {
		return nil, reason
	}
	return parseCodex(result)
}

func readRPCReply(scanner *bufio.Scanner, id int) (json.RawMessage, Reason) {
	wantID := strconv.Itoa(id)
	for scanner.Scan() {
		var reply rpcReply
		if err := json.Unmarshal(scanner.Bytes(), &reply); err != nil {
			return nil, InvalidResponse
		}
		if string(reply.ID) != wantID {
			continue
		}
		if reply.Error != nil {
			if reply.Error.Code == -32601 {
				return nil, UnsupportedCLI
			}
			return nil, processFailure(context.Background(), nil, []byte(reply.Error.Message))
		}
		if len(reply.Result) == 0 || string(reply.Result) == "null" {
			return nil, InvalidResponse
		}
		return reply.Result, ""
	}
	return nil, InvalidResponse
}

type codexLimit struct {
	LimitID   string       `json:"limitId"`
	Primary   *codexWindow `json:"primary"`
	Secondary *codexWindow `json:"secondary"`
}

type codexWindow struct {
	UsedPercent json.RawMessage `json:"usedPercent"`
	Minutes     int             `json:"windowDurationMins"`
	ResetsAt    int64           `json:"resetsAt"`
}

func parseCodex(raw []byte) ([]Window, Reason) {
	var result struct {
		RateLimits json.RawMessage            `json:"rateLimits"`
		ByLimitID  map[string]json.RawMessage `json:"rateLimitsByLimitId"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, InvalidResponse
	}
	snapshot := result.ByLimitID["codex"]
	if len(snapshot) == 0 || string(snapshot) == "null" {
		snapshot = result.RateLimits
	}
	var limit codexLimit
	if err := json.Unmarshal(snapshot, &limit); err != nil || (limit.LimitID != "" && limit.LimitID != "codex") {
		return nil, InvalidResponse
	}

	var windows []Window
	for _, raw := range []*codexWindow{limit.Primary, limit.Secondary} {
		if raw == nil {
			continue
		}
		var period Period
		switch raw.Minutes {
		case 300:
			period = FiveHours
		case 10080:
			period = Week
		default:
			continue
		}
		used, valid := decodeNumber(raw.UsedPercent, 100)
		if !valid {
			continue
		}
		remaining := 100 - used
		windows = append(windows, Window{Period: period, RemainingPercent: &remaining, ResetsAt: epochTime(raw.ResetsAt)})
	}
	if len(windows) == 0 {
		return nil, InvalidResponse
	}
	return windows, ""
}
