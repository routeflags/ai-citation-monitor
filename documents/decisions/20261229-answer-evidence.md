# 回答本文と検索クエリは明示フラグと show でのみ開示する（D31）

| 項目 | 内容 |
|---|---|
| 日付 | 2026-12-29 |
| 入力 | issue #21「export/show: 記録した回答本文と web_search のクエリを CLI から読めない」 |
| 前提 | D7（レコードの中身）、D16（hash-only）、D19（スキーマと出力は公開契約）、第 6 不変条件（認証情報は保存・表示しない） |
| 決定 | 既定の export は変えず、`export --with-answer` / `--with-queries` と `aicm show --run <id>` で本文と検索クエリを明示的に開示する |

## 決定

1. **既定の `aicm export` は変えない**（D19）。既定の行は `answer_sha256` を持ち、
   `answer_text` / `body_stored` / `search_queries` は JSON / JSONL のフィールドとしても
   出さない。CSV のヘッダも従来のまま。
2. **`export --with-answer` は `answer_text` を追加する**。`--with-queries` は
   `search_queries`（配列）を追加する。どちらかを指定したときは `body_stored`
   （真偽値）も追加し、空の本文や空の配列が「hash-only で保存していない」のか
   「保存したが空/クエリなし」なのかを読めるようにする。
   - CSV では指定したフラグに応じて列を末尾に追加する（`answer_text`、
     `search_queries`、`body_stored` の順。`body_stored` はどちらかのフラグで 1 列）。
     `search_queries` は 1 セルに JSON 配列として入れる。
   - `--with-queries` だけのときは `answer_text` を出さない（本文は大きい・秘密を含み得る
     ので、名前どおり明示したものだけを出す）。
3. **`aicm show --run <id>` を追加する**。1 run の質問・条件・状態・時刻・回答ハッシュ・
   回答本文・検索クエリ・引用・使用量（input/output/total tokens、tool_calls）を表示する
   読み取り専用コマンド。1 run を名指しする操作は本文を求める明示的な依頼なので、人間向け
   出力でも本文を表示する。
   - 本文が hash-only（`body_stored = false`）のときは空の回答ではなく「not stored:
     recorded hash-only」と表示する。
   - 失敗した run も開け、error_code / error_message を表示する。
   - `--json` は `export --format jsonl` の 1 行と同じ run オブジェクト（常に
     `answer_text` / `body_stored` / `search_queries` / `citations` を含む）に、トップ
     レベルの `total_tokens` を足した形。
   - `--run` は正の整数必須。未知の id は exit 2（`run_not_found`）。認証情報もネット
     ワークも使わない。
4. **検索クエリは保存済みの `raw_response_json` から、各プロバイダーのアダプターが読む**。
   Provider 固有 JSON をアダプターの外に出さない規約（`CONTRIBUTING.md` / 
   `docs/architecture.md`）に従い、`internal/providers/<name>` に
   `SearchQueries(raw []byte) []string` を置く。CLI は run に記録された provider 名で
   振り分けるだけ。読む形は次のとおり:
   - openai / grok: `output[].type == "web_search_call"` の `action.queries`（配列。
     issue が挙げた形）と `action.query`（単数。現行の fixture / API が返す形）の両方。
   - gemini: `candidates[].groundingMetadata.webSearchQueries`。
   - perplexity: `output[].type == "search_results"` の `queries`。
   - anthropic: `content[]` の `type == "server_tool_use"` かつ `name == "web_search"`
     の `input.query`（配列 `queries` も許容）。
   取得できない本体（hash-only、失敗レスポンス、壊れた JSON、クエリの無いプロバイダー）
   では空リストを返し、`body_stored` で保存有無を示す。クエリの重複・順序はそのまま
   残す（モデルが送った証拠）。
5. **全文の `raw_response_json` は表示・export しない**。本文と検索クエリの取得に必要な
   範囲だけを開示する。生 JSON 全体は大きく、秘密・個人情報を含み得るため、必要なら別の
   明示フラグの決定にする。
6. **スキーマは変えない**。`responses.answer_text` / `raw_response_json` /
   `body_stored` は既にあり、読み出しだけを追加する。`internal/storage/sqlite.Run` に
   `TotalTokens` を足すが、これは `usage_records` からの読み出し項目で、公開スキーマや
   export の既定の列は変えない。

## 理由

- 本文は大きいし、秘密・個人情報が混ざり得る（issue の指摘）。既定の export を変えると
  既存の消費者とパイプの出力が変わる（D19）。フラグで明示するのが後方互換で安全。
- sqlite3 で DB を直接開かなくても、分析（どの主張にどの引用が付いたか、ブランド認識）に
  必要な本文と検索クエリを CLI から読めるようにする。
- 検索クエリの形はプロバイダーで違う。issue は `action.queries` を挙げているが、現行の
  openai / grok の fixture は `action.query`（単数）を返す。両方を読むことで、実測で
  観測した形と issue の形の両方に対応する。他のプロバイダーの形も同じ場所で扱う。
- クエリの抽出をアダプターに置くのは、Provider JSON がアダプターの外に出ないという
  既存の境界を守るため。

## 検討した代替案

| 案 | 却下理由 |
|---|---|
| 既定の export に常に本文とクエリを入れる | 既存の出力契約（D19）が変わり、大きい・秘密を含み得る本文が意図せず流れる |
| `show --run` だけを実装する | 複数 run を分析するときに JSONL で一括して本文・クエリを読めない。issue は両方を挙げている |
| `export --with-answer` に検索クエリも含める | 本文とクエリは別の関心事で、本文だけが要る場面でクエリまで出す必要はない。別フラグで明示する |
| 検索クエリを記録時に別テーブル/列へ保存する | スキーマの公開契約を変える（D19）。`raw_response_json` に既にあり、後から読める |
| 生 JSON 全体も show に出す | 大きく秘密を含み得る。本文とクエリで足りる |
| CLI で汎用 JSON を走査する | プロバイダー固有 JSON をアダプターの外で解釈することになる（境界違反） |

## 影響

- `aicm export --with-answer` / `--with-queries`、`aicm show --run <id>` を追加。既定の
  export 出力はバイト単位で変わらない（JSON / JSONL / CSV とも）。
- 新しい error reason `run_not_found`。
- `docs/cli-reference.md` の `export` / `show` 節、`docs/architecture.md` の provider
  境界と本文の記述、`CHANGELOG.md`、README / README.ja、AI エージェント向けスキルを更新。
- スキーマ変更・migration なし。`docs/metrics.md` の率の定義は変わらない。
- テスト: 各プロバイダーの `SearchQueries`（fixture と issue の形・壊れた JSON）、
  `internal/cli`（既定 export にフィールドが無いこと、フラグ付き JSONL/CSV、
  hash-only、show の human/JSON、失敗 run、未知 id、dispatch）。

## 未検証 / 既知の限界

- 検索クエリは保存時の `raw_response_json` に依存する。`--store hash-only` の run では
  取得できない（`body_stored = false` で示す）。
- プロバイダー API のレスポンス形が変わると抽出できなくなる。その場合は空リストになり、
  show は「none recorded」と表示する（保存自体は残る）。
- `raw_response_json` 全体は表示しない。デバッグに全文が要る場合は別の明示的な口が要る。
- 見えるのは検索クエリの文字列だけで、検索結果の一覧や引用との対応付けは行わない。
