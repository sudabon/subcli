# Design

## Context

動機は [proposal.md](proposal.md) を参照する。現行の `doctor` は公式 CLI の検出、バージョン、ログイン状態を診断する。`provider.StatusChecker` が返す引数は認証状態の確認用である。既存の `policy.Check` と静的テストは、子プロセス起動の許可、認証情報への非アクセス、直接 HTTP 依存の範囲を検証する。 [doctor](../../../internal/cli/doctor.go)・[プロバイダインターフェース](../../../internal/provider/provider.go)・[静的テスト](../../../internal/policy/compliance_test.go)

参照した dispatcher は `de21eba62689525162b306fb0811149ba46f267f`。ローカルの agy 1.5.25 では `usage --help` と `usage --json` の応答を確認した。Codex 0.174.0 の照会契約は公式仕様と dispatcher の匿名化済み実測応答に基づく。Claude は公式 statusline の仕様と `ccstatusline` の標準入力からの読み取りを参照した。実装時に確認した各プロバイダの照合結果は CLI 契約に記録した。 [Codex App Server](https://learn.chatgpt.com/docs/app-server#6-rate-limits-chatgpt)・[Claude Code statusline](https://code.claude.com/docs/en/statusline#rate-limit-usage)・[ccstatusline の読み取り処理](https://github.com/sirmalloc/ccstatusline/blob/0c94df755665ed7794f082863821fd5f428cdf60/src/utils/usage-prefetch.ts#L359-L374)・[実機照合](../../../docs/cli-contracts/usage-status.md#実機照合2026-12-05)

## Goals / Non-Goals

- 既存の CLI 検出、認証モード設定、許可マトリクスを使って利用枠を取得する。
- 実アカウントを使わないテストで、公式 CLI とのやり取りと残量表示を検証できるようにする。
- 初版の範囲は、呼び出し時の照会、Claude の前回値の保存、表と JSON の出力に限定する。

## Decisions

### コマンドと取得処理

Cobra のルートに `status` を追加し、`status record-claude` はその子コマンドにする。CLI 層は `buildRegistry`、`LookPath`、`Environ`、時刻と I/O の注入を再利用する。利用枠固有の取得処理とデータ型は内部パッケージに置く。認証状態の診断と利用枠の取得は性質の異なる入力を必要とするため、利用枠取得専用の実装を追加できる形にする。 [Cobra の登録と依存関係](../../../internal/cli/root.go)・[認証状態の確認](../../../internal/provider/provider.go)

dispatcher を子プロセスとして呼ぶ案では、`status --json` が Claude の OAuth 収集も起動する。dispatcher の収集器は Go の `internal` 配下にあり、別モジュールからの直接 import には共通モジュールへの移動が必要になる。取得契約とテストケースを参考に、必要な処理を `subcli` の Go コードで実装する。 [dispatcher の収集処理](https://github.com/sudabon/coding_agent_dispatcher/blob/de21eba62689525162b306fb0811149ba46f267f/cmd/dispatch/collect.go#L77-L96)

### 公式 CLI の呼び出し

`auth = "api_key"` は一覧で対象外にする。サブスクリプションの Codex と agy の起動可否は `policy.OpStatus` で判定する。バイナリ解決には既存レジストリ、起動には Windows の npm shim も扱う `childcmd.CommandContext` を使う。Codex はサブスクリプション用の `ChildEnv`、agy は認証・接続先の上書きを除く既存の `HeadlessChildEnv` を使う。 [Windows の起動処理](../../../internal/childcmd/command_windows.go)・[現在の許可判定](../../../internal/policy/policy.go)

- **Codex** は `app-server --listen stdio://` を固定引数で起動する。JSON-RPC の `initialize` 応答を受けて `initialized` を送り、`account/rateLimits/read` の応答を ID で照合する。`rateLimitsByLimitId.codex` を優先し、そのスナップショットが無い場合に `rateLimits` の Codex 互換スナップショットを使う。期間と使用率を検証し、追加のグループや通知は読み飛ばす。 [公式アカウント利用枠仕様](https://learn.chatgpt.com/docs/app-server#6-rate-limits-chatgpt)
- **agy** は同じバイナリの `usage --help` に専用のサブコマンド名と `--json` があることを確認してから、非対話の `usage --json` を実行する。実測した `command.data.groups[].buckets[]` のうち既知の群と期間を扱い、成功ステータスと有効な残量を検証する。バケット ID による群判定により、表示名や言語設定に依存せずに集計できる。 [実測の解析処理](https://github.com/sudabon/coding_agent_dispatcher/blob/de21eba62689525162b306fb0811149ba46f267f/internal/collector/agyofficial/parse.go#L54-L103)

照会は並行し、Codex に 5 秒、agy に 10 秒の期限を設ける。agy の能力確認と照会は同じ期限を共有する。実機では agy の照会単体に約 5 秒かかる場合があり、能力確認の時間も含めて期限を調整した。子プロセスの標準入出力をサイズ制限付きで処理し、成功、期限切れ、キャンセル、異常終了の各経路でプロセスとパイプを回収する。診断には定型化した理由を使い、子プロセスの応答原文は保持しない。利用時点ごとの照会で始めると実行経路が単純で、statusline から呼ぶ受け取りコマンドにも外部照会が発生しない。

### Claude の入力と保存

`status record-claude` は Claude Code の statusline が渡す JSON を上限付きで読み、5 時間枠と週枠に必要な使用率・リセット時刻を許可リストで取り出す。`0` は有効な数値であり、欠落・`null` と区別する。少なくとも一つの有効な枠がある入力の場合に、受信時刻と正規化した枠をまとめて置き換える。両枠が欠落する初回のペイロードも正常に処理できる。

保存先はログと同じユーザー状態ディレクトリの `claude-usage.json` とする。既定値は `$XDG_STATE_HOME/subcli/claude-usage.json`、未設定時は `~/.local/state/subcli/claude-usage.json`。保存項目は形式バージョン、受信時刻、枠の情報と、`CLAUDE_CONFIG_DIR` に対応するプロファイル識別値に限る。プロファイル識別値は、明示された設定ディレクトリを正規化したパスのハッシュ、未指定時は既定プロファイルの固定値とする。利用するのは現在のプロファイルに対応する 1 件であり、識別のために Claude 側のファイルやアカウント情報へアクセスする必要はない。ファイルはユーザー専用の権限で作り、同じディレクトリの一時ファイルから完全なスナップショットへ置き換える。読み取りと書き込みが並行しても、部分的なレコードは表示に使わない。 [既存の状態ディレクトリ](../../../internal/logging/logging.go#L36-L46)

`ccstatusline` は必要な値が不足する場合などに OAuth API から補完する。受け取り口のデータは公式 statusline JSON に限定し、保存済みの値を取得時刻付きで表示する。リセット後は同じ枠の更新を待つ。リセット時刻が得られない枠も、受信から対応期間を過ぎれば更新待ちにする。 [ccstatusline の補完処理](https://github.com/sirmalloc/ccstatusline/blob/0c94df755665ed7794f082863821fd5f428cdf60/src/utils/usage-prefetch.ts#L395-L425)

### 残量と状態の出力

共通のデータ型は、プロバイダ、取得経路、受信時刻、取得状態、枠を持つ。パーセントへの換算は一度だけ行い、0〜100 の有効範囲を外れる値を根拠に残量を表示しない。表では 5 時間枠・週枠の残量とリセットまでの時間を表示する。JSON は [利用枠表示仕様](specs/provider-usage-status/spec.md) の v1 契約に従い、リセット時刻を UTC の RFC 3339 で返す。

| 状態 | 表示条件 |
| --- | --- |
| `available` | 一つ以上の枠に表示できる残量がある |
| `waiting` | Claude のスナップショットが未取得、現在のプロファイルに該当しない、または全枠が更新待ち |
| `unavailable` | 公式 CLI の不在、未対応、未ログイン、期限切れ、失敗、読み取りエラーなどで残量を得られない |
| `not_applicable` | 設定が API キーモードである |

`reason` には `no_snapshot`、`snapshot_expired`、`cli_missing`、`unsupported_cli`、`login_required`、`timeout`、`invalid_response`、`request_failed`、`cache_error`、`policy_denied`、`api_key_mode` の該当する値を使う。ある枠だけが更新待ちの場合は、当該枠の残量を `null` にし、利用できる枠の表示を続ける。未提供の枠は配列に現れないため、JSON でも `0`、`null`、枠の欠落を判別できる。

## Risks / Trade-offs

- **公式 CLI の契約の変化** → Codex app-server の初期化手順と agy の実測形をバージョン付きで記録する。想定外の応答は取得不可とし、他社の結果は表示する。
- **Claude の初回表示と鮮度** → 初回応答を受け取るまでは未取得と表示する。同じ設定ディレクトリでアカウントを手動で切り替えた場合、次の受信まで旧値が残る場合がある。前回値と受信時刻を明示し、枠ごとのリセットで失効させる。
- **繰り返し照会時の待ち時間** → Codex と agy への照会を並行し、プロバイダごとに待ち時間を制限する。Claude の statusline からは保存専用の `record-claude` を呼ぶ。

## Migration Plan

コマンド追加後は、既存の `subcli` 設定で `subcli status` を使える。Claude の表示を有効にする利用者は、Claude Code の statusline で、受け取った JSON を `subcli status record-claude` と現在の表示コマンドに渡すラッパーを設定する。保存に失敗しても表示コマンドが実行される設定例を README に載せる。接続を解除する場合は元の statusline コマンドに戻せる。

`dispatch status --json` を利用するスクリプトを移行する場合は、`subcli status --json` の `providers` と v1 の項目に読み替える。
