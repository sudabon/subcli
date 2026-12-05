# provider-usage-status Specification

## Purpose
Claude Code、Codex、Antigravity のサブスクリプション利用枠を一つの CLI で確認できるようにする。5 時間枠と 1 週間枠の残量、リセット時刻、および取得状態を、利用者とスクリプトが判別できる形で提示する。

## Requirements

### Requirement: 利用枠の一覧表示
システムは `subcli status` を提供し、`claude`、`codex`、`agy` の順に、取得できた 5 時間枠と 7 日枠の使用率とリセットまでの時間を、coding_agent_dispatcher の `dispatch status` と同じ表形式で表示しなければならない（SHALL）。未提供の枠、既知の使用率 `0%` と `100%`、リセット時刻不明、取得失敗を区別しなければならない（SHALL）。

- 1 行目の見出しは `LANE    WINDOW       GAUGE           USED   RESET  FR  DETAIL` とする。列幅は `LANE` 6 桁、`WINDOW` 11 桁、`GAUGE` 14 桁、`USED` 4 桁の右寄せ、`RESET` 6 桁の右寄せ、`FR` 2 桁とし、列は 2 桁の空白で区切る。行末の空白は出力しない。
- 枠は 1 行ずつ表示する。`WINDOW` は claude と codex では `5h`、`weekly` の順、agy では `gemini 5h`、`gemini wk`、`3p 5h`、`3p wk` の順とする。提供元が返さなかった枠の行は表示しない。
- `USED` は使用率（100 − 残量）を整数に丸めたパーセントとする。`GAUGE` は使用率に比例して 14 桁を塗り、使用率が 0 より大きい場合は少なくとも 1 桁を塗る。使用率が 70% 未満は `▒`、70% 以上 90% 未満は `▓`、90% 以上は `█` で塗り、残りを `░` とする。使用率が得られない枠は `USED` を `--` とし、ゲージを描かない。
- `RESET` はリセットまでの時間を、1 日以上は `<日>d<時>h`、1 時間以上は `<時>h<分を 2 桁>m`、それ未満は `<分>m` で表示する。リセット時刻が不明な場合は `--`、経過済みの場合は `0m` とする。
- `FR` には、今回の照会で取得した値に `●`、Claude の前回受信値に `◐`、値が得られないプロバイダに `✕` を表示する。
- 値が得られないプロバイダは 1 行にまとめる。この行では `WINDOW`、`USED`、`RESET` を `--` とし、ゲージを描かない。`DETAIL` には、取得不能の場合は `取得できません / <原因>` を、API キーモードの場合は `対象外 / APIキーモード` を表示する。原因は `要再認証`（未ログイン）、`CLI不在`、`CLI未対応`、`タイムアウト`、`応答形式変化`、`照会失敗`、`保存値エラー`、`ポリシー拒否`、`未受信`（Claude の値が未受信）のいずれかとする。

標準出力が端末で、かつ環境変数 `NO_COLOR` が空でない値に設定されていない場合に限り、ゲージと `USED` を使用率の水準に応じて緑・黄・赤で着色し、見出しと補助情報を弱く表示する（SHALL）。それ以外の場合は ANSI エスケープシーケンスを出力してはならない（MUST NOT）。

#### Scenario: 見出しと列位置
- **WHEN** 3 社とも利用枠を取得でき、標準出力がパイプである
- **THEN** 1 行目は `LANE    WINDOW       GAUGE           USED   RESET  FR  DETAIL` となり、各枠の行の `USED`、`RESET`、`FR` は見出しと同じ桁位置にそろい、ANSI エスケープシーケンスは含まれない

#### Scenario: 週枠のみと使い切った枠の表示
- **WHEN** Codex の応答に残量がゼロの週枠だけが含まれる
- **THEN** Codex は `weekly` の行だけが表示され、`USED` は `100%`、ゲージは 14 桁すべてが `█` となり、`5h` の行は表示されない

#### Scenario: 未使用の枠とリセット時刻不明の枠
- **WHEN** agy の 3p 群の 5 時間枠が残量 100% で、リセット時刻が未設定である
- **THEN** `3p 5h` の行の `USED` は `0%`、ゲージはすべて `░`、`RESET` は `--` となる

#### Scenario: 一部のプロバイダが照会に失敗する
- **WHEN** agy が未ログインで、Codex の利用枠の取得に成功する
- **THEN** agy は `✕` と `取得できません / 要再認証` の 1 行で表示されてゲージは描かれず、Codex は `●` と使用率・ゲージ・リセットまでの時間を表示する

#### Scenario: API キーモードのプロバイダ
- **WHEN** Codex の設定が `auth = "api_key"` である
- **THEN** Codex は `✕` と `対象外 / APIキーモード` の 1 行で表示され、数値とゲージは表示されない

#### Scenario: 端末への出力と色の抑止
- **WHEN** 使用率 95% の枠を、端末へ `NO_COLOR` 未設定で出力する場合と、`NO_COLOR=1` を設定して出力する場合
- **THEN** 前者ではゲージと `USED` が赤で着色され、後者ではエスケープシーケンスが出力されず、どちらの場合もゲージの塗り文字は `█` となる

### Requirement: JSON 出力と終了コード
システムは `subcli status --json` で単一の JSON オブジェクトを標準出力に出し、診断は標準エラーへ出さなければならない（SHALL）。JSON は `schema_version`（初版は `1`）と `providers` を持ち、`providers` には常に `claude`、`codex`、`agy` が含まれる。

各プロバイダは `state`（`available`、`waiting`、`unavailable`、`not_applicable`）、`source`、`observed_at`、`reason`、`windows` を持つ。`source` は取得経路を表し、値は `claude_statusline`、`codex_app_server`、`agy_usage` とする。`observed_at` は subcli が値を受け取った時刻を表す。各枠は `period`、`group`、`remaining_percent`、`resets_at` を持つ。未提供の枠は `windows` に入れず、更新待ちの枠は `remaining_percent: null` とする。時刻は RFC 3339 形式とし、未知の時刻と不要な理由は `null` とする。`group` は agy の場合は `gemini` または `3p`、それ以外は `null` とする。

一覧の出力に成功した場合は、プロバイダ単位のエラーの有無にかかわらず終了コード 0 を返す。引数、設定の読み込み、出力のエラーは非ゼロ終了とする。

#### Scenario: 出力が JSON だけである
- **WHEN** Codex の照会がタイムアウトした状態で `subcli status --json` が一覧の出力に成功する
- **THEN** 標準出力には 3 社の状態を含む JSON オブジェクトが 1 個だけ出力され、Codex の `state` は `unavailable`、`reason` は `timeout` となり、終了コードは 0 になる

#### Scenario: API キーモードを表示する
- **WHEN** `auth = "api_key"` のプロバイダについて `subcli status --json` を実行する
- **THEN** 当該プロバイダは `not_applicable` と表示され、`windows` は空で、CLI の起動やサブスクリプションの照会は行われない

### Requirement: Codex の公式 CLI による利用枠照会
システムは Codex のサブスクリプション枠を、ローカルの `codex app-server` と標準入出力で通信し、`account/rateLimits/read` で取得しなければならない（SHALL）。`codex` の利用枠を選び、`windowDurationMins` が 300 の枠を `5h`、10080 の枠を `1w` と扱う。残量は `100 - usedPercent`、リセット時刻は `resetsAt` を使う。

#### Scenario: primary が 7 日枠である
- **WHEN** 応答の `primary.windowDurationMins` が 10080 で、`secondary` が空である
- **THEN** `1w` の枠だけが出力され、使用率から算出した残量と提供元のリセット時刻が表示される

#### Scenario: 複数の利用枠グループがある
- **WHEN** 応答の `rateLimitsByLimitId` に `codex` と別グループが含まれる
- **THEN** `codex` の枠を採用し、別グループの枠で不足を補わない

### Requirement: agy の公式 CLI による利用枠照会
システムは agy のサブスクリプション枠を、対応するローカルの公式 CLI の `agy usage --json` から取得しなければならない（SHALL）。Gemini 群と 3p 群の各枠は、提供元の `remaining_fraction` と `reset_time` を使う。提供元がリセット未設定を示すために返した Unix エポックは不明として扱う。同じ群・期間に複数のバケットがある場合は、残量が最小のバケットと同じバケットのリセット時刻を採用する。

#### Scenario: 同じ Gemini 週枠に複数のバケットがある
- **WHEN** Gemini 週枠の 2 バケットが残量 0.4 と 0.6、それぞれ別のリセット時刻を返す
- **THEN** Gemini 週枠の残量は `40%` となり、残量 0.4 のバケットのリセット時刻が表示される

#### Scenario: CLI が usage サブコマンドに対応していない
- **WHEN** 利用可能な agy が `usage --json` をサポートしていない
- **THEN** agy は未対応と表示され、対話セッションもモデル推論も開始されない

#### Scenario: 応答が想定外の形式である
- **WHEN** `agy usage --json` の終了コードは 0 だが、応答ステータスが失敗を示すか読み取れる既知の枠が無い
- **THEN** agy は取得不可となり、推定した残量は表示されない

### Requirement: Claude の公式 statusline から利用枠を記録する
システムは、利用者が Claude Code の statusline から呼び出す `subcli status record-claude` を提供しなければならない（SHALL）。標準入力から 1 個の JSON オブジェクトを受け取り、`rate_limits.five_hour` と `rate_limits.seven_day` の妥当な `used_percentage`、`resets_at` および受信時刻を、ローカルのユーザー状態領域に保存する。残量は `100 - used_percentage` とする。標準入力に含まれる他の項目や JSON 原文を保存、表示、記録してはならない（MUST NOT）。受け取り処理は他プロバイダを照会せず、成功時の標準出力は空とする。

#### Scenario: 通常の statusline 更新を記録する
- **WHEN** `record-claude` が 5 時間枠の使用率 25 と有効なリセット時刻を含む入力を受け取る
- **THEN** ローカルに当該枠の値と受信時刻が記録され、後の `subcli status` で Claude の `5h` の行に前回受信した使用率 `25%` が表示される

#### Scenario: Claude の最初の応答より前に statusline が呼ばれる
- **WHEN** 正常な入力に利用枠の項目が含まれない
- **THEN** 呼び出しは成功し、既存のスナップショットは上書きされない

#### Scenario: 入力か保存に失敗する
- **WHEN** 入力が不正、入力の上限を超過、またはローカル保存に失敗する
- **THEN** 呼び出しは非ゼロで終了し、標準エラーの診断に入力本文は含まれず、既存のスナップショットは壊れない

### Requirement: Claude の前回値と更新待ちの表示
システムは Claude のスナップショットを、現在の Claude 設定プロファイルで受信した前回値として表示しなければならない（SHALL）。前回値の行は `FR` を `◐` とし、`DETAIL` に受信時刻をローカル時刻の `MM-DD HH:MM 受信` 形式で表示する。スナップショットが無い場合は、Claude を `✕` と `取得できません / 未受信` の 1 行で表示する。各枠のリセット時刻を過ぎた場合、またはリセット時刻が不明で枠の期間以上経過した場合は、その枠の使用率を更新待ちとして扱わなければならない（SHALL）。更新待ちの枠の行は `FR` を `◐`、`USED` を `--`、`DETAIL` を `更新待ち` とし、ゲージを描かない。

#### Scenario: 前回値を受信時刻とともに表示する
- **WHEN** 現在のプロファイルについて、12 月 5 日 08:57（ローカル時刻）に受信したリセット前の 5 時間枠が保存されている
- **THEN** Claude の `5h` の行は `◐`、受信した使用率とゲージ、`12-05 08:57 受信` を表示する

#### Scenario: 5 時間枠だけがリセットを迎える
- **WHEN** Claude の保存済み 5 時間枠がリセット時刻に達し、同じスナップショットの週枠は有効である
- **THEN** `5h` の行は `USED` が `--`、`DETAIL` が `更新待ち` となりゲージは描かれず、`weekly` の行は受信済みの使用率と受信時刻を表示する

#### Scenario: 現在のプロファイルに保存済みの値が無い
- **WHEN** 最初の利用枠データを受信する前か、別の設定プロファイルのスナップショットだけが保存されている
- **THEN** Claude は `✕` と `取得できません / 未受信` の 1 行で表示され、該当しないスナップショットの数値は表示されない
