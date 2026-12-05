# Tasks

## 1. CLI 契約更新・実機検証・fixture 採取

- [x] 1.1 2026-12-01 改定規約に合わせて `internal/policy/matrix.go` と関連仕様・テストを更新し、両認証モードで `agy` のヘッドレス操作を許可する。あわせて最低対応版 `1.5.20` と実行検証に使った `1.5.21` の `--version` と `--help` を `docs/cli-contracts/agy-1.5.20.txt` と `docs/cli-contracts/agy-1.5.21.txt` に保存する
- [x] 1.2 `subcli` と同じく stdin を継承せず、stdout と stderr を分離した非 TTY 子プロセスで `agy -p --output-format stream-json` を実行する。以下の確認結果を `docs/cli-contracts/research-notes.md` に記録する
  - 終端 `result` と会話 ID の有無、出力欠落や停止（`google-antigravity/antigravity-cli#76`）の再現有無と検証した OS・バージョン
  - 先頭が `-` のプロンプトが値として渡ること、および `/` で始まるプロンプトが `--disable-slash-commands` で本文として扱われること
  - 未認証の失敗と、存在しない会話 ID で継続したときに新しい会話を開始せず非ゼロ終了すること
- [x] 1.3 一時ワークスペースで `--mode plan` / `--mode accept-edits` と、呼び出し単位の公式権限制御を実測する。読み取りができること、`read-only` で事前許可済みの書き込みやシェル・拡張ツール経由の変更を止められること、既存の拒否・確認ルールが有効であることを確認する。`edit` は作業範囲内の編集ができ、確認を一括省略する設定を継承しないことを確認する。これらと soft-deny の発生条件、stderr 通知文言、`result.status`、終了コードを `docs/cli-contracts/research-notes.md` に記録する
- [x] 1.4 両認証モードで起動し、保存済みの `modelProvider` と異なる指定を公式の呼び出し単位設定で適用できることを確認する。`AGY_ADC_AUTH`、`AGY_ACCOUNT`、`AGY_BUSINESS_PAYGO_TIER`、`GOOGLE_GEMINI_BASE_URL` と、親 `agy` から継承される `ANTIGRAVITY_*` 変数を調べ、認証経路・接続先・会話選択に影響する変数を `docs/cli-contracts/research-notes.md` に記録する
- [x] 1.5 一時ワークスペースで `testdata/agy/success.ndjson`・`testdata/agy/tool_use.ndjson`・`testdata/agy/error.ndjson` を採取する。関連する会話 ID を一貫したダミー値にし、認証情報・API キー・個人固有のパス・ツール入力／出力に含まれる機密情報が残っていないことを確認する

## 2. プロバイダインターフェース・ランナー拡張

- [x] 2.1 `internal/provider/provider.go` の `RunRequest` に `Auth AuthMode` を追加し、次の経路で認証モードを伝播させる
  - `runner.Run`: 既存の `Options.Auth` を `HeadlessArgv` 呼び出し前に `req.Auth` へ設定する
  - `cli` 層の事前検証（`executeHeadless` / `compare.go` / `chain.go`）: `pcfg.Auth` を `req.Auth` へ設定する
  - `runner.RunChain` の全段事前検証: `ChainStep.Auth` を `checkReq.Auth` へ設定する

  両認証モードで、事前検証と実行時の引数・環境変数が同じ認証モードに基づくことをテストする
- [x] 2.2 `run` / `resume` / `compare` / `chain` の事前検証で、実際に使う `agy` の解決済みパスを時間上限付きの `--version` で確認する。ポリシー、API キー、引数の検証を先に済ませ、比較・連携は全参加分の検証に通ってから依頼を開始する。`1.5.20`、旧版、判定不能、確認失敗をテストする
- [x] 2.3 タスク 1.3 で確認した soft-deny 通知を stderr の読み取り時に識別し、`run` / `resume` / `compare` / `chain` で警告を stderr に表示する。直近 64KB のバッファから通知が流れた場合も検出でき、`--json` の出力と終了コードに影響しないことをテストする
- [x] 2.4 タスク 1.4 で確認した認証・接続先・会話を上書きする環境変数をヘッドレス起動時に除去する。指定された Gemini API キーの子プロセスへの受け渡しと、`GOOGLE_GEMINI_BASE_URL` による転送の防止をテストする
- [x] 2.5 パイプ実行で `agy` の終端 `result` と会話 ID を検証する。`run` は成功した終端の ID を保存し、`resume` は保存済みの ID と一致する結果で成功する。終了コード 0 での終端欠落・不正、継続時の ID 不一致、子の非ゼロ終了コード伝播をテストする

## 3. `agy` ヘッドレスアダプタ実装

- [x] 3.1 `internal/provider/agy/agy.go` に `HeadlessArgv(req)` を実装し、`internal/provider/agy/agy_test.go` を追加する。実装に含める内容は次のとおり
  - タスク 1.2 で確定した形式でのプロンプト受け渡し
  - `--output-format stream-json`
  - 常に明示する `--mode plan|accept-edits`
  - タスク 1.3 で検証した `read-only` の権限制御。対応バージョン確認（タスク 2.2）または `--settings` の構築に失敗した場合は起動前にエラーにする
  - `--disable-slash-commands`
  - `--model`、`--conversation`
  - 認証経路と権限制御を指定する一つの `--settings` オーバーライド
  - 空または未知の `Auth` に対するエラー
  - 危険フラグおよび `--mode auto` を生成しないこと

  あわせて `internal/policy/compliance_test.go` の `TestNoDangerousFlags` を拡張する。`agy` について Auth（`subscription` / `api_key`）× perm（`read-only` / `edit`）× 継続の有無の全組み合わせで、引数生成の成功、`--mode` の明示、および危険フラグと `--mode auto` が含まれないことを確認する
- [x] 3.2 `internal/provider/agy/agy.go` に、design Decision 3 のステートレス規則に従う `Parse(line)` を実装する。実装に含める内容は次のとおり
  - ネストされたペイロードの解釈
  - `init` → `SessionStarted`
  - `agent_response` の `step_update` → `Unknown`
  - tool の `DONE` → `ToolCall` + `ToolResult`
  - tool の `ACTIVE` → `Unknown`
  - `result` → `Usage` と最終応答の `Text` + `Completed`、または `TerminalError: true` の `Error`
  - 未知イベントの `Unknown` 保持
  - 既知イベントの追加フィールドの `Raw` 保持

  `testdata/agy/{success,tool_use,error}.ndjson` を使ったパーサテストを `internal/provider/agy/agy_test.go` に追加する。`text_delta` が欠ける場合と途中経過を含む場合の両方で、本文が `result.response` の 1 件になることを確認する
- [x] 3.3 `internal/render/render.go` の `summarizeToolInput` で `agy` のツール引数キー（例: `CommandLine` 等）が 1 行要約に反映されるよう対応し、`go test ./internal/render/...` で確認する

## 4. 偽 CLI ハーネス拡充・統合テスト・ドキュメント更新

- [x] 4.1 `testdata/bin/agy` を `claude` / `codex` と同等のテスト機能に拡充し、実 CLI・認証なしで動作することを確認する。拡充する内容は次のとおり
  - 引数・ダミーの環境変数・CWD・同時実行数の記録
  - `--conversation` による継続応答
  - fixture 再生
  - 終了コード・遅延の再現
  - stderr への soft-deny 通知の再現
  - 対応版・旧版・不正な応答を返せる `--version` の実装
- [x] 4.2 `internal/provider/providers_test.go`・`internal/cli/headless_test.go`・`internal/cli/workflow_test.go` の `agy` がヘッドレス未対応であることを前提にしたテストを、次の受け入れテストへ更新する。`subscription` / `api_key` 双方を検証し、`go test -race ./...` が全件通過することを確認する
  - `run` / `resume` / `compare` / `chain` の実行
  - 保存した ID での `resume` と、`compare` / `chain` での最終応答の使用
  - 終端結果の異常時と会話 ID の不一致時に、セッションを新規保存せず、後続段を起動しないこと。終了コード 0 で終端結果が異常なら 1 を返し、子プロセスが非ゼロならその値を返すこと
  - API キー未設定時や対応外バージョン時に、先行する `claude` / `codex` も含め、ヘッドレスの依頼を開始しないこと
- [x] 4.3 `docs/COMPLIANCE.md`・`README.md`・`USAGE.md` の `agy` 対応表と利用手順・注意点を更新し、`go vet ./... && go test -race ./... && go build ./cmd/subcli` がすべて成功することを確認する。`USAGE.md` と `docs/cli-contracts/research-notes.md` には次の点を記載する
  - 最低対応バージョン `1.5.20`
  - 実測した `read-only` の適用条件と拒否時の扱い
  - 認証モード別の経路と、ヘッドレス実行時の接続先
  - ツール通知は逐次表示し、本文は最終応答を表示すること
  - soft-deny の挙動
