# Proposal

## Why

`subcli status` は `coding_agent_dispatcher` の `dispatch status` から利用枠の照会を移植したが、表示は独自の `PROVIDER / 5h 残量 / 1w 残量 / 状態` 形式で、残量・`5h0m0s後` のような Go の Duration 表記・長い状態文が混在する。dispatcher と同じ表を出し、両ツールを同じ見方で読めるようにする。

## What Changes

- **BREAKING**（人間向け表示のみ）: `subcli status` の表を dispatcher の `dispatch status` テーブルと同じ形式に置き換える。
  - 列は `LANE  WINDOW  GAUGE  USED  RESET  FR  DETAIL`。1 枠を 1 行で表示し、agy は `gemini 5h` / `gemini wk` / `3p 5h` / `3p wk`、他は `5h` / `weekly` の行を出す。
  - 数値を残量から**使用率**（`USED` = 100 − 残量）に変え、14 桁の使用率ゲージを付ける。70% と 90% を境に塗り文字と色を変える。
  - リセットまでの時間を `5h00m` / `2d15h` / `12m` の短い形式で示す。不明は `--`、経過済みは `0m`。
  - 鮮度バッジ（`●` 今回取得、`◐` Claude の前回値、`✕` 取得不能）と、短い原因ラベルを使う。原因ラベルの例は `取得できません / 要再認証`。
  - 未提供の枠は行を出さない。値の無い枠と取得不能なプロバイダでは、ゲージを描かず `--` を表示する。
  - 端末へ出力するときだけ色を付け、`NO_COLOR` またはパイプ出力では色を付けない。
- `subcli status --json`（schema v1、`remaining_percent`）、終了コード、標準エラーへの診断は変更しない。
- dispatcher の `--oneline`、TUI、配車表の予約線、推定・較正バッジ（`~` / `=`）は対象外とする。

## Capabilities

### New Capabilities

なし

### Modified Capabilities

- `provider-usage-status`: 表形式の一覧表示の要件を、使用率・ゲージ・バッジ・原因ラベルを用いる dispatcher 互換の形式に改める。Claude の前回値と更新待ちの表示要件と、記録後の表示シナリオも同じ表示語彙に合わせる。

## Impact

- `internal/cli/status.go` の `writeUsageTable` / `formatUsageWindow` を、新しい表レンダラ（`internal/cli/status_table.go`）に置き換える。データ取得と `usage` パッケージ、JSON 出力は変更しない。
- 新しい依存は追加しない。色付けの判定に既存の `render.IsTerminal` を再利用する。
- README の `status` の説明と Claude statusline 節の表示文言を更新し、列とバッジの読み方を記載する。
- 表の文字列をパースしている利用者がいれば影響を受ける。機械処理には `--json` を案内する。
