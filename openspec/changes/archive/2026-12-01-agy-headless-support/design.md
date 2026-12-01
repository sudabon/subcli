# Design

## Context

適用先には先行のポリシー改定を取り込む。`internal/policy/matrix.go` が `agy` の両認証モードで `run` / `resume` / `compare` / `chain` を許可し、メインの `multi-provider-workflows` 仕様がその事前検証を定義していることを着手時に確認する。
しかし現在のコードベースには以下の実装ギャップが残っている：

1. `internal/provider/agy/agy.go` の `HeadlessArgv` と `Parse` が `provider.ErrUnsupported` を返す未実装状態。
2. `provider.RunRequest`（`internal/provider/provider.go`）に `Auth` フィールドがなく、`HeadlessArgv(req)` が認証モードを受け取れないため、`agy` の `auth = "api_key"` で呼び出し単位の `--settings '{"modelProvider":"gemini"}'` を付与できない（`runner.Options.Auth` は既に存在するが、`ChildEnv` にしか使われていない）。
3. 既存のパイプ実行では、子プロセスが終了コード 0 を返し、`agy` の終端結果が欠けていても成功扱いになりうる。
4. `testdata/agy/*.ndjson` が未採取であり、`testdata/bin/agy` がスタブ実装のまま。
5. `run` 系は成功時（終了コード 0）に子プロセスの stderr を破棄する（`internal/cli/run.go` の `finalizeHeadlessExit`）。`agy` のヘッドレス soft-deny 通知は stderr にしか出ないため、このままでは権限不足でツール操作が拒否されても成功に見える。

## Goals / Non-Goals

**Goals:**
- `claude` / `codex` と同じ統一インターフェース・統一イベント形式・統一テスト水準で `agy` の `run` / `resume` / `sessions` / `compare` / `chain` を利用可能にする。
- `auth = "subscription"` と `auth = "api_key"` の両方で `~/.gemini/antigravity-cli/settings.json` や認証ファイルに一切触れず安全に動作させる。
- CI をオフラインかつ認証不要（偽 CLI + 実測 fixture ベース）のまま維持する。

**Non-Goals:**
- `agy --input-format stream-json` を用いた常駐マルチターンプロセスや `agy acp` サーバ化（`subcli` の単発実行・非循環原則の範囲外）。
- `internal/geminiapi` による直接 HTTP 呼び出し実装（Phase 0 で `--settings '{"modelProvider":"gemini"}'` による `agy` 呼び出し単位切替が検証済みのため不要）。
- 権限確認をバイパスする `--dangerously-skip-permissions` の自動付与。

## Decisions

### 1. `RunRequest` への `Auth` フィールド追加
- **選択**: `provider.RunRequest` に `Auth provider.AuthMode` フィールドを追加する。
  - `runner.Run` は既存の `Options.Auth` を正とし、`HeadlessArgv` 呼び出し前に `req.Auth = opts.Auth` を設定する（`ChildEnv` と引数構築の認証モードを 1 つの値から導く）。
  - `cli` 層の事前検証（`executeHeadless` / `compare.go` / `chain.go` の `HeadlessArgv(req)` 呼び出し）では `pcfg.Auth` を `req.Auth` に設定する。
  - `internal/runner/chain.go` の全段事前検証でも、実行時と同じ `ChainStep.Auth` を `checkReq.Auth` に設定する。
  - `agy.HeadlessArgv(req)` は `api_key` で `modelProvider: "gemini"` を指定する。`subscription` では端末側の `modelProvider: "gemini"` が残っていても公式アカウント経路を使う。CLI が定義する既定値 `""` で上書きできることを実測し、権限制御と合わせて呼び出し単位の一つの `--settings` にまとめる。`req.Auth` が空または未知の場合や、選んだ認証経路を確保できない場合はエラーにする。 [公式 CLI の設定](https://antigravity.google/docs/settings/)
  - API キーは設定で指定された環境変数から読み、子プロセスの `GEMINI_API_KEY` として渡す。`subscription` では既知の API キー環境変数を除く。`GOOGLE_GEMINI_BASE_URL` など、タスク 1.4 で特定した経路変更用の環境変数はヘッドレス起動時に除去し、選んだ経路に限ってリクエストする。 [公式 CLI の認証](https://antigravity.google/docs/install?tab=cli)
- **代替案**: `InteractiveAuthArgs` のように別のオプションインターフェース `HeadlessAuthArgv(auth, req)` を追加する案。
- **理由**: `RunRequest` に含めるほうが `runner.Run` や事前検証での分岐を増やさない。空値を `subscription` と見なすと、`Auth` の設定漏れがある呼び出し経路で `auth = "api_key"` 設定にもかかわらず `--settings` が付かず、サブスクリプション利用枠で黙って実行されるため、空値は拒否する。`claude` / `codex` は `Auth` を参照しないため影響しない。

### 2. `agy` ヘッドレス引数・権限マッピング
- **選択**:
  - 基本引数: プロンプト（`-p` / `--print` の値）、`--output-format stream-json`、`--mode <plan|accept-edits>`、`--disable-slash-commands`。
  - プロンプトの渡し方: 公式ドキュメントは `agy -p "<prompt>"`（プロンプトは `-p` の値）とだけ記載しており、`--` 区切りは記載がない。`claude` の `-p ... -- <prompt>` 方式は前提にできないため、先頭が `-` のプロンプトでも値として解釈される `--print=<prompt>` 形式を第一候補とし、タスク 1.2 で実機確定する。
  - `--perm read-only`（または空）では `--mode plan` と公式 CLI の呼び出し単位の権限制御を併用する。`plan` は計画用の指示であり、明示的な許可ルールがモードより優先される。タスク 1.3 でファイル書き込み、シェル経由の変更、使える場合は拡張ツール経由の変更を拒否できる構成を確認し、`read-only` の提供条件とする。既存の拒否・確認ルールの効力も確認する。確認できない場合は `read-only` での起動を拒否する。 [公式の実行モード](https://antigravity.google/docs/cli/modes) · [公式の権限制御](https://antigravity.google/docs/permissions/?tab=cli)
  - `--perm edit` では `--mode accept-edits` を指定する。利用者の設定に確認を一括省略するプリセットがあっても、呼び出し単位の権限制御で作業範囲外の操作まで承認されないことを確認する。どちらの権限でもモードを明示し、`auto` と権限バイパスの指定を禁止する。 [公式の権限制御](https://antigravity.google/docs/permissions/?tab=cli)
  - `--disable-slash-commands` は常に付与する: `chain --then "{{.Prev}}"` では前段モデルの出力がそのままプロンプトになり、それが `/` で始まるとスラッシュコマンド／スキルとして展開・実行されるため。
  - モデル指定時: `--model <model>`。
  - セッション継続時: `--conversation <provider_session_id>`（`1.5.14` から存在する正式名。`-r` / `--resume` は `1.5.16` で追加された別名）。
  - 最低対応バージョンは `1.5.20`。同梱の `agy changelog` によると、この版で存在しない `--conversation` ID が非ゼロ終了するよう修正された。実際に使う解決済みバイナリを時間上限付きの `--version` で確認し、旧版・判定不能・確認失敗の場合はヘッドレス実行を拒否する。`compare` / `chain` では全参加分の検証を先に行い、バージョン確認は静的な事前検証を通過した後に行う。モデルへの依頼は全件が通過してから開始する。
  - 作業ディレクトリ: `codex` / `claude` と同じく `runner` 側で `exec.Cmd.Dir = req.Cwd` を設定する。
- **代替案**: `--perm edit` に `--mode auto` を使う案。
- `--disable-slash-commands` は同梱の `agy changelog` によると `1.1.9` で追加された。ヘッドレス操作に渡されたスラッシュ始まりの文字列はプロンプト本文として扱う。

### 3. `agy` `stream-json` NDJSON の正規化ルール
各行のペイロードは `event` と同名のキーの下にネストされ、`init` の `conversation_id` は行のトップレベルにある。`text_delta` はステップ単位の差分で、途中経過も含みうる。本文は終端 `result.response` を採用し、比較・連携には同じ最終応答を引き渡す。 [公式ヘッドレス仕様](https://antigravity.google/docs/cli/headless/#streaming-json)

`Parse` は `claude` / `codex` と同じく行単位・状態なしで実装する（Adapter は共有され、`compare` では並列に使われる）。行をまたぐ状態を前提にした変換規則は採らない。以下のように `internal/event.Event` へマッピングする（実機 fixture 採取後に細部を確定）：

| `agy` NDJSON 行 | 正規化 `event.Kind` | 主なフィールド |
| --- | --- | --- |
| `event="init"` | `SessionStarted` | `SessionID` = 行トップレベルの `conversation_id` |
| `event="step_update"`, `step_type="agent_response"` | `Unknown` | 元の JSON を保持する。表示用・連携用の本文は終端から取得する |
| `event="step_update"`, `step_type="tool"`, `state="DONE"`, `tool_info != nil` | `ToolCall` → `ToolResult`（1 行から 2 イベント） | `ToolName = tool_info.name`、`ToolInput = tool_info.parameters` / `Text = tool_info.output`（`tool_info.error` があれば `type` と `message` を含める） |
| `event="step_update"`, `step_type="tool"`, `state="ACTIVE"` | `Unknown` | 実行中の通知。確定情報は `DONE` 行で揃うため変換しない |
| `event="result"`（`result.usage != nil`） | `Usage` | `InputTokens = result.usage.input_tokens`、`OutputTokens = result.usage.output_tokens`（`step_update.usage` は step 単位の値のため使わない） |
| `event="result"`（`result.status == "SUCCESS"`） | `Text` → `Completed` | 空でない `result.response` を `Text` として 1 回出力する。`SessionID = result.conversation_id` |
| `event="result"`（`result.status != "SUCCESS"`） | `Error`（`TerminalError: true`） | `Text = result.error`（空なら `result.status`） |
| その他（`user_input`, `checkpoint`, 未知の `event`/`step_type`） | `Unknown` | `Raw` に元 JSON 保持 |

- `compare` / `chain` が集約する `event.Text` は最終応答の 1 件になる。ツールのイベントはストリーム中に処理し、本文は応答完了時に表示する。未知の追加フィールドは `Raw` に保持し、既知のイベントの解釈を続ける。
- ランナーは `agy` の終了コードが 0 でも、正常な終端結果が得られなければ失敗を返す。`run` の保存には終端の会話 ID を使い、`resume` ではその ID が要求した ID と一致することを確認する。子が非ゼロで終了した場合は既存の終了コード伝播に従う。
- **注意点（`render.summarizeToolInput` との整合）**: `agy` の `run_command` ツール引数は `{"CommandLine": "..."}` のように PascalCase キーを使う場合があるため、`internal/render/render.go` の `summarizeToolInput` で `CommandLine` / `Path` 等のキーも 1 行要約対象に含めると表示品質が揃う。

### 4. 非 TTY での出力検証

公式トラッカーでは `#76` が `1.1.1` の修正で完了している。`subcli` と同じく stdin を継承せず、stdout と stderr を分けた子プロセスで再確認する。未認証の場合は対話を開始せず失敗することも確認する。対応版で出力欠落や停止が再現する場合はバージョンと OS を記録し、その環境を対応対象とする前に原因を確認する。既存のパイプ経路で終端結果を検証して出力欠落を検出する。 [公式 CLI の Issue #76](https://github.com/google-antigravity/antigravity-cli/issues/76) · [公式ヘッドレス仕様](https://antigravity.google/docs/cli/headless/)

### 5. soft-deny 通知の表示
- **背景**: ヘッドレスモードで承認を得られないツール操作は soft-deny され、実行は継続して終了コード 0 で終わる。通知は stderr にだけ出て、stream-json には現れない（公式 headless docs）。
- タスク 1.3 で soft-deny 通知の条件と文言を採取する。stderr 読み取り時に通知を識別して件数または存在を保持し、直近 64KB の診断バッファから通知が流れた場合も警告できるようにする。`run` / `resume` / `compare` / `chain` は stderr にだけ警告を表示する。終了コードは終端結果と既存の終了判定に従う。通常の進捗やツール入力の原文は警告に含めない。

## Risks / Trade-offs

- **[Risk] `agy` CLI の `stream-json` スキーマ変更** → 未知のイベントは `Raw` 付きの `event.Unknown` にし、既知イベントの追加フィールドも `Raw` に保持する。終端の検証と fixture ベースのテストで破壊的な変更を検知する。
- **[Risk] `--mode plan` / `--mode accept-edits` 時のヘッドレス soft-deny 挙動** → Decision 5 で警告表示する。実機確認結果を `research-notes.md` と `USAGE.md` に明記する。
- **[Risk] `read-only` の保証範囲** → タスク 1.3 で既存の許可ルールより優先される書き込み制御を確認し、検証した権限の範囲を `USAGE.md` に記載する。
- **[Risk] `agy` で `-` で始まるプロンプトの解釈** → Decision 2 のとおり `--print=<prompt>` 形式を第一候補とし、タスク 1.2 で実機確定する。
- **[Risk] 認証・課金経路を変える環境変数** → `AGY_ADC_AUTH`、`AGY_ACCOUNT`、`AGY_BUSINESS_PAYGO_TIER`、`GOOGLE_GEMINI_BASE_URL` と、親の `agy` が設定する `ANTIGRAVITY_CONVERSATION_ID` などの影響をタスク 1.4 で確認する。運用上の利用枠や追加クレジットは公式アカウント側の設定に従う。
- **[Risk] 規約の適用範囲** → 固定されたローカルのエージェント実行を提供する。`chain` の前段出力は利用者が指定したテンプレートに従い、次のサービスへ送られる。公式資格情報の流用、複数人での利用枠共有、外部ループ向けの推論中継は第6条の禁止事項に従う。 [追加利用規約 第6条](https://antigravity.google/terms/)
