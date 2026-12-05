package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sudabon/subcli/internal/config"
	"github.com/sudabon/subcli/internal/event"
	"github.com/sudabon/subcli/internal/provider"
	"github.com/sudabon/subcli/internal/render"
	"github.com/sudabon/subcli/internal/runner"
	"github.com/sudabon/subcli/internal/session"
)

func testRepoRoot(t *testing.T) string {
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

func fakeBinLookPath(t *testing.T) func(string) (string, error) {
	t.Helper()
	binDir := filepath.Join(testRepoRoot(t), "testdata", "bin")
	return func(file string) (string, error) {
		p := filepath.Join(binDir, file)
		if _, err := os.Stat(p); err != nil {
			return "", err
		}
		return p, nil
	}
}

func TestSessionsCmd_ListShowRmAndMissingID(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "sessions.db")
	openStore := func() (*session.Store, error) {
		return session.Open(dbPath)
	}

	// Pre-populate a record
	st, err := openStore()
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	t0 := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
	rec, err := st.Create(context.Background(), session.Record{
		ID:                "abc12345",
		Provider:          "claude",
		ProviderSessionID: "claude-real-id",
		Cwd:               "/workspace/subcli",
		CreatedAt:         t0,
		LastRunAt:         t0,
		PromptPreview:     "README を要約して",
	})
	_ = st.Close()
	if err != nil {
		t.Fatalf("create record: %v", err)
	}

	execCmd := func(args ...string) (string, string, error) {
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.OpenStore = openStore
		deps.Stdout = &stdout
		deps.Stderr = &stderr
		cmd := NewRootCmd(deps)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return stdout.String(), stderr.String(), err
	}

	// Bare `sessions` behaves like `sessions list`
	out, _, err := execCmd("sessions")
	if err != nil {
		t.Fatalf("sessions error: %v", err)
	}
	if !strings.Contains(out, rec.ID) || !strings.Contains(out, "claude") || !strings.Contains(out, "README を要約して") {
		t.Errorf("sessions output unexpected:\n%s", out)
	}

	// `sessions list`
	outList, _, err := execCmd("sessions", "list")
	if err != nil {
		t.Fatalf("sessions list error: %v", err)
	}
	if outList != out {
		t.Errorf("sessions and sessions list outputs differ:\n%s\nvs\n%s", out, outList)
	}

	// `sessions show <id>`
	outShow, _, err := execCmd("sessions", "show", rec.ID)
	if err != nil {
		t.Fatalf("sessions show error: %v", err)
	}
	for _, want := range []string{"id: abc12345", "provider: claude", "provider_session_id: claude-real-id", "cwd: /workspace/subcli"} {
		if !strings.Contains(outShow, want) {
			t.Errorf("sessions show missing %q:\n%s", want, outShow)
		}
	}

	// `sessions show` missing ID returns error
	if _, _, err := execCmd("sessions", "show", "missing-id"); err == nil {
		t.Fatalf("expected error for missing session ID on show")
	}

	// `sessions rm <id>`
	outRm, _, err := execCmd("sessions", "rm", rec.ID)
	if err != nil {
		t.Fatalf("sessions rm error: %v", err)
	}
	if !strings.Contains(outRm, rec.ID) {
		t.Errorf("sessions rm output unexpected: %s", outRm)
	}

	// `sessions rm` missing ID returns error
	if _, _, err := execCmd("sessions", "rm", rec.ID); err == nil {
		t.Fatalf("expected error when removing already-deleted session ID")
	}
}

func TestRunCmd_InvalidPermAndPolicyCheck(t *testing.T) {
	t.Run("rejects invalid --perm before launching child", func(t *testing.T) {
		lookedUp := false
		deps := testDeps(t)
		deps.LookPath = func(file string) (string, error) {
			lookedUp = true
			return "/usr/bin/" + file, nil
		}
		deps.Stdout = &bytes.Buffer{}
		deps.Stderr = &bytes.Buffer{}
		for _, badPerm := range []string{"full", "bypass", "bypassPermissions", "danger-full-access"} {
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"run", "claude", "--perm", badPerm, "hello"})
			if err := cmd.Execute(); err == nil {
				t.Errorf("expected error for --perm=%q", badPerm)
			}
		}
		if lookedUp {
			t.Fatalf("LookPath must not be called when --perm is invalid")
		}
	})

	t.Run("run rejects policy-denied auth before launching child", func(t *testing.T) {
		lookedUp := false
		var stderr bytes.Buffer
		deps := testDeps(t)
		deps.LoadConfig = func() (config.Config, error) {
			cfg := config.Default()
			cfg.Providers.Claude.Auth = provider.AuthMode("unrecognized")
			return cfg, nil
		}
		deps.LookPath = func(file string) (string, error) {
			lookedUp = true
			return "/usr/bin/" + file, nil
		}
		deps.Stdout = &bytes.Buffer{}
		deps.Stderr = &stderr
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"run", "claude", "--no-store", "hello"})
		err := cmd.Execute()
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 || !exitErr.Silent {
			t.Fatalf("expected silent ExitError code 1, got %v", err)
		}
		if lookedUp {
			t.Fatalf("LookPath must not be called when policy denies run")
		}
		if !strings.Contains(stderr.String(), "拒否されました") || !strings.Contains(stderr.String(), "参照 URL:") {
			t.Errorf("expected policy denial details on stderr, got:\n%s", stderr.String())
		}
	})

	t.Run("resume rejects policy-denied auth before launching child", func(t *testing.T) {
		lookedUp := false
		var stderr bytes.Buffer
		deps := testDeps(t)
		st, err := deps.OpenStore()
		if err != nil {
			t.Fatal(err)
		}
		rec, err := st.Create(context.Background(), session.Record{
			Provider:          "claude",
			ProviderSessionID: "sess-denied-1",
			Cwd:               t.TempDir(),
			CreatedAt:         deps.Now(),
			LastRunAt:         deps.Now(),
		})
		_ = st.Close()
		if err != nil {
			t.Fatal(err)
		}
		deps.LoadConfig = func() (config.Config, error) {
			cfg := config.Default()
			cfg.Providers.Claude.Auth = provider.AuthMode("unrecognized")
			return cfg, nil
		}
		deps.LookPath = func(file string) (string, error) {
			lookedUp = true
			return "/usr/bin/" + file, nil
		}
		deps.Stdout = &bytes.Buffer{}
		deps.Stderr = &stderr
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"resume", rec.ID, "continue"})
		err = cmd.Execute()
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 || !exitErr.Silent {
			t.Fatalf("expected silent ExitError code 1, got %v", err)
		}
		if lookedUp {
			t.Fatalf("LookPath must not be called when policy denies resume")
		}
		if !strings.Contains(stderr.String(), "拒否されました") || !strings.Contains(stderr.String(), "参照 URL:") {
			t.Errorf("expected policy denial details on stderr, got:\n%s", stderr.String())
		}
	})

	t.Run("run execution timeout reports timeout message and non-zero silent exit", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Environ = func() []string {
			env := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_MODE", "sleep")
			return provider.SetEnv(env, "FAKE_CLI_SLEEP_SEC", "5")
		}
		deps.Stdout = &stdout
		deps.Stderr = &stderr
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"run", "claude", "--no-store", "--timeout", "150ms", "hello"})
		err := cmd.Execute()
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code == 0 || !exitErr.Silent {
			t.Fatalf("expected non-zero silent ExitError on timeout, got %v (stderr=%s)", err, stderr.String())
		}
		if !strings.Contains(stderr.String(), "タイムアウトしました") {
			t.Errorf("expected timeout message on stderr, got:\n%s", stderr.String())
		}

		// Verify finalizeHeadlessExit defaults to exit code 124 when timed-out child exited 0.
		stderr.Reset()
		err = finalizeHeadlessExit(&deps, "claude", runner.Result{Started: true, TimedOut: true, ExitCode: 0}, context.DeadlineExceeded)
		if !errors.As(err, &exitErr) || exitErr.Code != 124 || !exitErr.Silent {
			t.Fatalf("expected silent ExitError code 124 for TimedOut with ExitCode 0, got %v", err)
		}
		if !strings.Contains(stderr.String(), "タイムアウトしました") {
			t.Errorf("expected timeout message on stderr, got:\n%s", stderr.String())
		}
	})

	t.Run("agy api_key missing env fails before LookPath and version check", func(t *testing.T) {
		lookedUp := false
		versionChecked := false
		var stderr bytes.Buffer
		deps := testDeps(t)
		deps.LoadConfig = func() (config.Config, error) {
			cfg := config.Default()
			cfg.Providers.Agy.Auth = provider.AuthAPIKey
			cfg.Providers.Agy.APIKeyEnv = "MISSING_GEMINI_KEY"
			return cfg, nil
		}
		deps.LookPath = func(file string) (string, error) {
			lookedUp = true
			return "/usr/bin/" + file, nil
		}
		deps.RunCapture = func(context.Context, string, []string, []string) (string, error) {
			versionChecked = true
			return "1.5.21", nil
		}
		deps.Stdout = &bytes.Buffer{}
		deps.Stderr = &stderr
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"run", "agy", "hello"})
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "MISSING_GEMINI_KEY") {
			t.Fatalf("expected missing API key error, got %v (stderr=%s)", err, stderr.String())
		}
		if lookedUp || versionChecked {
			t.Fatalf("LookPath (%v) and version check (%v) must not run before API key validation", lookedUp, versionChecked)
		}
	})

	t.Run("agy version check accepts 1.5.20 and rejects old, unparseable, or failing versions", func(t *testing.T) {
		t.Run("accepts minimum supported 1.5.20", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			deps := testDeps(t)
			deps.Environ = func() []string {
				return provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_VERSION", "1.5.20")
			}
			deps.Stdout = &stdout
			deps.Stderr = &stderr
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"run", "agy", "--no-store", "hello"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("run agy with 1.5.20 failed: %v (stderr=%s)", err, stderr.String())
			}
		})

		t.Run("accepts 1.5.21 when stderr prints unrelated warning", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			deps := testDeps(t)
			deps.Environ = func() []string {
				env := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_VERSION", "1.5.21")
				return provider.SetEnv(env, "FAKE_CLI_AGY_VERSION_STDERR", "warning: update check skipped")
			}
			deps.Stdout = &stdout
			deps.Stderr = &stderr
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"run", "agy", "--no-store", "hello"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("run agy with stderr warning failed: %v (stderr=%s)", err, stderr.String())
			}
		})

		cases := []struct {
			name       string
			env        []string
			diagnostic string
		}{
			{name: "old version 1.5.19", env: []string{"FAKE_CLI_AGY_VERSION=1.5.19"}},
			{name: "old version 1.5.19 with newer version in stderr", env: []string{"FAKE_CLI_AGY_VERSION=1.5.19", "FAKE_CLI_AGY_VERSION_STDERR=Update available: 1.6.0"}},
			{name: "prerelease 1.5.20-rc.1", env: []string{"FAKE_CLI_AGY_VERSION=1.5.20-rc.1"}},
			{name: "unparseable version", env: []string{"FAKE_CLI_AGY_VERSION=agy-dev"}},
			{name: "version command failure", env: []string{"FAKE_CLI_AGY_VERSION_EXIT_CODE=2", "FAKE_CLI_AGY_VERSION_STDERR=broken binary"}, diagnostic: "broken binary"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				invLog := filepath.Join(t.TempDir(), "invocations.log")
				baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_INVOCATION_LOG", invLog)
				for _, kv := range tc.env {
					k, v, _ := strings.Cut(kv, "=")
					baseEnv = provider.SetEnv(baseEnv, k, v)
				}
				var stderr bytes.Buffer
				deps := testDeps(t)
				deps.Environ = func() []string { return baseEnv }
				deps.Stdout = &bytes.Buffer{}
				deps.Stderr = &stderr
				cmd := NewRootCmd(deps)
				cmd.SetArgs([]string{"run", "agy", "--no-store", "hello"})
				err := cmd.Execute()
				if err == nil || !strings.Contains(err.Error(), "1.5.20") {
					t.Fatalf("expected version error mentioning 1.5.20, got %v (stderr=%s)", err, stderr.String())
				}
				if !strings.Contains(err.Error(), tc.diagnostic) {
					t.Errorf("version error = %v, want diagnostic %q", err, tc.diagnostic)
				}
				if _, statErr := os.Stat(invLog); !os.IsNotExist(statErr) {
					t.Fatalf("agy headless execution must not start when version check fails")
				}
			})
		}

		t.Run("resume rejects old agy version before launching child", func(t *testing.T) {
			invLog := filepath.Join(t.TempDir(), "invocations.log")
			baseEnv := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_INVOCATION_LOG", invLog)
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_VERSION", "1.5.19")
			deps := testDeps(t)
			st, err := deps.OpenStore()
			if err != nil {
				t.Fatal(err)
			}
			rec, err := st.Create(context.Background(), session.Record{
				Provider:          "agy",
				ProviderSessionID: "conv-resume-ver-1",
				Cwd:               t.TempDir(),
				CreatedAt:         deps.Now(),
				LastRunAt:         deps.Now(),
			})
			_ = st.Close()
			if err != nil {
				t.Fatal(err)
			}
			deps.Environ = func() []string { return baseEnv }
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"resume", rec.ID, "continue"})
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "1.5.20") {
				t.Fatalf("expected version error mentioning 1.5.20 on resume, got %v", err)
			}
			if _, statErr := os.Stat(invLog); !os.IsNotExist(statErr) {
				t.Fatalf("resume must not launch agy when version check fails")
			}
		})
	})
}

func TestRunSessionsResume_RoundTrip_ClaudeAndCodex(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "sessions.db")
	openStore := func() (*session.Store, error) {
		return session.Open(dbPath)
	}
	workDir := t.TempDir()

	t.Run("claude run -> sessions -> resume round-trip", func(t *testing.T) {
		argsFile := filepath.Join(t.TempDir(), "claude-args.txt")
		envFile := filepath.Join(t.TempDir(), "claude-env.txt")
		now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)

		baseEnv := fakeCLIEnv()
		baseEnv = provider.SetEnv(baseEnv, "ANTHROPIC_API_KEY", "sk-ant-should-not-leak")
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_RECORD_ARGS", argsFile)
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_RECORD_ENV", envFile)

		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return workDir, nil }
		deps.OpenStore = openStore
		deps.Now = func() time.Time { return now }
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		// 1. run claude
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"run", "claude", "--model", "claude-sonnet-4", "README を要約して"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("run claude error: %v (stderr=%s)", err, stderr.String())
		}
		if !strings.Contains(stdout.String(), "hello from fake claude") {
			t.Errorf("run stdout missing fake output:\n%s", stdout.String())
		}
		if !strings.Contains(stdout.String(), render.SubscriptionCostDisclaimer) {
			t.Errorf("run stdout missing subscription reference-cost disclaimer:\n%s", stdout.String())
		}

		recordedArgs, _ := os.ReadFile(argsFile)
		if !strings.Contains(string(recordedArgs), "--permission-mode\nplan\n") || !strings.Contains(string(recordedArgs), "--model\nclaude-sonnet-4\n") {
			t.Errorf("unexpected recorded claude args:\n%s", string(recordedArgs))
		}
		recordedEnv, _ := os.ReadFile(envFile)
		if strings.Contains(string(recordedEnv), "ANTHROPIC_API_KEY=") {
			t.Errorf("ANTHROPIC_API_KEY leaked in subscription mode")
		}

		// Extract saved local session ID from store
		st, err := openStore()
		if err != nil {
			t.Fatalf("openStore: %v", err)
		}
		list, err := st.List(context.Background())
		_ = st.Close()
		if err != nil || len(list) != 1 {
			t.Fatalf("expected 1 saved session, got %d (err=%v)", len(list), err)
		}
		localID := list[0].ID
		if list[0].Provider != "claude" || list[0].ProviderSessionID != "fake-claude-sess-001" {
			t.Errorf("saved session mismatch: %+v", list[0])
		}

		// 2. resume <local-id>
		later := now.Add(15 * time.Minute)
		stdout.Reset()
		stderr.Reset()
		deps.Now = func() time.Time { return later }

		resumeCmd := NewRootCmd(deps)
		resumeCmd.SetArgs([]string{"resume", localID, "続きを書いて"})
		if err := resumeCmd.Execute(); err != nil {
			t.Fatalf("resume claude error: %v (stderr=%s)", err, stderr.String())
		}
		if !strings.Contains(stdout.String(), "resumed:fake-claude-sess-001") {
			t.Errorf("resume stdout missing resumed text:\n%s", stdout.String())
		}
		recordedResumeArgs, _ := os.ReadFile(argsFile)
		if !strings.Contains(string(recordedResumeArgs), "--resume\nfake-claude-sess-001\n") {
			t.Errorf("resume did not pass --resume flag:\n%s", string(recordedResumeArgs))
		}

		// Confirm last_run_at updated
		st, _ = openStore()
		updated, err := st.Get(context.Background(), localID)
		_ = st.Close()
		if err != nil {
			t.Fatalf("Get updated session: %v", err)
		}
		if !updated.LastRunAt.Equal(later) {
			t.Errorf("LastRunAt = %v, want %v", updated.LastRunAt, later)
		}
	})

	t.Run("codex run --json -> resume round-trip and --no-store", func(t *testing.T) {
		argsFile := filepath.Join(t.TempDir(), "codex-args.txt")
		cwdFile := filepath.Join(t.TempDir(), "codex-cwd.txt")
		baseEnv := fakeCLIEnv()
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_RECORD_ARGS", argsFile)
		baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_RECORD_CWD", cwdFile)

		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Environ = func() []string { return baseEnv }
		deps.Getwd = func() (string, error) { return workDir, nil }
		deps.OpenStore = openStore
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		// 1. run codex with --json
		cmd := NewRootCmd(deps)
		subdir := filepath.Join(workDir, "project")
		if err := os.Mkdir(subdir, 0o700); err != nil {
			t.Fatal(err)
		}
		cmd.SetArgs([]string{"run", "codex", "--json", "--perm", "edit", "--cwd", "project", "テスト"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("run codex error: %v (stderr=%s)", err, stderr.String())
		}

		lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
		if len(lines) < 3 {
			t.Fatalf("expected >=3 JSONL lines, got %d:\n%s", len(lines), stdout.String())
		}
		for i, line := range lines {
			var ev event.Event
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				t.Fatalf("JSONL line %d invalid JSON: %v (%s)", i, err, line)
			}
			if ev.Provider != "codex" {
				t.Errorf("line %d provider = %q, want codex", i, ev.Provider)
			}
		}

		st, _ := openStore()
		list, _ := st.List(context.Background())
		_ = st.Close()
		var codexID string
		for _, r := range list {
			if r.Provider == "codex" {
				codexID = r.ID
				if r.Cwd != subdir {
					t.Fatalf("stored cwd = %q, want %q", r.Cwd, subdir)
				}
			}
		}
		if codexID == "" {
			t.Fatalf("expected codex session to be saved")
		}

		// 2. resume codex session
		stdout.Reset()
		stderr.Reset()
		resCmd := NewRootCmd(deps)
		resCmd.SetArgs([]string{"resume", codexID, "もっと詳しく"})
		if err := resCmd.Execute(); err != nil {
			t.Fatalf("resume codex error: %v (stderr=%s)", err, stderr.String())
		}
		if !strings.Contains(stdout.String(), "resumed:fake-codex-thread-001") {
			t.Errorf("resume codex stdout unexpected:\n%s", stdout.String())
		}
		recordedArgs, _ := os.ReadFile(argsFile)
		if !strings.Contains(string(recordedArgs), "exec\nresume\n--json\n") {
			t.Errorf("unexpected codex resume args:\n%s", string(recordedArgs))
		}
		recordedCwd, _ := os.ReadFile(cwdFile)
		resolvedWorkDir, _ := filepath.EvalSymlinks(subdir)
		resolvedRecorded, _ := filepath.EvalSymlinks(strings.TrimSpace(string(recordedCwd)))
		if resolvedRecorded != resolvedWorkDir {
			t.Errorf("codex resume cwd = %q, want %q", resolvedRecorded, resolvedWorkDir)
		}

		// 3. --no-store does not add a record
		beforeCount := len(list)
		stdout.Reset()
		stderr.Reset()
		noStoreCmd := NewRootCmd(deps)
		noStoreCmd.SetArgs([]string{"run", "codex", "--no-store", "一時実行"})
		if err := noStoreCmd.Execute(); err != nil {
			t.Fatalf("run --no-store error: %v", err)
		}
		st, _ = openStore()
		afterList, _ := st.List(context.Background())
		_ = st.Close()
		if len(afterList) != beforeCount {
			t.Errorf("--no-store should not persist session: before=%d after=%d", beforeCount, len(afterList))
		}
	})

	t.Run("resume nonexistent local session ID fails without launching CLI", func(t *testing.T) {
		lookedUp := false
		deps := testDeps(t)
		deps.OpenStore = openStore
		deps.LookPath = func(file string) (string, error) {
			lookedUp = true
			return "", errors.New("should not be called")
		}
		deps.Stdout = &bytes.Buffer{}
		deps.Stderr = &bytes.Buffer{}
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"resume", "does-not-exist", "hello"})
		if err := cmd.Execute(); err == nil {
			t.Fatalf("expected error for nonexistent session ID")
		}
		if lookedUp {
			t.Fatalf("LookPath must not be called when session ID does not exist")
		}
	})
}

func TestTerminalProviderErrorWithSuccessfulChild(t *testing.T) {
	for _, provID := range []string{"claude", "codex", "agy"} {
		for _, op := range []string{"run", "compare", "chain"} {
			t.Run(provID+"/"+op, func(t *testing.T) {
				deps := testDeps(t)
				invocations := filepath.Join(t.TempDir(), "calls")
				fixture := filepath.Join(testRepoRoot(t), "testdata", provID, "error.ndjson")
				deps.Environ = func() []string {
					return append(fakeCLIEnv(), "FAKE_CLI_FIXTURE="+fixture, "FAKE_CLI_INVOCATION_LOG="+invocations)
				}
				args := []string{"run", provID, "hello"}
				switch op {
				case "compare":
					args = []string{"compare", "--providers", provID, "hello"}
				case "chain":
					args = []string{"chain", "--steps", provID + "," + provID, "--prompt", "hello", "--then", "{{.Prev}}"}
				}
				cmd := NewRootCmd(deps)
				cmd.SetArgs(args)
				var exit *ExitError
				if err := cmd.Execute(); !errors.As(err, &exit) || exit.Code != 1 {
					t.Fatalf("exit = %v, want 1", err)
				}
				calls, err := os.ReadFile(invocations)
				if err != nil || len(strings.Fields(string(calls))) != 1 {
					t.Fatalf("child invocations = %q, err = %v", calls, err)
				}
				if op == "run" {
					store, err := deps.OpenStore()
					if err != nil {
						t.Fatal(err)
					}
					defer store.Close()
					records, err := store.List(context.Background())
					if err != nil || len(records) != 0 {
						t.Fatalf("failed run saved %d records, err = %v", len(records), err)
					}
				}
			})
		}
	}
}

type failingOutput struct{ err error }

func (w failingOutput) Write([]byte) (int, error) { return 0, w.err }

func TestOutputFailurePropagated(t *testing.T) {
	for _, args := range [][]string{
		{"run", "claude", "--json", "hello"},
		{"resume", "saved", "--json", "hello"},
		{"compare", "--providers", "claude,codex", "--json", "hello"},
		{"chain", "--steps", "claude,codex", "--prompt", "hello", "--then", "{{.Prev}}"},
		{"chain", "--steps", "claude,codex", "--json", "--prompt", "hello", "--then", "{{.Prev}}"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			deps := testDeps(t)
			if args[0] == "resume" {
				st, err := deps.OpenStore()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := st.Create(context.Background(), session.Record{
					ID: "saved", Provider: "claude", ProviderSessionID: "sess-1", Cwd: t.TempDir(),
					CreatedAt: deps.Now(), LastRunAt: deps.Now(),
				}); err != nil {
					_ = st.Close()
					t.Fatal(err)
				}
				_ = st.Close()
			}
			want := errors.New("output full")
			deps.Stdout = failingOutput{want}
			cmd := NewRootCmd(deps)
			cmd.SetArgs(args)
			err := cmd.Execute()
			if !errors.Is(err, want) {
				t.Fatalf("got %v, want output error", err)
			}
			var exitErr *ExitError
			if errors.As(err, &exitErr) && exitErr.Code != 1 {
				t.Fatalf("output failure returned ExitError code %d, want default exit code 1 (err=%v)", exitErr.Code, err)
			}
		})
	}
}

func TestResumePrelaunchFailurePreservesLastRun(t *testing.T) {
	deps := testDeps(t)
	store, err := deps.OpenStore()
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	last := deps.Now().Add(-time.Hour)
	record, err := store.Create(context.Background(), session.Record{Provider: "codex", ProviderSessionID: "thread", Cwd: t.TempDir(), CreatedAt: last, LastRunAt: last})
	if err != nil {
		t.Fatal(err)
	}
	deps.LookPath = func(string) (string, error) { return "", errors.New("missing executable") }
	cmd := NewRootCmd(deps)
	cmd.SetArgs([]string{"resume", record.ID, "hello"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected a launch error")
	}
	got, err := store.Get(context.Background(), record.ID)
	if err != nil || !got.LastRunAt.Equal(last) {
		t.Fatalf("last_run_at = %v, err = %v", got.LastRunAt, err)
	}
}

func TestRunSessionsResume_RoundTrip_Agy(t *testing.T) {
	for _, auth := range []provider.AuthMode{provider.AuthSubscription, provider.AuthAPIKey} {
		t.Run(string(auth), func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "sessions.db")
			openStore := func() (*session.Store, error) {
				return session.Open(dbPath)
			}
			workDir := t.TempDir()
			argsFile := filepath.Join(t.TempDir(), "agy-args.txt")
			envFile := filepath.Join(t.TempDir(), "agy-env.txt")
			now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

			baseEnv := fakeCLIEnv()
			baseEnv = provider.SetEnv(baseEnv, "CUSTOM_GEMINI_KEY", "AIzaAgyTestKey")
			baseEnv = provider.SetEnv(baseEnv, "GEMINI_API_KEY", "AIzaAmbientKey")
			baseEnv = provider.SetEnv(baseEnv, "GOOGLE_API_KEY", "AIzaAmbientGoogle")
			baseEnv = provider.SetEnv(baseEnv, "GOOGLE_GEMINI_BASE_URL", "http://127.0.0.1:9999")
			baseEnv = provider.SetEnv(baseEnv, "AGY_ADC_AUTH", "true")
			baseEnv = provider.SetEnv(baseEnv, "ANTIGRAVITY_CONVERSATION_ID", "parent-conv-99")
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_INIT_CONV_ID", "init-only-id")
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_CONV_ID", "terminal-agy-conv-001")
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_TEXT", "final agy reply")
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_AGY_INTERMEDIATE_DELTA", "intermediate draft should not appear")
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_RECORD_ARGS", argsFile)
			baseEnv = provider.SetEnv(baseEnv, "FAKE_CLI_RECORD_ENV", envFile)

			var stdout, stderr bytes.Buffer
			deps := testDeps(t)
			deps.LoadConfig = func() (config.Config, error) {
				cfg := config.Default()
				cfg.Providers.Agy.Auth = auth
				cfg.Providers.Agy.APIKeyEnv = "CUSTOM_GEMINI_KEY"
				return cfg, nil
			}
			deps.Environ = func() []string { return baseEnv }
			deps.Getwd = func() (string, error) { return workDir, nil }
			deps.OpenStore = openStore
			deps.Now = func() time.Time { return now }
			deps.Stdout = &stdout
			deps.Stderr = &stderr

			// 1. run agy
			cmd := NewRootCmd(deps)
			cmd.SetArgs([]string{"run", "agy", "--model", "Gemini 4 Neon (High)", "要約して"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("run agy (%s) error: %v (stderr=%s)", auth, err, stderr.String())
			}
			if !strings.Contains(stdout.String(), "final agy reply") {
				t.Errorf("stdout missing final response:\n%s", stdout.String())
			}
			if strings.Contains(stdout.String(), "intermediate draft should not appear") {
				t.Errorf("stdout must not include intermediate text_delta:\n%s", stdout.String())
			}

			recordedArgs, _ := os.ReadFile(argsFile)
			argsStr := string(recordedArgs)
			for _, want := range []string{
				"--print=要約して\n",
				"--output-format\nstream-json\n",
				"--mode\nplan\n",
				"--disable-slash-commands\n",
				"--model\nGemini 4 Neon (High)\n",
			} {
				if !strings.Contains(argsStr, want) {
					t.Errorf("recorded args missing %q:\n%s", want, argsStr)
				}
			}
			if auth == provider.AuthAPIKey {
				if !strings.Contains(argsStr, `"modelProvider":"gemini"`) {
					t.Errorf("api_key args missing modelProvider=gemini:\n%s", argsStr)
				}
			} else {
				if !strings.Contains(argsStr, `"modelProvider":""`) {
					t.Errorf("subscription args missing modelProvider=\"\":\n%s", argsStr)
				}
			}

			recordedEnv, _ := os.ReadFile(envFile)
			envLines := strings.Split(strings.TrimSpace(string(recordedEnv)), "\n")
			for _, stripped := range []string{"GOOGLE_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_ADC_AUTH", "ANTIGRAVITY_CONVERSATION_ID"} {
				if _, ok := provider.LookupEnvSlice(envLines, stripped); ok {
					t.Errorf("%s leaked to child env in %s mode", stripped, auth)
				}
			}
			if auth == provider.AuthAPIKey {
				if val, ok := provider.LookupEnvSlice(envLines, "GEMINI_API_KEY"); !ok || val != "AIzaAgyTestKey" {
					t.Errorf("GEMINI_API_KEY = (%q, %v), want AIzaAgyTestKey", val, ok)
				}
			} else {
				if _, ok := provider.LookupEnvSlice(envLines, "GEMINI_API_KEY"); ok {
					t.Errorf("GEMINI_API_KEY leaked in subscription mode")
				}
			}

			// 2. Verify saved session uses terminal conversation_id
			st, err := openStore()
			if err != nil {
				t.Fatalf("openStore: %v", err)
			}
			list, err := st.List(context.Background())
			_ = st.Close()
			if err != nil || len(list) != 1 {
				t.Fatalf("expected 1 saved session, got %d (err=%v)", len(list), err)
			}
			if list[0].Provider != "agy" || list[0].ProviderSessionID != "terminal-agy-conv-001" {
				t.Fatalf("saved session = %+v, want terminal-agy-conv-001", list[0])
			}

			// 3. resume saved session with --perm edit
			stdout.Reset()
			stderr.Reset()
			resumeCmd := NewRootCmd(deps)
			resumeCmd.SetArgs([]string{"resume", list[0].ID, "--perm", "edit", "続きをお願い"})
			if err := resumeCmd.Execute(); err != nil {
				t.Fatalf("resume agy (%s) error: %v (stderr=%s)", auth, err, stderr.String())
			}
			if !strings.Contains(stdout.String(), "resumed:terminal-agy-conv-001") {
				t.Errorf("resume stdout missing resumed text:\n%s", stdout.String())
			}
			recordedResumeArgs, _ := os.ReadFile(argsFile)
			resumeArgsStr := string(recordedResumeArgs)
			if !strings.Contains(resumeArgsStr, "--conversation\nterminal-agy-conv-001\n") || !strings.Contains(resumeArgsStr, "--mode\naccept-edits\n") {
				t.Errorf("unexpected resume args:\n%s", resumeArgsStr)
			}
		})
	}
}

func TestAgyToolErrorsDisplayInRunAndCompare(t *testing.T) {
	const ndjson = `{"event":"step_update","step_update":{"conversation_id":"conv-1","step_type":"tool","state":"ERROR","tool_info":{"name":"write_file","parameters":{"Path":"note.txt"},"output":"tool output","error":{"type":"TOOL_ERROR","message":"Matches user-configured deny rule."}}}}
{"event":"result","result":{"conversation_id":"conv-1","status":"SUCCESS","response":"Turn completed"}}
`
	fixture := filepath.Join(t.TempDir(), "tool-denied.ndjson")
	if err := os.WriteFile(fixture, []byte(ndjson), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"run", "agy", "--no-store", "edit note.txt"},
		{"compare", "--providers", "agy,claude", "edit note.txt"},
	} {
		t.Run(args[0], func(t *testing.T) {
			var stdout bytes.Buffer
			deps := testDeps(t)
			deps.Environ = func() []string {
				return provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_FIXTURE", fixture)
			}
			deps.Stdout = &stdout
			cmd := NewRootCmd(deps)
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("tool failure must preserve a successful turn: %v", err)
			}
			for _, want := range []string{"tool: write_file (note.txt)", "tool error: write_file: TOOL_ERROR: Matches user-configured deny rule.", "Turn completed"} {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("%s output is missing %q:\n%s", args[0], want, &stdout)
				}
			}
		})
	}
}

func TestAgyToolFixtureDisplayAndTerminalFailures(t *testing.T) {
	t.Run("tool_use fixture displays tool summary and single final response", func(t *testing.T) {
		fixture := filepath.Join(testRepoRoot(t), "testdata", "agy", "tool_use.ndjson")
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		deps.Environ = func() []string {
			return provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_FIXTURE", fixture)
		}
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"run", "agy", "--no-store", "read hello.txt"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("run agy fixture error: %v (stderr=%s)", err, stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "[agy] tool: read_file (/workspace/example/hello.txt)") {
			t.Errorf("missing tool summary:\n%s", out)
		}
		if strings.Count(out, "subcli agy fixture sample") != 1 {
			t.Errorf("expected final response exactly once:\n%s", out)
		}
	})

	t.Run("missing or malformed terminal result exits 1 without saving session", func(t *testing.T) {
		for _, mode := range []string{"missing_result", "empty_stdout", "empty_terminal_id", "malformed_result", "result_error"} {
			t.Run(mode, func(t *testing.T) {
				deps := testDeps(t)
				deps.Environ = func() []string {
					env := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_MODE", mode)
					return provider.SetEnv(env, "FAKE_CLI_AGY_EXIT_CODE", "0")
				}
				cmd := NewRootCmd(deps)
				cmd.SetArgs([]string{"run", "agy", "hello"})
				err := cmd.Execute()
				var exitErr *ExitError
				if !errors.As(err, &exitErr) || exitErr.Code != 1 {
					t.Fatalf("mode=%s err = %v, want ExitError code 1", mode, err)
				}
				st, err := deps.OpenStore()
				if err != nil {
					t.Fatal(err)
				}
				recs, err := st.List(context.Background())
				_ = st.Close()
				if err != nil || len(recs) != 0 {
					t.Fatalf("failed agy run (%s) saved %d sessions (err=%v)", mode, len(recs), err)
				}
			})
		}
	})

	t.Run("non-zero child exit code propagates without saving session", func(t *testing.T) {
		deps := testDeps(t)
		deps.Environ = func() []string {
			env := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_MODE", "missing_result")
			return provider.SetEnv(env, "FAKE_CLI_AGY_EXIT_CODE", "4")
		}
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"run", "agy", "hello"})
		err := cmd.Execute()
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 4 {
			t.Fatalf("err = %v, want ExitError code 4", err)
		}
		st, _ := deps.OpenStore()
		recs, _ := st.List(context.Background())
		_ = st.Close()
		if len(recs) != 0 {
			t.Fatalf("non-zero exit run saved %d sessions", len(recs))
		}
	})

	t.Run("resume fails on conversation ID mismatch and preserves stored ID", func(t *testing.T) {
		deps := testDeps(t)
		st, err := deps.OpenStore()
		if err != nil {
			t.Fatal(err)
		}
		rec, err := st.Create(context.Background(), session.Record{
			Provider:          "agy",
			ProviderSessionID: "conv-original-123",
			Cwd:               t.TempDir(),
			CreatedAt:         deps.Now(),
			LastRunAt:         deps.Now(),
		})
		_ = st.Close()
		if err != nil {
			t.Fatal(err)
		}

		deps.Environ = func() []string {
			return provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_MODE", "mismatched_conv")
		}
		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"resume", rec.ID, "continue"})
		err = cmd.Execute()
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("resume mismatch err = %v, want ExitError code 1", err)
		}

		st, _ = deps.OpenStore()
		got, err := st.Get(context.Background(), rec.ID)
		_ = st.Close()
		if err != nil || got.ProviderSessionID != "conv-original-123" {
			t.Fatalf("stored session = (%+v, %v), want preserved ProviderSessionID", got, err)
		}
	})
}

func TestAgySoftDenyWarnings_RunAndResume(t *testing.T) {
	for _, tc := range []struct {
		name        string
		mode        string
		actions     string
		wantActions string
		json        bool
	}{
		{name: "run text soft_deny", mode: "soft_deny", actions: "command,write_file", wantActions: "操作: command, write_file", json: false},
		{name: "run json soft_deny_overflow", mode: "soft_deny_overflow", wantActions: "操作: command", json: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			deps := testDeps(t)
			deps.Environ = func() []string {
				env := provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_MODE", tc.mode)
				if tc.actions != "" {
					env = provider.SetEnv(env, "FAKE_CLI_AGY_SOFT_DENY_ACTIONS", tc.actions)
				}
				return env
			}
			deps.Stdout = &stdout
			deps.Stderr = &stderr

			args := []string{"run", "agy", "--no-store"}
			if tc.json {
				args = append(args, "--json")
			}
			args = append(args, "hello")
			cmd := NewRootCmd(deps)
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("expected exit 0 on soft-deny, got %v (stderr=%s)", err, stderr.String())
			}
			warning := stderr.String()
			if !strings.Contains(warning, "soft-deny") || !strings.Contains(warning, "permissions.allow") || !strings.Contains(warning, tc.wantActions) || strings.Contains(warning, "--perm edit") || strings.Contains(warning, "--dangerously-skip-permissions") {
				t.Errorf("expected soft-deny warning with %q and permissions.allow guidance (without bypass flag), got:\n%s", tc.wantActions, warning)
			}
			if tc.json {
				for i, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
					var ev event.Event
					if err := json.Unmarshal([]byte(line), &ev); err != nil {
						t.Fatalf("line %d invalid JSONL: %v (%s)", i, err, line)
					}
				}
			}
		})
	}

	t.Run("resume soft_deny_overflow warns on stderr with exit 0", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		deps := testDeps(t)
		st, err := deps.OpenStore()
		if err != nil {
			t.Fatal(err)
		}
		rec, err := st.Create(context.Background(), session.Record{
			Provider:          "agy",
			ProviderSessionID: "fake-agy-overflow-001",
			Cwd:               t.TempDir(),
			CreatedAt:         deps.Now(),
			LastRunAt:         deps.Now(),
		})
		_ = st.Close()
		if err != nil {
			t.Fatal(err)
		}
		deps.Environ = func() []string {
			return provider.SetEnv(fakeCLIEnv(), "FAKE_CLI_AGY_MODE", "soft_deny_overflow")
		}
		deps.Stdout = &stdout
		deps.Stderr = &stderr

		cmd := NewRootCmd(deps)
		cmd.SetArgs([]string{"resume", rec.ID, "continue"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("resume soft_deny_overflow err = %v, want nil (stderr=%s)", err, stderr.String())
		}
		if warning := stderr.String(); !strings.Contains(warning, "soft-deny") || !strings.Contains(warning, "permissions.allow") || !strings.Contains(warning, "操作: command") || strings.Contains(warning, "--perm edit") || strings.Contains(warning, "--dangerously-skip-permissions") {
			t.Errorf("expected soft-deny warning with action name and permissions.allow guidance, got:\n%s", stderr.String())
		}
	})
}
