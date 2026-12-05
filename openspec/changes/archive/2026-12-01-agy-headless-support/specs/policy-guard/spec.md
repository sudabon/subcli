# Spec Delta

## REMOVED Requirements

### Requirement: agy サブスクの対話起動・ログインにおける TTY および非エージェント制約

## RENAMED Requirements

- FROM: `### Requirement: 他 AI エージェント配下実行のヒューリスティック検出`
- TO: `### Requirement: 実行コンテキスト制約機構と他 AI エージェント配下実行のヒューリスティック検出`

## MODIFIED Requirements

### Requirement: 許可マトリクスによる実行前ポリシー判定
システムは、プロバイダ・認証モード（`subscription` / `api_key`）・操作種別（`login`, `open`, `run`, `resume`, `compare`, `chain`）・実行コンテキスト（TTY の有無および他 AI エージェント配下かどうか）に基づき、これらの操作で公式 CLI の子プロセスを起動する前に操作の可否を判定しなければならない（SHALL）。不許可と判定された場合、システムは子プロセスを一切起動せず、日本語の拒否理由と根拠となる公式ドキュメント URL を表示して非ゼロ終了コードで終了しなければならない（MUST）。

#### Scenario: claude / codex / agy のサブスク認証で許可操作を実行する
- **WHEN** `claude`、`codex`、または `agy` の `subscription` モードで `login`, `open`, `run`, `resume`, `compare`, `chain` のいずれかの可否を判定する
- **THEN** ポリシー判定は許可を返す（TTY 状態や他 AI エージェント配下であるかを問わない）

#### Scenario: API キーモードで login を実行しようとする
- **WHEN** `claude`、`codex`、または `agy` の `api_key` モードで `login` の可否を判定する
- **THEN** ポリシー判定は拒否を返し、日本語の理由と公式参照 URL を提示し、子プロセスを起動しない

#### Scenario: agy API キーモードで login 以外の操作を判定する
- **WHEN** `agy` の `api_key` モードで `open`, `run`, `resume`, `compare`, `chain` のいずれかの可否を判定する
- **THEN** ポリシー判定は許可を返す

### Requirement: 実行コンテキスト制約機構と他 AI エージェント配下実行のヒューリスティック検出
システムは、将来的な規約変更に備えて実行コンテキスト（TTY の有無および他 AI エージェント配下かどうか）に基づくガード機構（`RequireDirectTTY`）およびヒューリスティック検出を備えなければならない（SHALL）。他 AI エージェント配下検出は以下の両方を検査し、いずれかに該当した場合はエージェント配下と判定する。
1. Phase 0 で確定した既知のエージェント環境変数（例: `CLAUDECODE`、`CODEX_SANDBOX*` 等）の存在。
2. 親プロセスチェーンを最大 10 階層まで遡った際に、既知の AI エージェントプロセス名（`claude`, `codex`, `agy`, `opencode`, `openclaw`, `cursor-agent` 等）が存在すること。

2026-12-01 確認の Google Antigravity 追加利用規約（`https://antigravity.google/terms/`）では未改変ハーネスを他ハーネスからツール/サブエージェントとして呼び出すことが明示的に許可されたため、現行マトリクスでは `agy` を含む全プロバイダで `RequireDirectTTY` を無効とする。

#### Scenario: 環境変数によるエージェント配下検出
- **WHEN** 既知の AI エージェント用環境変数が設定された状態で `detectUnderAgent` を実行する
- **THEN** システムは他 AI エージェント配下と判定し、検出した環境変数名を検出理由として記録する

#### Scenario: 親プロセスチェーンによるエージェント配下検出
- **WHEN** 環境変数が未設定であっても、最大 10 階層以内の祖先プロセスに既知の AI エージェント名が含まれる状態で `detectUnderAgent` を実行する
- **THEN** システムは他 AI エージェント配下と判定し、検出した祖先プロセス名を検出理由として記録する
