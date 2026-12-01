# provider-agy Specification

## Purpose
Google Antigravity 公式 `agy` CLI を未改変のままヘッドレスおよびセッション継続で起動し、サブスクリプション・API キー双方の認証モード分離・権限モード変換・`stream-json` イベント正規化・規約上の禁止事項遵守を担保するための要件を定義する。

## Requirements

### Requirement: agy ヘッドレスおよび継続実行の引数構築
`agy` アダプタは、実機契約および公式ヘッドレス仕様に基づき、ヘッドレス実行用の引数を構築しなければならない（SHALL）。引数は次のとおりとする。
- プロンプトを値とする `-p` / `--print`
- `--output-format stream-json`
- `--mode`
- `--disable-slash-commands`
- モデル指定時の `--model <model>`
- セッション継続時の `--conversation <conversation_id>`

`--mode` は常に明示し、`--perm` の `read-only`（未指定を含む）を `--mode plan` に、`edit` を `--mode accept-edits` に変換しなければならない（SHALL）。`read-only` では、読み取りを行える状態で、既存の許可ルールがあってもエージェントのファイル書き込みと、シェルや拡張ツールを介した変更を拒否できる公式の権限制御を適用しなければならない（MUST）。`read-only` の起動前には、対象バイナリが最低対応バージョンを満たすことを確認し、拒否ルールを含む呼び出し単位の `--settings` を構築しなければならない（MUST）。次の 3 つは、いかなる条件でも行ってはならない（MUST NOT）。
- `--mode` の省略
- `--mode auto` の出力
- 権限確認をバイパスするフラグ（`--dangerously-skip-permissions` 等）の出力

`edit` ではワークスペース内の編集を許可し、保存済みの確認一括省略プリセットによる権限拡大を防がなければならない（MUST）。

認証モード（`RunRequest.Auth`）が空または未知の値の場合は、引数を生成せずにエラーを返さなければならない（MUST）。

#### Scenario: read-only 権限でのヘッドレス実行引数生成
- **WHEN** `auth = "subscription"`、モデル指定、および `--perm read-only` で `agy` のヘッドレス実行引数を生成する
- **THEN** プロンプトを値とする `-p` / `--print`、`--output-format stream-json`、`--mode plan`、`--disable-slash-commands`、`--model` と、公式アカウントの経路および読み取り権限を指定する `--settings` が適用される

#### Scenario: 許可ルールがある環境での読み取り専用実行
- **WHEN** ユーザー設定でファイル書き込みやコマンド実行が許可されている環境で `agy` を `--perm read-only` で実行する
- **THEN** エージェントは対象を読み取ることができ、ワークスペースを変更する操作は拒否される

#### Scenario: 読み取り専用の事前検証に失敗した場合の拒否
- **WHEN** `read-only` 実行で対応バージョンを確認できないか、拒否ルールを含む `--settings` を構築できない
- **THEN** システムは理由を表示して非ゼロ終了し、ヘッドレスの依頼を開始しない

#### Scenario: edit 権限およびセッション継続時の引数生成
- **WHEN** 有効な認証モード、既存の `provider_session_id`、および `--perm edit` を指定して `agy` の継続実行引数を生成する
- **THEN** ヘッドレス引数に `--mode accept-edits` および `--conversation <provider_session_id>` が含まれる

#### Scenario: edit が確認一括省略の設定を引き継がない
- **WHEN** CLI の保存済み設定に確認一括省略のプリセットがあり、`agy` を `--perm edit` で起動する
- **THEN** ワークスペース内の編集は許可され、確認が必要な操作には公式の権限制御が適用される

#### Scenario: API キーモードでの呼び出し単位バックエンド指定
- **WHEN** `auth = "api_key"` で `agy` のヘッドレス実行引数を生成する
- **THEN** 当該呼び出しだけに適用する `--settings` の中で `modelProvider` が `gemini` に設定される

#### Scenario: サブスクモードでの呼び出し単位バックエンド指定
- **WHEN** CLI の保存済み設定が Gemini API を指定している状態で `auth = "subscription"` を指定する
- **THEN** 呼び出し単位の設定で公式アカウントの経路を選ぶ。選んだ経路を適用できなければエラーになる

#### Scenario: 認証モード未指定時の引数生成拒否
- **WHEN** `RunRequest.Auth` が空のまま `agy` のヘッドレス実行引数を生成する
- **THEN** 引数は生成されずエラーが返り、子プロセスは起動されない

#### Scenario: スラッシュで始まるプロンプトの引数生成
- **WHEN** `chain` の前段出力のように `/` で始まるプロンプトで `agy` のヘッドレス実行引数を生成する
- **THEN** `--disable-slash-commands` が含まれ、プロンプトはスラッシュコマンドやスキルとして展開されずに `-p` / `--print` の値として渡される

### Requirement: agy ヘッドレス実行前の CLI バージョン確認
システムは、ヘッドレスで使用する解決済みの公式 `agy` バイナリの `--version` を時間上限付きで確認し、`1.5.20` 以上であることを確かめてから依頼を開始しなければならない（MUST）。比較・連携では全段の事前検証に含める。確認が失敗した場合や判定できない場合は、失敗理由と必要なバージョンを表示して非ゼロ終了しなければならない（MUST）。

#### Scenario: 旧バージョンや判定不能なバージョンでの起動拒否
- **WHEN** 使用する `agy` が `1.5.20` 未満であるか、`--version` の実行または解釈に失敗する
- **THEN** システムは必要なバージョンを表示し、`agy -p` を起動せずに失敗を返す

### Requirement: agy 子プロセス環境変数の認証モード分離
`agy` アダプタは、`auth = "subscription"` 時に子プロセス環境変数から `GEMINI_API_KEY` および `GOOGLE_API_KEY` を必ず除去しなければならない（MUST）。`auth = "api_key"` 時は設定で指定された環境変数（`api_key_env`、既定 `GEMINI_API_KEY`）から値を読み取り、`GEMINI_API_KEY` として子プロセスへ渡さなければならない（SHALL）。ヘッドレス実行およびそのバージョン確認では、選んだ認証経路や接続先を上書きする環境変数のうち、実機で影響を確認したものを除去しなければならない（MUST）。ヘッドレスの Gemini API 呼び出しは Google の既定エンドポイントを使用する。

#### Scenario: サブスクモードでの API キー環境変数除去
- **WHEN** シェル環境に `GEMINI_API_KEY` と `GOOGLE_API_KEY` が設定されている状態で、`auth = "subscription"` の `agy` 子プロセス環境を構築する
- **THEN** 子プロセス環境から両環境変数が除去され、公式アカウントの経路で起動される

#### Scenario: API キーモードでの環境変数注入
- **WHEN** `api_key_env = "MY_GEMINI_KEY"` が設定され、`MY_GEMINI_KEY` と `GOOGLE_GEMINI_BASE_URL` に値が存在する状態で `auth = "api_key"` のヘッドレス子プロセス環境を構築する
- **THEN** 子プロセス環境に `GEMINI_API_KEY` が設定され、`GOOGLE_API_KEY` と `GOOGLE_GEMINI_BASE_URL` は除去される

### Requirement: agy stream-json 出力の正規化パース
`agy` アダプタは、`--output-format stream-json` の各 NDJSON 行を、行をまたぐ状態を持たずに以下の正規化イベントへ変換しなければならない（SHALL）。各行のペイロードは `event` と同名のキーの下にネストされている。
- `event = "init"` → `session_started`（`SessionID` = 行トップレベルの `conversation_id`）
- `event = "step_update"` かつ `step_update.step_type = "agent_response"` → `unknown` として生データを保持する
- `event = "step_update"` かつ `step_type = "tool"`、`state` が `"DONE"` または `"ERROR"` で `tool_info` を含む → `tool_call` と `tool_result` をこの順に出力する。`tool_info.error` がある場合は、その内容を `tool_result` に含める。失敗したツール結果はテキスト表示で `tool error` と表示する
- `event = "step_update"` かつ `step_type = "tool"`、`state = "ACTIVE"` → `unknown`
- `event = "result"` → 次のとおり変換する
  - `result.usage` がある場合は `usage`（`input_tokens` / `output_tokens`）
  - `result.status = "SUCCESS"` の場合は、空でない `result.response` を `text` として 1 回出力し、`result.conversation_id` を持つ `completed` を出力する
  - `result.status` が `SUCCESS` 以外（`ERROR` / `CANCELED` / `INTERRUPTED` / `INVALID` / `WAITING` / `RUNNING` 等）の場合は、`TerminalError = true` の `error`

未知の `event` 種別や `step_type` は `unknown` として生データを保持する。既知のイベントの追加フィールドは、元の JSON に保持して既知の種類として処理する。いずれもストリーム処理を継続しなければならない（SHALL）。

本文と使用量は終端の `result.response` と `result.usage` を使用する。`step_update` の差分と使用量は正規化イベントに重複して加えてはならない（MUST NOT）。

#### Scenario: 実出力 fixture の成功・ツール使用・エラー解析
- **WHEN** `testdata/agy/` に保存された成功・ツール使用・エラーの fixture を 1 行ずつパーサへ入力する
- **THEN** `session_started`, `text`, `tool_call`, `tool_result`, `usage`, `completed`（エラー時は `TerminalError = true` の `error`）が期待どおり抽出され、未知イベントは `unknown` として保持される

#### Scenario: 終了コード 0 でも result.status が ERROR の場合の失敗判定
- **WHEN** `agy` が `event = "result"` かつ `result.status = "ERROR"`（または `SUCCESS` 以外）の行を出力して終了コード 0 で終了する
- **THEN** パーサは `TerminalError = true` の `error` イベントを返し、ランナーおよびコマンドは終了コード 1 で失敗し、新しいセッションを保存しない

#### Scenario: ツール step の ACTIVE → DONE 更新
- **WHEN** 同じ `step_index` のツール行が `state = "ACTIVE"`、`state = "DONE"` の順にパーサへ入力される
- **THEN** `tool_call` と `tool_result` は `DONE` 行からそれぞれ 1 回だけ生成され、`ACTIVE` 行は `unknown` になる

#### Scenario: 終端の最終応答を 1 回だけ出力する
- **WHEN** `text_delta` 行が存在しないか、途中経過を含む `text_delta` 行に続いて `response` を含む成功の `result` 行がパーサへ入力される
- **THEN** 最終応答の `text` イベントが 1 回だけ生成され、`compare` の本文と `chain` の次段への入力に使われる

### Requirement: agy の soft-deny 通知の表示
`subcli` は、`agy` の stderr で検出した soft-deny を `run` / `resume` / `compare` / `chain` の警告として標準エラー出力に表示しなければならない（SHALL）。後続の診断で通知が stderr バッファから押し出されても、検出結果を保持する。`--json` 指定時も標準出力は正規化イベントの JSONL とする。警告による終了コードの変更を行ってはならない（MUST NOT）。

#### Scenario: 承認が必要な操作の soft-deny 通知
- **WHEN** `agy` が承認を得られない操作に対し soft-deny 通知を stderr に出して、正常な終端結果と終了コード 0 を返す
- **THEN** `subcli` は標準エラー出力に soft-deny の警告を表示し、必要な操作に絞って `permissions.allow` を確認するよう案内する。終了コードは 0 のままとなる

#### Scenario: --json 指定時の soft-deny 通知
- **WHEN** `--json` を指定した `run` で `agy` が soft-deny 通知を stderr に出して終了コード 0 で終了する
- **THEN** 警告は標準エラー出力にのみ表示され、標準出力の各行は正規化イベントの有効な JSON のままとなる

### Requirement: agy 認証情報および規約禁止事項の遵守
`agy` アダプタは、Antigravity の認証ファイル・OAuth トークン・OS キーチェーン・`~/.gemini/antigravity-cli/settings.json` を読み取り・書き換えしてはならず（MUST NOT）、未改変の公式 `agy` バイナリを公式インターフェースで起動する範囲を超えてはならない（MUST NOT）。ヘッドレス機能は単一ユーザーのローカル実行を対象とし、個人利用枠の複数人での共有や外部ループ向けの推論中継を提供してはならない（MUST NOT）。 [追加利用規約 第6条](https://antigravity.google/terms/)

#### Scenario: 認証ファイル・設定ファイル非干渉の静的検証
- **WHEN** 静的遵守テストを実行する
- **THEN** `internal/provider/agy` に認証ファイル・キーチェーン・`settings.json` への直接アクセスや `net/http` 依存、危険フラグ生成が一切含まれないことが確認される
