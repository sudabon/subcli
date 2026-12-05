# Design

## Context

動機は [proposal.md](proposal.md) を参照する。現行の表は [`internal/cli/status.go`](../../../internal/cli/status.go) の `writeUsageTable` が `text/tabwriter` で組み立て、`formatUsageWindow` が残量と `time.Duration` の文字列を、`usageReason` が長い日本語の状態文を返す。`usageReason` は `--json` 時の標準エラー診断にも使われる。表に対応するテストは無い。

参照する dispatcher は `de21eba62689525162b306fb0811149ba46f267f` の `internal/render`（`table.go`、`gauge.go`、`duration.go`、`badge.go`、`failkind.go`、`render.go`）。dispatcher の内部パッケージは別モジュールから import できないため、表示規則を subcli 側で再実装する。subcli の取得結果は `usage.Report`（`State`、`Source`、`ObservedAt`、`Reason`、`Windows[]` の `Period`・`Group`・`RemainingPercent`・`ResetsAt`）で、dispatcher の `lane.LaneStatus` とは語彙が異なる。

## Goals / Non-Goals

**Goals:**

- 同じ入力に対して、見出し・列幅・ゲージ・残時間・バッジの文字列を dispatcher のテーブルと一致させる。
- 表示を入力（`usage.Report`、現在時刻、色の有無）だけで決まる純関数とし、テーブル駆動テストで固定する。

**Non-Goals:**

- `usage.Report` と JSON v1 の形は変更しない。取得処理、ポリシー判定、標準エラーへの診断も変更しない。
- dispatcher の `Options.Reserves`（予約線）、`Refreshing`（`↻`）、推定・較正バッジ（`~` / `=`）は、subcli に対応する入力が無いため実装しない。

## Decisions

### 配置: `internal/cli/status_table.go` に表レンダラを置く

`writeUsageTable` と `formatUsageWindow` を削除し、同じパッケージの新ファイルに `writeUsageTable(w io.Writer, reports map[string]usage.Report, now time.Time, color bool) error` を置く。`usageReason` は JSON 時の標準エラー診断に残す。

- 代替案: `internal/render` に置く。同パッケージはイベントのストリーム描画（`TTYRenderer` など）を担っており、status の表だけのために `usage` への依存を増やす利点が無い。呼び出し元は `status` だけなので CLI パッケージ内に閉じる。

### 列と文字列は dispatcher の定数をそのまま写す

列幅（6 / 11 / 14 / 4 / 6 / 2、区切り 2 桁）、塗り文字（`▒` `▓` `█` `░`）、しきい値（0.70 / 0.90、境界値は上の水準）、`Remaining` の分岐（`--` / `0m` / `%dd%dh` / `%dh%02dm` / `%dm`）、行末の空白除去、取得不能行の形を dispatcher と同じ値で実装する。窓ラベルは `5h` / `weekly` / `gemini 5h` / `gemini wk` / `3p 5h` / `3p wk` とする。

- 使用率は `used = (100 − RemainingPercent) / 100` を 0〜1 に丸め込んでから、dispatcher と同じ `Percent`（`int(math.Round(used*100))`）とゲージの式（`math.Round(used*14)`、使用中なら最低 1 桁）を適用する。換算を 1 か所にまとめ、ゲージ・USED・水準が同じ値を参照するようにする。
- 行の順序は `usageEndpoints`（claude → codex → agy）と、`Period`・`Group` から決まる固定の窓順序に従う。`Windows` の並びには依存しない。

### 表示幅は文字数で数え、新しい依存を追加しない

dispatcher は `go-runewidth` で East Asian Ambiguous を半角として幅を数える。subcli で詰め物をする列に入る文字は ASCII、バッジ（`●` `◐` `✕`）、ゲージ文字だけで、いずれも dispatcher の条件では幅 1 になる。そのため `utf8.RuneCountInString` で同じ結果が得られる。全角を含む `DETAIL` は最終列で詰め物をしない。

- 代替案: `go-runewidth` を追加する。詰め物をする列に全角が入らない限り結果は同じで、依存を増やす理由にならない。将来、詰め物をする列に全角を入れる場合はこの前提を見直す。

### バッジと DETAIL への写像

| 入力 | FR | 行 | DETAIL |
| --- | --- | --- | --- |
| `available`（Codex / agy） | `●` | 窓ごと | 空 |
| Claude の値あり枠 | `◐` | 窓ごと | `MM-DD HH:MM 受信` |
| Claude の更新待ち枠（`RemainingPercent == nil`） | `◐` | 窓ごと、`USED` `--`、ゲージなし | `更新待ち` |
| `waiting` + `snapshot_expired` | `◐` | 窓ごと（全枠が更新待ち） | `更新待ち` |
| `unavailable` / `waiting` + `no_snapshot` | `✕` | 1 行 | `取得できません / <原因>` |
| `not_applicable` | `✕` | 1 行 | `対象外 / APIキーモード` |
| `available` で窓が 0 件（防御的） | `●` | 1 行 | `窓がありません`（dispatcher と同じ） |

原因の短いラベルは dispatcher の `FailLabel` と同じ語を優先する（未ログイン → `要再認証`、CLI 不在 → `CLI不在`、応答形式 → `応答形式変化`）。dispatcher に対応する語が無い理由は、同じ長さの短い語にする（`CLI未対応`、`タイムアウト`、`照会失敗`、`保存値エラー`、`ポリシー拒否`、`未受信`）。未知の理由は dispatcher と同じく `取得できません` だけにする。

- Claude の値に `●` ではなく `◐` を使う理由: 値は今回の照会ではなく、過去に statusline から受信したものだからである。dispatcher の stale（値は保持しているが今回の取得ではない）の意味に合う。受信時刻を同じ行に出し、鮮度を判断できるようにする。
- API キーモードに `✕` を使う理由: dispatcher の `✕` は「値が得られず、ゲージを描かない」という意味で、この条件に当てはまる。取得失敗との違いは `DETAIL` の `対象外` で示す。

### 受信時刻は `now` のタイムゾーンで整形する

`ObservedAt.In(now.Location()).Format("01-02 15:04")` を使う。本番の `deps.Now` は `time.Now()`（ローカル時刻）なので、利用者にはローカル時刻で表示される。テストでは固定タイムゾーンの `now` を注入でき、`time.Local` に依存しない。

### 色の判定

`color = render.IsTerminal(deps.Stdout) && NO_COLOR が空`。`NO_COLOR` は `deps.Environ()` から `provider.LookupEnvSlice` で読む。テストで環境を注入できるようにするためである。ANSI コード（緑 32、黄 33、赤 31、dim 2、reset 0）と、着色対象（見出しは dim、ゲージと USED は水準色、RESET・FR・DETAIL は dim、取得不能行のゲージと USED は dim）は dispatcher の `Palette` と `tableRow` に合わせる。幅は着色前の文字列で数える。

## Risks / Trade-offs

- [表の文字列をパースしている既存スクリプトが壊れる] → 表は人間向けとし、README で機械処理には `--json` を使うよう案内する。JSON は変更しない。
- [表は使用率、JSON は残量となり、意味が逆になる] → README の列説明に「USED は使用率、`--json` の `remaining_percent` は残量」と明記する。JSON を使用率へ変えると v1 契約の破壊になるため、今回は変更しない。
- [dispatcher 側の表示が今後変わると差が生じる] → 参照したコミットを本設計に記録した。見出しと代表行を完全一致で検証するテストを置き、差分を検出しやすくする。
- [`DETAIL` が長い行は 80 桁を超える]（例: `取得できません / 応答形式変化` は 84 桁）→ dispatcher と同じ挙動として許容する。列位置は `DETAIL` の手前までで固定される。

## Migration Plan

利用者側の作業は不要である。表を読み取るスクリプトがあれば `subcli status --json` に移行する。問題があれば、このコミットを revert すると従来の表に戻せる。データ形式と保存ファイルは変更しないため、切り戻し時の移行作業も無い。
