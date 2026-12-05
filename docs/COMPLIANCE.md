# subcli Compliance & Terms Summary

Confirmed-Date: 2026-12-01

> **注意**: 本書は各社の公開ドキュメントおよび公式フォーラムでの回答をもとに整理した設計上の遵守方針であり、法的助言ではありません。各社の方針は随時更新されるため、月 1 回または各公式 CLI のメジャー更新時に必ず参照 URL を再確認し、本書の `Confirmed-Date` と `internal/policy/matrix.go` を更新してください。

---

## 1. 基本原則

1. **公式 CLI ランチャー兼ビューアに徹する**: 各社のモデル API やバックエンドを直接呼ばない（例外は Gemini API キーの従量課金モードのみ）。
2. **認証情報に一切触れない**: 各公式 CLI の認証ファイル・キーチェーン・OAuth トークンを読まない、コピーしない、環境変数へ注入しない。ログインは公式 CLI の正規フローに完全に委ねる。
3. **個人・単一ユーザー・ローカル専用**: サーバ化、MCP/HTTP 公開、他人への提供、複数アカウントの自動ローテーションは実装しない。
4. **コードで規約ガードを強制する**: 禁止操作は実行前に `policy.Check()` で拒否し、静的テストで認証ファイルアクセス・危険フラグ・意図しない HTTP 通信を CI で防止する。

---

## 2. 各社の公式見解（要約・2026-12-01 再確認）

### 2.1 Anthropic（Claude Code）

- コンシューマー向けプラン（Free / Pro / Max 等）の OAuth 資格情報は、Claude.ai や公式 Claude Code CLI などのネイティブアプリケーションの通常利用を前提としている。
- 第三者開発者が Claude.ai ログインを独自アプリに組み込むこと、ユーザーに代わってプラン資格情報でリクエストを中継すること、資格情報やセッショントークンを収集・保存・仲介することは禁止されている。
- 一方で、エンドユーザーが**未改変の公式 Claude Code バイナリ**に自身のサブスクリプションで直接サインインして利用することは妨げられない。
- サードパーティ製ツール・カスタムハーネス・外部フレームワークがコンシューマー OAuth トークンを流用することは禁止されており、独自統合では API キー等の正規開発者チャネルが必要。
- `claude -p`（非対話モード）および Agent SDK とプラン利用枠の扱いについては最新サポート記事を継続監視する必要がある（2026-10-07 時点でプランログイン時はサブスク利用枠消費）。

### 2.2 OpenAI（Codex CLI）

- Codex CLI は「Sign in with ChatGPT（サブスクリプション）」と「OpenAI API キー（従量課金）」の双方を公式にサポートしている。
- `codex exec` は保存済みの CLI 認証を再利用でき、スクリプトや CI からの非対話実行が公式ドキュメントで案内されている。
- 自動化・CI 環境では API キー（`CODEX_API_KEY` / `OPENAI_API_KEY`）の利用が推奨既定値とされ、ChatGPT サブスク認証での自動運用は上級扱い。
- `~/.codex/auth.json` にはアクセストークンが含まれるため、パスワード同等に厳重に取り扱うよう公式に注意喚起されている（`subcli` はこのファイルを一切読まない）。

### 2.3 Google（Antigravity CLI）

- **Antigravity サブスクリプション（Google AI Pro / Ultra 等）**と **Google AI Studio API キー（従量課金）**は別個の利用枠・契約体系である。
- 公式追加利用規約（`https://antigravity.google/terms/`）および公式 FAQ（`https://antigravity.google/docs/faq`）（2026-12-01 再確認）:
  - **明示的に許可される利用**: **未改変の Antigravity ハーネス**をサポートされたインターフェース経由で利用すること（例: Agent Client Protocol 等のサードパーティ UI でラップする、**別のハーネスからツールやサブエージェントとして呼び出す**、**Antigravity CLI をヘッドレスモード `agy -p` で実行する**、カスタムエージェント・MCP サーバ・スキル・ルール・フック・プラグイン等の公式拡張機構で構成する）。
  - **引き続き禁止される利用**:
    - (a) Antigravity が提供する利用権や資格情報（OAuth トークン等）を公式 Antigravity ランタイム外のサードパーティ製ソフトウェア・ツール内で直接利用すること。
    - (b) Antigravity ランタイムを改変・バイパスすること、または外部エージェントループや推論バックエンド向けの **raw model proxy（生モデル中継）** としてハーネスを転用すること。
    - (c) 個人の利用権を複数ユーザー間で共有・プーリング・再販すること。
  - **制裁範囲**: 規約違反時の停止措置は Antigravity へのアクセスに限定され（異議申し立て経路あり）、Google アカウント全体（Gmail や Drive 等）には影響しない。
  - **サードパーティモデルの扱い**: Antigravity 内でサードパーティ製または OSS モデルをメインエージェントモデルに選択した場合、そのモデルの利用規約（Anthropic モデルの場合は Anthropic Commercial Terms）が適用される。
  - 外部のサードパーティ製エージェントを Antigravity 外から Gemini モデルへ直接接続する場合は、引き続き **Google AI Studio API キー**または **Gemini Enterprise Agent Platform** が必要。
- 既知の不具合（`google-antigravity/antigravity-cli#76`）: 旧版で非 TTY の stdout 出力欠落が報告されていたが、`1.1.1` で修正済み。`agy 1.5.21`（macOS）での非 TTY 実機検証でも再現せず、`subcli` 側でも終端 `result` と会話 ID を検証して欠落を検出する。

---

## 3. 許可マトリクス方針（`subcli` の実装境界）

2026-12-01 確認の改定規約および FAQ により、未改変の公式 `agy` バイナリを公式インターフェース（対話・ヘッドレス `agy -p`・他ハーネスからの呼び出し）で起動する構成は明示的に許可された。そのため、`policy.Check()` では `agy`（subscription）についても `claude` / `codex` と同様に `login` / `open` / `run` / `resume` / `compare` / `chain` を許可し、他 AI エージェント配下禁止・直接 TTY 必須制約および `open` の厳格な追加引数ホワイトリストを撤廃した。`open` は `claude` / `codex` と同様に権限バイパス系フラグを拒否する公式 CLI ランチャーである。`agy` のヘッドレス実行（`run` / `resume` / `compare` / `chain`）は `1.5.20` 以上を事前確認し、既定 `read-only`（`--perm edit` 明示時のみ編集許可）、soft-deny 検知、接続先および認証経路を上書きする環境変数の除去を適用する。

一方で、改定規約でも引き続き禁止される **(a) 認証情報への接触・流用、(b) ランタイム改変・raw model proxy 化、(c) 複数アカウント共有/プーリング** を防ぐため、認証ファイル非接触・`chain` の 2〜3 段固定/非循環制限・単一アカウント制約・HTTP/MCP サーバ化禁止・危険フラグ遮断は維持する。

凡例: `✅` 許可（実装済み） / `❌` 拒否（`policy.Check()` で実行前エラー） / `—` 対象外・CLI 照会なし（子プロセス非起動）

| 操作 | `claude` (subscription) | `codex` (subscription) | `agy` (subscription) | `agy` (api_key) |
| --- | :---: | :---: | :---: | :---: |
| `login`（公式ログイン起動） | ✅ | ✅ | ✅ | ❌ ※1 |
| `open`（対話 TUI へ `exec` 置換） | ✅ | ✅ | ✅ | ✅ |
| `run`（ヘッドレス単発） | ✅ | ✅ | ✅ ※2 | ✅ ※2 |
| `resume`（セッション継続） | ✅ | ✅ | ✅ ※2 | ✅ ※2 |
| `compare`（並列比較） | ✅ | ✅ | ✅ ※2 | ✅ ※2 |
| `chain`（最大 3 段の直列連携・ループなし） | ✅ | ✅ | ✅ ※2 | ✅ ※2 |
| `status`（公式 CLI による利用枠照会） | — ※3 | ✅ | ✅ | — ※3 |
| 複数アカウントの自動切替 | ❌ | ❌ | ❌ | ❌ |
| サーバ / MCP / HTTP 外部公開 | ❌ | ❌ | ❌ | ❌ |

- **※1**: API キーモードは公式ログインを使わないため拒否（`claude` / `codex` の `api_key` モードも同様）。
- **※2**: 公式 `agy` CLI `1.5.20` 以上が必要。呼び出し単位の `--settings` で認証経路・権限制御を分離し、`~/.gemini/antigravity-cli/settings.json` や認証ファイルには一切触れない。
- **※3**: Claude の利用枠は公式 CLI を起動せず、公式 statusline が渡す値のローカル受信（`status record-claude`）で表示する。すべての `api_key` モードはサブスクリプション照会の対象外（`not_applicable`）として子プロセスを起動しない（なお `policy.Check()` でも未許可の `status` 組み合わせは拒否される）。

利用枠照会の起動はサブスクリプションの Codex と agy に限る。Codex はローカルの app-server の標準入出力で `account/rateLimits/read` を呼び、agy は非対話で `usage --help` と `usage --json` を呼ぶ。認証は各 CLI の既存ログインに委ねる。agy の照会にも接続先と認証経路の上書きを除く環境フィルタを適用する。 [利用枠照会の CLI 契約](cli-contracts/usage-status.md)

---

## 4. 参照 URL 一覧（2026-12-01 再確認済み）

### Anthropic
- Claude Code Legal and compliance（認証と資格情報の利用）:
  https://code.claude.com/docs/en/legal-and-compliance
- Agent SDK / `claude -p` とプランの利用枠:
  https://support.claude.com/en/articles/15036540

### OpenAI
- Codex Authentication:
  https://developers.openai.com/codex/auth
- Codex Non-interactive mode（`codex exec`）:
  https://developers.openai.com/codex/noninteractive

### Google
- Antigravity Terms（2026-12-01 原文再確認済み）:
  https://antigravity.google/terms/
- Antigravity FAQ（2026-12-01 原文再確認済み）:
  https://antigravity.google/docs/faq
- Antigravity CLI Headless mode（2026-12-01 原文再確認済み）:
  https://antigravity.google/docs/cli/headless
- 既知の不具合（非 TTY での出力欠落）:
  https://github.com/google-antigravity/antigravity-cli/issues/76
- （参考・旧方針）2026-10 時点の Google AI Developers Forum 回答は上記の改定規約・FAQ により置き換えられた。

---

## 5. 定期再確認手順

1. 月 1 回、または `claude` / `codex` / `agy` のメジャー更新時に第 4 節の全 URL を確認する。
2. 規約や方針に変更があった場合は、まず `internal/policy/matrix.go` とそのテストを更新し、その後各プロバイダアダプタへ反映する。
3. 本書先頭の `Confirmed-Date: YYYY-MM-DD` を更新する（`subcli doctor` はこの日付から 30 日以上経過した場合に警告を表示する）。
