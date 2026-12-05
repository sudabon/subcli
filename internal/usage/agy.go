package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/sudabon/subcli/internal/childcmd"
	"github.com/sudabon/subcli/internal/provider"
)

// Agy reads the official CLI's usage data after checking for the dedicated subcommand.
func Agy(ctx context.Context, path string, env []string) ([]Window, Reason) {
	ctx, cancel := context.WithTimeout(ctx, agyProbeTimeout)
	defer cancel()
	env = provider.SetEnv(env, "CI", "true")

	help, helpStderr, reason := captureAgy(ctx, path, env, "--help")
	if reason != "" {
		return nil, reason
	}
	if !supportsAgyUsage(help) && !supportsAgyUsage(helpStderr) {
		return nil, UnsupportedCLI
	}
	data, _, reason := captureAgy(ctx, path, env, "--json")
	if reason != "" {
		return nil, reason
	}
	return parseAgy(data)
}

func captureAgy(ctx context.Context, path string, env []string, option string) (stdoutData, stderrData []byte, reason Reason) {
	cmd, err := childcmd.CommandContext(ctx, path, "usage", option)
	if err != nil {
		return nil, nil, processFailure(ctx, err, nil)
	}
	cmd.Env = env
	cmd.WaitDelay = pipeWait
	stdout, stderr := boundedOutput{limit: maxPayload}, boundedOutput{limit: maxStderr}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		reason := processFailure(ctx, err, stderr.data)
		if reason == RequestFailed {
			reason = processFailure(ctx, err, stdout.data)
		}
		return nil, nil, reason
	}
	if stdout.overflow {
		return nil, nil, InvalidResponse
	}
	return stdout.data, stderr.data, ""
}

func supportsAgyUsage(help []byte) bool {
	var command, jsonFlag bool
	for _, line := range bytes.Split(help, []byte{'\n'}) {
		fields := bytes.Fields(line)
		if len(fields) >= 3 && string(fields[0]) == "Usage:" && string(fields[1]) == "agy" && string(fields[2]) == "usage" {
			command = true
		}
		if len(fields) > 0 && string(fields[0]) == "--json" {
			jsonFlag = true
		}
	}
	return command && jsonFlag
}

type agyBucket struct {
	ID                string          `json:"id"`
	Window            string          `json:"window"`
	RemainingFraction json.RawMessage `json:"remaining_fraction"`
	ResetTime         string          `json:"reset_time"`
}

func parseAgy(raw []byte) ([]Window, Reason) {
	var result struct {
		Status  string `json:"status"`
		Command struct {
			Name string `json:"name"`
			Data struct {
				Groups []struct {
					Buckets []agyBucket `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(raw, &result); err != nil || result.Status != "SUCCESS" || result.Command.Name != "usage" {
		return nil, InvalidResponse
	}

	type bucketKey struct {
		group  string
		period Period
	}
	buckets := make(map[bucketKey]Window)
	for _, group := range result.Command.Data.Groups {
		for _, bucket := range group.Buckets {
			name, _, hasPrefix := strings.Cut(bucket.ID, "-")
			if !hasPrefix || (name != "gemini" && name != "3p") {
				continue
			}
			var period Period
			switch bucket.Window {
			case "5h":
				period = FiveHours
			case "weekly":
				period = Week
			default:
				continue
			}
			fraction, valid := decodeNumber(bucket.RemainingFraction, 1)
			if !valid {
				continue
			}
			key := bucketKey{group: name, period: period}
			remaining := 100 * fraction
			if previous, ok := buckets[key]; ok && *previous.RemainingPercent <= remaining {
				continue
			}
			var reset *time.Time
			if parsed, err := time.Parse(time.RFC3339Nano, bucket.ResetTime); err == nil && !parsed.IsZero() && !parsed.Equal(time.Unix(0, 0)) {
				utc := parsed.UTC()
				if utc.Year() >= 1 && utc.Year() <= 9999 {
					reset = &utc
				}
			}
			buckets[key] = Window{Period: period, Group: &name, RemainingPercent: &remaining, ResetsAt: reset}
		}
	}
	var windows []Window
	for _, group := range []string{"gemini", "3p"} {
		for _, period := range []Period{FiveHours, Week} {
			if window, ok := buckets[bucketKey{group: group, period: period}]; ok {
				windows = append(windows, window)
			}
		}
	}
	if len(windows) == 0 {
		return nil, InvalidResponse
	}
	return windows, ""
}
