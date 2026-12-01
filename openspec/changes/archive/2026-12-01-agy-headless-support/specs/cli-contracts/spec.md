# Spec Delta

## MODIFIED Requirements

### Requirement: ヘッドレス出力 fixture の採取と機密情報排除
本リポジトリは、ヘッドレス実行対象プロバイダ（`claude`, `codex`, `agy`）の実出力を `testdata/<provider>/*.ndjson` として保存しなければならない（SHALL）。各プロバイダについて、無害な短いプロンプトを用いた「成功」「ツール使用」「エラー」の 3 パターンを採取し、認証情報・API キー・個人固有の機密情報を含めてはならない（MUST NOT）。`agy` の fixture は、未改変の公式 `agy -p --output-format stream-json` を用いて、一時ワークスペースで採取する。サブスクリプション認証・API キー認証のいずれも使用できる。個人固有のパスや識別子は、JSON の形とイベント間の対応関係を保って置換する。非 TTY パイプの出力と終端結果の実機検証を `docs/cli-contracts/` に記録しなければならない（SHALL）。

#### Scenario: 3 パターンの実出力 fixture 保存
- **WHEN** 各プロバイダ（`claude`, `codex`, `agy`）のヘッドレスコマンドを無害な短いプロンプトで実行して出力を記録する
- **THEN** `testdata/<provider>/` 配下に成功・ツール使用・エラーの 3 パターンに対応する `.ndjson` ファイルが保存され、トークンや API キー、個人固有の情報が含まれないことが確認されている

#### Scenario: agy 最新 CLI 契約と非 TTY 出力挙動の記録
- **WHEN** 最低対応版 `1.5.20` と検証に使う現行の公式 `agy` の `--version`・`--help` を採取し、現行版で非 TTY のヘッドレス実行を検証する
- **THEN** 両バージョンの `docs/cli-contracts/agy-<version>.txt` が保存され、非 TTY 実行に使ったバージョンと終端結果、権限、認証経路の確認結果が `docs/cli-contracts/research-notes.md` に記録される
