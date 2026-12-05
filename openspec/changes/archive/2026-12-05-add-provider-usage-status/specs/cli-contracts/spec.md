# CLI Contracts Spec Delta

## ADDED Requirements

### Requirement: サブスクリプション利用枠の入出力契約
本リポジトリは、Codex app-server の利用枠応答、`agy usage --json` の能力確認と応答、および Claude Code の statusline JSON の利用枠フィールドについて、確認したバージョンまたは参照仕様とサンプルを記録しなければならない（SHALL）。テストデータは各コマンドの入出力の形を保持し、認証情報、アカウント識別子、ユーザーのパスや会話内容を含めてはならない（MUST NOT）。

#### Scenario: 利用枠契約をオフラインで検証する
- **WHEN** 実バイナリやログイン済みアカウントを持たない環境でテストを実行する
- **THEN** 記録した契約を反映した fixture と偽 CLI で、正常応答、週枠のみ、値の欠落、未ログイン、形式の変更を検証できる
