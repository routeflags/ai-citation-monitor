# 質問の無効化は active 列で行い、行と履歴は消さない（D30）

| 項目 | 内容 |
|---|---|
| 日付 | 2026-12-29 |
| 入力 | issue #20「questions: セットから外した質問を active のまま残す（無効化する手段がない）」 |
| 前提 | D6（DB が正）、D19（スキーマは公開契約）、`CONTRIBUTING.md` の不変条件 3（記録は追記のみ） |
| 決定 | `questions.active` を CLI から切り替える（`deactivate` / `activate` / `import --prune`）。質問の行、version、過去の run は消さない |

## 決定

1. **`aicm questions deactivate <id>` / `aicm questions activate <id>` を追加する**。
   `<id>` は質問キー（`Q01` など）で、`questions.active` だけを更新する。質問行、
   `question_versions`、その質問を参照する `runs` は変更しない。既に同じ状態なら
   `changed=false` で成功する（冪等）。存在しない id は exit 2（`question_not_found`）。
2. **`aicm questions import --prune` を追加する**（YAML / CSV の両方）。セットを upsert した
   後、そのセットに含まれない active な質問を `active=0` にする。行は削除しない。過去の
   `runs` は `question_id` を参照しており、行を消すと履歴と `verify` が壊れるため。
   - `--stage` との併用は exit 2（`usage`）で拒否する。stage の部分集合を import して
     prune すると、他の stage の質問まで無効化してしまう。
   - `--check` / `--dry-run` は何も書かないので prune もしない（出力も従来どおり）。
   - `--prune` を付けたときだけ、サマリに `deactivated=N`（JSON は `deactivated`）を
     追加する。付けない場合の既定出力は変えない。
   - 件数は「今回 active から inactive に落とした数」。既に inactive の行は数えない。
3. **import / `questions add` はその質問を active に戻す**。`UpsertQuestion` の
   `ON CONFLICT ... DO UPDATE` に `active = 1` を加える。これまでも戻り値は
   `Active: true` を返していたのに DB の `active` は変わらず、実際の状態と戻り値が
   食い違っていた。セットに含まれる質問は active という規則を DB と戻り値の両方で
   揃える。
4. **`questions list` の既定は active のみのまま**。`--all` を付けると inactive も含め、
   text 出力に `active` 列と active / inactive 件数を出す。`--json` は同じ行を返す
   （各行の `Active` フィールドは従来からある）。
5. **`run` は active な質問だけを計画する**（既存の `DB.Questions` のまま）。inactive な
   質問は `--question-id` でも選べない（exit 2）。一方、記録済みの run はレポートの率に
   そのまま含める。レポートの「run が無い質問」一覧（coverage の roster）は active な
   質問集合なので、無効化した質問はその一覧から外れる（`docs/metrics.md` に明記）。
   `verify` と過去の run の参照はそのまま通る。
6. **`init --force-questions` の挙動は変えない**。新しいセットに無い質問は従来どおり
   active のまま残し、警告に `questions import --prune` という解消手段を追記する。

## 理由

- issue の再現は「50 問から 10 問への入れ替えで 60 問 active のまま」。記録が 1 run でも
  あると DB を消して作り直す回避策は履歴を失う。行を残して `active` だけ落とすのが、
  追記型の記録と両立する唯一の方法。
- `questions` テーブルは既に `active` 列を持ち、`Questions()` が active のみを返す。
  新しいスキーマは不要（migration なし、D19 の公開契約は不変）。
- 既定の import で自動 prune すると、部分的なセットを import しただけで他の質問が
  消える。フラグで明示する方が安全で、既存の import の挙動も変えない。
- `init` が自動で prune しないのは、init が「新しいセットを書き出す」コマンドであり、
  既存 DB の質問を無効化する判断は利用者が import で行うべきだから。

## 検討した代替案

| 案 | 却下理由 |
|---|---|
| 質問行を `DELETE` する | `runs.question_id` を参照する履歴が壊れる。`verify` も失敗する。不変条件 3（記録は追記のみ）と矛盾 |
| import で常に prune する | 部分的なセットや `--stage` import で意図しない質問が消える。既存の import 挙動も変わる |
| `questions.active` を別テーブルで履歴管理する | 現在の `active` 列で足りる。履歴は `runs` と `question_versions` に既にある |
| `init --force-questions` で自動 prune | init の責務を超える。警告と `--prune` の案内で十分 |
| `deactivate` を数値の row id で指定する | 利用者が見るのは安定した質問キー（`Q01`）。CLI の他の質問コマンドも key を使う |

## 影響

- 新しいコマンド: `aicm questions deactivate <id>` / `activate <id>`、`questions import
  --prune`、`questions list --all`。新しい error reason `question_not_found`。
- 既定の `questions import` / `questions list` の出力は変わらない。`--prune` と `--all`
  を付けたときだけ追加の表示がある。
- `run` の `questions_missing` メッセージが「active な質問が無い」ことを示し、
  `questions activate <id>` を案内するようになる。
- スキーマ変更・migration なし。`aicm export` の既定の列は変わらない（D19）。
- レポートの coverage の未測定質問一覧は active な質問集合を映す（`docs/metrics.md`）。
- テスト: `internal/cli`（prune で行・run が残ること、`verify` が通ること、
  `--stage` 併用拒否、deactivate/activate の冪等性と不明 id、再 import での再有効化、
  `list --all`、inactive を `--question-id` で拒否）、`internal/storage/sqlite` は既存
  テストで `UpsertQuestion` の変更を確認。

## 未検証 / 既知の限界

- `import --prune` の upsert と prune は同じトランザクションではない。prune の途中で
  DB エラーが起きた場合、upsert 済みの行は残り、prune は完了しない。同じ import を
  再実行すれば冪等に完了する。
- `--prune` と `--stage` は併用できない。ステージ単位でセットを入れ替えたい場合は、
  全質問を含むセットを import するか、`deactivate <id>` を個別に使う。
- 無効化した質問は `questions list` の既定出力に出ない。`--all` で確認する。
- 無効化はレポートの率を変えない（記録済み run はそのまま数える）。新規計測の計画と
  coverage の未測定一覧だけに効く。
