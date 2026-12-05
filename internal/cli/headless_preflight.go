package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/sudabon/subcli/internal/logging"
	"github.com/sudabon/subcli/internal/provider"
)

var versionCheckTimeout = 5 * time.Second

func validateHeadlessVersion(
	ctx context.Context,
	deps *Deps,
	prov provider.Provider,
	auth provider.AuthMode,
	binPath string,
	baseEnv []string,
) error {
	checker, ok := prov.(provider.HeadlessVersionChecker)
	if !ok {
		return nil
	}
	verCtx, cancel := context.WithTimeout(ctx, versionCheckTimeout)
	defer cancel()

	capture := deps.RunCaptureStdout
	if capture == nil {
		capture = deps.RunCapture
	}
	out, err := capture(verCtx, binPath, []string{"--version"}, provider.HeadlessChildEnv(prov, baseEnv, auth))
	if ctxErr := verCtx.Err(); ctxErr != nil {
		err = ctxErr
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, exec.ErrWaitDelay) {
			err = fmt.Errorf("タイムアウト: %w", err)
		}
		if output := strings.TrimSpace(out); output != "" {
			err = fmt.Errorf("%w（CLI 出力: %q）", err, logging.Redact(output))
		}
		return fmt.Errorf("%s CLI (%s) のバージョン確認に失敗しました（%s 以上が必要です）: %w", prov.ID(), binPath, checker.MinHeadlessVersion(), err)
	}
	return checker.CheckHeadlessVersion(out)
}

func warnSoftDeny(w io.Writer, label string, count int, actions []string) {
	if count <= 0 || w == nil {
		return
	}
	detail := fmt.Sprintf("%d 件", count)
	if len(actions) > 0 {
		detail = fmt.Sprintf("%d 件、操作: %s", count, strings.Join(actions, ", "))
	}
	fmt.Fprintf(w, "警告: %s のヘッドレス実行中に承認が必要なツール操作が自動拒否（soft-deny）されました（%s）。必要な操作に絞って公式 CLI の permissions.allow を確認してください。\n", label, detail)
}

func warnSoftDenyStep(w io.Writer, stepIndex int, provID string, count int, actions []string) {
	warnSoftDeny(w, fmt.Sprintf("ステップ %d (%s)", stepIndex+1, provID), count, actions)
}
