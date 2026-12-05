package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sudabon/subcli/internal/config"
	"github.com/sudabon/subcli/internal/event"
	"github.com/sudabon/subcli/internal/provider"
	"github.com/sudabon/subcli/internal/render"
)

func TestCompareCmd_ClaudeAndCodex_TTYAndJSONL(t *testing.T) {
	workDir := t.TempDir()

	t.Run("side-by-side TTY on wide terminal", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Getwd = func() (string, error) { return workDir, nil }
		deps.TermWidth = func() int { return 120 }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"compare", "--providers", "claude,codex", "要約して"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("compare error: %v (stderr=%s)", err, stderr.String())
		}

		out := stdout.String()
		for _, want := range []string{
			"[claude]",
			"[codex]",
			"─┼─",
			"hello from fake claude",
			"hello from fake codex",
			render.SubscriptionCostDisclaimer,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("wide compare output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("stacked layout when piped", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Getwd = func() (string, error) { return workDir, nil }
		t.Setenv("COLUMNS", "240")
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"compare", "--providers", "claude,codex", "要約して"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("compare narrow error: %v", err)
		}

		out := stdout.String()
		if strings.Contains(out, "─┼─") {
			t.Errorf("narrow output should stack vertically, not side-by-side:\n%s", out)
		}
		if !strings.Contains(out, "=== [claude] ===") || !strings.Contains(out, "=== [codex] ===") {
			t.Errorf("narrow output missing stacked headers:\n%s", out)
		}
	})

	t.Run("--json outputs normalized JSONL with provider tags", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Getwd = func() (string, error) { return workDir, nil }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"compare", "--providers", "claude,codex", "--json", "要約して"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("compare --json error: %v (stderr=%s)", err, stderr.String())
		}

		lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
		if len(lines) < 4 {
			t.Fatalf("expected >=4 JSONL lines, got %d:\n%s", len(lines), stdout.String())
		}
		seenProviders := map[string]bool{}
		for i, line := range lines {
			var ev render.CompareJSONLEvent
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				t.Fatalf("line %d invalid JSON: %v (%s)", i, err, line)
			}
			if ev.Provider == "" {
				t.Errorf("line %d missing provider: %s", i, line)
			}
			seenProviders[ev.Provider] = true
		}
		if !seenProviders["claude"] || !seenProviders["codex"] {
			t.Errorf("expected events from both claude and codex, got %v", seenProviders)
		}
	})
}

func TestCompareCmd_AgyThreeProviders_SubscriptionAndAPIKey(t *testing.T) {
	for _, tc := range []struct {
		name          string
		auth          provider.AuthMode
		customKeyEnv  string
		wantGeminiKey string
	}{
		{name: "subscription", auth: provider.AuthSubscription},
		{name: "api_key custom", auth: provider.AuthAPIKey, customKeyEnv: "CUSTOM_GEMINI_KEY", wantGeminiKey: "AIzaCompareKey"},
		{name: "api_key default", auth: provider.AuthAPIKey, wantGeminiKey: "AIzaDefaultCompareKey"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			argsFile := filepath.Join(t.TempDir(), "agy.args")
			envFile := filepath.Join(t.TempDir(), "agy.env")
			baseEnv := fakeCLIEnv()
			baseEnv = provider.SetEnv(baseEnv, "CUSTOM_GEMINI_KEY", "AIzaCompareKey")
			baseEnv = provider.SetEnv(baseEnv, "GEMINI_API_KEY", "AIzaDefaultCompareKey")
			baseEnv = provider.SetEnv(baseEnv, "GOOGLE_GEMINI_BASE_URL", "http://127.0.0.1:9999")
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_RECORD_ARGS", argsFile)
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_RECORD_ENV", envFile)
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_TEXT", "agy final compare text")
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_INTERMEDIATE_DELTA", "agy-draft-ignored")

			var stdout, stderr bytes.Buffer
			deps := testDeps(t)
			deps.LoadConfig = func() (config.Config, error) {
				cfg := config.Default()
				cfg.Providers.Agy.Auth = tc.auth
				if tc.customKeyEnv != "" {
					cfg.Providers.Agy.APIKeyEnv = tc.customKeyEnv
				}
				return cfg, nil
			}
			deps.Environ = func() []string { return baseEnv }
			deps.Getwd = func() (string, error) { return t.TempDir(), nil }
			deps.TermWidth = func() int { return 140 }
			deps.Stdout = &stdout
			deps.Stderr = &stderr

			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"compare", "--providers", "claude,codex,agy", "要約して"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("compare 3 providers (%s) error: %v (stderr=%s)", tc.name, err, stderr.String())
			}
			out := stdout.String()
			for _, want := range []string{"[claude]", "[codex]", "[agy]", "agy final compare text"} {
				if !strings.Contains(out, want) {
					t.Errorf("compare output missing %q:\n%s", want, out)
				}
			}
			if strings.Contains(out, "agy-draft-ignored") {
				t.Errorf("compare output must use final response, not intermediate delta:\n%s", out)
			}

			argsBytes, _ := os.ReadFile(argsFile)
			envBytes, _ := os.ReadFile(envFile)
			if tc.auth == provider.AuthAPIKey {
				if !strings.Contains(string(argsBytes), `"modelProvider":"gemini"`) || !strings.Contains(string(envBytes), "GEMINI_API_KEY="+tc.wantGeminiKey+"\n") {
					t.Errorf("api_key compare mismatch:\nargs=%s\nenv=%s", argsBytes, envBytes)
				}
			} else {
				if !strings.Contains(string(argsBytes), `"modelProvider":""`) || strings.Contains(string(envBytes), "GEMINI_API_KEY=") {
					t.Errorf("subscription compare mismatch:\nargs=%s\nenv=%s", argsBytes, envBytes)
				}
			}
			if strings.Contains(string(envBytes), "GOOGLE_GEMINI_BASE_URL=") {
				t.Errorf("GOOGLE_GEMINI_BASE_URL leaked in compare")
			}
		})
	}
}

func TestWorkflowsRejectPolicyBeforeLaunchingAnyProcess(t *testing.T) {
	for _, args := range [][]string{
		{"compare", "--providers", "agy,codex", "hello"},
		{"chain", "--steps", "agy,codex", "--prompt", "hello", "--then", "{{.Prev}}"},
	} {
		t.Run(args[0], func(t *testing.T) {
			invLog := filepath.Join(t.TempDir(), "invocations.log")
			var stderr bytes.Buffer
			deps := testDeps(t)
			deps.LoadConfig = func() (config.Config, error) {
				cfg := config.Default()
				// A policy matrix entry is required for every participant's auth mode.
				cfg.Providers.Codex.Auth = "unsupported"
				return cfg, nil
			}
			deps.Environ = func() []string {
				return provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_INVOCATION_LOG", invLog)
			}
			deps.LookPath = func(file string) (string, error) {
				t.Fatalf("looked up %s before checking policy for all participants", file)
				return "", nil
			}
			deps.Stderr = &stderr
			cmd := NewRootCmd(deps)
			cmd.SetArgs(args)
			var exitErr *ExitError
			if err := cmd.Execute(); !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Fatalf("expected policy denial with exit 1, got %v", err)
			}
			if !strings.Contains(stderr.String(), "拒否されました ("+args[0]+" codex)") {
				t.Errorf("missing policy denial for codex: %s", &stderr)
			}
			if _, err := os.Stat(invLog); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("child process started despite policy denial (invocation log stat: %v)", err)
			}
		})
	}
}

func TestCompareCmd_AgyPreflightRejectsBeforeLaunchingAnyProcess(t *testing.T) {
	t.Run("missing api_key for agy rejects before launching claude", func(t *testing.T) {
		invLog := filepath.Join(t.TempDir(), "invocations.log")
		baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_INVOCATION_LOG", invLog)

		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.LoadConfig = func() (config.Config, error) {
			cfg := config.Default()
			cfg.Providers.Agy.Auth = provider.AuthAPIKey
			cfg.Providers.Agy.APIKeyEnv = "MISSING_GEMINI_KEY"
			return cfg, nil
		}
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return t.TempDir(), nil }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"compare", "--providers", "claude,agy", "比較して"})
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "MISSING_GEMINI_KEY") {
			t.Fatalf("expected missing API key error, got %v (stderr=%s)", err, stderr.String())
		}
		if _, statErr := os.Stat(invLog); !os.IsNotExist(statErr) {
			data, _ := os.ReadFile(invLog)
			t.Fatalf("no process may launch when agy API key is missing, got:\n%s", string(data))
		}
	})

	t.Run("unsupported agy version rejects before launching claude or agy", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			env  []string
		}{
			{name: "old version 1.5.19", env: []string{"FAKE_CLI_AGY_VERSION=1.5.19"}},
			{name: "unparseable version", env: []string{"FAKE_CLI_AGY_VERSION=dev"}},
			{name: "version exit failure", env: []string{"FAKE_CLI_AGY_VERSION_EXIT_CODE=1"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				invLog := filepath.Join(t.TempDir(), "invocations.log")
				baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_INVOCATION_LOG", invLog)
				for _, kv := range tc.env {
					k, v, _ := strings.Cut(kv, "=")
					baseEnv = provider.SetEnv(baseEnv, k, v)
				}
				var stdout, stderr bytes.Buffer
				deps := testDeps(t)
				deps.Environ = func() []string { return baseEnv }
				deps.Getwd = func() (string, error) { return t.TempDir(), nil }
				deps.Stdout = &stdout
				deps.Stderr = &stderr

				cmd := NewRootCmd(deps)
				cmd.SetArgs([]string{"compare", "--providers", "claude,agy", "比較して"})
				err := cmd.Execute()
				if err == nil || !strings.Contains(err.Error(), "1.5.20") {
					t.Fatalf("expected version error mentioning 1.5.20, got %v", err)
				}
				if _, statErr := os.Stat(invLog); !os.IsNotExist(statErr) {
					data, _ := os.ReadFile(invLog)
					t.Fatalf("no process may launch when agy version fails, got:\n%s", string(data))
				}
			})
		}
	})
}

func TestCompareCmd_AgySoftDenyAndTerminalFailure(t *testing.T) {
	t.Run("soft_deny_overflow warns on stderr without affecting json stdout or exit code", func(t *testing.T) {
		baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_MODE", "soft_deny_overflow")
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return t.TempDir(), nil }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"compare", "--providers", "claude,agy", "--json", "比較"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("compare soft-deny err = %v, want nil (stderr=%s)", err, stderr.String())
		}
		if warning := stderr.String(); !strings.Contains(warning, "soft-deny") || !strings.Contains(warning, "操作: command") || strings.Contains(warning, "--dangerously-skip-permissions") {
			t.Errorf("expected soft-deny warning with action name on stderr, got:\n%s", warning)
		}
		for i, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
			var ev render.CompareJSONLEvent
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				t.Fatalf("line %d invalid JSONL: %v (%s)", i, err, line)
			}
		}
	})

	t.Run("missing terminal result exits 1 while preserving peer output", func(t *testing.T) {
		baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_MODE", "missing_result")
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return t.TempDir(), nil }
		deps.TermWidth = func() int { return 120 }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"compare", "--providers", "claude,agy", "比較"})
		err := cmd.Execute()
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("expected ExitError code 1, got %v", err)
		}
		if !strings.Contains(stdout.String(), "hello from fake claude") {
			t.Errorf("expected claude output to still be displayed:\n%s", stdout.String())
		}
	})
}

func TestCompareCmd_EnforcesConfigMaxConcurrencyAndPartialFailureExitCode(t *testing.T) {
	t.Run("respects max_concurrency from config", func(t *testing.T) {
		concDir := t.TempDir()
		baseEnv := fakeCLIEnv()
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_MODE", "concurrency")
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CONCURRENCY_DIR", concDir)
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_SLEEP_SEC", "0.15")

		cfg := config.Default()
		cfg.Providers.Claude.MaxConcurrency = 1

		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.LoadConfig = func() (config.Config, error) { return cfg, nil }
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return t.TempDir(), nil }
		deps.TermWidth = func() int { return 120 }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"compare", "--providers", "claude,claude,claude", "並列チェック"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("compare error: %v (stderr=%s)", err, stderr.String())
		}

		data, err := os.ReadFile(filepath.Join(concDir, "counts.claude"))
		if err != nil {
			t.Fatalf("read counts.claude: %v", err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			n, convErr := strconv.Atoi(strings.TrimSpace(line))
			if convErr != nil {
				t.Fatalf("parse count %q: %v", line, convErr)
			}
			if n > 1 {
				t.Fatalf("claude concurrency reached %d, exceeded config max_concurrency=1", n)
			}
		}
	})

	t.Run("respects max_concurrency for agy from config", func(t *testing.T) {
		concDir := t.TempDir()
		baseEnv := fakeCLIEnv()
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_MODE", "concurrency")
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CONCURRENCY_DIR", concDir)
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_SLEEP_SEC", "0.15")

		cfg := config.Default()
		cfg.Providers.Agy.MaxConcurrency = 1

		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.LoadConfig = func() (config.Config, error) { return cfg, nil }
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return t.TempDir(), nil }
		deps.TermWidth = func() int { return 120 }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"compare", "--providers", "agy,agy,agy", "並列チェック"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("compare agy concurrency error: %v (stderr=%s)", err, stderr.String())
		}

		data, err := os.ReadFile(filepath.Join(concDir, "counts.agy"))
		if err != nil {
			t.Fatalf("read counts.agy: %v", err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			n, convErr := strconv.Atoi(strings.TrimSpace(line))
			if convErr != nil {
				t.Fatalf("parse count %q: %v", line, convErr)
			}
			if n > 1 {
				t.Fatalf("agy concurrency reached %d, exceeded config max_concurrency=1", n)
			}
		}
	})

	t.Run("returns non-zero exit code when one provider fails after displaying all results", func(t *testing.T) {
		baseEnv := fakeCLIEnv()
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CLAUDE_MODE", "exit")
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CLAUDE_EXIT_CODE", "5")
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_STDERR_MSG", "claude failure")

		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return t.TempDir(), nil }
		deps.TermWidth = func() int { return 120 }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"compare", "--providers", "claude,codex", "比較"})
		err := cmd.Execute()
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 5 {
			t.Fatalf("expected ExitError code 5, got %v", err)
		}
		if !strings.Contains(stdout.String(), "hello from fake codex") {
			t.Errorf("expected codex output to still be displayed:\n%s", stdout.String())
		}
		if !strings.Contains(stderr.String(), "claude failure") {
			t.Errorf("expected claude stderr on stderr:\n%s", stderr.String())
		}
	})
}

func TestChainCmd_TwoAndThreeSteps_AndJSONL(t *testing.T) {
	workDir := t.TempDir()

	t.Run("2-step chain expands Prev from claude to codex", func(t *testing.T) {
		codexArgs := filepath.Join(t.TempDir(), "codex.args")
		baseEnv := fakeCLIEnv()
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CLAUDE_TEXT", "claude-plan-abc")
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CODEX_TEXT", "codex-review-xyz")
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CODEX_RECORD_ARGS", codexArgs)

		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return workDir, nil }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{
			"chain",
			"--steps", "claude,codex",
			"--prompt", "実装案を出して",
			"--then", "次の案をレビューして、改善点を挙げて: {{.Prev}}",
		})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("chain error: %v (stderr=%s)", err, stderr.String())
		}

		out := stdout.String()
		for _, want := range []string{
			"=== Step 1/2 [claude] ===",
			"claude-plan-abc",
			"=== Step 2/2 [codex] ===",
			"codex-review-xyz",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("chain output missing %q:\n%s", want, out)
			}
		}

		argsBytes, err := os.ReadFile(codexArgs)
		if err != nil {
			t.Fatalf("read codex args: %v", err)
		}
		if !strings.Contains(string(argsBytes), "次の案をレビューして、改善点を挙げて: claude-plan-abc") {
			t.Errorf("codex did not receive expanded --then template (including comma):\n%s", string(argsBytes))
		}
	})

	t.Run("3-step chain with --json emits step-tagged JSONL", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Getwd = func() (string, error) { return workDir, nil }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{
			"chain",
			"--steps", "claude,codex,claude",
			"--prompt", "案を出して",
			"--then", "レビュー: {{.Prev}}",
			"--then", "統合: {{.Prev}}",
			"--json",
		})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("chain --json error: %v (stderr=%s)", err, stderr.String())
		}

		lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
		seenSteps := map[int]string{}
		for i, line := range lines {
			var ce render.ChainJSONLEvent
			if err := json.Unmarshal([]byte(line), &ce); err != nil {
				t.Fatalf("line %d invalid JSON: %v", i, err)
			}
			if ce.Kind == event.Text {
				seenSteps[ce.Step] = ce.Provider
			}
		}
		if seenSteps[1] != "claude" || seenSteps[2] != "codex" || seenSteps[3] != "claude" {
			t.Errorf("unexpected step/provider mapping in JSONL: %v", seenSteps)
		}
	})
}

func TestChainCmd_AgyAndStepLimitsBeforeLaunch(t *testing.T) {
	t.Run("3-step chain claude -> agy -> codex works in subscription and api_key modes", func(t *testing.T) {
		for _, auth := range []provider.AuthMode{provider.AuthSubscription, provider.AuthAPIKey} {
			t.Run(string(auth), func(t *testing.T) {
				agyArgs := filepath.Join(t.TempDir(), "agy.args")
				codexArgs := filepath.Join(t.TempDir(), "codex.args")
				baseEnv := fakeCLIEnv()
				baseEnv = provider.SetEnv(baseEnv, "CUSTOM_GEMINI_KEY", "AIzaChainCliKey")
				baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CLAUDE_TEXT", "/slash-plan-from-claude")
				baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_TEXT", "agy-final-review")
				baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_INTERMEDIATE_DELTA", "agy-draft-must-not-propagate")
				baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CODEX_TEXT", "codex-final-summary")
				baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_RECORD_ARGS", agyArgs)
				baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CODEX_RECORD_ARGS", codexArgs)

				var stdout, stderr bytes.Buffer
				deps := testDeps(t)
				deps.LoadConfig = func() (config.Config, error) {
					cfg := config.Default()
					cfg.Providers.Agy.Auth = auth
					cfg.Providers.Agy.APIKeyEnv = "CUSTOM_GEMINI_KEY"
					return cfg, nil
				}
				deps.Environ = func() []string { return baseEnv }
				deps.Getwd = func() (string, error) { return t.TempDir(), nil }
				deps.Stdout = &stdout
				deps.Stderr = &stderr

				cmd := NewRootCmd(deps)
				cmd.SetArgs([]string{
					"chain",
					"--steps", "claude,agy,codex",
					"--prompt", "案を出して",
					"--then", "{{.Prev}}",
					"--then", "最終確認: {{.Prev}}",
				})
				if err := cmd.Execute(); err != nil {
					t.Fatalf("chain (%s) error: %v (stderr=%s)", auth, err, stderr.String())
				}

				agyArgsText, _ := os.ReadFile(agyArgs)
				if !strings.Contains(string(agyArgsText), "--disable-slash-commands\n") || !strings.Contains(string(agyArgsText), "--print=/slash-plan-from-claude\n") {
					t.Errorf("agy did not receive slash prompt safely:\n%s", string(agyArgsText))
				}
				codexArgsText, _ := os.ReadFile(codexArgs)
				if !strings.Contains(string(codexArgsText), "最終確認: agy-final-review") {
					t.Errorf("codex did not receive agy final response:\n%s", string(codexArgsText))
				}
				if strings.Contains(string(codexArgsText), "agy-draft-must-not-propagate") {
					t.Errorf("codex received intermediate delta instead of final response:\n%s", string(codexArgsText))
				}
			})
		}
	})

	t.Run("missing api_key or unsupported version for agy rejects before launching claude", func(t *testing.T) {
		t.Run("missing api_key", func(t *testing.T) {
			invLog := filepath.Join(t.TempDir(), "invocations.log")
			baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_INVOCATION_LOG", invLog)
			deps := testDeps(t)
			deps.LoadConfig = func() (config.Config, error) {
				cfg := config.Default()
				cfg.Providers.Agy.Auth = provider.AuthAPIKey
				cfg.Providers.Agy.APIKeyEnv = "MISSING_CHAIN_KEY"
				return cfg, nil
			}
			deps.Environ = func() []string { return baseEnv }
			deps.Getwd = func() (string, error) { return t.TempDir(), nil }
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"chain", "--steps", "claude,agy", "--prompt", "案", "--then", "{{.Prev}}"})
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "MISSING_CHAIN_KEY") {
				t.Fatalf("expected missing API key error, got %v", err)
			}
			if _, statErr := os.Stat(invLog); !os.IsNotExist(statErr) {
				t.Fatalf("step 1 (claude) must not launch when step 2 (agy) API key is missing")
			}
		})

		t.Run("old agy version 1.5.19", func(t *testing.T) {
			invLog := filepath.Join(t.TempDir(), "invocations.log")
			baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_INVOCATION_LOG", invLog)
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_VERSION", "1.5.19")
			deps := testDeps(t)
			deps.Environ = func() []string { return baseEnv }
			deps.Getwd = func() (string, error) { return t.TempDir(), nil }
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"chain", "--steps", "claude,agy", "--prompt", "案", "--then", "{{.Prev}}"})
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "1.5.20") {
				t.Fatalf("expected version error mentioning 1.5.20, got %v", err)
			}
			if _, statErr := os.Stat(invLog); !os.IsNotExist(statErr) {
				t.Fatalf("step 1 (claude) must not launch when agy version is unsupported")
			}
		})
	})

	t.Run("agy terminal failure stops chain and soft_deny_overflow warns on stderr with exit 0", func(t *testing.T) {
		t.Run("missing terminal result stops before step 2 with exit 1", func(t *testing.T) {
			invLog := filepath.Join(t.TempDir(), "invocations.log")
			baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_INVOCATION_LOG", invLog)
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_MODE", "missing_result")
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_EXIT_CODE", "0")
			deps := testDeps(t)
			deps.Environ = func() []string { return baseEnv }
			deps.Getwd = func() (string, error) { return t.TempDir(), nil }
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"chain", "--steps", "agy,codex", "--prompt", "案", "--then", "{{.Prev}}"})
			err := cmd.Execute()
			var exitErr *ExitError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Fatalf("expected ExitError code 1, got %v", err)
			}
			data, _ := os.ReadFile(invLog)
			if strings.Contains(string(data), "codex:") {
				t.Fatalf("step 2 (codex) must not start after agy terminal failure:\n%s", string(data))
			}
		})

		t.Run("non-zero agy exit code propagates and stops before step 2", func(t *testing.T) {
			invLog := filepath.Join(t.TempDir(), "invocations.log")
			baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_INVOCATION_LOG", invLog)
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_MODE", "exit")
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_EXIT_CODE", "6")
			deps := testDeps(t)
			deps.Environ = func() []string { return baseEnv }
			deps.Getwd = func() (string, error) { return t.TempDir(), nil }
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"chain", "--steps", "agy,codex", "--prompt", "案", "--then", "{{.Prev}}"})
			err := cmd.Execute()
			var exitErr *ExitError
			if !errors.As(err, &exitErr) || exitErr.Code != 6 {
				t.Fatalf("expected ExitError code 6, got %v", err)
			}
			data, _ := os.ReadFile(invLog)
			if strings.Contains(string(data), "codex:") {
				t.Fatalf("step 2 (codex) must not start after agy exit 6:\n%s", string(data))
			}
		})

		t.Run("soft_deny_overflow emits warning to stderr with --json intact", func(t *testing.T) {
			baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_MODE", "soft_deny_overflow")
			var stdout, stderr bytes.Buffer
			deps := testDeps(t)
			deps.Environ = func() []string { return baseEnv }
			deps.Getwd = func() (string, error) { return t.TempDir(), nil }
			deps.Stdout = &stdout
			deps.Stderr = &stderr
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"chain", "--steps", "agy,codex", "--prompt", "案", "--then", "{{.Prev}}", "--json"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("chain soft_deny_overflow err = %v, want nil (stderr=%s)", err, stderr.String())
			}
			if warning := stderr.String(); !strings.Contains(warning, "soft-deny") || !strings.Contains(warning, "操作: command") || strings.Contains(warning, "--dangerously-skip-permissions") {
				t.Errorf("expected soft-deny warning with action name on stderr, got:\n%s", warning)
			}
			for i, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
				var ce render.ChainJSONLEvent
				if err := json.Unmarshal([]byte(line), &ce); err != nil {
					t.Fatalf("line %d invalid JSONL: %v (%s)", i, err, line)
				}
			}
		})
	})

	t.Run("rejects 1 step and 4 steps without launching any process", func(t *testing.T) {
		lookedUp := false
		deps := testDeps(t)
		deps.LookPath = func(file string) (string, error) {
			lookedUp = true
			return "", errors.New("should not be called")
		}
		deps.Stdout = &bytes.Buffer{}
		deps.Stderr = &bytes.Buffer{}

		for _, steps := range []string{"claude", "claude,codex,claude,codex"} {
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{
				"chain",
				"--steps", steps,
				"--prompt", "案を出して",
				"--then", "次: {{.Prev}}",
			})
			if err := cmd.Execute(); err == nil {
				t.Errorf("expected error for --steps=%q", steps)
			}
		}
		if lookedUp {
			t.Fatalf("LookPath must not be called when step count is out of bounds")
		}
	})

	t.Run("step 1 failure stops chain and never launches step 2", func(t *testing.T) {
		invLog := filepath.Join(t.TempDir(), "invocations.log")
		baseEnv := fakeCLIEnv()
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_INVOCATION_LOG", invLog)
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CLAUDE_MODE", "exit")
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_CLAUDE_EXIT_CODE", "6")
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_STDERR_MSG", "step1 failed hard")

		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return t.TempDir(), nil }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{
			"chain",
			"--steps", "claude,codex",
			"--prompt", "案を出して",
			"--then", "次: {{.Prev}}",
		})
		err := cmd.Execute()
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 6 {
			t.Fatalf("expected ExitError code 6, got %v", err)
		}
		data, _ := os.ReadFile(invLog)
		if strings.Contains(string(data), "codex:") {
			t.Fatalf("step 2 (codex) must not be launched after step 1 failure:\n%s", string(data))
		}
		if !strings.Contains(stderr.String(), "step1 failed hard") {
			t.Errorf("stderr missing step 1 error output:\n%s", stderr.String())
		}
	})
}
