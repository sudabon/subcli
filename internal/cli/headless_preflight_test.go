package cli

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sudabon/subcli/internal/provider"
)

func TestDefaultRunCaptureBoundsWaitForInheritedPipes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell wrapper")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()

	start := time.Now()
	out, err := defaultRunCapture(ctx, "/bin/sh", []string{"-c", "echo wrapper-started >&2\nsleep 3 &\nwait"}, fakeCLIEnv())
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Errorf("capture took %s waiting for an inherited pipe", elapsed)
	}
	if err == nil || !strings.Contains(out, "wrapper-started") {
		t.Errorf("capture = (%q, %v), want output from the wrapper and a failure", out, err)
	}
}

func TestRunAgyReportsVersionDeadlineAndUsesHeadlessEnv(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	deps := testDeps(t)
	deps.Environ = func() []string {
		return []string{"AGY_ADC_AUTH=true", "ANTIGRAVITY_CONVERSATION_ID=parent", "GEMINI_API_KEY=dummy-key"}
	}
	deps.RunCapture = func(ctx context.Context, _ string, _ []string, env []string) (string, error) {
		for _, key := range []string{"AGY_ADC_AUTH", "ANTIGRAVITY_CONVERSATION_ID", "GEMINI_API_KEY"} {
			if _, ok := provider.LookupEnvSlice(env, key); ok {
				t.Errorf("version check passed %s to agy", key)
			}
		}
		<-ctx.Done()
		return "startup stalled", errors.New("signal: killed")
	}

	cmd := NewRootCmd(deps)
	cmd.SetArgs([]string{"run", "agy", "--no-store", "hello"})
	err := cmd.ExecuteContext(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("version check error = %v, want context.DeadlineExceeded", err)
	}
	for _, want := range []string{"タイムアウト", "1.5.20", "startup stalled"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("version check error = %v, want %q", err, want)
		}
	}
}
