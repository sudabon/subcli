# Spec Delta

## MODIFIED Requirements

### Requirement: TTY ストリーミング表示と JSONL 出力レンダリング
システムは、通常（TTY）モードではプロバイダごとの色付きプレフィックス、到着したテキストイベント、ツール呼び出しの 1 行要約、および末尾の使用量（usage）を表示しなければならない（SHALL）。`agy` ではツールイベントを逐次表示し、本文は終端結果の最終応答を 1 回表示する。`auth = "subscription"` でコスト値が表示される場合は「参考値（実際の請求ではありません）」と明記しなければならない（MUST）。`--json` 指定時は、全正規化イベントを 1 行 1 JSON の JSONL 形式で標準出力へ出力しなければならない（SHALL）。

#### Scenario: サブスクモードでの TTY 出力とコスト注記
- **WHEN** `auth = "subscription"` のプロバイダで `subcli run` を TTY モードで実行し、`usage` イベントに `cost_usd` が含まれる
- **THEN** プロバイダ色付きプレフィックス、到着したテキスト、ツール 1 行要約に続き、コストが「参考値（実際の請求ではありません）」の注記付きで表示される

#### Scenario: agy のツールイベントと最終応答の表示
- **WHEN** `subcli run agy` がツールイベント、応答途中の `step_update`、および成功の終端結果を出力する
- **THEN** ツールの要約が逐次表示され、最終応答の本文が応答完了時に 1 回表示される

#### Scenario: --json フラグでの JSONL 出力
- **WHEN** ユーザーが `subcli run --json codex "テスト"` を実行する
- **THEN** 標準出力の各行が正規化イベントの有効な JSON オブジェクトとして出力される
