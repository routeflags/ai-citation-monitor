# run の質問選択は --question-id で行い、--stage は記録ラベルのまま（D29）

| 項目 | 内容 |
|---|---|
| 日付 | 2026-12-29 |
| 入力 | issue #19「run: 質問を id で選べない（--stage は絞り込みに使われず、--limit は question_key 順）」 |
| 前提 | D8（率の分母）、D19（スキーマと出力は公開契約）、`CONTRIBUTING.md` の不変条件 2（グループをまたいで合算しない） |
| 決定 | `run --question-id` で active な質問を id 指定で選ぶ。`--stage` は記録ラベルのままで、質問の絞り込みに使わない |

## 決定

1. **`aicm run --question-id` を追加する**。カンマ区切りと繰り返し指定の両方を受け付ける
   （`--question-id Q01,Q02` / `--question-id Q01 --question-id Q02`）。前後の空白は除き、
   重複は 1 つにまとめる。
2. **選択は active な質問だけを対象にする**。指定した id が存在しない、または inactive の
   場合は、計測を始める前に exit 2（reason `usage`）で失敗する。黙って 0 問を計画すると
   「0 件と計測した」ように見えるため。エラーには該当 id を列挙する。
3. **選択後の並びは `question_key` 順**（DB の active 質問一覧の順）を保つ。`--limit` は
   選択後の集合の先頭 N 問に適用する。id 指定の順番で並べ替えない（既存の `--limit` の
   順序契約を保ち、同じ指定が常に同じ計画になる）。
4. **`--stage` に stage の意味を持たせない**。`stages.<name>.question_ids` は YAML 質問
   セットの属性で、DB には保存されていない（`questions` テーブルに stage の列はなく、
   `questions import --stage` は import 時に部分集合を書き込むだけ）。`run --stage` に
   絞り込みの意味を持たせるには、stage メンバーシップを保持するスキーマ追加か、実行時に
   YAML ファイルを読み直す必要がある。issue は「`--question-id` または `--stage` に意味を
   持たせる」のどちらでもよいとしているので、スキーマを変えずに済む `--question-id` を
   採る。`--stage` はこれまでどおり plan_key と記録に付くラベル（smoke / initial /
   regular）であり、ヘルプと docs で「絞り込みではない」と明記する。
5. **スキーマ・plan_key・既存の記録は変えない**。選択は CLI が `runner.BuildPlan` に渡す
   質問一覧を絞るだけで、`plan_key` の材料（question_id / version / provider / model /
   repeat / stage / session）はそのまま。

## 理由

- 特定のクラスタだけを smoke で回すたびに、id の並びをツールの都合に合わせて質問セットを
  作り直す必要があった（issue の回避策）。計測対象はオペレーターが明示的に選ぶべきで、
  `question_key` の辞書順は選択規則ではない。
- 既存の `--limit` は「question_key 順の先頭 N」で、選択の手段ではない。`--limit` の
  意味を変えず、選択用の別フラグを足す方が、既存の自動化と期待を壊さない。
- `--stage` を絞り込みに変えると、同じコマンド行が YAML ファイルの内容（ステージ定義）に
  依存する。DB だけで再現できる計測の入力ではなくなり、過去のセットの YAML が手元に無い
  環境では再現できない。ステージのメンバーシップを DB に持たせる案はスキーマの公開契約
  （D19）を変えるので、別の決定にする。

## 検討した代替案

| 案 | 却下理由 |
|---|---|
| `--stage` を YAML の stage 定義で絞り込みに使う | stage メンバーシップが DB に無く、スキーマ追加か実行時の YAML 読み直し（パス依存）が要る。D19 の公開契約を変える |
| `--limit` の意味を「id 順ではなく stage 順」に変える | 質問の並びを操作する手段ではなく、どの質問を選ぶかは指定できない。既存の `--limit` の挙動も変わる |
| `--question-id` に存在しない id を黙って無視する | 0 問の計測が成功したように見える。タイポで別の質問セットを測る危険もある |
| 選択順をフラグの順番にする | 同じ集合を別の順で渡すと計画順が変わる。既存の question_key 順の契約を保つ方が単純 |

## 影響

- `aicm run --help` と `docs/cli-reference.md` の `run` 節に `--question-id` を追加し、
  `--stage` がラベルであること、`--limit` が選択後に適用されることを明記する。README /
  README.ja と AI エージェント向けスキルにも要点を追記する。
- スキーマ変更・migration なし。`aicm export` の既定の列は変わらない（D19）。
- `questions import --stage`（import 時の部分集合指定）は従来どおり。
- テスト: `internal/cli`（id 選択・カンマ/繰り返し・重複・不明 id・inactive id・
  `--limit` との組み合わせ・実行で選んだ質問だけが記録されること）。

## 未検証 / 既知の限界

- `--stage` を指定しても stage の質問集合には絞られない。ステージ単位の実行は、利用者が
  `--question-id` で id を渡すか、import 時に `questions import --stage` で部分集合を
  作る必要がある。
- 選択できるのは active な質問だけ。inactive な質問を回すには `questions activate <id>`
  で戻す（D30）。
- `--question-id` の順番は計画順に反映されない（常に `question_key` 順）。
