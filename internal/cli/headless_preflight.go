package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/sudabon/subcli/internal/provider"
)

const versionCheckTimeout = 5 * time.Second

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

	out, err := deps.RunCapture(verCtx, binPath, []string{"--version"}, prov.ChildEnv(baseEnv, auth))
	if err != nil {
		return fmt.Errorf("%s CLI (%s) のバージョン確認に失敗しました（%s 以上が必要です）: %w", prov.ID(), binPath, checker.MinHeadlessVersion(), err)
	}
	return checker.CheckHeadlessVersion(out)
}

func warnSoftDeny(w io.Writer, provID string, count int) {
	if count <= 0 || w == nil {
		return
	}
	fmt.Fprintf(w, "警告: %s のヘッドレス実行中に承認が必要なツール操作が自動拒否（soft-deny）されました（%d 件）。必要に応じて権限モード（--perm edit）または公式 CLI の許可ルールを確認してください。\n", provID, count)
}

func warnSoftDenyStep(w io.Writer, stepIndex int, provID string, count int) {
	if count <= 0 || w == nil {
		return
	}
	fmt.Fprintf(w, "警告: ステップ %d (%s) のヘッドレス実行中に承認が必要なツール操作が自動拒否（soft-deny）されました（%d 件）。必要に応じて権限モード（--perm edit）または公式 CLI の許可ルールを確認してください。\n", stepIndex+1, provID, count)
}
