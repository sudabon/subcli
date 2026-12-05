package runner_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sudabon/subcli/internal/event"
	"github.com/sudabon/subcli/internal/logging"
	"github.com/sudabon/subcli/internal/provider"
	"github.com/sudabon/subcli/internal/provider/agy"
	"github.com/sudabon/subcli/internal/provider/claude"
	"github.com/sudabon/subcli/internal/provider/codex"
	"github.com/sudabon/subcli/internal/runner"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod not found")
		}
		dir = parent
	}
}

func fakeEnv(t *testing.T, extra ...string) []string {
	t.Helper()
	fakeBin := filepath.Join(repoRoot(t), "testdata", "bin")
	path := fakeBin + string(os.PathListSeparator) + os.Getenv("PATH")
	env := []string{"PATH=" + path}
	for _, kv := range extra {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			env = provider.SetEnv(env, k, v)
		}
	}
	return env
}

func TestRunner_LongLineOver64KB(t *testing.T) {
	const payloadBytes = 512 * 1024 // 512KB (> 64KB bufio.Scanner default limit)
	fakeBin := filepath.Join(repoRoot(t), "testdata", "bin", "claude")

	var texts []string
	res, err := runner.Run(context.Background(), runner.Options{
		BinPath:  fakeBin,
		Provider: claude.New(""),
		Request:  provider.RunRequest{Prompt: "big", Perm: provider.PermReadOnly},
		Auth:     provider.AuthSubscription,
		BaseEnv: fakeEnv(t,
			"FAKE_CLI_MODE=longline",
			"FAKE_CLI_LONG_LINE_BYTES=524288",
		),
		OnEvent: func(ev event.Event) {
			if ev.Kind == event.Text {
				texts = append(texts, ev.Text)
			}
		},
	})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0 (stderr=%q)", res.ExitCode, res.Stderr)
	}
	got := strings.Join(texts, "")
	if len(got) != payloadBytes {
		t.Fatalf("text length = %d, want %d", len(got), payloadBytes)
	}
}

func TestRunner_Stderr64KBRingBufferAndExitCodePropagation(t *testing.T) {
	fakeBin := filepath.Join(repoRoot(t), "testdata", "bin", "codex")
	var logBuf bytes.Buffer
	logger := logging.NewWriter(&logBuf)

	res, err := runner.Run(context.Background(), runner.Options{
		BinPath:  fakeBin,
		Provider: codex.New(""),
		Request:  provider.RunRequest{Prompt: "fail", Perm: provider.PermReadOnly},
		Auth:     provider.AuthSubscription,
		BaseEnv: fakeEnv(t,
			"FAKE_CLI_MODE=stderr_overflow",
			"FAKE_CLI_EXIT_CODE=7",
		),
		Logger: logger,
	})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if res.ExitCode != 7 {
		t.Fatalf("ExitCode = %d, want 7", res.ExitCode)
	}
	if !res.StderrTruncated {
		t.Errorf("expected StderrTruncated=true for >64KB stderr")
	}
	if len(res.Stderr) != runner.DefaultStderrCap {
		t.Errorf("len(Stderr) = %d, want %d", len(res.Stderr), runner.DefaultStderrCap)
	}
	if !strings.Contains(res.Stderr, "STDERR_TAIL_MARKER_END") {
		t.Errorf("Stderr missing tail marker")
	}
	if !strings.Contains(logBuf.String(), "STDERR_TAIL_MARKER_END") {
		t.Errorf("logger output missing stderr tail")
	}
}

func TestRunner_ChildEnvSanitization(t *testing.T) {
	fakeBin := filepath.Join(repoRoot(t), "testdata", "bin", "claude")
	envFile := filepath.Join(t.TempDir(), "env.txt")

	res, err := runner.Run(context.Background(), runner.Options{
		BinPath:  fakeBin,
		Provider: claude.New("MY_ANTHROPIC_KEY"),
		Request:  provider.RunRequest{Prompt: "check env", Perm: provider.PermReadOnly},
		Auth:     provider.AuthSubscription,
		BaseEnv: fakeEnv(t,
			"ANTHROPIC_API_KEY=sk-ant-should-be-stripped",
			"ANTHROPIC_AUTH_TOKEN=tok-should-be-stripped",
			"FAKE_CLI_RECORD_ENV="+envFile,
		),
	})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	data, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read recorded env: %v", err)
	}
	envText := string(data)
	if strings.Contains(envText, "ANTHROPIC_API_KEY=") {
		t.Errorf("ANTHROPIC_API_KEY leaked to child in subscription mode")
	}
	if strings.Contains(envText, "ANTHROPIC_AUTH_TOKEN=") {
		t.Errorf("ANTHROPIC_AUTH_TOKEN leaked to child in subscription mode")
	}
}

func TestRunner_TimeoutAndSignalEscalation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX signal escalation test runs on Unix")
	}

	fakeBin := filepath.Join(repoRoot(t), "testdata", "bin", "claude")

	t.Run("ignores SIGINT and SIGTERM then killed by SIGKILL", func(t *testing.T) {
		sigLog := filepath.Join(t.TempDir(), "signals.log")
		ready := make(chan struct{}, 1)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go func() {
			<-ready
			time.Sleep(50 * time.Millisecond)
			cancel()
		}()

		start := time.Now()
		res, err := runner.Run(ctx, runner.Options{
			BinPath:     fakeBin,
			Provider:    claude.New(""),
			Request:     provider.RunRequest{Prompt: "trap", Perm: provider.PermReadOnly},
			Auth:        provider.AuthSubscription,
			GracePeriod: 150 * time.Millisecond,
			BaseEnv: fakeEnv(t,
				"FAKE_CLI_MODE=signal",
				"FAKE_CLI_IGNORE_SIGINT=1",
				"FAKE_CLI_IGNORE_SIGTERM=1",
				"FAKE_CLI_SIGNAL_LOG="+sigLog,
			),
			OnEvent: func(ev event.Event) {
				if ev.Kind == event.SessionStarted {
					select {
					case ready <- struct{}{}:
					default:
					}
				}
			},
		})
		elapsed := time.Since(start)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if !res.Canceled || res.ExitCode == 0 {
			t.Errorf("res = %+v, want Canceled=true and non-zero ExitCode", res)
		}
		if elapsed < 250*time.Millisecond {
			t.Errorf("elapsed = %v, expected at least two grace intervals (~300ms)", elapsed)
		}
		data, readErr := os.ReadFile(sigLog)
		if readErr != nil {
			t.Fatalf("read signal log: %v", readErr)
		}
		sigs := string(data)
		if !strings.Contains(sigs, "SIGINT") || !strings.Contains(sigs, "SIGTERM") {
			t.Errorf("expected both SIGINT and SIGTERM before SIGKILL, got:\n%s", sigs)
		}
	})

	t.Run("timeout stops sleeping child", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()

		res, err := runner.Run(ctx, runner.Options{
			BinPath:     fakeBin,
			Provider:    claude.New(""),
			Request:     provider.RunRequest{Prompt: "sleep", Perm: provider.PermReadOnly},
			Auth:        provider.AuthSubscription,
			GracePeriod: 100 * time.Millisecond,
			BaseEnv: fakeEnv(t,
				"FAKE_CLI_MODE=sleep",
				"FAKE_CLI_SLEEP_SEC=30",
			),
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", err)
		}
		if !res.TimedOut || res.ExitCode == 0 {
			t.Errorf("res = %+v, want TimedOut=true and non-zero ExitCode", res)
		}
	})
}

func TestRunner_FixtureReplay(t *testing.T) {
	root := repoRoot(t)
	fakeBin := filepath.Join(root, "testdata", "bin", "claude")
	fixture := filepath.Join(root, "testdata", "claude", "tool_use.ndjson")

	var kinds []event.Kind
	res, err := runner.Run(context.Background(), runner.Options{
		BinPath:  fakeBin,
		Provider: claude.New(""),
		Request:  provider.RunRequest{Prompt: "replay", Perm: provider.PermReadOnly},
		Auth:     provider.AuthSubscription,
		BaseEnv: fakeEnv(t,
			"FAKE_CLI_MODE=fixture",
			"FAKE_CLI_FIXTURE="+fixture,
		),
		OnEvent: func(ev event.Event) {
			kinds = append(kinds, ev.Kind)
		},
	})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}

	seen := make(map[event.Kind]bool)
	for _, k := range kinds {
		seen[k] = true
	}
	for _, want := range []event.Kind{
		event.SessionStarted,
		event.ToolCall,
		event.ToolResult,
		event.Text,
		event.Usage,
		event.Completed,
	} {
		if !seen[want] {
			t.Errorf("missing expected event kind %q (got %v)", want, kinds)
		}
	}
}

func TestRunnerMalformedResultIsReported(t *testing.T) {
	fixture := filepath.Join(t.TempDir(), "invalid.ndjson")
	if err := os.WriteFile(fixture, []byte("{\"type\":\"result\",\"usage\":\"unexpected\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	var events []event.Event
	res, err := runner.Run(t.Context(), runner.Options{
		BinPath: filepath.Join(repoRoot(t), "testdata", "bin", "claude"), Provider: claude.New(""),
		Request: provider.RunRequest{Prompt: "hello"}, Auth: provider.AuthSubscription,
		BaseEnv: fakeEnv(t, "FAKE_CLI_FIXTURE="+fixture), Logger: logging.NewWriter(&logs),
		OnEvent: func(ev event.Event) { events = append(events, ev) },
	})
	if err == nil || res.ExitCode == 0 || !strings.Contains(logs.String(), "provider parse error") || len(events) != 1 || events[0].Kind != event.Unknown {
		t.Fatalf("result = %+v, error = %v, events = %v, log = %s", res, err, events, logs.String())
	}
}

func TestRunnerCodexDashPromptIsSentOnStdin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake CLIs are POSIX shell scripts")
	}
	dir := t.TempDir()
	stdinFile := filepath.Join(dir, "stdin")
	argsFile := filepath.Join(dir, "args")
	res, err := runner.Run(context.Background(), runner.Options{
		BinPath:  filepath.Join(repoRoot(t), "testdata", "bin", "codex"),
		Provider: codex.New(""),
		Request:  provider.RunRequest{Prompt: "-", Perm: provider.PermReadOnly},
		Auth:     provider.AuthSubscription,
		BaseEnv: fakeEnv(t,
			"FAKE_CLI_FIXTURE="+filepath.Join(repoRoot(t), "testdata", "codex", "success.ndjson"),
			"FAKE_CLI_RECORD_STDIN="+stdinFile,
			"FAKE_CLI_RECORD_ARGS="+argsFile,
		),
	})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("Run = %+v, %v; want success", res, err)
	}
	stdin, err := os.ReadFile(stdinFile)
	if err != nil {
		t.Fatalf("read recorded stdin: %v", err)
	}
	if string(stdin) != "-" {
		t.Errorf("stdin = %q, want %q", stdin, "-")
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read recorded args: %v", err)
	}
	if !strings.HasSuffix(string(args), "--\n-\n") {
		t.Errorf("args = %q, want the prompt after --", args)
	}
}

func TestRunner_AgyAuthPropagationAndEnvSanitization(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake CLIs are POSIX shell scripts")
	}
	fakeBin := filepath.Join(repoRoot(t), "testdata", "bin", "agy")

	cases := []struct {
		name              string
		auth              provider.AuthMode
		wantModelProvider string
		wantGeminiKey     string
	}{
		{
			name:              "subscription",
			auth:              provider.AuthSubscription,
			wantModelProvider: `"modelProvider":""`,
			wantGeminiKey:     "",
		},
		{
			name:              "api_key",
			auth:              provider.AuthAPIKey,
			wantModelProvider: `"modelProvider":"gemini"`,
			wantGeminiKey:     "AIzaCustomRunnerKey",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			argsFile := filepath.Join(t.TempDir(), "agy.args")
			envFile := filepath.Join(t.TempDir(), "agy.env")

			res, err := runner.Run(context.Background(), runner.Options{
				BinPath:  fakeBin,
				Provider: agy.New("CUSTOM_GEMINI_KEY"),
				Request:  provider.RunRequest{Prompt: "hello", Perm: provider.PermReadOnly},
				Auth:     tc.auth,
				BaseEnv: fakeEnv(t,
					"CUSTOM_GEMINI_KEY=AIzaCustomRunnerKey",
					"GEMINI_API_KEY=AIzaAmbientKey",
					"GOOGLE_API_KEY=AIzaAmbientGoogleKey",
					"GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:9999",
					"AGY_ADC_AUTH=true",
					"AGY_ACCOUNT=other@example.com",
					"AGY_BUSINESS_PAYGO_TIER=1",
					"ANTIGRAVITY_AGENT=1",
					"ANTIGRAVITY_CONVERSATION_ID=parent-conv-999",
					"ANTIGRAVITY_CSRF_TOKEN=secret-csrf",
					"FAKE_CLI_RECORD_ARGS="+argsFile,
					"FAKE_CLI_RECORD_ENV="+envFile,
				),
			})
			if err != nil || res.ExitCode != 0 {
				t.Fatalf("Run = (%+v, %v), want exit 0", res, err)
			}

			argsText, err := os.ReadFile(argsFile)
			if err != nil {
				t.Fatalf("read args: %v", err)
			}
			if !strings.Contains(string(argsText), tc.wantModelProvider) {
				t.Errorf("recorded args missing %s:\n%s", tc.wantModelProvider, string(argsText))
			}

			envBytes, err := os.ReadFile(envFile)
			if err != nil {
				t.Fatalf("read env: %v", err)
			}
			envLines := strings.Split(strings.TrimSpace(string(envBytes)), "\n")
			for _, stripped := range []string{
				"GOOGLE_API_KEY",
				"GOOGLE_GEMINI_BASE_URL",
				"AGY_ADC_AUTH",
				"AGY_ACCOUNT",
				"AGY_BUSINESS_PAYGO_TIER",
				"ANTIGRAVITY_AGENT",
				"ANTIGRAVITY_CONVERSATION_ID",
				"ANTIGRAVITY_CSRF_TOKEN",
			} {
				if val, ok := provider.LookupEnvSlice(envLines, stripped); ok {
					t.Errorf("expected %s to be stripped, got %q", stripped, val)
				}
			}

			gotKey, hasKey := provider.LookupEnvSlice(envLines, "GEMINI_API_KEY")
			if tc.wantGeminiKey == "" {
				if hasKey {
					t.Errorf("GEMINI_API_KEY should be stripped in subscription mode, got %q", gotKey)
				}
			} else if !hasKey || gotKey != tc.wantGeminiKey {
				t.Errorf("GEMINI_API_KEY = (%q, %v), want (%q, true)", gotKey, hasKey, tc.wantGeminiKey)
			}
		})
	}

	t.Run("rejects empty auth before launching child", func(t *testing.T) {
		invLog := filepath.Join(t.TempDir(), "invocations.log")
		res, err := runner.Run(context.Background(), runner.Options{
			BinPath:  fakeBin,
			Provider: agy.New(""),
			Request:  provider.RunRequest{Prompt: "hello", Perm: provider.PermReadOnly},
			Auth:     "",
			BaseEnv:  fakeEnv(t, "FAKE_CLI_INVOCATION_LOG="+invLog),
		})
		if err == nil || res.Started {
			t.Fatalf("Run with empty Auth = (%+v, %v), want pre-launch error", res, err)
		}
		if _, statErr := os.Stat(invLog); !os.IsNotExist(statErr) {
			t.Fatalf("child process must not start when Auth is empty")
		}
	})
}

func TestRunner_AgyTerminalResultAndConversationIDValidation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake CLIs are POSIX shell scripts")
	}
	fakeBin := filepath.Join(repoRoot(t), "testdata", "bin", "agy")

	t.Run("uses terminal result conversation_id over init conversation_id", func(t *testing.T) {
		res, err := runner.Run(context.Background(), runner.Options{
			BinPath:  fakeBin,
			Provider: agy.New(""),
			Request:  provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly},
			Auth:     provider.AuthSubscription,
			BaseEnv: fakeEnv(t,
				"FAKE_CLI_AGY_INIT_CONV_ID=init-conv-ignored",
				"FAKE_CLI_AGY_CONV_ID=terminal-conv-final",
			),
		})
		if err != nil || res.ExitCode != 0 {
			t.Fatalf("Run = (%+v, %v), want success", res, err)
		}
		if res.TerminalSessionID != "terminal-conv-final" {
			t.Errorf("TerminalSessionID = %q, want terminal-conv-final", res.TerminalSessionID)
		}
	})

	t.Run("resume succeeds when terminal conversation_id matches", func(t *testing.T) {
		res, err := runner.Run(context.Background(), runner.Options{
			BinPath:  fakeBin,
			Provider: agy.New(""),
			Request:  provider.RunRequest{Prompt: "continue", Perm: provider.PermReadOnly, ProviderSessionID: "conv-match-123"},
			Auth:     provider.AuthSubscription,
			BaseEnv:  fakeEnv(t),
		})
		if err != nil || res.ExitCode != 0 {
			t.Fatalf("Run = (%+v, %v), want success", res, err)
		}
		if res.TerminalSessionID != "conv-match-123" {
			t.Errorf("TerminalSessionID = %q, want conv-match-123", res.TerminalSessionID)
		}
	})

	failModes := []struct {
		name    string
		mode    string
		sessID  string
		wantErr string
	}{
		{name: "missing terminal result with exit 0", mode: "missing_result"},
		{name: "empty stdout with exit 0", mode: "empty_stdout"},
		{name: "successful result with empty conversation_id", mode: "empty_terminal_id", wantErr: "会話 ID が含まれていません"},
		{name: "malformed result JSON with exit 0", mode: "malformed_result"},
		{name: "result status ERROR with exit 0", mode: "result_error"},
		{name: "mismatched resume conversation_id with exit 0", mode: "mismatched_conv", sessID: "conv-expected-1"},
	}
	for _, tc := range failModes {
		t.Run(tc.name, func(t *testing.T) {
			res, err := runner.Run(context.Background(), runner.Options{
				BinPath:  fakeBin,
				Provider: agy.New(""),
				Request:  provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly, ProviderSessionID: tc.sessID},
				Auth:     provider.AuthSubscription,
				BaseEnv:  fakeEnv(t, "FAKE_CLI_AGY_MODE="+tc.mode, "FAKE_CLI_AGY_EXIT_CODE=0"),
			})
			if res.ExitCode != 1 {
				t.Errorf("ExitCode = %d, want 1 (err=%v)", res.ExitCode, err)
			}
			if tc.mode != "result_error" && err == nil {
				t.Fatalf("expected non-nil error for mode=%s", tc.mode)
			}
			if tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}

	t.Run("propagates non-zero child exit code", func(t *testing.T) {
		res, err := runner.Run(context.Background(), runner.Options{
			BinPath:  fakeBin,
			Provider: agy.New(""),
			Request:  provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly},
			Auth:     provider.AuthSubscription,
			BaseEnv:  fakeEnv(t, "FAKE_CLI_AGY_MODE=missing_result", "FAKE_CLI_AGY_EXIT_CODE=4"),
		})
		if err != nil {
			t.Errorf("unexpected stream err when child already exited non-zero: %v", err)
		}
		if res.ExitCode != 4 {
			t.Errorf("ExitCode = %d, want 4", res.ExitCode)
		}
	})
}

func TestRunner_AgySoftDenyDetectionAnd64KBOverflow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake CLIs are POSIX shell scripts")
	}
	fakeBin := filepath.Join(repoRoot(t), "testdata", "bin", "agy")

	for _, mode := range []string{"soft_deny", "soft_deny_overflow"} {
		t.Run(mode, func(t *testing.T) {
			res, err := runner.Run(context.Background(), runner.Options{
				BinPath:  fakeBin,
				Provider: agy.New(""),
				Request:  provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly},
				Auth:     provider.AuthSubscription,
				BaseEnv:  fakeEnv(t, "FAKE_CLI_AGY_MODE="+mode),
			})
			if err != nil || res.ExitCode != 0 {
				t.Fatalf("Run(%s) = (%+v, %v), want exit 0", mode, res, err)
			}
			if res.SoftDenyCount != 1 {
				t.Errorf("SoftDenyCount = %d, want 1", res.SoftDenyCount)
			}
			if len(res.SoftDenyActions) != 1 || res.SoftDenyActions[0] != "command" {
				t.Errorf("SoftDenyActions = %q, want [command]", res.SoftDenyActions)
			}
			if mode == "soft_deny_overflow" {
				if !res.StderrTruncated {
					t.Errorf("expected StderrTruncated=true for soft_deny_overflow")
				}
				if strings.Contains(res.Stderr, "auto-denied") {
					t.Errorf("expected soft-deny notice to be evicted from trailing 64KB buffer")
				}
			}
		})
	}

	t.Run("detects stderr soft-deny notice without trailing newline via Finish", func(t *testing.T) {
		script := filepath.Join(t.TempDir(), "agy-no-newline")
		content := `#!/bin/sh
printf 'jetski: no output produced — a tool required the "write_file" permission that headless mode cannot prompt for, so it was auto-denied.' >&2
printf '{"event":"init","conversation_id":"conv-nonl"}\n'
printf '{"event":"result","result":{"conversation_id":"conv-nonl","status":"SUCCESS","response":"ok"}}\n'
`
		if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		res, err := runner.Run(context.Background(), runner.Options{
			BinPath:  script,
			Provider: agy.New(""),
			Request:  provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly},
			Auth:     provider.AuthSubscription,
			BaseEnv:  fakeEnv(t),
		})
		if err != nil || res.ExitCode != 0 {
			t.Fatalf("Run(no newline) = (%+v, %v), want exit 0", res, err)
		}
		if res.SoftDenyCount != 1 || len(res.SoftDenyActions) != 1 || res.SoftDenyActions[0] != "write_file" {
			t.Errorf("SoftDeny = (%d, %q), want (1, [write_file])", res.SoftDenyCount, res.SoftDenyActions)
		}
	})

	t.Run("detects soft-deny from stdout step_update when stderr notice is absent and avoids double-counting", func(t *testing.T) {
		script := filepath.Join(t.TempDir(), "agy-step-softdeny")
		content := `#!/bin/sh
if [ "${WITH_STDERR:-0}" = "1" ]; then
  printf 'jetski: no output produced — a tool required the "command" permission that headless mode cannot prompt for, so it was auto-denied.\n' >&2
fi
printf '{"event":"init","conversation_id":"conv-step"}\n'
printf '{"event":"step_update","step_update":{"conversation_id":"conv-step","step_index":1,"state":"ERROR","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","error":{"type":"TOOL_ERROR","message":"user denied permission"}}}}\n'
printf '{"event":"result","result":{"conversation_id":"conv-step","status":"SUCCESS","response":"continued"}}\n'
`
		if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}

		// Stdout-only fallback
		res, err := runner.Run(context.Background(), runner.Options{
			BinPath:  script,
			Provider: agy.New(""),
			Request:  provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly},
			Auth:     provider.AuthSubscription,
			BaseEnv:  fakeEnv(t),
		})
		if err != nil || res.ExitCode != 0 {
			t.Fatalf("Run(stdout fallback) = (%+v, %v), want exit 0", res, err)
		}
		if res.SoftDenyCount != 1 || len(res.SoftDenyActions) != 1 || res.SoftDenyActions[0] != "run_command" {
			t.Errorf("stdout fallback SoftDeny = (%d, %q), want (1, [run_command])", res.SoftDenyCount, res.SoftDenyActions)
		}

		// Both stdout and stderr: count stays 1 (not double-counted) and stderr permission category is kept.
		resBoth, err := runner.Run(context.Background(), runner.Options{
			BinPath:  script,
			Provider: agy.New(""),
			Request:  provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly},
			Auth:     provider.AuthSubscription,
			BaseEnv:  fakeEnv(t, "WITH_STDERR=1"),
		})
		if err != nil || resBoth.ExitCode != 0 {
			t.Fatalf("Run(both) = (%+v, %v), want exit 0", resBoth, err)
		}
		if resBoth.SoftDenyCount != 1 || len(resBoth.SoftDenyActions) != 1 || resBoth.SoftDenyActions[0] != "command" {
			t.Errorf("both SoftDeny = (%d, %q), want (1, [command])", resBoth.SoftDenyCount, resBoth.SoftDenyActions)
		}
	})

	t.Run("rejects mismatched Request.Auth and Options.Auth", func(t *testing.T) {
		_, err := runner.Run(context.Background(), runner.Options{
			BinPath:  fakeBin,
			Provider: agy.New(""),
			Request:  provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly, Auth: provider.AuthAPIKey},
			Auth:     provider.AuthSubscription,
			BaseEnv:  fakeEnv(t),
		})
		if err == nil || !strings.Contains(err.Error(), "auth mode mismatch") {
			t.Fatalf("expected auth mode mismatch error, got %v", err)
		}
	})
}
