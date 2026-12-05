package usage

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func usageFixture(t *testing.T, parts ...string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join(append([]string{"..", "..", "testdata", "usage"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func probeFixture(t *testing.T, provider string) (string, []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell CLI fixtures")
	}
	bin, err := filepath.Abs(filepath.Join("..", "..", "testdata", "bin", provider))
	if err != nil {
		t.Fatal(err)
	}
	return bin, []string{"PATH=" + os.Getenv("PATH")}
}

func checkUsageWindow(t *testing.T, got Window, period Period, group string, percent float64, reset string) {
	t.Helper()
	if got.Period != period || got.RemainingPercent == nil || math.Abs(*got.RemainingPercent-percent) > 1e-9 {
		t.Fatalf("unexpected window: %+v, want %s at %v%%", got, period, percent)
	}
	if group == "" && got.Group != nil || group != "" && (got.Group == nil || *got.Group != group) {
		t.Fatalf("unexpected group: %+v, want %q", got, group)
	}
	if reset == "" && got.ResetsAt != nil || reset != "" && (got.ResetsAt == nil || got.ResetsAt.Format(time.RFC3339) != reset) {
		t.Fatalf("unexpected reset: %v, want %q", got.ResetsAt, reset)
	}
}

func TestCodexReadsOnlyTheRequestedLimitGroup(t *testing.T) {
	bin, env := probeFixture(t, "codex")
	windows, reason := Codex(context.Background(), bin, append(env, "FAKE_CLI_CODEX_USAGE_FIXTURE="+usageFixture(t, "codex", "by-limit-id.json")))
	if reason != "" || len(windows) != 1 {
		t.Fatalf("expected one Codex window, got %d with %q", len(windows), reason)
	}
	checkUsageWindow(t, windows[0], Week, "", 55, "2026-12-09T12:00:00Z")
}

func TestCodexClosesPipesOnDeadlineAndCancel(t *testing.T) {
	bin, baseEnv := probeFixture(t, "codex")
	for _, cancelNow := range []bool{false, true} {
		name, want := "deadline", Timeout
		if cancelNow {
			name, want = "cancel", RequestFailed
		}
		t.Run(name, func(t *testing.T) {
			ready := filepath.Join(t.TempDir(), "reading")
			env := append(baseEnv, "FAKE_CLI_CODEX_USAGE_READY="+ready)
			ctx, cancel := context.WithCancel(context.Background())
			if !cancelNow {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 750*time.Millisecond)
			}
			defer cancel()
			done := make(chan Reason, 1)
			start := time.Now()
			go func() {
				_, reason := Codex(ctx, bin, env)
				done <- reason
			}()
			if cancelNow {
				until := time.Now().Add(time.Second)
				for {
					if _, err := os.Stat(ready); err == nil {
						break
					}
					if time.Now().After(until) {
						t.Fatal("mock never received rate limit request")
					}
					time.Sleep(10 * time.Millisecond)
				}
				cancel()
			}
			select {
			case reason := <-done:
				if reason != want {
					t.Fatalf("got %q, want %q", reason, want)
				}
				if _, err := os.Stat(ready); err != nil {
					t.Fatalf("mock did not reach its reading state: %v", err)
				}
			case <-time.After(1500 * time.Millisecond):
				t.Fatalf("CLI was left waiting for a held pipe after %s (%s)", name, time.Since(start))
			}
		})
	}
}

func TestAgySelectsTheMostLimitedBucketPerGroup(t *testing.T) {
	bin, env := probeFixture(t, "agy")
	windows, reason := Agy(context.Background(), bin, append(env, "FAKE_CLI_AGY_USAGE_FIXTURE="+usageFixture(t, "agy", "both.json")))
	if reason != "" || len(windows) != 4 {
		t.Fatalf("expected four grouped windows, got %d with %q", len(windows), reason)
	}
	checkUsageWindow(t, windows[0], FiveHours, "gemini", 58, "2026-12-05T15:00:00Z")
	checkUsageWindow(t, windows[1], Week, "gemini", 40, "2026-12-10T12:00:00Z")
	checkUsageWindow(t, windows[2], FiveHours, "3p", 100, "")
	checkUsageWindow(t, windows[3], Week, "3p", 0, "2026-12-09T12:00:00Z")
}

func TestAgyDoesNotProbeAnUnsupportedCLI(t *testing.T) {
	bin, env := probeFixture(t, "agy")
	calls := filepath.Join(t.TempDir(), "args")
	env = append(env, "FAKE_CLI_AGY_USAGE_UNSUPPORTED=1", "FAKE_CLI_AGY_APPEND_ARGS="+calls)
	windows, reason := Agy(context.Background(), bin, env)
	if len(windows) != 0 || reason != UnsupportedCLI {
		t.Fatalf("unexpected response: %v %q", windows, reason)
	}
	got, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "---CALL---\nusage\n--help\n" {
		t.Fatalf("unexpected CLI calls: %s", got)
	}
}

func TestAgyReportsLoginRequired(t *testing.T) {
	bin, env := probeFixture(t, "agy")
	env = append(env, "FAKE_CLI_AGY_USAGE_ERROR="+usageFixture(t, "agy", "unauthenticated.stderr"))
	windows, reason := Agy(context.Background(), bin, env)
	if len(windows) != 0 || reason != LoginRequired {
		t.Fatalf("unexpected agy login result: %v %q", windows, reason)
	}
}

func TestAgyRejectsUsagelessResponses(t *testing.T) {
	for _, sample := range []string{
		"{",
		`{"status":"ERROR","command":{"name":"usage","data":{"groups":[]}}}`,
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":null}]}]}}}`,
	} {
		windows, reason := parseAgy([]byte(sample))
		if len(windows) != 0 || reason != InvalidResponse {
			t.Fatalf("unexpected response for %s: %v %q", sample, windows, reason)
		}
	}
}
