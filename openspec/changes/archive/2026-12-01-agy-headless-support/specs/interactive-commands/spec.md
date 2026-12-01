# Spec Delta

## MODIFIED Requirements

### Requirement: 公式ログイン起動コマンド subcli login
システムは `subcli login <provider>` コマンドを提供し、事前にポリシー判定を通過した場合に限り、対象プロバイダの公式ログインコマンドを標準入力・標準出力・標準エラー出力を継承して起動しなければならない（SHALL）。システムはログイン結果やトークンを読み取らず、終了コードのみを報告しなければならない（MUST）。

#### Scenario: 許可されたプロバイダでのログイン起動
- **WHEN** ユーザーがポリシー条件を満たす環境で `subcli login codex`（または `claude`, `agy`）を実行する
- **THEN** 対象公式 CLI のログインフローが TTY/stdio 継承で起動され、終了後にその終了コードが表示される

#### Scenario: ポリシー不許可時のログイン拒否
- **WHEN** `auth=api_key` のプロバイダに対して `subcli login <provider>` を実行する
- **THEN** 公式 CLI は起動されず、拒否理由と参照 URL が表示されて非ゼロ終了する

### Requirement: 対話 TUI 起動コマンド subcli open
システムは `subcli open <provider> [-- <extra-args>...]` コマンドを提供し、事前にポリシー判定を通過した場合に限り、公式 CLI の対話セッションを起動しなければならない（SHALL）。Unix 環境ではプロセス置換により `subcli` 自身を公式 CLI プロセスへ置き換え入出力を仲介してはならず（MUST）、Windows 環境では stdio を継承した子プロセス起動で終了を待機しなければならない（SHALL）。

#### Scenario: Unix 環境からの対話起動
- **WHEN** Unix 環境から `subcli open agy` または `subcli open claude -- --model ...` を実行する
- **THEN** ポリシー判定を通過し、`subcli` プロセスが対象公式 CLI のプロセスへ置き換わり、危険フラグを含まない追加引数がそのまま渡される

#### Scenario: 危険フラグを含む open の拒否
- **WHEN** `subcli open <provider> -- --dangerously-skip-permissions` のように権限バイパスフラグを含む追加引数で実行する
- **THEN** 公式 CLI は起動されず、危険フラグ拒否エラーを表示して非ゼロ終了する
