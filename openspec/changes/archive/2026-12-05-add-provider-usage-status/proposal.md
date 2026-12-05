# Proposal

## Why

Claude Code、Codex、Antigravity のどれを使うか判断するときに、5 時間枠と 1 週間枠の残量・リセット時刻を `subcli` からまとめて確認したい。`coding_agent_dispatcher` の Codex と agy の取得方法を参考にし、Claude は `ccstatusline` が利用する公式 statusline のデータから取得する。

## What Changes

- `subcli status` と `subcli status --json` を追加し、サブスクリプションの残量とリセット時刻を一覧表示する。agy は Gemini 群と 3p 群を個別に表示する。
- Codex と agy は、インストール済みの公式 CLI で利用枠を照会する。API キーモードはサブスクリプション枠の照会対象外として表示する。
- `subcli status record-claude` を追加する。利用者が Claude Code の statusline から呼び出し、残量の計算に必要な値だけをローカルに保存する。表示では、Claude の前回値、未取得、リセット後の更新待ちを識別できるようにする。
- 未提供の枠、使い切った枠、照会エラーを区別する。あるプロバイダに障害があっても、他社の取得結果を表示する。

## Capabilities

### New Capabilities

- `provider-usage-status` は利用枠の照会、Claude の statusline 入力、残量とリセット時刻の表示を定義する。

### Modified Capabilities

- `policy-guard` に、公式 CLI で利用枠を照会できる認証モードと操作を追加する。
- `cli-contracts` に、利用枠照会のバージョン・入出力契約と匿名化したテストデータの記録を追加する。

## Impact

- Cobra のコマンドツリー、プロバイダ別の子プロセス起動、既存の認証モード設定と許可マトリクスを使う。
- ローカル状態ディレクトリに Claude の利用枠スナップショットを保存し、設定例と出力項目を README に記載する。
- Codex と agy のプロトコルを Go から呼び出し、Claude の受け取り口も Go で実装する。利用者が statusline を接続することで 3 社の表示がそろう。
