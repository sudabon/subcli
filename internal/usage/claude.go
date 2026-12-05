package usage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/sudabon/subcli/internal/logging"
)

const snapshotVersion = 1

type claudeWindow struct {
	Period         Period     `json:"period"`
	UsedPercentage *float64   `json:"used_percentage"`
	ResetsAt       *time.Time `json:"resets_at"`
}

type claudeSnapshot struct {
	Version    int            `json:"version"`
	Profile    string         `json:"profile"`
	ReceivedAt time.Time      `json:"received_at"`
	Windows    []claudeWindow `json:"windows"`
}

func ClaudeSnapshotPath() (string, error) {
	logPath, err := logging.DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(logPath), "claude-usage.json"), nil
}

func claudeProfileID(dir string) (string, error) {
	if dir == "" {
		return "default", nil
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(path))
	return hex.EncodeToString(hash[:]), nil
}

func readBounded(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxPayload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPayload {
		return nil, errors.New("JSON のサイズが上限を超えています")
	}
	return data, nil
}

type statuslineLimit struct {
	UsedPercent json.RawMessage `json:"used_percentage"`
	ResetsAt    json.RawMessage `json:"resets_at"`
}

// RecordClaude retains one complete, allowlisted snapshot from the status line.
func RecordClaude(path, profileDir string, received time.Time, input io.Reader) error {
	raw, err := readBounded(input)
	if err != nil {
		return errors.New("Claude の statusline 入力を読み取れません。入力サイズの上限は 1 MiB です")
	}
	var payload *struct {
		RateLimits *struct {
			FiveHour *statuslineLimit `json:"five_hour"`
			SevenDay *statuslineLimit `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return errors.New("Claude の statusline 入力に JSON オブジェクトが必要です")
	}
	if payload.RateLimits == nil {
		return nil
	}

	rates := payload.RateLimits
	var windows []claudeWindow
	for _, entry := range []struct {
		period Period
		limit  *statuslineLimit
	}{{FiveHours, rates.FiveHour}, {Week, rates.SevenDay}} {
		if entry.limit == nil {
			continue
		}
		used, state := decodeMetric(entry.limit.UsedPercent, 100)
		switch state {
		case metricMissing:
			continue
		case metricInvalid:
			return fmt.Errorf("Claude の statusline 入力の %s 使用率が不正です", entry.period)
		}
		resetsAt, err := decodeEpochTime(entry.limit.ResetsAt)
		if err != nil {
			return fmt.Errorf("Claude の statusline 入力の %s リセット時刻が不正です", entry.period)
		}
		windows = append(windows, claudeWindow{Period: entry.period, UsedPercentage: &used, ResetsAt: resetsAt})
	}
	if len(windows) == 0 {
		return nil
	}
	profile, err := claudeProfileID(profileDir)
	if err != nil {
		return fmt.Errorf("Claude の設定ディレクトリを解決できません: %w", err)
	}
	snapshot := claudeSnapshot{Version: snapshotVersion, Profile: profile, ReceivedAt: received.UTC(), Windows: windows}
	if err := storeClaude(path, snapshot); err != nil {
		return fmt.Errorf("Claude の利用枠を保存できません: %w", err)
	}
	return nil
}

func storeClaude(path string, snapshot claudeSnapshot) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".claude-usage-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(snapshot)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return replaceClaudeSnapshot(file.Name(), path)
}

func ReadClaude(path, profileDir string, now time.Time) Report {
	report, _ := ReadClaudeDetail(path, profileDir, now)
	return report
}

// ReadClaudeDetail reads the cached Claude snapshot and returns any underlying
// cache/decode error for diagnostic logging alongside the normalized Report.
func ReadClaudeDetail(path, profileDir string, now time.Time) (Report, error) {
	report, reason, err := readClaudeSnapshot(path, profileDir, now)
	switch reason {
	case NoSnapshot:
		return Unobserved(ClaudeStatusline, Waiting, reason), nil
	case CacheError:
		return Unobserved(ClaudeStatusline, Unavailable, reason), err
	default:
		return report, nil
	}
}

func readClaudeSnapshot(path, profileDir string, now time.Time) (Report, Reason, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Report{}, NoSnapshot, nil
	}
	if err != nil {
		return Report{}, CacheError, err
	}
	if !info.Mode().IsRegular() {
		return Report{}, CacheError, fmt.Errorf("claude snapshot %q is not a regular file", path)
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Report{}, NoSnapshot, nil
	}
	if err != nil {
		return Report{}, CacheError, err
	}
	raw, err := readBounded(file)
	closeErr := file.Close()
	if err != nil {
		return Report{}, CacheError, err
	}
	if closeErr != nil {
		return Report{}, CacheError, closeErr
	}
	var snapshot claudeSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return Report{}, CacheError, fmt.Errorf("claude snapshot decode: %w", err)
	}
	if snapshot.Version != snapshotVersion || snapshot.ReceivedAt.IsZero() {
		return Report{}, CacheError, fmt.Errorf("claude snapshot invalid metadata (version=%d)", snapshot.Version)
	}
	profile, err := claudeProfileID(profileDir)
	if err != nil {
		return Report{}, CacheError, err
	}
	if snapshot.Profile != profile {
		return Report{}, NoSnapshot, nil
	}
	windows := make([]Window, 0, len(snapshot.Windows))
	var hasCurrent bool
	for _, saved := range snapshot.Windows {
		var length time.Duration
		switch saved.Period {
		case FiveHours:
			length = 5 * time.Hour
		case Week:
			length = 7 * 24 * time.Hour
		default:
			return Report{}, CacheError, fmt.Errorf("claude snapshot unknown period %q", saved.Period)
		}
		if saved.UsedPercentage == nil || !inRange(*saved.UsedPercentage, 100) {
			return Report{}, CacheError, fmt.Errorf("claude snapshot out-of-range used_percentage for %s", saved.Period)
		}
		window := Window{Period: saved.Period}
		expiry := snapshot.ReceivedAt.Add(length)
		if saved.ResetsAt != nil {
			reset := saved.ResetsAt.UTC()
			expiry = reset
			window.ResetsAt = &reset
		}
		if now.Before(expiry) {
			remaining := roundPercent(100 - *saved.UsedPercentage)
			window.RemainingPercent = &remaining
			hasCurrent = true
		}
		windows = append(windows, window)
	}
	if len(windows) == 0 {
		return Report{}, CacheError, errors.New("claude snapshot contains no windows")
	}
	if !hasCurrent {
		return Expired(ClaudeStatusline, windows, snapshot.ReceivedAt), "", nil
	}
	return Observed(ClaudeStatusline, windows, snapshot.ReceivedAt), "", nil
}
