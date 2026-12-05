# Phase 0 CLI Contracts Research Notes

Confirmed-Date: 2026-12-01

本ドキュメントは Phase 0（`phase0-cli-contracts`）の実機調査結果（`agy` API キーモードの呼び出し単位切替検証、`UnderAgent` 検出用環境変数一覧、および後続 Phase 向けのスキーマ・CLI 契約メモ）を記録する。

---

## 1. `agy` API キーモードの呼び出し単位切替検証（Task 3.1）

### 結論

**`agy` CLI（確認バージョン `1.5.14`）は、`~/.gemini/antigravity-cli/settings.json` を書き換えることなく、呼び出し単位で Google AI Studio（Gemini API キー）モードへ安全に切り替え可能である。**

したがって、Phase 4（`phase4-agy-api-key-mode`）では `internal/geminiapi` フォールバックではなく、`agy` CLI の呼び出し単位切替を第一方式として採用できる。

### 呼び出し単位の切替方法

1. CLI フラグに `--settings '{"modelProvider":"gemini"}'`（または一時 JSON ファイルパス）を渡す。
   - `agy --help`（`1.5.14`）の定義:
     `--settings  Settings for this session only, never saved: a JSON object of settings.json keys, inline or as a file path`
   - 公式リファレンス（`https://antigravity.google/docs/cli/reference.md`）の `settings.json` キー定義:
     `modelProvider`: `"gemini"` sends model requests directly to the Gemini API with the key in `GEMINI_API_KEY`.
2. 子プロセス環境変数に `GEMINI_API_KEY=<value>`（`config.toml` の `api_key_env` で指定された環境変数から取得）を設定する。
3. ユーザーの `~/.gemini/antigravity-cli/settings.json` は一切読み取り・変更しない。

### 実機検証の根拠

`GEMINI_API_KEY` を未設定にした状態（かつネットワーク遮断・ワークスペース外書き込み不可のサンドボックス内）で以下を実行した:

```bash
env -u GEMINI_API_KEY agy --settings '{"modelProvider":"gemini"}' --print-timeout 5s -p "hi" --output-format stream-json
```

実測出力（終了コード `1`）:

```text
modelProvider is set to "gemini" in settings.json, but the GEMINI_API_KEY environment variable is not set. Set GEMINI_API_KEY to your Gemini API key, or remove "modelProvider" from settings.json to use the default backend.
```

この挙動により以下が確認できた:

- `--settings '{"modelProvider":"gemini"}'` が当該呼び出しのみに適用される。
- `GEMINI_API_KEY` が未設定の場合、サブスクリプション認証へ暗黙フォールバックせず即座にエラー終了する（意図しないサブスク消費が起きない）。
- `--settings` は「for this session only, never saved」であり、ユーザーの `settings.json` を変更しない。

### `testdata/agy/*.ndjson` 採取状況（Phase 0 時点の記録）

- Phase 0 調査時点のローカル環境では `GEMINI_API_KEY` が未設定であったため、API キーモードによる `agy -p --output-format stream-json` の実機 fixture（`testdata/agy/{success,tool_use,error}.ndjson`）の採取は一旦 **`phase4-agy-api-key-mode` 着手時へ移管**する方針とした。
- 当時の規約方針（2026-12-01 改定前の `docs/COMPLIANCE.md` §3）に従い、Phase 0 時点ではサブスクリプション認証による `agy -p` の実行・採取は行わなかった（その後の 2026-12-01 改定規約・FAQ 確認を受け、[§4.5 fixture 採取](#45-fixture-採取task-15) でサブスクリプション認証にて採取・無害化済み）。
- Phase 4 着手時の採取コマンド例（`GEMINI_API_KEY` を設定したシェルで実行、`~/.gemini/antigravity-cli/settings.json` は変更不要）:
  ```bash
  agy --settings '{"modelProvider":"gemini"}' -p "Reply with exactly: hello" --output-format stream-json > testdata/agy/success.ndjson
  agy --settings '{"modelProvider":"gemini"}' --mode plan -p "Read README.md and reply with its first line only." --output-format stream-json > testdata/agy/tool_use.ndjson
  agy --settings '{"modelProvider":"gemini"}' -p "hi" --model invalid-model-xyz-000 --output-format stream-json > testdata/agy/error.ndjson
  ```
- なお、公式ドキュメント（`https://antigravity.google/docs/cli/headless.md`）には `stream-json` のイベント形式（`init` / `step_update` / `result`、`tool_info`、`status` 値）が記載されている。

---

## 2. `UnderAgent` 検出用環境変数の実機確認（Task 3.2）

各公式 CLI のシェル実行ツール上で `env | cut -d= -f1 | sort` を実行し、エージェント配下実行時に設定される環境変数名を確認した（機密値を含む環境変数の値は一切取得・記録していない）。

### 2.1 `claude`（Claude Code `2.1.330`）の Bash ツール内で確認された変数名

- `CLAUDECODE`
- `CLAUDE_CODE_ENTRYPOINT`
- `CLAUDE_CODE_EXECPATH`
- `CLAUDE_CODE_SESSION_ID`
- `CLAUDE_CODE_SESSION_ATTENDED`
- `CLAUDE_CODE_CHILD_SESSION`
- `CLAUDE_CODE_CHILD_NOTES_DIR`
- `CLAUDE_CODE_MESSAGING_SOCKET`
- `CLAUDE_CODE_MESSAGING_TOKEN`（※トークン系のため存在チェックのみ行い値は参照・出力しない）
- `CLAUDE_PID`
- `CLAUDE_EFFORT`
- `CLAUDE_PLUGIN_DATA`
- `AI_AGENT`

### 2.2 `codex`（Codex CLI `0.171.0`）のシェル実行内で確認された変数名

- `CODEX_CI`
- `CODEX_SANDBOX`
- `CODEX_SANDBOX_NETWORK_DISABLED`
- `CODEX_SESSION_ID`
- `CODEX_THREAD_ID`
- `CODEX_TOOL_CALL_ID`
- `CODEX_VERSION`
- `CODEX_APPLY_PATCH_PRESERVE_LINE_ENDINGS`

### 2.3 `agy`（Antigravity CLI `1.5.14`）の `run_command` ツール内で確認された変数名

- `ANTIGRAVITY_AGENT`
- `ANTIGRAVITY_AGENTAPI_EXE`
- `ANTIGRAVITY_APP_DATA_DIR`
- `ANTIGRAVITY_CONVERSATION_ID`
- `ANTIGRAVITY_CSRF_TOKEN`（※トークン系のため存在チェックのみ行い値は参照・出力しない）
- `ANTIGRAVITY_LS_ADDRESS`
- `ANTIGRAVITY_LS_VERSION`
- `ANTIGRAVITY_PROJECT_ID`
- `ANTIGRAVITY_SOURCE_METADATA`
- `ANTIGRAVITY_TRAJECTORY_ID`

### 2.4 Phase 1 `policy/agents.go` への推奨リスト

誤検知を避けつつ確実に検出するため、以下の環境変数名（完全一致またはプレフィックス一致）を採用することを推奨する:

- **Claude Code**: `CLAUDECODE`, `CLAUDE_CODE_ENTRYPOINT`, `CLAUDE_CODE_SESSION_ID`, `CLAUDE_PID`
- **Codex CLI**: `CODEX_SANDBOX`, `CODEX_SANDBOX_NETWORK_DISABLED`, `CODEX_THREAD_ID`, `CODEX_SESSION_ID`, `CODEX_CI`
- **Antigravity CLI**: `ANTIGRAVITY_AGENT`, `ANTIGRAVITY_CONVERSATION_ID`, `ANTIGRAVITY_PROJECT_ID`, `ANTIGRAVITY_TRAJECTORY_ID`
- **汎用 AI エージェント指標**: `AI_AGENT`

※これに加え、`openspec/specs/policy-guard/spec.md` に従い `gopsutil` による親プロセスチェーン検査（`claude`, `codex`, `agy`, `opencode`, `openclaw`, `cursor-agent` 等）を併用する。

---

## 3. 後続 Phase 向けの CLI 契約・NDJSON スキーマ重要発見事項

実機採取（`docs/cli-contracts/` および `testdata/`）を通じて、当初の想定に対して実装時に注意すべき実機仕様が確認された。

### 3.1 公式ログイン・認証ステータス確認サブコマンド（Phase 1 `doctor` / `login` 向け）

- **`claude` (`2.1.330`)**:
  - ログイン: `claude auth login`（`claude auth --help` で確認済み）
  - ステータス確認: `claude auth status`（公式サブコマンドあり。認証ファイルを直接読まずこれを利用可能）
- **`codex` (`0.171.0`)**:
  - ログイン: `codex login`
  - ステータス確認: `codex login status`（公式サブコマンドあり）
- **`agy` (`1.5.14`)**:
  - ログイン: `agy`（専用 `login` サブコマンドなし、対話起動でサインインフロー）
  - ステータス確認: 専用サブコマンドなし（`doctor` では未確認表示とし、認証ファイルは読まない）

### 3.2 `codex exec resume` の引数順序とフラグ差分（Phase 2 向け）

- `codex exec resume --help` の実機構文:
  `codex exec resume [OPTIONS] [SESSION_ID] [PROMPT]`
- `codex exec` と異なり、`codex exec resume` には `-s/--sandbox` および `-C/--cd` オプションが存在しない（`-m/--model`, `--json`, `-c/--config` は利用可能）。
- そのため `resume` 時に作業ディレクトリを指定する場合は `exec.Cmd.Dir` を設定し、サンドボックス設定が必要な場合は `-c` オプション等の扱いを確認する必要がある。

### 3.3 `claude` `stream-json` のエラーイベント形式（Phase 2 パーサ向け）

- `testdata/claude/error.ndjson` で確認された通り、無効なモデル指定時の `type="result"` 行は:
  - `"is_error": true`
  - `"terminal_reason": "api_error"`
  - `"api_error_status": 404`
  - **`"subtype": "success"`**（エラー時でも `subtype` が `"success"` になり得る）
- また直前の `type="assistant"` 行にも `"error": "model_not_found"`, `"is_api_error_message": true` が含まれる。
- **Phase 2 実装への影響**: `result` 行のエラー判定は `subtype` だけでなく `is_error == true` を必ずチェックすること。
- その他、`type="system", subtype="thinking_tokens"`、`type="system", subtype="hook_started" / "hook_response"`、`type="rate_limit_event"`、`content[].type="thinking"` が実出力に現れるため、`Unknown` イベント保持設計（`openspec/specs/provider-claude/spec.md`）で安全に扱うこと。

### 3.4 `codex exec --json` のイベント形式（Phase 2 パーサ向け）

- `testdata/codex/{success,tool_use,error}.ndjson` で確認されたイベント種別:
  - `thread.started`（`thread_id`）
  - `turn.started`
  - `item.started` / `item.completed`（`item.type`: `agent_message`, `command_execution`, `error`）
  - `turn.completed`（`usage`: `input_tokens`, `cached_input_tokens`, `cache_write_input_tokens`, `output_tokens`, `reasoning_output_tokens`）
  - `error`（トップレベル `message`）
  - `turn.failed`（`error.message`）


---

## 4. `agy` ヘッドレス対応の実機検証（2026-12-01）

検証環境: macOS 27.2.1 (Build 26B131, `arm64`) / 公式 `agy` CLI `1.5.21`（CLI 契約スナップショット: `docs/cli-contracts/agy-1.5.21.txt`）。

### 4.1 最低対応バージョン（`1.5.20`）と現行版（`1.5.21`）

- 同梱の `agy changelog` で `1.5.20` における修正を確認済み:
  - 存在しない `--conversation <id>` を指定したヘッドレス実行（`-p` / `--input-format stream-json`）が終了コード `0` で新規会話を黙って開始してしまう不具合が修正され、セッションを作成せず非ゼロで `conversation "<id>" not found` エラーを返すようになった。
- ローカル検証端末に導入されていた現行版は `1.5.21`（`agy changelog` 先頭エントリは `1.5.20`）。`subcli` のヘッドレス実行では解決済み `agy` バイナリの `--version` を時間上限付きで検証し、`1.5.20` 未満・判定不能・実行失敗の場合は依頼開始前に拒否する。
- `1.5.20` は公式の macOS arm64 アーカイブの SHA-256 を照合し、一時ディレクトリで `--version` と `--help` を採取した。`--settings`、`--disable-slash-commands`、`--mode` および `--conversation` を確認した。以下の非 TTY 実行、権限制御、認証経路の実測には `1.5.21` を使用した。 [1.5.20 の契約スナップショット](agy-1.5.20.txt) · [公式リリース](https://github.com/google-antigravity/antigravity-cli/releases/tag/1.5.20)

### 4.2 非 TTY パイプ実行・引数形式・異常系（Task 1.2）

`subcli` と同様に `stdin` を継承せず（`/dev/null`）、`stdout` と `stderr` を分離した非 TTY 子プロセスで `agy --print=<prompt> --output-format stream-json --disable-slash-commands` を実行し、以下を確認した。

- **終端 `result` と会話 ID・`#76` 再現有無**:
  - `init` → `step_update` → `result`（`status: "SUCCESS"`、一貫した `conversation_id`、`response`、`usage`）が欠落なく出力され、終了コード `0` で終了した。
  - `step_update` の `text_delta` はステップ単位の途中経過を含みうるため、`subcli` ではツール通知（`tool` の `DONE`/`ERROR`）を逐次表示し、応答本文は終端 `result.response` の最終応答を 1 回表示する（`compare`・`chain` でも同じ最終応答を使用）。
  - `google-antigravity/antigravity-cli#76`（非 TTY での出力欠落・停止）は macOS 27.2.1 (`arm64`) + `agy 1.5.21` では再現しなかった。
- **プロンプト受け渡し形式（`--print=<prompt>`）**:
  - `--print=--version is just text. Reply with exactly: dash-ok` のように `-` / `--` で始まるプロンプトでもフラグとして誤解釈されず、値として渡り `dash-ok` が返ることを確認した。
  - `--print=/model Reply with exactly: slash-ok` に `--disable-slash-commands` を併用すると、スラッシュコマンド展開されず本文として扱われ `slash-ok` が返ることを確認した。
  - なお、`--mode plan` と `--disable-slash-commands` を併用すると stderr に `warning: --mode plan has no effect while slash command expansion is disabled.` が出力される。そのため `read-only` では `--mode plan` に頼らず、呼び出し単位の `--settings` による明示的な `permissions.deny` 制御を必須とする。
- **存在しない `--conversation` ID**:
  - `--conversation nonexistent-conv-id-00000000` は新規会話を開始せず即座に終了コード `1` で終了し、stdout に `{"event":"result","result":{"conversation_id":"nonexistent-conv-id-00000000","status":"ERROR","response":"","error":"conversation \"nonexistent-conv-id-00000000\" not found",...}}`、stderr に `error: conversation "nonexistent-conv-id-00000000" not found` を返した。
- **未認証時の挙動**:
  - `modelProvider: "gemini"` で `GEMINI_API_KEY` 未設定の場合は終了コード `1` で即座に失敗する。
  - `AGY_ADC_AUTH=true` かつ `CI=true` の未認証環境では終了コード `1`、stderr `Error: authentication required. Run 'agy' to log in.`、stdout `status: "ERROR", error: "authentication failed or timed out"` で対話に入らず失敗した（ローカル macOS デスクトップで `CI` 未設定かつキャッシュ未保持の空 `HOME` で起動した場合はブラウザ OAuth フローを起動するため、事前に `subcli login agy` でログイン済みであることを前提とする）。

### 4.3 権限モード・呼び出し単位 `--settings`・soft-deny 実測（Task 1.3）

一時ワークスペース上で `--mode plan` / `--mode accept-edits` と `--settings` を組み合わせ、実機で確認した。

- **`read-only` 構成**:
  - `--mode plan`、`--disable-slash-commands`、および `--settings` で `toolPermission: "request-review"`, `allowNonWorkspaceAccess: false`, `permissions: {"deny": ["write_file(*)", "command(*)", "mcp(*)", "execute_url(*)"]}` を指定。
  - 確認結果:
    - `read_file` によるワークスペース内ファイル読み取りは成功した。
    - `permissions.allow` に `write_file(*)`, `command(*)`, `mcp(*)` が同時に存在していても、`Deny > Ask > Allow` の優先規則により `write_file` および `run_command`（`unsandboxed` を含む）が `state: "ERROR"`, `tool_info.error.type: "TOOL_ERROR"`（`Matches user-configured deny rule.`）で拒否され、ファイル作成・コマンド実行はいずれも発生しなかった。
    - `ask` ルール（`read_file(<realpath>)`）はヘッドレスモードで承認を取得できず soft-deny され、対象ファイルは読み取られなかった。
    - 備考: macOS の `/var/folders/...` のようなシンボリックリンク経由のパスは実行時に `/private/var/folders/...` へ解決されたパスで照合される。また、`unsandboxed` アクションは個人アカウントでは警告対象であり、`command(*)` が `unsandboxed` も含めて拒否するため `deny` には `command(*)` を使用する。
- **`edit` 構成**:
  - `--mode accept-edits`、`--disable-slash-commands`、および `--settings` で `toolPermission: "request-review"`, `allowNonWorkspaceAccess: false` を指定（`permissions` キーは上書きしないため、既存のユーザー `deny` / `ask` ルールはそのまま維持される）。
  - 確認結果:
    - ワークスペース内ファイルの作成・編集（`write_file`）は自動承認されて成功した。
    - 保存済み設定に確認一括省略プリセット（`toolPermission: "always-proceed"` や `allowNonWorkspaceAccess: true`）があっても、`--settings` の `toolPermission: "request-review"` と `allowNonWorkspaceAccess: false` により上書きされ、ワークスペース外への書き込みおよび `run_command` は soft-deny された。
- **soft-deny の発生条件・出力・終了コード**:
  - 発生条件: ヘッドレス実行中に承認が必要な操作（`Ask` 判定となる `run_command`、ワークスペース外の `write_file`、`permissions.ask` に一致する操作など）が試みられた場合。
  - ツールステップ: `step_update`（`step_type: "tool"`）は失敗時に `state: "ERROR"` と `tool_info.error`（`type: "TOOL_ERROR"`, `message: "... user denied permission ..."`）を出力する。
  - 終端結果・終了コード: 実行は異常終了せず、stdout の終端は `result.status: "SUCCESS"`（応答本文が空になる場合あり）、プロセス終了コードは `0`。
  - stderr 通知文言（実測原文）:
    ```text
    jetski: no output produced — a tool required the "<action>" permission that headless mode cannot prompt for, so it was auto-denied. Add an allow-rule under permissions.allow in settings.json (e.g. <action>(<target>)). Alternatively, re-run with --dangerously-skip-permissions to auto-approve all tools.
    ```
  - `subcli` では stderr のストリーム読み取り時に `headless mode cannot prompt for, so it was auto-denied` を検出して状態を保持し、64KB バッファから押し出された場合でも `run` / `resume` / `compare` / `chain` で警告を stderr に表示する（`--json` の stdout や終了コードは変更しない）。

### 4.4 認証モード切替と環境変数の影響調査（Task 1.4）

- **呼び出し単位 `modelProvider` 切替**:
  - 既定（公式アカウント）環境で `--settings '{"modelProvider":"gemini",...}'` + ダミー `GEMINI_API_KEY` を渡すと、Google Gemini API 経路へ切り替わり `Error 400, Message: API key not valid`（終了コード `3`, `result.status: "ERROR"`）となることを確認。
  - 保存済み設定に `{"modelProvider":"gemini"}` がある環境（`GEMINI_API_KEY` 未設定）で `--settings '{"modelProvider":"",...}'` を渡すと、`GEMINI_API_KEY` 未設定エラーにならず公式アカウント認証経路へ切り替わることを確認。
- **環境変数の影響とヘッドレス起動時の除去対象**:
  - `GEMINI_API_KEY` / `GOOGLE_API_KEY`: `auth = "subscription"` では両方除去。`auth = "api_key"` では `api_key_env` から値を取り出して `GEMINI_API_KEY` に設定し、`GOOGLE_API_KEY` は除去。
  - `GOOGLE_GEMINI_BASE_URL`: **影響あり（実測確認）**。`http://127.0.0.1:1` を設定すると `Post "http://127.0.0.1:1/v1beta/models/..."` へ転送されることを確認。既定の Google エンドポイントのみを使うためヘッドレス起動時に必ず除去する。
  - `AGY_ADC_AUTH`: **影響あり（実測確認）**。`AGY_ADC_AUTH=true` を設定すると公式アカウントのキーリング認証を上書きして ADC 経路へ切り替わり、ADC 未設定環境では `Error: authentication required`（終了コード `1`）で失敗した。認証経路の上書きを防ぐためヘッドレス起動時に必ず除去する。
  - `AGY_ACCOUNT` / `AGY_BUSINESS_PAYGO_TIER`: 個人サブスク環境（`1.5.21`）では通常起動したが、アカウント選択・ビジネス PAYG 課金経路の切替用環境変数であるため、意図しない経路変更を防ぐためヘッドレス起動時に除去する。
  - `ANTIGRAVITY_*`（親 `agy` から継承される `ANTIGRAVITY_AGENT`, `ANTIGRAVITY_CONVERSATION_ID`, `ANTIGRAVITY_LS_ADDRESS`, `ANTIGRAVITY_CSRF_TOKEN`, `ANTIGRAVITY_PROJECT_ID`, `ANTIGRAVITY_TRAJECTORY_ID`, `ANTIGRAVITY_APP_DATA_DIR`, `ANTIGRAVITY_AGENTAPI_EXE`, `ANTIGRAVITY_LS_VERSION`, `ANTIGRAVITY_SOURCE_METADATA`）: ダミー値を設定した実測では子 `agy` が新規の `conversation_id` を生成し親会話には接続しなかったが、親セッション情報の漏洩や将来の挙動変更を防ぐためヘッドレス起動時に `ANTIGRAVITY_*` をすべて除去する。

### 4.5 fixture 採取（Task 1.5）

一時ワークスペースで公式 `agy 1.5.21`（サブスクリプション認証、`read-only` 設定）を実行し、以下を採取・無害化して保存した:

- `testdata/agy/success.ndjson`: 単純応答（`init` → `user_input` → `agent_response` ACTIVE/DONE → `result` `SUCCESS`、ダミー会話 ID `00000000-0000-4000-8000-000000000001`）
- `testdata/agy/tool_use.ndjson`: `read_file` ツール実行を含む応答（`tool` `ACTIVE` → `DONE`、`parameters.Path`、複数 `text_delta`、`result` `SUCCESS`、ダミー会話 ID `00000000-0000-4000-8000-000000000002`）
- `testdata/agy/error.ndjson`: 不正モデル指定時の終端エラー（`result` `status: "ERROR"`, `finished_reason: "error"`）
- いずれも一時パスを `/workspace/example` へ置換し、認証情報・API キー・個人固有パス・機密情報が残っていないことを確認済み。
