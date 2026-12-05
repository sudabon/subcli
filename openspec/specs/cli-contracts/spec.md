# cli-contracts Specification

## Purpose
公式 CLI（`claude`, `codex`, `agy`）の実機バージョン・ヘルプ契約、ヘッドレス出力 fixture、環境変数調査結果、`agy` API キー切替検証結果、および規約確認文書を実装開始前にリポジトリへ記録・固定するための契約仕様を定義する。

## Requirements

### Requirement: 公式 CLI のバージョンとヘルプ契約の保存
本リポジトリは、`claude`、`codex`、`agy` 各公式 CLI の `--version` およびヘルプ出力（`claude --help`、`codex --help`、`codex exec --help`、`agy --help`）をバージョン付きファイルとして `docs/cli-contracts/<provider>-<version>.txt` に保存しなければならない（SHALL）。フラグ仕様やコマンド構造は推測で記述してはならない（MUST NOT）。

#### Scenario: 各プロバイダの契約ファイル採取
- **WHEN** Phase 0 の調査作業で各公式 CLI のバージョン確認およびヘルプ出力を取得する
- **THEN** `docs/cli-contracts/claude-<version>.txt`、`docs/cli-contracts/codex-<version>.txt`、`docs/cli-contracts/agy-<version>.txt` が作成され、実際の `--version` および `--help`（`codex` は `codex exec --help` を含む）の出力が記録される

### Requirement: ヘッドレス出力 fixture の採取と機密情報排除
本リポジトリは、ヘッドレス実行対象プロバイダ（`claude`, `codex`, `agy`）の実出力を `testdata/<provider>/*.ndjson` として保存しなければならない（SHALL）。各プロバイダについて、無害な短いプロンプトを用いた「成功」「ツール使用」「エラー」の 3 パターンを採取し、認証情報・API キー・個人固有の機密情報を含めてはならない（MUST NOT）。`agy` の fixture は、未改変の公式 `agy -p --output-format stream-json` を用いて、一時ワークスペースで採取する。サブスクリプション認証・API キー認証のいずれも使用できる。個人固有のパスや識別子は、JSON の形とイベント間の対応関係を保って置換する。非 TTY パイプの出力と終端結果の実機検証を `docs/cli-contracts/` に記録しなければならない（SHALL）。

#### Scenario: 3 パターンの実出力 fixture 保存
- **WHEN** 各プロバイダ（`claude`, `codex`, `agy`）のヘッドレスコマンドを無害な短いプロンプトで実行して出力を記録する
- **THEN** `testdata/<provider>/` 配下に成功・ツール使用・エラーの 3 パターンに対応する `.ndjson` ファイルが保存され、トークンや API キー、個人固有の情報が含まれないことが確認されている

#### Scenario: agy 最新 CLI 契約と非 TTY 出力挙動の記録
- **WHEN** 最低対応版 `1.5.20` と検証に使う現行の公式 `agy` の `--version`・`--help` を採取し、現行版で非 TTY のヘッドレス実行を検証する
- **THEN** 両バージョンの `docs/cli-contracts/agy-<version>.txt` が保存され、非 TTY 実行に使ったバージョンと終端結果、権限、認証経路の確認結果が `docs/cli-contracts/research-notes.md` に記録される

### Requirement: agy API キーモードの呼び出し単位切替可否の検証記録
Phase 0 調査では、`agy` の API キーモード（Google AI Studio）をユーザーのグローバル設定ファイル（`~/.gemini/antigravity-cli/settings.json`）を書き換えることなく呼び出し単位（フラグ・環境変数・設定ディレクトリ指定等）で切り替えられるかを検証し、その結果を `docs/cli-contracts/` に記録しなければならない（SHALL）。

#### Scenario: 呼び出し単位の切替手段の判定
- **WHEN** `agy` CLI のヘルプおよび実機挙動を確認して呼び出し単位の API キー切替手段の有無を調査する
- **THEN** 切替手段の具体的な方法（存在する場合）または直接呼び出し不可のため Gemini API フォールバックを採用する判断（存在しない場合）が `docs/cli-contracts/` に記録され、ユーザーの `settings.json` は変更されない

### Requirement: UnderAgent 検出用環境変数の実機確認
Phase 0 調査では、各公式 CLI のシェル実行ツール上から環境変数を取得し、AI エージェント配下での実行を識別する環境変数名（例: `CLAUDECODE`、`CODEX_SANDBOX*` 等）を実機確認して記録しなければならない（SHALL）。

#### Scenario: 各 CLI 配下での環境変数一覧の確定
- **WHEN** 各公式 CLI のシェル実行機能から環境変数を確認する
- **THEN** エージェント配下判定に使用する環境変数名の一覧が機密値を除いた形で `docs/cli-contracts/` に記録される

### Requirement: 規約確認文書 docs/COMPLIANCE.md の整備
本リポジトリは、各社（Anthropic / OpenAI / Google）の公式見解要約、許可マトリクスの方針、規約確認日、および参照 URL を記載した `docs/COMPLIANCE.md` を保持しなければならない（SHALL）。

#### Scenario: 規約 URL の再確認と確認日の記録
- **WHEN** 参照 URL（Anthropic / OpenAI / Google の公式ドキュメントおよびフォーラム回答）を再確認する
- **THEN** `docs/COMPLIANCE.md` に各社の規約要約、最新の確認日（YYYY-MM-DD 形式）、および参照 URL 一覧が記録されリポジトリにコミットされる

### Requirement: サブスクリプション利用枠の入出力契約
本リポジトリは、Codex app-server の利用枠応答、`agy usage --json` の能力確認と応答、および Claude Code の statusline JSON の利用枠フィールドについて、確認したバージョンまたは参照仕様とサンプルを記録しなければならない（SHALL）。テストデータは各コマンドの入出力の形を保持し、認証情報、アカウント識別子、ユーザーのパスや会話内容を含めてはならない（MUST NOT）。

#### Scenario: 利用枠契約をオフラインで検証する
- **WHEN** 実バイナリやログイン済みアカウントを持たない環境でテストを実行する
- **THEN** 記録した契約を反映した fixture と偽 CLI で、正常応答、週枠のみ、値の欠落、未ログイン、形式の変更を検証できる
