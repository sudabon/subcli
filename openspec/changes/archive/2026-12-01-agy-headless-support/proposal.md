# Proposal

## Why

2026-12-01 確認の改定規約と公式 FAQ は、未改変の公式 `agy` CLI のヘッドレス実行と、他のハーネスからのツール／サブエージェント呼び出しを許可している。この change では、`internal/policy/matrix.go` と関連仕様（`policy-guard` / `interactive-commands`）を改定規約に合わせて更新したうえで、未実装だった `internal/provider/agy` のヘッドレス実行・イベント正規化を追加し、`run` / `resume` / `compare` / `chain` で `agy` を利用可能にする。 [追加利用規約 第6条](https://antigravity.google/terms/) · [公式 FAQ](https://antigravity.google/docs/faq/)

## What Changes

- `internal/policy/matrix.go` で `agy`（`subscription`）の `run` / `resume` / `compare` / `chain` を許可し、他 AI エージェント配下・直接 TTY 制約（`RequireDirectTTY`）を外す。対話起動 `open agy` の厳格な追加引数ホワイトリストを廃止し、危険フラグおよび `toolPermission=always-proceed` の遮断に置き換える。
- `internal/provider/agy` にヘッドレス実行・セッション継続（`agy -p --output-format stream-json` / `--conversation <id>`）の引数構築と NDJSON ストリームパーサを実装する。
- `provider.RunRequest` に認証モード（`AuthMode`）を追加し、事前検証と実行時の引数・環境変数に同じモードを適用する。呼び出し単位の `--settings` で公式アカウントと Gemini API の経路を選び、設定した経路で起動できない場合はエラーにする。
- `--perm` に応じて `--mode plan` / `--mode accept-edits` を明示する。`read-only` では、`plan` に加えて、既存の許可ルールがある場合も書き込みを止める公式の権限制御を実機で確認して適用する。`--disable-slash-commands` を付与し、権限確認をバイパスする引数を生成しないことを検証する。 [公式の実行モード](https://antigravity.google/docs/cli/modes)
- `agy` の soft-deny（承認が必要なツール操作の拒否。終了コード 0 で、通知は stderr のみ）を、成功時にも警告として表示する。
- `agy` 1.5.20 以上をヘッドレス実行前に確認する。公式 CLI の実機契約と無害な fixture（`testdata/agy/{success,tool_use,error}.ndjson`）を採取し、最低対応版と検証に使った現行版の互換性、非 TTY の出力、権限制御、認証経路を確認する。終端 `result` の欠落と、継続時の会話 ID 不一致は失敗として扱う。
- `testdata/bin/agy` の偽 CLI ハーネスを `claude` / `codex` と同等のテスト対応（引数・環境変数・CWD・同時実行数記録、エラー・継続・タイムアウト再現）へ拡充し、`run` / `resume` / `compare` / `chain` の統合テストを追加する。
- `README.md`・`USAGE.md`・`docs/COMPLIANCE.md` を更新し、`agy` のヘッドレス全機能対応を反映する。

## Capabilities

### New Capabilities
- `provider-agy`: Google Antigravity 公式 `agy` CLI のヘッドレスおよびセッション継続実行アダプタ（`subscription` / `api_key` の認証モード別引数構築、権限モード変換、`stream-json` NDJSON パーサ、規約・安全性制約の遵守）。

### Modified Capabilities
- `policy-guard`: 2026-12-01 改定規約に基づき `agy` サブスクのヘッドレス・比較・連携操作を許可し、TTY・非エージェント制約を現行マトリクスで無効化（機構自体は将来用に保持）。
- `interactive-commands`: `agy` サブスクの `login` / `open` の非エージェント制約を撤廃し、`open` の危険フラグ遮断を明記。
- `cli-contracts`: `agy` の最新 CLI 契約の記録と、サブスクリプションまたは API キー認証での `testdata/agy/*.ndjson` fixture 採取（旧「サブスク採取禁止」制約の改定）および非 TTY 出力挙動（`#76`）の検証記録。
- `headless-commands`: `agy` のツール進捗と終端の最終応答を既存の表示形式で出力。
- `headless-runner`: ヘッドレス引数構築への認証モード受け渡し、`agy` の終端結果・会話 ID の検証、および `testdata/bin/agy` 偽 CLI のヘッドレス検証対応拡充。
- `multi-provider-workflows`: `agy`（`subscription` / `api_key`）を含めた `subcli compare` および `subcli chain` の実行対応。

## Impact

- 新規・更新コード:
  - `internal/policy/matrix.go`, `internal/policy/matrix_test.go`, `internal/policy/compliance_test.go`（`agy` ポリシー改定、`TestNoDangerousFlags` を Auth × perm × 継続の有無に拡張）
  - `internal/event/event.go`, `internal/event/event_test.go`（ツールエラー表示用の `ToolError` フィールド追加）
  - `internal/provider/provider.go`, `internal/provider/providers_test.go`（`RunRequest.Auth`・`HeadlessVersionChecker`・`TerminalResultValidator`・`SoftDenyDetector`・`SoftDenyActionExtractor`・`HeadlessChildEnv` の追加）
  - `internal/provider/agy/agy.go`, `internal/provider/agy/agy_test.go`（`HeadlessArgv`、`Parse`、バージョン確認、soft-deny 検出、ヘッドレス用の認証・権限制御、`open` の `always-proceed` 検証とそのテスト）
  - `internal/runner/runner.go`, `internal/runner/runner_test.go`, `internal/runner/stderr_monitor.go`, `internal/runner/stderr_monitor_test.go`, `internal/runner/chain.go`, `internal/runner/chain_test.go`（実行と事前検証への認証モード伝播、終端結果・会話 ID の検証、stderr ストリーミングによる soft-deny 検知）
  - `internal/cli/headless_preflight.go`, `internal/cli/headless_preflight_test.go`, `internal/cli/root.go`, `internal/cli/run.go`, `internal/cli/compare.go`, `internal/cli/chain.go`（事前検証、時間上限付きバージョン確認、soft-deny 警告表示）
  - `internal/cli/cli_test.go`, `internal/cli/deps_test.go`, `internal/cli/headless_test.go`, `internal/cli/memory_test.go`, `internal/cli/open_review_test.go`, `internal/cli/workflow_test.go`
  - `internal/render/render.go`, `internal/render/compare.go`, `internal/render/render_test.go`（`summarizeToolInput` の `agy` 引数キー対応、`ToolResult` エラー表示）
  - `testdata/agy/{success,tool_use,error}.ndjson`, `testdata/bin/agy`
- 更新ドキュメント:
  - `docs/cli-contracts/agy-1.5.20.txt`, `docs/cli-contracts/agy-1.5.21.txt`, `docs/cli-contracts/research-notes.md`
  - `docs/COMPLIANCE.md`, `README.md`, `USAGE.md`
