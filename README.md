# subcli

複数の公式コーディングエージェント CLI を、各社の利用規約の範囲内で安全に起動・切り替えするための**個人利用向けローカルランチャー**です。

## 公式 CLI を単体で使う場合との違い

`subcli` は公式 CLI を置き換えるものではありません。公式 CLI を子プロセスとして起動し、その前後に共通の操作方法と安全策を加えます。`open` は Unix ではプロセス置換で起動するため、対話中の操作は公式 CLI を直接起動した場合と変わりません。

| 観点 | 公式 CLI を単体で使う場合 | `subcli` を使う場合 |
| --- | --- | --- |
| 非対話実行の呼び出し方 | CLI ごとに書き方が異なる（`claude -p --output-format stream-json ...` / `codex exec --json ...` / `agy --print=... --output-format stream-json ...`） | `subcli run <provider> "<prompt>"` で同じように呼び出せる |
| 権限の指定 | CLI ごとに異なる（`--permission-mode plan` / `--sandbox read-only` / `agy` の `--settings` による `permissions.deny` など）。`codex exec resume` は `--sandbox` を受け付けない | `--perm read-only\|edit`（既定は `read-only`）に統一し、各 CLI に合った指定方法に変換する |
| 出力形式 | `claude`・`codex`・`agy` で JSON イベントの構造が異なる | 共通のイベント形式に正規化し、`--json` を付けるとすべて同じ構造の JSONL を出力する |
| 失敗の判定 | 終了コードが 0 でも、結果がエラーや終端欠落・soft-deny の場合がある | `claude` の `is_error`、`codex` の `turn.failed`、`agy` の `result.status` 異常・終端欠落・会話 ID 不一致を検出し終了コード 1 を返す。`agy` の soft-deny は stderr に警告を表示する |
| 複数 CLI での比較 | それぞれ手動で実行し、結果を見比べる | `compare` で並列実行し、結果を横並び（端末幅 100 桁以上）または縦積みで表示する。1 つが失敗しても残りは最後まで実行する |
| CLI 間の受け渡し | 出力を手でコピーして次の CLI に渡す | `chain` で前段の出力を `{{.Prev}}` として次段のプロンプトに埋め込み、`claude → agy → codex` のように 2〜3 段をつなぐ |
| セッション管理 | CLI ごとに ID の形式も保存場所も異なる | `claude`・`codex`・`agy` のセッションを共通のローカル ID で一覧・表示できる。`resume <id>` だけでプロバイダと作業ディレクトリも復元する |
| エージェント間のメモリ | CLI ごとに別のファイル（`CLAUDE.md` / `AGENTS.md` など）で管理する | `.subcli/memory/MEMORY.md` があれば、`subcli open` 時に 3 つの CLI のどれにも自動で接続する。リポジトリ直下の `CLAUDE.md` / `AGENTS.md` は変更しない。`memory init` で `.subcli/` を `.gitignore` に追加し、Git が追跡している場合は接続しない |
| API キーの環境変数 | シェルの環境変数（`ANTHROPIC_API_KEY` など）がそのまま公式 CLI に渡る | `auth = "subscription"` では子プロセスの環境から `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` / `GEMINI_API_KEY` などを取り除き、サブスクリプションの認証で動くようにする。`auth = "api_key"` では設定した環境変数名から値を渡す。さらに `agy` のヘッドレス実行・バージョン確認時は、認証モードにかかわらず接続先・認証経路・親会話選択を上書きする環境変数も除去する（`open` / `login` / `doctor` では除去しない） |
| 権限バイパスのフラグ | `--dangerously-skip-permissions` などを付けて起動できる | `open` の追加引数に `--dangerously-skip-permissions` / `--yolo` / `danger-full-access` / `approval_policy=never` などがあれば、起動前に拒否する。`run` 系は決まったフラグしか渡さない |
| 規約で制限された操作 | 利用者が自分で判断する | プロバイダ・認証モード・操作の組み合わせを許可マトリクスで判定する。制限されている場合は子プロセスを起動せず、理由と参照 URL を表示する（例：`auth = "api_key"` での `login` 実行） |
| 環境の確認 | CLI ごとにバージョンやログイン状態を確認する | `subcli doctor` で 3 つの CLI の有無・バージョン・ログイン状態・規約確認日（30 日以上で警告）をまとめて表示する |
| 中断とタイムアウト | タイムアウトは自分で設定する（`timeout` コマンドなど） | `run` 系は既定で 30 分のタイムアウト。中断時はプロセスグループ全体に SIGINT → SIGTERM → SIGKILL を順に送り（Windows は Job Object）、孫プロセスを残さない |

**注意**

- `run` / `resume` / `compare` / `chain` は `claude`・`codex`・`agy` の 3 プロバイダすべて（`subscription` / `api_key` 双方）に対応しています。`agy` のヘッドレス実行には公式 `agy` CLI **`1.5.20` 以上**が必要です（詳細は [USAGE.md](USAGE.md) を参照）。
- `run` 系で指定できるのは `--model` / `--perm` / `--cwd` / `--timeout` などに限られ、公式 CLI の任意のフラグは渡せません。細かいオプションが必要な場合は、公式 CLI を直接使うか、`subcli open <provider> -- <extra-args>` で対話起動してください。

## 重要な前提と規約遵守方針

- **各公式 CLI で各自がログインすること**: `subcli` は独自認証フローを持たず、各公式 CLI（`claude` / `codex` / `agy`）の正規ログイン手順をそのまま起動します。利用者はご自身の環境で、各公式 CLI に対してご自身のアカウントでログインしてください。
- **`subcli` は認証情報に触れないこと**: `subcli` は各公式 CLI の認証ファイル・OAuth トークン・OS キーチェーンを一切読み取り、コピー、保存、仲介しません。
- **個人利用のローカルツールであること**: `subcli` は単一ユーザー・個人利用のローカル CLI です。サーバ化・HTTP/MCP としての外部公開・複数アカウントの自動切替機能は提供しません。
- `login`・`open`・`run`・`resume`・`compare`・`chain` と、`status` の公式 CLI 照会は実行前に `internal/policy` の許可マトリクスを通過します。規約上制限された操作は子プロセスを起動せずに拒否します。

詳細は [docs/COMPLIANCE.md](docs/COMPLIANCE.md) を参照してください。

## アルファ版のコマンド

| コマンド | 説明 |
| --- | --- |
| `subcli doctor` | 各公式 CLI（`claude` / `codex` / `agy`）の検出、バージョン、公式ステータス確認（対応 CLI のみ）、および `docs/COMPLIANCE.md` の規約確認日（30 日以上で警告）を表示します |
| `subcli status [--json]` | 各プロバイダのサブスクリプションについて、5 時間枠と 7 日枠の使用率・リセットまでの時間を表示します |
| `subcli status record-claude` | Claude Code の公式 statusline から標準入力で受け取った利用枠をローカルスナップショットへ保存します |
| `subcli login <provider>` | 対象プロバイダの公式ログインコマンドを TTY/stdio 継承で起動し、終了コードのみを表示します |
| `subcli open <provider> [-- <extra-args>...]` | 対象プロバイダの対話 TUI を起動します（Unix では `syscall.Exec` でプロセス置換、Windows では stdio 継承で待機）。Git が追跡していないローカルの `.subcli/memory/MEMORY.md` があれば自動で共有メモリを接続します |
| `subcli memory <subcommand>` | リポジトリルート配下の `.subcli/memory/` でエージェント間共有メモリ（`.gitignore` 対象・チーム非共有）を初期化・追記・同期・インポートします |
| `subcli run <provider> "<prompt>"` | Claude・Codex・Antigravity (`agy`) で単発実行し、成功時にセッションを保存します |
| `subcli resume <id> "<prompt>"` | 保存したセッションで会話を続けます |
| `subcli sessions [list\|show\|rm]` | ローカルセッションを一覧・表示・削除します |
| `subcli compare --providers <p1,p2> "<prompt>"` | 同じプロンプトを複数のプロバイダで並列実行して結果を比較します |
| `subcli chain --steps <p1,p2> --prompt "<prompt>" --then "{{.Prev}}"` | 2〜3 段の処理を順に実行し、前段の出力を次段に渡します |

オプションと使用例は [使い方ガイド](USAGE.md) を参照してください。

## サブスクリプション利用枠

```sh
subcli status
subcli status --json
```

Codex と agy は既存のログインを使って公式 CLI で照会します。agy は Gemini 群と 3p 群を個別に表示します。プランで提供されている枠だけを行として表示し、`auth = "api_key"` のプロバイダは `✕` と `対象外 / APIキーモード` を表示します。照会に失敗したプロバイダがあっても、他のプロバイダの結果を確認できます。

```text
LANE    WINDOW       GAUGE           USED   RESET  FR  DETAIL
claude  5h           ▒▒▒▒░░░░░░░░░░   26%   5h00m  ◐   12-05 09:57 受信
claude  weekly       ░░░░░░░░░░░░░░    0%    4d2h  ◐   12-05 09:57 受信
codex   5h           ▒▒▒░░░░░░░░░░░   20%   5h00m  ●
codex   weekly       ▒▒▒▒▒▒▒▒░░░░░░   60%    4d2h  ●
agy     gemini 5h    ▒▒▒▒▒▒░░░░░░░░   42%   5h00m  ●
agy     gemini wk    ▒▒▒▒▒▒▒▒░░░░░░   60%    5d2h  ●
agy     3p 5h        ░░░░░░░░░░░░░░    0%      --  ●
agy     3p wk        ██████████████  100%    4d2h  ●
```

一部プロバイダが未受信・未ログインで、Codex が週枠のみの場合の出力例です。

```text
LANE    WINDOW       GAUGE           USED   RESET  FR  DETAIL
claude  --                             --      --  ✕   取得できません / 未受信
codex   weekly       ██████████████  100%    4d2h  ●
agy     --                             --      --  ✕   取得できません / 要再認証
```

- **列の意味**:
  - `LANE`: プロバイダ名（`claude` / `codex` / `agy`）
  - `WINDOW`: 利用枠（`5h` / `weekly`、agy は `gemini 5h` / `gemini wk` / `3p 5h` / `3p wk`）
  - `GAUGE`: 14 桁の使用率ゲージ。使用率が 70% 未満は `▒`（緑）、70% 以上 90% 未満は `▓`（黄）、90% 以上は `█`（赤）、残りは `░` で表します。値が得られない行はゲージを描きません
  - `USED`: **使用率**（`100 - 残量` のパーセント）。値が得られない枠は `--` です（`--json` の `remaining_percent` は**残量**を表すため意味が逆になります）
  - `RESET`: リセットまでの残時間（`4d2h` / `5h00m` / `12m`、経過済みは `0m`、不明は `--`）
  - `FR`: 鮮度バッジ。`●` は今回取得した値、`◐` は Claude の前回受信値、`✕` は取得不能または対象外
  - `DETAIL`: 受信時刻（`MM-DD HH:MM 受信`）、`更新待ち`、取得不能の原因（`取得できません / 要再認証` など）、`対象外 / APIキーモード`
- **色の制御**: 標準出力が端末かつ環境変数 `NO_COLOR` が空でない値に設定されていない場合のみ色を付けます。`NO_COLOR` 設定時やパイプ・リダイレクト出力では ANSI エスケープシーケンスを出力しません（色なしでも塗り文字の違いで水準を判別できます）。
- **機械処理**: 表形式は人間向け表示のため、スクリプト等での機械処理には `--json` を使ってください。

`--json` は `schema_version: 1` と `providers.claude`、`providers.codex`、`providers.agy` を持つ単一のオブジェクトを出力します。各プロバイダには `state`、`source`、`observed_at`、`reason`、`windows` があり、各枠には `period`（`5h` / `1w`）、`group`、`remaining_percent`、`resets_at` があります。時刻は RFC 3339 形式です。未提供の枠は配列に含まれず、更新待ちの枠は残量が `null`、使い切った枠は `0` です。照会エラーの詳細は `reason` と標準エラーで確認できます。一覧を出力できた場合の終了コードは 0 です。

### Claude Code の statusline を接続する

現在の statusline コマンドが `ccstatusline` の場合は、次のスクリプトを `~/.local/bin/subcli-statusline.sh` に保存します。最後の行の `ccstatusline` には、普段使っている表示コマンドを指定してください。

```sh
#!/bin/sh
# 終端の印を使い、コマンド置換で入力末尾の改行が失われるのを防ぎます。
usage_payload=$(cat && printf '.') || exit 1
usage_payload=${usage_payload%.}
printf '%s' "$usage_payload" | subcli status record-claude || :
printf '%s' "$usage_payload" | ccstatusline
```

Claude Code のユーザー設定 `~/.claude/settings.json` で、既存の `statusLine.command` をこのスクリプトに向けます。`CLAUDE_CONFIG_DIR` を設定している場合は、その設定ディレクトリの `settings.json` を使用します。

```json
{
  "statusLine": {
    "type": "command",
    "command": "sh \"$HOME/.local/bin/subcli-statusline.sh\""
  }
}
```

`subcli status` には、Claude Code の最初の API 応答後に statusline が受け取った利用枠が `◐` と受信時刻（`MM-DD HH:MM 受信`）付きで表示されます。最初の受信前は `✕` と `取得できません / 未受信`、枠のリセット後は新しい値を受け取るまで `◐`・`USED` `--`（ゲージなし）・`更新待ち` と表示されます。スナップショットは `$XDG_STATE_HOME/subcli/claude-usage.json`（未設定時は `~/.local/state/subcli/claude-usage.json`）に保存されます。上記スクリプトでは statusline の表示を止めないよう `|| :` を付けていますが、`record-claude` や `status` 照会の失敗詳細は `$XDG_STATE_HOME/subcli/subcli.log` に記録されます（`CLAUDE_CONFIG_DIR` を使う場合は絶対パスの指定を推奨します）。 [Claude Code の statusline 仕様](https://code.claude.com/docs/en/statusline#rate-limit-usage)

## 設定ファイル

設定ファイルは `$XDG_CONFIG_HOME/subcli/config.toml`（未設定時は OS 標準の設定ディレクトリ配下の `subcli/config.toml`）から読み込みます。存在しない場合は全プロバイダが `auth = "subscription"`、`max_concurrency = 2` のデフォルト設定で動作します。

```toml
[providers.claude]
auth = "subscription"            # "subscription" | "api_key"
api_key_env = "MY_ANTHROPIC_KEY" # auth = "api_key" のときだけ参照する環境変数名
max_concurrency = 2

[providers.codex]
auth = "subscription"
api_key_env = "MY_OPENAI_KEY"
max_concurrency = 2

[providers.agy]
auth = "subscription"            # "subscription" | "api_key"
api_key_env = "GEMINI_API_KEY"   # auth = "api_key" のときだけ参照する環境変数名
max_concurrency = 2
```

- 1 プロバイダ 1 アカウントのみ対応します（複数アカウント定義や未知フィールドはエラーになります）。
- 設定ファイルに API キーの生値は記述せず、参照する環境変数名（`api_key_env`）のみを指定してください。

## 開発・テスト

実公式 CLI や認証情報を使用せずに、ユニットテストおよび静的遵守テストを実行できます。

```bash
go vet ./...
go test -race ./...
go build ./cmd/subcli
```
