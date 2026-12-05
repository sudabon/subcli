package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"

	"github.com/spf13/cobra"
	"github.com/sudabon/subcli/internal/logging"
	"github.com/sudabon/subcli/internal/policy"
	"github.com/sudabon/subcli/internal/provider"
	"github.com/sudabon/subcli/internal/render"
	"github.com/sudabon/subcli/internal/usage"
)

var usageEndpoints = []struct {
	id, source string
	probe      func(context.Context, string, []string) ([]usage.Window, usage.Reason, error)
}{
	{id: "claude", source: usage.ClaudeStatusline},
	{id: "codex", source: usage.CodexAppServer, probe: usage.Codex},
	{id: "agy", source: usage.AgyUsage, probe: usage.Agy},
}

type usageDocument struct {
	SchemaVersion int                     `json:"schema_version"`
	Providers     map[string]usage.Report `json:"providers"`
}

func newStatusCmd(deps *Deps) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "各プロバイダのサブスクリプション利用枠の使用率を表示する",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			return runStatus(ctx, deps, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "利用枠と取得状態を JSON で出力する")
	cmd.AddCommand(&cobra.Command{
		Use:   "record-claude",
		Short: "標準入力から Claude Code の statusline 利用枠を保存する",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := usage.ClaudeSnapshotPath()
			if err != nil {
				deps.Logger.Warn("status record-claude path failed", logging.Field{Key: "error", Value: logging.Redact(err.Error())})
				return err
			}
			dir, _ := provider.LookupEnvSlice(deps.Environ(), "CLAUDE_CONFIG_DIR")
			if err := usage.RecordClaude(path, dir, deps.Now(), cmd.InOrStdin()); err != nil {
				deps.Logger.Warn("status record-claude failed", logging.Field{Key: "error", Value: logging.Redact(err.Error())})
				return err
			}
			return nil
		},
	})
	return cmd
}

type usageReply struct {
	id, source string
	windows    []usage.Window
	reason     usage.Reason
	err        error
}

func runStatus(ctx context.Context, deps *Deps, asJSON bool) error {
	cfg, err := deps.LoadConfig()
	if err != nil {
		return err
	}
	reg := buildRegistry(cfg)
	env := deps.Environ()
	callCtx := deps.DetectContext()
	reports := make(map[string]usage.Report, len(usageEndpoints))
	replies := make(chan usageReply, len(usageEndpoints))
	pending := 0
	for _, endpoint := range usageEndpoints {
		pc, err := cfg.Provider(endpoint.id)
		if err != nil {
			return err
		}
		if pc.Auth == provider.AuthAPIKey {
			reports[endpoint.id] = usage.Unobserved(endpoint.source, usage.NotApplicable, usage.APIKeyMode)
			continue
		}
		if endpoint.probe == nil {
			path, err := usage.ClaudeSnapshotPath()
			if err != nil {
				deps.Logger.Warn("status claude snapshot path failed",
					logging.Field{Key: "provider", Value: endpoint.id},
					logging.Field{Key: "error", Value: logging.Redact(err.Error())},
				)
				reports[endpoint.id] = usage.Unobserved(endpoint.source, usage.Unavailable, usage.CacheError)
			} else {
				profile, _ := provider.LookupEnvSlice(env, "CLAUDE_CONFIG_DIR")
				report, readErr := usage.ReadClaudeDetail(path, profile, deps.Now())
				if readErr != nil {
					deps.Logger.Warn("status claude snapshot read failed",
						logging.Field{Key: "provider", Value: endpoint.id},
						logging.Field{Key: "error", Value: logging.Redact(readErr.Error())},
					)
				}
				reports[endpoint.id] = report
			}
			continue
		}

		decision := policy.Check(endpoint.id, pc.Auth, policy.OpStatus, callCtx)
		if !decision.Allow {
			reports[endpoint.id] = usage.Unobserved(endpoint.source, usage.Unavailable, usage.PolicyDenied)
			fmt.Fprintf(deps.Stderr, "%s: %s\n", endpoint.id, decision.Reason)
			if decision.DocURL != "" {
				fmt.Fprintln(deps.Stderr, decision.DocURL)
			}
			continue
		}
		adapter, ok := reg.Get(endpoint.id)
		if !ok {
			deps.Logger.Warn("status provider missing from registry", logging.Field{Key: "provider", Value: endpoint.id})
			reports[endpoint.id] = usage.Unobserved(endpoint.source, usage.Unavailable, usage.RequestFailed)
			continue
		}
		binary, err := deps.LookPath(adapter.Binary())
		if err != nil {
			deps.Logger.Warn("status cli lookup failed",
				logging.Field{Key: "provider", Value: endpoint.id},
				logging.Field{Key: "error", Value: logging.Redact(err.Error())},
			)
			reports[endpoint.id] = usage.Unobserved(endpoint.source, usage.Unavailable, usage.CLIMissing)
			continue
		}
		childEnv := provider.HeadlessChildEnv(adapter, env, pc.Auth)
		pending++
		go func() {
			windows, reason, probeErr := endpoint.probe(ctx, binary, childEnv)
			replies <- usageReply{endpoint.id, endpoint.source, windows, reason, probeErr}
		}()
	}
	for range pending {
		reply := <-replies
		if reply.reason != "" {
			fields := []logging.Field{
				{Key: "provider", Value: reply.id},
				{Key: "reason", Value: string(reply.reason)},
			}
			if reply.err != nil {
				fields = append(fields, logging.Field{Key: "error", Value: logging.Redact(reply.err.Error())})
			}
			deps.Logger.Warn("status probe failed", fields...)
			reports[reply.id] = usage.Unobserved(reply.source, usage.Unavailable, reply.reason)
		} else {
			if reply.err != nil {
				deps.Logger.Warn("status probe shutdown warning",
					logging.Field{Key: "provider", Value: reply.id},
					logging.Field{Key: "error", Value: logging.Redact(reply.err.Error())},
				)
			}
			reports[reply.id] = usage.Observed(reply.source, reply.windows, deps.Now())
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if asJSON {
		for _, endpoint := range usageEndpoints {
			report := reports[endpoint.id]
			if report.State == usage.Unavailable && report.Reason != nil && *report.Reason != usage.PolicyDenied {
				fmt.Fprintf(deps.Stderr, "%s: %s\n", endpoint.id, usageReason(*report.Reason))
			}
		}
		return json.NewEncoder(deps.Stdout).Encode(usageDocument{SchemaVersion: 1, Providers: reports})
	}
	noColor, _ := provider.LookupEnvSlice(env, "NO_COLOR")
	color := render.IsTerminal(deps.Stdout) && noColor == ""
	return writeUsageTable(deps.Stdout, reports, deps.Now(), color)
}

func usageReason(reason usage.Reason) string {
	switch reason {
	case usage.NoSnapshot:
		return "未取得"
	case usage.SnapshotExpired:
		return "更新待ち"
	case usage.CLIMissing:
		return "CLI が見つかりません"
	case usage.UnsupportedCLI:
		return "利用枠照会に未対応の CLI"
	case usage.LoginRequired:
		return "未ログイン"
	case usage.Timeout:
		return "タイムアウト"
	case usage.InvalidResponse:
		return "利用枠の応答形式を解釈できません"
	case usage.CacheError:
		return "保存済みの利用枠を読み取れません"
	case usage.PolicyDenied:
		return "ポリシーで照会が拒否されました"
	case usage.APIKeyMode:
		return "対象外（API キーモード）"
	default:
		return "照会に失敗しました"
	}
}
