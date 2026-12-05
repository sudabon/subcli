package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sudabon/subcli/internal/config"
	"github.com/sudabon/subcli/internal/logging"
	"github.com/sudabon/subcli/internal/provider"
)

func TestStatusJSON_PartialFailurePreservesZeroAndMissingWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell CLI fixtures")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	fixtures := filepath.Join(testRepoRoot(t), "testdata", "usage")
	codexEnv, agyEnv := filepath.Join(t.TempDir(), "codex-env"), filepath.Join(t.TempDir(), "agy-env")
	var stdout, stderr, logBuf bytes.Buffer
	deps := testDeps(t)
	deps.Stdout, deps.Stderr = &stdout, &stderr
	deps.Logger = logging.NewWriter(&logBuf)
	deps.Environ = func() []string {
		return append(fakeCLIEnv(),
			"FAKE_CLI_RECORD_ENV="+codexEnv,
			"FAKE_CLI_AGY_RECORD_ENV="+agyEnv,
			"OPENAI_API_KEY=test-codex-auth", "GEMINI_API_KEY=test-agy-auth",
			"AGY_ACCOUNT=test-agy-override",
			"FAKE_CLI_CODEX_USAGE_FIXTURE="+filepath.Join(fixtures, "codex", "weekly-only.json"),
			"FAKE_CLI_AGY_USAGE_ERROR="+filepath.Join(fixtures, "agy", "unauthenticated.stderr"))
	}
	cmd := NewRootCmd(deps)
	cmd.SetArgs([]string{"status", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var result struct {
		SchemaVersion int `json:"schema_version"`
		Providers     map[string]struct {
			State   string
			Reason  *string
			Source  string
			Windows []struct {
				Period           string
				RemainingPercent *float64 `json:"remaining_percent"`
				ResetsAt         string   `json:"resets_at"`
			}
		}
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("expected a single JSON object: %v\n%s", err, &stdout)
	}
	if result.SchemaVersion != 1 || len(result.Providers) != 3 {
		t.Fatalf("unexpected document: %s", &stdout)
	}
	if claude := result.Providers["claude"]; claude.State != "waiting" || claude.Windows == nil || len(claude.Windows) != 0 {
		t.Fatalf("expected an empty Claude result: %s", &stdout)
	}
	if agy := result.Providers["agy"]; agy.State != "unavailable" || agy.Reason == nil || *agy.Reason != "login_required" {
		t.Fatalf("expected a login failure: %s", &stdout)
	}
	codex := result.Providers["codex"]
	if codex.State != "available" || codex.Source != "codex_app_server" || len(codex.Windows) != 1 {
		t.Fatalf("expected a weekly-only Codex result: %s", &stdout)
	}
	window := codex.Windows[0]
	if window.Period != "1w" || window.RemainingPercent == nil || *window.RemainingPercent != 0 || window.ResetsAt != "2026-12-09T12:00:00Z" {
		t.Fatalf("unexpected Codex window: %s", &stdout)
	}
	if !strings.Contains(stderr.String(), "agy") || strings.Contains(stderr.String(), "Please sign in to view account usage") {
		t.Fatalf("expected a sanitized agy diagnostic: %q", stderr.String())
	}
	if !strings.Contains(logBuf.String(), "status probe failed") || !strings.Contains(logBuf.String(), "login_required") {
		t.Errorf("expected failed status probe details in logger, got:\n%s", logBuf.String())
	}
	for path, forbidden := range map[string][]string{
		codexEnv: {"OPENAI_API_KEY="}, agyEnv: {"GEMINI_API_KEY=", "AGY_ACCOUNT="},
	} {
		env, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range forbidden {
			if bytes.Contains(env, []byte(key)) {
				t.Errorf("subscription probe inherited %s", key)
			}
		}
	}
}

func TestStatusTable_PipeOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell CLI fixtures")
	}
	fixtures := filepath.Join(testRepoRoot(t), "testdata", "usage")
	fixedNow := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	t.Run("partial_failure_weekly_only", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		pipeR, pipeW, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer pipeR.Close()

		var stderr bytes.Buffer
		deps := testDeps(t)
		deps.Now = func() time.Time { return fixedNow }
		deps.Stdout, deps.Stderr = pipeW, &stderr
		deps.Environ = func() []string {
			return append(fakeCLIEnv(),
				"FAKE_CLI_CODEX_USAGE_FIXTURE="+filepath.Join(fixtures, "codex", "weekly-only.json"),
				"FAKE_CLI_AGY_USAGE_ERROR="+filepath.Join(fixtures, "agy", "unauthenticated.stderr"))
		}

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"status"})
		execErr := cmd.Execute()
		pipeW.Close()
		if execErr != nil {
			t.Fatalf("expected exit code 0, got error: %v", execErr)
		}

		raw, err := io.ReadAll(pipeR)
		if err != nil {
			t.Fatal(err)
		}
		out := string(raw)
		if strings.Contains(out, "\x1b") {
			t.Errorf("pipe output must not contain ANSI escape sequences:\n%q", out)
		}
		want := strings.Join([]string{
			"LANE    WINDOW       GAUGE           USED   RESET  FR  DETAIL",
			"claude  --                             --      --  ✕   取得できません / 未受信",
			"codex   weekly       ██████████████  100%    4d2h  ●",
			"agy     --                             --      --  ✕   取得できません / 要再認証",
		}, "\n") + "\n"
		if out != want {
			t.Errorf("table output mismatch\n--- got ---\n%s--- want ---\n%s", out, want)
		}
	})

	t.Run("all_three_providers", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		claudeFixture, err := os.ReadFile(filepath.Join(fixtures, "claude", "both.json"))
		if err != nil {
			t.Fatal(err)
		}
		observed := time.Date(2026, 12, 5, 9, 57, 0, 0, time.UTC)

		recordDeps := testDeps(t)
		recordDeps.Now = func() time.Time { return observed }
		recordDeps.Stdin = bytes.NewReader(claudeFixture)
		recordDeps.Stdout, recordDeps.Stderr = io.Discard, io.Discard
		recordCmd := NewRootCmd(recordDeps)
		recordCmd.SetArgs([]string{"status", "record-claude"})
		if err := recordCmd.Execute(); err != nil {
			t.Fatal(err)
		}

		pipeR, pipeW, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer pipeR.Close()

		var stderr bytes.Buffer
		deps := testDeps(t)
		deps.Now = func() time.Time { return fixedNow }
		deps.Stdout, deps.Stderr = pipeW, &stderr
		deps.Environ = func() []string {
			return append(fakeCLIEnv(),
				"FAKE_CLI_CODEX_USAGE_FIXTURE="+filepath.Join(fixtures, "codex", "both.json"),
				"FAKE_CLI_AGY_USAGE_FIXTURE="+filepath.Join(fixtures, "agy", "both.json"))
		}

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"status"})
		execErr := cmd.Execute()
		pipeW.Close()
		if execErr != nil {
			t.Fatalf("expected exit code 0, got error: %v", execErr)
		}

		raw, err := io.ReadAll(pipeR)
		if err != nil {
			t.Fatal(err)
		}
		out := string(raw)
		if strings.Contains(out, "\x1b") {
			t.Errorf("pipe output must not contain ANSI escape sequences:\n%q", out)
		}
		want := strings.Join([]string{
			"LANE    WINDOW       GAUGE           USED   RESET  FR  DETAIL",
			"claude  5h           ▒▒▒▒░░░░░░░░░░   26%   5h00m  ◐   12-05 09:57 受信",
			"claude  weekly       ░░░░░░░░░░░░░░    0%    4d2h  ◐   12-05 09:57 受信",
			"codex   5h           ▒▒▒░░░░░░░░░░░   20%   5h00m  ●",
			"codex   weekly       ▒▒▒▒▒▒▒▒░░░░░░   60%    4d2h  ●",
			"agy     gemini 5h    ▒▒▒▒▒▒░░░░░░░░   42%   5h00m  ●",
			"agy     gemini wk    ▒▒▒▒▒▒▒▒░░░░░░   60%    5d2h  ●",
			"agy     3p 5h        ░░░░░░░░░░░░░░    0%      --  ●",
			"agy     3p wk        ██████████████  100%    4d2h  ●",
		}, "\n") + "\n"
		if out != want {
			t.Errorf("table output mismatch\n--- got ---\n%s--- want ---\n%s", out, want)
		}
	})
}

func TestStatusJSON_SkipsUnpermittedProbes(t *testing.T) {
	var stdout, stderr bytes.Buffer
	deps := testDeps(t)
	deps.Stdout, deps.Stderr = &stdout, &stderr
	deps.LoadConfig = func() (config.Config, error) {
		cfg := config.Default()
		cfg.Providers.Claude.Auth = provider.AuthAPIKey
		cfg.Providers.Codex.Auth = provider.AuthAPIKey
		cfg.Providers.Agy.Auth = provider.AuthMode("unrecognized")
		return cfg, nil
	}
	deps.LookPath = func(name string) (string, error) {
		t.Fatalf("unexpected binary lookup for %s", name)
		return "", os.ErrNotExist
	}
	cmd := NewRootCmd(deps)
	cmd.SetArgs([]string{"status", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Providers map[string]struct{ State, Reason string }
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude", "codex"} {
		if got := result.Providers[name]; got.State != "not_applicable" || got.Reason != "api_key_mode" {
			t.Errorf("%s: unexpected state: %+v", name, got)
		}
	}
	if got := result.Providers["agy"]; got.State != "unavailable" || got.Reason != "policy_denied" || !strings.Contains(stderr.String(), "https://") {
		t.Fatalf("missing policy denial: %s\n%s", &stdout, &stderr)
	}
}

func TestStatusRecordClaude_UsesOnlyLocalState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	deps := testDeps(t)
	deps.Now = func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) }
	deps.Stdin = strings.NewReader(`{"rate_limits":{"five_hour":{"used_percentage":25}},"other":"private input"}`)
	deps.Stdout, deps.Stderr = &stdout, &stderr
	deps.LookPath = func(name string) (string, error) {
		t.Fatalf("recording attempted a lookup for %s", name)
		return "", os.ErrNotExist
	}
	record := NewRootCmd(deps)
	record.SetArgs([]string{"status", "record-claude"})
	if err := record.Execute(); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("unexpected recorder output: %q / %q", stdout.String(), stderr.String())
	}
	deps.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
	status := NewRootCmd(deps)
	status.SetArgs([]string{"status"})
	if err := status.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "25%") || !strings.Contains(stdout.String(), "◐") || !strings.Contains(stdout.String(), "12-05 12:00 受信") || strings.Contains(stdout.String(), "private input") {
		t.Fatalf("unexpected recorded value: %s", &stdout)
	}
}

func TestStatusCommandErrors(t *testing.T) {
	t.Run("argument", func(t *testing.T) {
		cmd := NewRootCmd(testDeps(t))
		cmd.SetArgs([]string{"status", "unrecognized"})
		if err := cmd.Execute(); err == nil {
			t.Fatal("unexpected success")
		}
	})
	t.Run("config", func(t *testing.T) {
		deps := testDeps(t)
		deps.LoadConfig = func() (config.Config, error) { return config.Config{}, os.ErrPermission }
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"status", "--json"})
		if err := cmd.Execute(); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("expected config error, got %v", err)
		}
	})
	t.Run("output", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		deps := testDeps(t)
		deps.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
		reader, writer := io.Pipe()
		reader.Close()
		defer writer.Close()
		deps.Stdout = writer
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"status", "--json"})
		if err := cmd.Execute(); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("expected output error, got %v", err)
		}
	})
	t.Run("record-claude logs malformed input error", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		var logBuf bytes.Buffer
		deps := testDeps(t)
		deps.Logger = logging.NewWriter(&logBuf)
		deps.Stdin = strings.NewReader(`{"rate_limits":{"five_hour":{"used_percentage":"bad"}}}`)
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"status", "record-claude"})
		if err := cmd.Execute(); err == nil {
			t.Fatal("expected error for malformed rate_limits")
		}
		if !strings.Contains(logBuf.String(), "status record-claude failed") {
			t.Errorf("expected record-claude failure in log, got:\n%s", logBuf.String())
		}
	})
}
