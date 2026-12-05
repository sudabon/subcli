# Tasks

## 1. 表レンダラ

- [x] 1.1 `internal/cli/status_table_test.go` に、固定タイムゾーンの `now` と `usage.Report` を入力とするテーブル駆動テストを先に書き、失敗することを確認する。対象は、見出しの完全一致、Claude・Codex・agy がそろう代表行の完全一致（列位置と行末の空白除去を含む）、Codex の週枠のみ・使用率 `100%`・`5h` 行なし、agy 3p の `0%`・全桁 `░`・RESET `--`、リセット経過の `0m`、残時間 `2d15h`・`5h00m`・`12m` の 3 形式、使用率 69/70/89/90% の境界の塗り文字とする。
- [x] 1.2 `internal/cli/status_table.go` に `writeUsageTable(w, reports, now, color)` を実装する。使用率への換算、ゲージ、残時間、窓ラベル、固定の行順、列の詰め物を design の定数で実装し、1.1 のテストが通ることを `go test ./internal/cli/ -run Table` で確認する。
- [x] 1.3 バッジと DETAIL の写像を実装する。テストで、Claude の値あり行が `◐` と `MM-DD HH:MM 受信`、Claude の更新待ち枠と `snapshot_expired` が `◐`・USED `--`・ゲージなし・`更新待ち`、`no_snapshot` が `✕ 取得できません / 未受信`、各 `unavailable` の理由が設計どおりの短いラベル、未知の理由がラベルなし、`not_applicable` が `✕ 対象外 / APIキーモード`、窓 0 件の `available` が `窓がありません` になることを確認する。
- [x] 1.4 色の付与を実装する。テストで、`color=false` の出力に `\x1b` が含まれないこと、`color=true` で使用率 95% の行のゲージと USED が赤、75% が黄、50% が緑で、取得不能行が dim になることを確認する。着色の有無で、エスケープ除去後の列位置が変わらないことも確認する。

## 2. CLI への接続

- [x] 2.1 `internal/cli/status.go` の旧 `writeUsageTable` と `formatUsageWindow` を削除し、`render.IsTerminal(deps.Stdout)` と `deps.Environ()` の `NO_COLOR` から色の有無を決めて新しいレンダラを呼ぶ。`usageReason` は JSON 時の標準エラー診断用に残す。`cmd.Short` の「残量」を「使用率」に改める。`go build ./...` が通ることと、`usageReason` の参照が JSON 経路に残っていることを `grep` で確認する。
- [x] 2.2 `internal/cli/status_test.go` に、偽 CLI を使った `subcli status`（`--json` なし）の CLI テストを追加する。Codex の週枠のみの fixture と agy 未ログインの fixture を使い、パイプ出力が見出しで始まること、エスケープシーケンスを含まないこと、Codex の `weekly` 行が `100%` であること、agy が `取得できません / 要再認証` であること、終了コードが 0 であることを確認する。既存の JSON テストは変更なしで通ることも確認する。

## 3. ドキュメント

- [x] 3.1 README の `status` 行と「サブスクリプション利用枠」節を更新する。表の出力例、列の意味（USED は使用率で `--json` の `remaining_percent` は残量）、バッジ（`●` `◐` `✕`）、塗り文字と色のしきい値、`NO_COLOR` とパイプ出力では色を付けないこと、機械処理には `--json` を使うことを記載する。Claude statusline 節の「前回値／未取得／更新待ち」の説明を、`◐` と受信時刻、`取得できません / 未受信`、`更新待ち` の表示に合わせる。出力例が 2.2 の実行結果と一致することを確認する。

## 4. 統合検証

- [x] 4.1 偽 CLI と Claude のスナップショット fixture を使ってビルド済みの `subcli status` をパイプで実行し、出力を dispatcher（`de21eba`）の `render.Table` の出力と比較する。比較では同等の入力（Claude を除く値と残時間）を使い、見出しと Codex・agy の行が一致することを確認して、結果を `docs/cli-contracts/usage-status.md` に記録する。
- [x] 4.2 `go vet ./...`、`go test -race -count=1 ./...`、`git diff --check`、`openspec validate align-status-table-with-dispatcher --strict` を実行し、すべて成功することを確認する。
