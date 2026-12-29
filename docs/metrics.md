# Metric definitions

Every rate in this tool is defined here, in `internal/analysis`, and nowhere else.
Callers never build a denominator themselves — a denominator that drifts makes the
number meaningless.

## Vocabulary

- **run** — one attempted call: one question, one provider, one model, one repeat.
  Success, failure and cancellation are all runs.
- **group** — `provider x model x stage`. Rates never cross a group.
- **judgeable run** — `status = success` **and** `citation_observability = observed`.
  Only these can be divided into a citation rate.
- **n** — the denominator. Always printed next to the rate.

## The nine metrics

| Metric | Numerator | Denominator |
|---|---|---|
| GEO citation rate | judgeable runs where `cited_own = 1` | judgeable runs in the group |
| Brand mention rate | successful runs where `brand_mentioned = 1` | successful runs in the group |
| AEO question citation rate | judgeable runs of that question where `cited_own = 1` | judgeable runs of that question |
| AEO question coverage | questions with at least one judgeable run that cited you | questions with at least one judgeable run |
| Competitor citation rate | judgeable runs whose citations include that site (the registered domain, or a subdomain of it when subdomains are included) | judgeable runs in the group |
| Citation share | citations of that domain | all citations of the group |
| Publication destination citation rate | judgeable runs whose citations include that destination (one run per destination, however many citations) | judgeable runs in the group |
| Publication destination citation share | citations mapped to that destination | all citations of the group |
| Trend | per bucket: the rates above | the same denominators, per bucket |

Details that matter:

- **Brand mention rate divides by successful runs**, not by judgeable ones: the
  mention is a property of the answer text, which a successful run always has.
- **How a brand term is matched.** Both sides are normalised (NFKC, whitespace
  folded, lower case). A plain ASCII term must sit on word boundaries, so the
  brand `Go` matches `Go 1.27.4` but not `Google`. A term with any non-ASCII
  character is matched as a substring, because those scripts have no boundary to
  anchor on. A term that appears **only inside a longer word** is recorded as an
  ambiguous mention and left out of the rate: unknown, not "not mentioned". The
  report prints that count separately.
- **Competitor citation rate is counted per site, not per host.** With
  `subdomains = true`, a citation is attributed to the most specific configured domain
  (`own_domain` or a competitor) that contains its host, and otherwise to the host's
  registrable domain (eTLD+1). Registering `example.com` therefore counts
  `www.example.com` and `blog.example.com` on the same row, which is the same rule
  `ClassifyDomain` uses. A configured domain deeper than its registrable domain
  (`blog.example.com`) keeps its own row and does not absorb `shop.example.com`.
  With `subdomains = false` the row is the exact host, because "exact match only" is a
  statement about the unit of comparison. A host the public suffix list cannot
  resolve (`localhost`, an IP address, `github.io` on its own) keeps its own row.
  A public suffix cannot be registered as a competitor: `aicm competitors add`, `aicm
  init --competitors` and the configuration validator refuse it (exit 2), since every
  customer under it would become one competitor (D23, D26). Rows already in the
  database are not deleted; `aicm competitors list` marks them, and a report keeps
  applying them until the config or the row is fixed.
- **Competitor citation rate does not add up to 100%.** One answer can cite
  several domains, so it is a per-domain rate, not a partition.
- **Citation share counts hosts, not sites.** `example.com` and `www.example.com` are
  two rows there even when the competitor rate counts them as one site. The two tables
  answer different questions ("how many answers cited this site" versus "where did the
  citations point"), so they have different denominators: judgeable runs and citations.
- **Citation share counts malformed citations as one each.** A URL without a host
  still came back from the provider, so dropping it would make the shares disagree
  with the citation counts. It appears as `(no host)` in the report. The denominator
  is the group's own citation total, and the report prints that scope.
- **Coverage's denominator is the questions that have a judgeable answer**, not the
  number of questions in the set and not the number of runs. Questions with only
  failed or `unknown` answers are listed separately, and questions with no run at
  all are listed as "not measured". The list of questions with no run is the active
  question set (`questions.active`): deactivating a question stops new runs and
  removes it from that list, but its recorded runs still count in every rate above
  (D30).

## Publication destinations

A publication destination is a **candidate place to publish**, not a competitor.
The two are independent: a host can be both, and the two tables answer different
questions. Destinations are registered in `aicm.toml`:

```toml
[[publication_destinations]]
id = "note"          # stable key, lower-case slug
label = "note.com"   # display label (default: id)
hosts = ["note.com"]

[[publication_destinations]]
id = "x"
label = "X"
hosts = ["x.com", "twitter.com"]  # explicit aliases; t.co is not automatic
```

Keep every top-level `key = value` line before the first
`[[publication_destinations]]` block. A TOML array of tables changes the current
table, so a later `store_answer_body = ...` would be read as a key of the last
destination. `aicm init` writes its own blocks in the safe order.

The contract is deliberately small:

- `id` is unique and is the JSON/table key.
- `hosts` are domains or hosts. They are canonicalised (lower case, IDN to
  punycode). A host matches itself and its subdomains on a label boundary, so
  `note.com` includes `www.note.com`.
- Different registrable domains are **never** merged automatically. `x.com`,
  `twitter.com` and `t.co` are one destination only when all are listed under it.
  Shorteners are not resolved; a short link is evidence of the shortener host.
- A public suffix (`github.io`, `co.jp`) is refused: it would group unrelated
  sites. Overlapping destinations (for example `note.com` and `blog.note.com`)
  are refused rather than assigned by list order.
- Raw citation evidence is never rewritten by destination aggregation. The
  aggregation name lives in the report/JSON; `citations.raw_url` keeps the
  provider's URL, `citations.hostname` keeps the host recorded at ingestion
  (canonicalised for comparison), and the report's **Observed hosts** table
  lists that stored host spelling.

### Denominator and display

For each `provider x model x stage` group and each question, `n` is the number of
**judgeable runs** of that question (success and citation metadata observed).
`cited runs` is the number of those runs whose citations include the destination
at least once. One answer can cite two URLs of the same destination: the run is
counted once in the rate, while `citation_count` counts both citations.

One answer can also cite several destinations. Every destination is evaluated
independently, so destination rates **do not add up to 100%** and must not be
read as an exclusive share of answers. The separate `share` uses all citations of
the group as its denominator, not the number of answers; citations of hosts that
are not mapped to any destination are part of that denominator but have no row.

When a destination has judgeable runs but none of them cite it, the rate is
`0.0% (n=0/D)`: that is **no citation**, not an unmeasured value. When `D = 0`
the rate is `— (not measured)`. Runs with `citation_observability = unknown` are
excluded from `D` and counted separately (the group's `runs_unknown`); a
question with only unknown answers shows `n=0/0` and its `unknown_runs`. No value
is aggregated across groups or across question sets/models/stages.

### Interpretation

The destination table is an **observation of cited answers in this sample**. It
does not say that publishing an article on note.com or X causes an AI service to
cite it, and it does not predict future citations. A null result can mean the
answer did not use that venue, the provider did not return citation metadata, or
the sample simply did not include it. Do not compare destination rates across
different question sets, models or stages as if they were one measurement.

## Brand terms status

A question set may declare `brand_terms_status: proposed | confirmed`. The value is
recorded on `question_sets` at import, and the report prints it in the conditions.
It is **provenance, not a measurement rule**: it changes no numerator and no
denominator.

- `proposed` — the term list is still a guess. The report says so next to the brand
  mention rate, because that rate depends on how the terms were chosen.
- `confirmed` — the list is settled. The report says so and adds no caution.
- not declared — the status was not recorded for the set behind the run: it was
  imported before the status was recorded, or the run names no question set (a run
  made after importing only a CSV list). The report says `not declared`, never
  `confirmed`.

The record is append-only. A set that was recorded without a status keeps that
value even when the same file is imported again: the SHA is the whole file, so the
same bytes are the same set, and `questions import` says what the record holds
(with a warning when the file declares something else). Change the question set —
and its `set_version` — to record a new status.

When a period mixes sets with different statuses, every status is listed
(`proposed` first) and a single `proposed` set is enough to keep the caution.

## Formatting rules

- A rate is written as the percentage with its denominator: `40.0% (n=2/5)`.
- **The percentage is rounded from the ratio, not from a float**: one decimal, and an
  exact halfway value goes to the even tenth. `1/16` prints `6.2%`, `23/80` prints
  `28.8%`, `1/2000` prints `0.0%` — the same tenth on every machine and Go version
  (`proofs/Rate.lean`, `tenths_spec`). A column of shares is therefore not required to
  add up to exactly `100.0%`; it stays within half a tenth per row (`share_column_bound`).
  `go test ./...` checks every numerator for every denominator up to 3000 against a
  second integer implementation, with exact rational arithmetic pinning every halfway
  value (`docs/decisions/20261128-rounding-exhaustive-test.md`, D25).
- **A difference between periods is in percentage points, and it is the difference
  between the two rates the table prints**: `1/5 -> 6/32` prints `20.0% -> 18.8%`, so the
  delta is `-1.2pt`. Subtracting the rows gives the delta column.
- `n = 0` is written as `— (not measured)` (Japanese: `—（未測定）`) and the JSON
  `value` is `null`. It is never `0.0%`.
- A difference between periods is in **percentage points** (`+12.5pt`), never a
  relative change.

## Failure and unknown are not zero

| Situation | Where it goes |
|---|---|
| The call failed (provider error, transport error) | `status = error`, counted in the report, excluded from every denominator |
| The call was cancelled (Ctrl+C) | `status = cancelled`, counted, excluded |
| The citation metadata was not observed (the call failed, or the answer arrived without it) | `citation_observability = unknown`, counted, excluded from citation rates (but included in the brand mention rate when the answer exists) |
| The answer text is empty | treated as a failed fetch (`error_code = empty_answer`), not as "no citation" |

### Status and observability are separate dimensions

The status columns and the unknown column are **not** a partition of the same runs:

- `runs_total = success + error + cancelled`, and each run is in exactly one of those.
- `runs_unknown` counts the runs whose citation metadata was not observed, **whatever
  their status**. A failed call usually has no observed citation metadata (no answer
  arrived), so it appears in `error` *and* `unknown`; a failed response that did carry
  citation metadata appears only in `error`.
- The citation-rate denominator is `success` **and** `observed`; the brand-mention
  denominator is every `success`.

A rate is therefore never a statement about unknown runs: unknown is an exclusion
reason, not a third status. If you want "answers that arrived but could not be judged",
read `success` together with `citation_observability`.

## Groups that mix measurement conditions

A group is `provider x model x stage`, so a period can put records of different
measurement conditions in one group: another question set, another API endpoint
version, or another `tool_version` (which carries the normaliser version). The rate is
still computed over the group's runs — it describes what was observed — but the group
is not one measurement, and the report says so.

`mixed_conditions` in `report --json` lists the fields that differ, for example
`tool_version: 0.1.0+norm3, 0.2.0+norm3`. The Markdown report prints the same line under
**Conditions**, keyed by the group label. An empty recorded value counts as a value of
its own and is printed as `—`: a run made without a question set was not measured with
the set the other runs name.

This is the same identity `aicm compare` uses to refuse a delta between periods
(`api_endpoint_version`, `question_set_sha256`, `tool_version`).

### Reading one question set on its own

The group key does not change, so the way to read one question set is to narrow
the runs: `aicm report`, `aicm compare` and `aicm trends` take
`--question-set-version` or `--question-set-sha256` (the full hash, or a prefix
that identifies one recorded hash). The filter is applied in the query that reads
the runs, next to the period and the provider / model / stage filters, so the
denominator of every rate is the runs of that set alone and `mixed_conditions` no
longer lists the set. The two flags are ANDed; a prefix that matches two recorded
hashes stops the command (exit 2) instead of reporting another set.

The report file name follows the same rule: it names every question set hash the
report aggregated (`qs-<hash>+<hash>`), and `unrecorded` for runs that recorded no
set, so a name carries a single hash only when that set is all the report holds.
Putting the question set into the group key instead would split a model's series
and remove the `conditions differ` explanation `compare` gives, which is what D24
and D27 already decided against.

## Comparing periods

`aicm compare` aligns two periods on the group key and refuses to subtract when the
two sides are not the same measurement:

- a different `api_endpoint_version`, `question_set_sha256` or `tool_version` →
  "conditions differ, so no delta" (the differing fields are printed)
- one side has no runs → "not measured (one side has no runs)"
- different `n` → the delta is printed with a note saying so

`--comparable-only` hides the rows that cannot be compared.

Both `compare` and `trends` use the same reason codes and the same wording:
`unmeasured` / `earlier_unmeasured` (one side has no measurement), `conditions_differ`,
`n_differs` and `no_history` (trends only). `trends` applies `conditions_differ` between
adjacent buckets, on the same three fields `compare` uses.

## Trends

- `daily`, `weekly` (ISO week), `monthly`; buckets are **JST** because the calendar
  the reader uses is JST.
- The first bucket has nothing before it, so its delta is `— (no history)`.
- When either side has no measurement (the previous bucket, or a bucket whose runs are
  not judgeable), the delta is `— (not measured)` and the note says why. The reason code
  is `earlier_unmeasured`, the existing name for a missing delta.
- Each bucket carries the measurement identities recorded in it (`identities` in
  `trends --json`) and, when they are not all equal, `mixed_conditions` in the same
  vocabulary as the report: a bucket can contain a `tool_version` change just as a group
  can. The rate and `n` are still shown; the mix is visible.
- When the previous bucket was not the same measurement (`api_endpoint_version`,
  `question_set_sha256` or `tool_version` differs; an empty value counts as absent),
  the delta is not computed: `reason = conditions_differ`, `detail` names the values,
  and the delta text is the unmeasured mark. This is the rule `compare` applies between
  periods. The rate and `n` of the bucket are still printed — they describe that bucket —
  but the change from the previous bucket is not a change in the site's visibility.
- When the previous bucket has a different denominator, the delta is printed with
  `reason = n_differs` and `detail = "<prev> vs <now>"`, using the same vocabulary
  and wording as `compare`. The two buckets are not the same sample size, so the
  difference in percentage points is read next to that note. `n_differs` is only used
  when the conditions agree: a different measurement is the more important reason.

## What the tool deliberately cannot tell you

- Whether an answer is *correct*: that needs a ground truth and human review.
- The citation rate of the consumer ChatGPT / Gemini UI, or of every user.
- Anything causal: attribution needs the other half of the experiment. In
  particular, a publication-destination rate is not the effect of publishing an
  article there, and several destinations can be cited in the same answer.
