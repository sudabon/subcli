# 利用枠照会の CLI 契約

## Codex CLI

Codex CLI 0.174.0 の `codex app-server --help` で `--listen stdio://` を確認した。標準入出力を改行区切りの JSON-RPC として使い、`initialize`、`initialized`、`account/rateLimits/read` の順で処理する。`windowDurationMins` の 300 と 10080 が対象で、`usedPercent` が使用率、`resetsAt` が Unix 秒のリセット時刻。応答の形は公式仕様と dispatcher の匿名化した実測データから確認した。 [App Server 仕様](https://learn.chatgpt.com/docs/app-server#6-rate-limits-chatgpt)・[dispatcher の照会データ](https://github.com/sudabon/coding_agent_dispatcher/tree/de21eba62689525162b306fb0811149ba46f267f/testdata/codex_usage)

## Antigravity CLI

agy 1.5.25 の `agy usage --help` は終了コード 0 で、標準エラーに `Usage: agy usage [flags]` と `--json` を表示した。非 TTY の `agy usage --json` が成功すると、標準出力に `status: "SUCCESS"`、`command.name: "usage"`、`command.data.groups[].buckets[]` を含む JSON が返る。バケットの `id` は `gemini-` または `3p-` で始まり、`window` は `5h` または `weekly`。`remaining_fraction` は 0〜1 の残量、`reset_time` は RFC 3339 の時刻で、Unix エポック値は未設定を表す。未ログイン時は終了コード 1 と標準エラーのログイン案内を確認した資料がある。 [agy の CLI リファレンス](https://antigravity.google/docs/cli/reference)・[dispatcher の照会データ](https://github.com/sudabon/coding_agent_dispatcher/tree/de21eba62689525162b306fb0811149ba46f267f/testdata/agy_usage)

## Claude Code

公式 statusline の標準入力には、対象サブスクリプションで最初の API 応答を受けた後、`rate_limits.five_hour` と `rate_limits.seven_day` が入る。各枠の `used_percentage` は使用率、`resets_at` は Unix 秒。受信側では、これらの値と受信時刻だけを利用枠データとして扱う。 [Claude Code の statusline 仕様](https://code.claude.com/docs/en/statusline#rate-limit-usage)・[ccstatusline の抽出処理](https://github.com/sirmalloc/ccstatusline/blob/0c94df755665ed7794f082863821fd5f428cdf60/src/utils/usage-prefetch.ts#L359-L374)

## テスト用データ

[`testdata/usage`](../../testdata/usage/) は応答の構造を保った合成 fixture。残量や日付はテスト用の値で、ログイン済みアカウントの情報を含めない。Codex の fixture は JSON-RPC 応答の `result`、agy と Claude の fixture は各インターフェースの JSON 本文を表す。`agy/unauthenticated.stderr` は終了コード 1 の場合の標準エラーを再現する。

## ビルドとオフライン検証（2026-12-05）

- macOS arm64 で `subcli` をビルドし、別プロセスで Claude の statusline データを保存した。偽 CLI で 3 社の表と JSON を確認し、Claude の 5 時間枠だけが更新待ちになっても他の枠が表示されることを確認した。
- `go vet ./...` と `go test -race -count=1 ./...` を実行し、既存の認証情報へのアクセス、直接 HTTP 依存、権限バイパス引数、許可マトリクスの静的検査が通過した。
- Windows amd64 向けに `subcli` をクロスビルドし、利用枠処理と npm shim を含む子プロセス起動経路のテストも同じターゲット向けにコンパイルした。Windows 上での実行は未確認。

## 実機照合（2026-12-05）

| プロバイダ | 照合結果 |
| --- | --- |
| Codex CLI 0.174.0 | 公式 app-server の照会と `subcli status --json` で、2 枠の残量とリセット時刻が一致した。 |
| agy 1.5.25 | ログイン済み環境で Gemini 群と 3p 群の 4 枠を取得できた。別々の照会では残量 4 枠・リセット時刻 3 枠が一致した。公式 CLI を連続で照会しても Gemini の 5 時間枠のリセット時刻が変わることを確認し、同一応答を使った照合では残量とリセット時刻が 4 枠とも一致した。 |
| Claude Code | 公式仕様に沿う fixture を別プロセスから `status record-claude` に渡し、受信時刻、残量、枠ごとの失効を確認した。実セッションから statusline を接続した検証は未実施。 |

## dispatcher テーブルとの照合（2026-12-05）

ビルド済みの `subcli` と偽 CLI（`testdata/bin`）・Claude スナップショット fixture（`testdata/usage/claude/both.json`）を使い、`subcli status` をパイプ出力で実行した結果を、`coding_agent_dispatcher`（`de21eba62689525162b306fb0811149ba46f267f`）の `internal/render.Table` と同一時刻・同等入力で比較した。

- **3 社取得成功ケース**（`codex/both.json`・`agy/both.json`・`claude/both.json`）: 見出し行と Codex（`5h` / `weekly`）・agy（`gemini 5h` / `gemini wk` / `3p 5h` / `3p wk`）の全行が `diff -u` で差分なし（完全一致）。Claude 行は `FR` 列まで一致し、`DETAIL` にローカル時刻の `MM-DD HH:MM 受信` が付与された。パイプ出力に ANSI エスケープシーケンスは含まれなかった。
- **部分失敗ケース**（`codex/weekly-only.json`・`agy/unauthenticated.stderr`・Claude 未受信）: 見出し行、Codex の `weekly` のみ `100%` 行（`5h` 行なし）、agy の `✕   取得できません / 要再認証` 行が `render.Table` と完全一致し、Claude は `✕   取得できません / 未受信` となった。
