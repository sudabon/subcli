package usage

import (
	"bufio"
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	windows, reason, err := Codex(context.Background(), bin, append(env, "FAKE_CLI_CODEX_USAGE_FIXTURE="+usageFixture(t, "codex", "by-limit-id.json")))
	if reason != "" || err != nil || len(windows) != 1 {
		t.Fatalf("expected one Codex window, got %d with reason=%q err=%v", len(windows), reason, err)
	}
	checkUsageWindow(t, windows[0], Week, "", 55, "2026-12-09T12:00:00Z")
}

func TestCodexPreservesParsedWindowsOnSlowOrFailingShutdown(t *testing.T) {
	bin, env := probeFixture(t, "codex")
	fixture := "FAKE_CLI_CODEX_USAGE_FIXTURE=" + usageFixture(t, "codex", "both.json")

	t.Run("non-zero exit after reply", func(t *testing.T) {
		windows, reason, waitErr := Codex(context.Background(), bin, append(env, fixture, "FAKE_CLI_CODEX_USAGE_POST_REPLY_EXIT=2"))
		if reason != "" || len(windows) != 2 {
			t.Fatalf("expected 2 windows despite shutdown error, got %d reason=%q err=%v", len(windows), reason, waitErr)
		}
		if waitErr == nil {
			t.Errorf("expected shutdown waitErr to be surfaced for logging")
		}
		checkUsageWindow(t, windows[0], FiveHours, "", 80, "2026-12-05T15:00:00Z")
		checkUsageWindow(t, windows[1], Week, "", 40, "2026-12-09T12:00:00Z")
	})

	t.Run("slow exit after reply is terminated without discarding data", func(t *testing.T) {
		start := time.Now()
		windows, reason, _ := Codex(context.Background(), bin, append(env, fixture, "FAKE_CLI_CODEX_USAGE_POST_REPLY_SLEEP=5"))
		if elapsed := time.Since(start); elapsed >= 2*time.Second {
			t.Fatalf("Codex waited too long on slow shutdown: %s", elapsed)
		}
		if reason != "" || len(windows) != 2 {
			t.Fatalf("expected 2 windows despite slow shutdown, got %d reason=%q", len(windows), reason)
		}
	})
}

func TestCodexParseEdgeCasesAndRPCErrors(t *testing.T) {
	t.Run("rejects mismatched limitId", func(t *testing.T) {
		raw := `{"rateLimits":{"limitId":"other","primary":{"usedPercent":20,"windowDurationMins":300,"resetsAt":1796482800}}}`
		windows, reason, err := parseCodex([]byte(raw))
		if len(windows) != 0 || reason != InvalidResponse || err == nil {
			t.Fatalf("parseCodex(mismatched limitId) = (%v, %q, %v), want InvalidResponse", windows, reason, err)
		}
	})

	t.Run("clamps small overshoot and rejects invalid known window", func(t *testing.T) {
		clamped := `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":100.4,"windowDurationMins":300,"resetsAt":1796482800.0},"secondary":{"usedPercent":20,"windowDurationMins":10080,"resetsAt":1796817600}}}`
		windows, reason, err := parseCodex([]byte(clamped))
		if reason != "" || err != nil || len(windows) != 2 {
			t.Fatalf("parseCodex(clamped) = (%v, %q, %v), want 2 windows", windows, reason, err)
		}
		if *windows[0].RemainingPercent != 0 {
			t.Errorf("clamped remaining = %v, want exact 0", *windows[0].RemainingPercent)
		}
		checkUsageWindow(t, windows[0], FiveHours, "", 0, "2026-12-05T15:00:00Z")

		for _, bad := range []string{
			`{"rateLimits":{"limitId":"codex","primary":{"usedPercent":500,"windowDurationMins":300},"secondary":{"usedPercent":20,"windowDurationMins":10080}}}`,
			`{"rateLimits":{"limitId":"codex","primary":{"usedPercent":"bad","windowDurationMins":300},"secondary":{"usedPercent":20,"windowDurationMins":10080}}}`,
			`{"rateLimits":{"limitId":"codex","primary":{"usedPercent":null,"windowDurationMins":300},"secondary":{"usedPercent":20,"windowDurationMins":10080}}}`,
		} {
			windows, reason, err := parseCodex([]byte(bad))
			if len(windows) != 0 || reason != InvalidResponse || err == nil {
				t.Errorf("parseCodex(%s) = (%v, %q, %v), want InvalidResponse", bad, windows, reason, err)
			}
		}
	})

	t.Run("classifies RPC -32601 as UnsupportedCLI", func(t *testing.T) {
		scanner := bufio.NewScanner(strings.NewReader("{\"id\":2,\"error\":{\"code\":-32601,\"message\":\"Method not found\"}}\n"))
		_, reason, err := readRPCReply(scanner, 2)
		if reason != UnsupportedCLI || err == nil {
			t.Fatalf("readRPCReply(-32601) = (%q, %v), want UnsupportedCLI", reason, err)
		}
	})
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
				_, reason, _ := Codex(ctx, bin, env)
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
			case <-time.After(3 * time.Second):
				t.Fatalf("CLI was left waiting for a held pipe after %s (%s)", name, time.Since(start))
			}
		})
	}
}

func TestAgySelectsTheMostLimitedBucketPerGroup(t *testing.T) {
	bin, env := probeFixture(t, "agy")
	windows, reason, err := Agy(context.Background(), bin, append(env, "FAKE_CLI_AGY_USAGE_FIXTURE="+usageFixture(t, "agy", "both.json")))
	if reason != "" || err != nil || len(windows) != 4 {
		t.Fatalf("expected four grouped windows, got %d with reason=%q err=%v", len(windows), reason, err)
	}
	// Exact equality check ensures 100 * 0.58 does not emit 57.99999999999999 in JSON.
	if *windows[0].RemainingPercent != 58 {
		t.Fatalf("gemini 5h remaining_percent = %.17g, want exact 58", *windows[0].RemainingPercent)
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
	windows, reason, err := Agy(context.Background(), bin, env)
	if len(windows) != 0 || reason != UnsupportedCLI || err == nil {
		t.Fatalf("unexpected response: %v %q %v", windows, reason, err)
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
	windows, reason, err := Agy(context.Background(), bin, env)
	if len(windows) != 0 || reason != LoginRequired || err == nil {
		t.Fatalf("unexpected agy login result: %v %q %v", windows, reason, err)
	}
}

func TestAgyRejectsUsagelessResponses(t *testing.T) {
	for _, sample := range []string{
		"{",
		`{"status":"ERROR","command":{"name":"usage","data":{"groups":[]}}}`,
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":null}]}]}}}`,
		// Malformed known bucket must fail closed even when another bucket is valid.
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.5},{"id":"gemini-weekly","window":"weekly","remaining_fraction":"bad"}]}]}}}`,
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.5},{"id":"gemini-weekly","window":"weekly","remaining_fraction":58}]}]}}}`,
	} {
		windows, reason, err := parseAgy([]byte(sample))
		if len(windows) != 0 || reason != InvalidResponse || err == nil {
			t.Fatalf("unexpected response for %s: %v %q %v", sample, windows, reason, err)
		}
	}

	t.Run("classifies JSON auth error as LoginRequired", func(t *testing.T) {
		sample := `{"status":"ERROR","error":"Please sign in to view account usage","command":{"name":"usage","data":{"groups":[]}}}`
		windows, reason, err := parseAgy([]byte(sample))
		if len(windows) != 0 || reason != LoginRequired || err == nil {
			t.Fatalf("unexpected response: %v %q %v", windows, reason, err)
		}
	})

	t.Run("clamps small remaining_fraction overshoot", func(t *testing.T) {
		sample := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":-0.01},{"id":"gemini-weekly","window":"weekly","remaining_fraction":1.02}]}]}}}`
		windows, reason, err := parseAgy([]byte(sample))
		if reason != "" || err != nil || len(windows) != 2 {
			t.Fatalf("unexpected response: %v %q %v", windows, reason, err)
		}
		if *windows[0].RemainingPercent != 0 || *windows[1].RemainingPercent != 100 {
			t.Fatalf("unexpected clamped values: %v, %v", *windows[0].RemainingPercent, *windows[1].RemainingPercent)
		}
	})
}
