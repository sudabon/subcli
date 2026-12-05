// Package usage reads and normalizes subscription limits from the official CLIs.
package usage

import (
	"encoding/json"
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
