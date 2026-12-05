// Package usage reads and normalizes subscription limits from the official CLIs.
package usage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

type Period string

const (
	FiveHours Period = "5h"
	Week      Period = "1w"
)

type State string

const (
	Available     State = "available"
	Waiting       State = "waiting"
	Unavailable   State = "unavailable"
	NotApplicable State = "not_applicable"
)

const (
	ClaudeStatusline = "claude_statusline"
	CodexAppServer   = "codex_app_server"
	AgyUsage         = "agy_usage"
)

type Reason string

const (
	NoSnapshot      Reason = "no_snapshot"
	SnapshotExpired Reason = "snapshot_expired"
	CLIMissing      Reason = "cli_missing"
	UnsupportedCLI  Reason = "unsupported_cli"
	LoginRequired   Reason = "login_required"
	Timeout         Reason = "timeout"
	InvalidResponse Reason = "invalid_response"
	RequestFailed   Reason = "request_failed"
	CacheError      Reason = "cache_error"
	PolicyDenied    Reason = "policy_denied"
	APIKeyMode      Reason = "api_key_mode"
)

type Window struct {
	Period           Period     `json:"period"`
	Group            *string    `json:"group"`
	RemainingPercent *float64   `json:"remaining_percent"`
	ResetsAt         *time.Time `json:"resets_at"`
}

type Report struct {
	State      State      `json:"state"`
	Source     string     `json:"source"`
	ObservedAt *time.Time `json:"observed_at"`
	Reason     *Reason    `json:"reason"`
	Windows    []Window   `json:"windows"`
}

func Unobserved(source string, state State, reason Reason) Report {
	return Report{Source: source, State: state, Reason: &reason, Windows: []Window{}}
}

func Observed(source string, windows []Window, at time.Time) Report {
	at = at.UTC()
	return Report{Source: source, State: Available, ObservedAt: &at, Windows: windows}
}

func Expired(source string, windows []Window, at time.Time) Report {
	at = at.UTC()
	reason := SnapshotExpired
	return Report{Source: source, State: Waiting, ObservedAt: &at, Reason: &reason, Windows: windows}
}

type metricState int

const (
	metricMissing metricState = iota
	metricValid
	metricInvalid
)

// decodeMetric parses a JSON numeric metric in [0, max], clamping small
// overshoots (up to 5% of max) into [0, max] while distinguishing missing/null
// fields from malformed or wildly out-of-range values.
func decodeMetric(raw json.RawMessage, max float64) (float64, metricState) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, metricMissing
	}
	var value float64
	if err := json.Unmarshal(trimmed, &value); err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, metricInvalid
	}
	tol := max * 0.05
	if value < -tol || value > max+tol {
		return 0, metricInvalid
	}
	if value < 0 {
		return 0, metricValid
	}
	if value > max {
		return max, metricValid
	}
	return value, metricValid
}

func roundPercent(v float64) float64 {
	r := math.Round(v*100) / 100
	if r == 0 {
		return 0
	}
	return r
}

// decodeEpochTime parses a JSON Unix epoch timestamp (integer or float seconds).
// Missing, null, or non-positive values represent an unset reset time.
func decodeEpochTime(raw json.RawMessage) (*time.Time, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var seconds float64
	if err := json.Unmarshal(trimmed, &seconds); err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return nil, fmt.Errorf("invalid resets_at value: %s", string(trimmed))
	}
	if seconds <= 0 {
		return nil, nil
	}
	sec, frac := math.Modf(seconds)
	if sec > float64(math.MaxInt64/2) {
		return nil, fmt.Errorf("resets_at out of range: %v", seconds)
	}
	t := time.Unix(int64(sec), int64(math.Round(frac*1e9))).UTC()
	if t.Year() < 1 || t.Year() > 9999 {
		return nil, fmt.Errorf("resets_at year out of range: %d", t.Year())
	}
	return &t, nil
}

// decodeNumber distinguishes JSON null and missing values from an actual zero.
func decodeNumber(raw json.RawMessage, max float64) (float64, bool) {
	var value *float64
	if err := json.Unmarshal(raw, &value); err != nil || value == nil || !inRange(*value, max) {
		return 0, false
	}
	return *value, true
}

func inRange(value, max float64) bool {
	return value >= 0 && value <= max
}

func epochTime(seconds int64) *time.Time {
	if seconds <= 0 {
		return nil
	}
	t := time.Unix(seconds, 0).UTC()
	if t.Year() < 1 || t.Year() > 9999 {
		return nil
	}
	return &t
}
