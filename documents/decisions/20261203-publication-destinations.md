# D28: 掲載先候補（publication destinations）の集計契約

| 項目 | 内容 |
|---|---|
| 日付 | 2026-12-03 |
| 入力 | issue #14「掲載先候補ごとの引用状況を質問別に表示する」 |
| 状態 | 実装済み（レポート / JSON / 設定検証 / docs / tests） |

## 背景

既存の `competitor_rate` は登録ドメインを競合として扱い、`domain_share` は
provider × model × stage のグループ全体をホスト単位で集計する。掲載先候補
（note.com / X など）を競合として登録すると、意味と出力名が誤解を招き、質問別の
「引用された回答 / 判定可能な回答」も見えない。

## 決定

### 1. 競合とは別の設定契約にする

`aicm.toml` のトップレベルに `[[publication_destinations]]` を置く。

```toml
[[publication_destinations]]
id = "note"
label = "note.com"
hosts = ["note.com"]

[[publication_destinations]]
id = "x"
label = "X"
hosts = ["x.com", "twitter.com"]
```

- `id`: 一意な小文字スラッグ。JSON / 表のキー。
- `label`: 表示名。省略時は `id`。
- `hosts`: その候補に属するホスト / ドメイン。

競合ドメインは「比較対象のサイト」、掲載先候補は「記事を置く可能性のある場所」で
あり、役割を混ぜない。同じホストが両方に現れても、2 つの表は独立した問いに答える。
DB スキーマは変更しない（集計規則であり、記録の意味を変えないため）。

### 2. ホスト統合と別名

- `note.com` は `www.note.com` を含む（ラベル境界のサブドメイン一致）。
- 異なる登録可能ドメインは自動統合しない。`x.com` と `twitter.com` は同じ
  destination の `hosts` に明示した場合だけ 1 行になる。`t.co` も明示時のみ。
- 短縮 URL の解決はしない。短縮ホストは証跡であり、解決には外部アクセスが必要で、
  このツールの「live 呼び出しをしない」制約にも反する。
- public suffix（`github.io` など）は拒否する。無関係なサイトを 1 候補にまとめて
  しまうため。
- 候補間でホストが親子関係になる場合も拒否する。リスト順で黙って決めない。

### 3. 分子・分母

グループは既存どおり `provider × model × stage`。その中で、質問ごとに:

- 分母 `n`: その質問の **judgeable run**（成功かつ引用メタデータ observed）。
- 分子 `cited_runs`: その run の引用のどれかが候補に一致した run 数。同じ回答が
  同じ候補を 2 回引用しても 1。
- `citation_count`: 一致した引用の総数（同じ回答の 2 引用は 2）。
- `share`: そのグループの全引用を分母にした引用シェア。回答数とは分母が違う。

1 つの回答が複数候補を引用し得るため、候補ごとの率は排他的ではなく、合計は 100%
にならない。グループをまたぐ合計は作らない。

### 4. 未測定・unknown・引用なし

- `n = 0` は `— (not measured)`。0.0% ではない。
- judgeable run があるのに引用 0 は `0.0% (n=0/D)`。これは「引用なし」。
- `citation_observability = unknown` は分母から外し、`runs_unknown` と質問別の
  `unknown_runs` に件数として出す。
- 質問に judgeable run が無ければ `n=0/0`。unknown 件数は別列。

### 5. 証跡

集計名・別名はレポート側の対応付けにすぎない。`citations.raw_url` と
`citations.hostname` は provider が返した値を保持し、レポートの
**Observed hosts** 表は生のホスト表記をそのまま出す。export も従来どおり
raw_url / hostname を出す。

### 6. 解釈

レポートの節と limits に「標本の観測であり、掲載が引用を増やす因果効果ではない」
ことを明記する。候補が引用されなかった場合も、検索が走らなかった・メタデータが
無かった・単に標本に含まれなかった、を区別して読む。

## 却下した案

| 案 | 却下理由 |
|---|---|
| `competitors` を流用する | 競合率の意味と出力名が変わり、既存レポートの読み方を壊す |
| 登録可能ドメイン（eTLD+1）で自動統合する | `x.com` / `twitter.com` / `t.co` を根拠なく同一視する。issue の明示別名要件に反する |
| DB に destination テーブルを追加する | 集計規則は設定で足りる。記録の意味を変えず、マイグレーションと既存 DB の移行を避ける |
| 引用 URL を正規化して destination 名に書き換える | 証跡が失われる。集計は表示時だけ行う |

## 検証

- `internal/analysis`: 同一回答の複数候補、同一候補の複数引用、明示別名、
  `n=0` と unknown の区別、シェア分母。
- `internal/config`: 正規化、round-trip、public suffix、重複 id、親子オーバーラップ。
- `internal/reporting`: 英語 / 日本語の表、質問別、Observed hosts、非因果注記。
- `internal/cli`: 設定からレポート / JSON / export まで。raw URL / host の保持。
- すべて offline。`make check`。
