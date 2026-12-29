# CLI reference

```
aicm [--config PATH] [--db PATH] [--json] [--quiet] [--verbose] [--no-color] [--no-dotenv] COMMAND
```

Global flags:

| Flag | Meaning |
|---|---|
| `--config` | path to the TOML configuration (default `aicm.toml`) |
| `--db` | database path, overriding the config |
| `--json` | stdout carries JSON only; logs and progress go to stderr |
| `--quiet` | no progress output |
| `--verbose` | request-level detail on stderr |
| `--no-color` | never style the human output, even on a terminal |
| `--no-dotenv` | do not read `.env` from the current directory (`AICM_NO_DOTENV=1` does the same) |

## Output and colour

Human output goes to stdout; logs, warnings and errors go to stderr. `--json`
makes stdout a single JSON document, so the two never mix.

The human output uses weight and colour for structure only: table headers and the
label column of the `run` plan are bold, a rising rate is green, a falling one red,
and a rate with no measurement is dim. Nothing else changes — the text and the
column widths are the same with and without colour, so `aicm compare | tee` shows
the same table a terminal does, byte for byte once the escapes are stripped.

Colour is written only when stdout is a terminal. `--json` output and everything on
stderr are never styled. These turn it off as well:

| Turn-off | |
|---|---|
| `--no-color` | the flag; always wins |
| `NO_COLOR` | environment variable, any non-empty value ([no-color.org](https://no-color.org)) |
| `TERM=dumb` | environment variable |

The escapes are the eight basic ANSI colours, which every terminal understands, so
no terminal capability is queried and nothing is downsampled.

## Credentials and `.env`

A provider key is resolved in this order:

1. the process environment;
2. `.env` in the current directory.

A parent directory is never searched. A variable present in the process
environment wins even when it is empty; `.env` does not override it. `--no-dotenv`
or `AICM_NO_DOTENV=1` disables the file. A missing `.env` is not an error. With
`--no-dotenv` / `AICM_NO_DOTENV`, `init` also does not ask for or write provider
keys.

Syntax is deliberately small:

- `KEY=VALUE` lines, or `export KEY=VALUE`.
- A line whose first non-space character is `#` is a comment; an inline `#` is part
  of the value.
- Leading/trailing whitespace around the key and value is trimmed. One matching
  pair of surrounding single or double quotes is removed.
- Blank lines are ignored; duplicate keys keep the last value.
- No variable expansion, command substitution or escape processing.
- A malformed line is skipped, and only its 1-based line number is reported. The
  rest of the file is still used.

Values are never printed, stored in a report, or included in an error message;
`--json` output and error text stay value-free. Loading is summarised as a count
on `--verbose`; `--dry-run` reports only `set` / `missing` per provider. A `.env`
readable by other users produces a warning; its mode is not changed
automatically. `.env` itself is never
searched: only the exact current-directory path is read.

`aicm init` asks for provider keys with hidden input in a terminal (Enter skips),
writes them to a new `.env` with `0600` (an existing file keeps its mode and is
warned about when other-readable), and leaves `aicm.toml` holding only
`api_key_env` names. An existing `.env` is skipped unless `--dotenv-append`
(update entered keys, append missing ones) or `--dotenv-replace` (replace the
file) is passed. Both flags need interactive key entry; `--non-interactive` never
asks for keys. A tracked or symbolic-link `.env` is refused, and `.env` is
added to `.gitignore`. No provider call is made to validate a key.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | validation failed, partial failure, or an integrity problem |
| 2 | configuration / usage problem |
| 3 | credential missing (nothing was sent) |
| 4 | API / transport failure — also when *every* call of a run failed (reason `api_failure`) |

A run where some calls succeeded and some failed is `partial_failure` (exit 1); a run
where nothing succeeded is `api_failure` (exit 4), so a script can tell a broken
credential or a provider outage from a mixed result.

With `--json`, a failure is `{"error":{"code":2,"reason":"config_incomplete","message":"..."}}`.
Reasons are stable strings: `config_incomplete`, `config_invalid`, `auth_missing`,
`model_missing`, `questions_missing`,
`api_failure`, `partial_failure`, `evidence_inconsistent`, `question_set_invalid`,
`question_file_exists`, `question_file_conflict`, `question_write_failed`,
`question_not_found`, `run_not_found`, `question_set_ambiguous`,
`set_version_required`, `dotenv_write_failed`, `period_invalid`, `usage`.

## init

```
aicm init [--non-interactive] [--site-id ID] [--site-name NAME] [--own-domain HOST]
          [--market ja-JP] [--language ja] [--report-language en|ja]
          [--brand-terms A,B] [--competitors D1,D2]
          [--db-path PATH] [--report-dir DIR] [--out FILE] [--force] [--skip-db]
          [--questions-file FILE | --no-questions]
          [--questions-out FILE] [--force-questions] [--set-version VERSION]
          [--dotenv-append | --dotenv-replace]
```

Writes the configuration and creates the project row. In a terminal it also
offers to create the first question set (below). Interactive when stdin is a
terminal and `--non-interactive` is absent. A configuration file is never
overwritten without `--force`. Only the flags you actually pass override an
existing configuration. In a terminal, init also asks for each provider's API
key with hidden input; `--non-interactive` never asks for keys, so existing
automation keeps working. See [Credentials and `.env`](#credentials-and-env).

### Interactive prompts and the first question set

Prompts show a fictional Wiki as an example and put the current/default value in
brackets:

```text
site_id (e.g. example-wiki):
own_domain (e.g. wiki.example.org):
site name (e.g. Example Wiki):
market [ja-JP]:
brand terms (e.g. Example Wiki,Example):
competitor domains (e.g. reference.example):
database path [measurements/aicm.db]:
```

`(e.g. ...)` is an illustration, not a default. Pressing Enter keeps the value in
`[...]`; the example is saved only when it is typed. The category prompt shows
its default (`[definition]`) and re-asks when the value is not in the category
vocabulary. After the site fields, init asks for the first questions (text and
category; Enter on the text finishes). It writes `questions.yml` (default:
beside the configuration; `--questions-out FILE` changes it), validates it with
strict stage nesting, imports it, and records the question-set provenance. The
generated set uses the confirmed project fields, `set_version: 1.0.0`
(`--set-version VERSION` overrides it), a `smoke` stage (1 run per question), an
`initial` stage (3 runs per question), and `brand_terms_status: proposed` (init
cannot know whether the term list is final). `aicm questions list` and a dry-run
with a chosen provider/model (`aicm run --provider P --model M --dry-run`) work
immediately after init. Init never calls a provider, needs no key, and does not
generate question text.

`--no-questions` skips the prompts and creates no question file. A generated
`questions.yml` is never overwritten without `--force-questions`; an existing
configuration needs `--force`. The generated path must end in `.yml`/`.yaml`,
and it is rejected when it is the configuration file or the database
(`question_file_conflict`), so `--force-questions` can never replace either of
them. These checks run before the configuration is written. `--questions-out`
and `--force-questions` apply only to the generated set; combining either with
`--questions-file` (or combining `--no-questions` with `--questions-file`,
`--questions-out`, `--force-questions`, or `--set-version`) is a usage error.
`--force-questions` also needs an interactive question flow; `--questions-file`
is the non-interactive path.

When `--force-questions` replaces a set whose content changed, init keeps an
identical set's version and bumps an existing numeric `X.Y.Z` by one patch
(`1.0.0` -> `1.0.1`). `--set-version` sets the value explicitly; an unparseable
existing version needs it. `init` upserts question rows like `questions import`;
replacing the YAML file does not delete questions already stored, and it warns
when stored questions are absent from the new set. Those questions stay active
and `aicm run` still plans them; `aicm questions import --prune` deactivates the
ones missing from the imported set (rows and past runs stay).

With `--non-interactive`, question data is explicit: pass `--questions-file
questions.yml` to import an existing YAML set (CSV stays the separate `aicm
questions import` workflow), or `--no-questions` to skip. Without either, init
writes the configuration and project row, skips questions, and prints
`questions: not created (...)`; it never invents sample questions. Existing
automation that omits both keeps working. A file whose `site_id`, `own_domain`,
`market` or `language` differs from the project produces a warning; the
configuration decides the measurement.

`--skip-db` writes the configuration but creates no database. Interactive
questions can still be written to `questions.yml`, but they are not imported.
The printed next step is the working recovery, for example `aicm init --force
--non-interactive --questions-file questions.yml`; it creates the database and
imports the set. `--questions-file` cannot be combined with `--skip-db` in the
same invocation; import it later with `aicm questions import` after a database
exists.

To add questions later, edit `questions.yml` (raise `set_version` when a text
changes) and run `aicm questions import --file questions.yml --strict`, or add
one with `aicm questions add`.

For provider keys, `init` writes only the entered values to `.env`. An existing
`.env` is never changed without `--dotenv-append` or `--dotenv-replace`; a
tracked or symbolic-link file is refused with `dotenv_write_failed`, and `.env` is
ensured in `.gitignore`. No key is validated against a provider.

`[report] language` follows `--language` unless `--report-language` says
otherwise: an operator who measures in Japanese expects the report in Japanese.
The CLI and its help stay English either way. A language other than `en` or `ja`
is a configuration error (exit 2), not a silent English report.

`--competitors` accepts the same values `competitors add` does: the value is
canonicalised, and a public suffix is a configuration error (exit 2). Nothing is
written when the configuration is invalid, and `--force` refuses while an invalid
value inherited from the existing file is still there: pass `--competitors` with the
replacement (or edit the file) to repair it. No database row is touched.

## questions

```
aicm questions add --id Q01 --text "..." --category definition [--language ja] [--version V]
aicm questions list [--all]
aicm questions deactivate <id>
aicm questions activate <id>
aicm questions import --file questions.yml|questions.csv [--stage smoke] [--check] [--dry-run] [--strict] [--prune] [--language ja]
```

- Categories: `definition`, `comparison`, `regulation`, `effect`, `safety`,
  `usage`, `purchase`, `list`, `identification`, `dosage`.
- A question version is derived from the question text unless you pass `--version`.
  Editing a text therefore starts a new version and never silently reuses an old
  measurement.
- `aicm init` can write and import the first YAML set interactively, or import
  one with `--questions-file`. CSV lists still use `questions import`.
- `list` shows active questions. `--all` includes inactive questions, printing an
  `active` column and active/inactive counts; `--json` lists the same rows.
- `deactivate <id>` / `activate <id>` flip `questions.active` for the question key
  (for example `Q01`). The row, its `question_versions` and every run that
  references it are kept, so past reports and `verify` continue to read the same
  evidence; only `run` stops planning a deactivated question. Both commands are
  idempotent (`changed=false` when the flag already had that value). An unknown id
  is `question_not_found` (exit 2).
- `import --prune` deactivates active questions that are not in the imported set
  (YAML or CSV) after upserting the rest. Rows are never deleted: `runs` still
  reference their `question_id`. It cannot be combined with `--stage` (importing
  one stage would deactivate every question outside it), and `--check` /
  `--dry-run` write nothing, so they prune nothing. Re-importing a set that
  includes a deactivated question — or `questions add` with the same id —
  activates it again. `--prune` adds `deactivated=N` to the summary (`deactivated`
  in `--json`); without the flag the output is unchanged.
- `import --check` validates and prints the summary without writing anything.
- `import --strict` turns the stage nesting warning into an error (exit 1, and not
  a single row is written). Without it a broken nesting only warns — and a broken
  nesting means the stage question sets no longer line up between runs, so the
  coverage denominator (questions with at least one citation-judgeable answer) stops
  meaning the same thing. `--strict` works with `--check` and `--dry-run`; CSV has
  no stages, so there it changes nothing.
- CSV requires the header `id,text,category`; `language` and `version` are optional
  columns.

## run

```
aicm run [--provider openai|gemini|anthropic|perplexity|grok|openai,anthropic,...] [--source ...] [--model M]
         [--repeat N] [--stage smoke|initial|regular] [--concurrency N] [--rpm N]
         [--limit N] [--question-id Q01,Q02] [--session S] [--store full|hash-only]
         [--dry-run] [--yes]
```

- One call = one question x one repeat x one provider/model. `--repeat` is 1..5.
- `--question-id` selects specific stored active questions: comma separated and
  repeatable (`--question-id Q01,Q02` or `--question-id Q01 --question-id Q02`).
  Spaces and duplicates are ignored. An unknown or inactive id is a usage error
  (exit 2) before anything is sent; silently planning nothing would look like a
  measurement of zero. The selected set keeps `question_key` order, and `--limit`
  takes the first N of that set. Without the flag, every active question is
  planned.
- `--stage` is only the label recorded on the run (`smoke` / `initial` /
  `regular`); it does not filter questions. The stage membership in
  `stages.<name>.question_ids` belongs to the YAML question set and is not stored
  in the database; choose questions with `--question-id` (or import only a stage
  with `questions import --stage`).
- A call already recorded with the same conditions and session is skipped, so a
  resumed run never pays twice. `--session` defaults to today's JST date.
- **A recorded failure holds its condition for that session.** The database keeps
  one row per measurement condition, so a call that failed is not resent in the
  same session; the plan says so and names `--session`, which is how a retry gets a
  new condition (for example after fixing a credential).
- `--store hash-only` keeps the answer hash and writes no answer text and no raw
  JSON (`store_answer_body = false` in the configuration does the same). Use it when
  the database is committed: the rates and the citations are unaffected, `verify`
  stops treating an empty body as a lost answer, and a hash-only row can no longer
  be re-checked against its text. `--store full` (the default) keeps both.
- `--dry-run` prints the questions, the planned call count, the store mode and the checks, and
  sends nothing. It needs no credential: a missing key
  is reported as `auth: <provider> <ENV>=missing` (a real run would exit 3), but
  the plan still prints and the exit code stays 0.
- Without `--yes` the command asks for confirmation when stdin is a terminal, and
  refuses on a non-interactive stdin rather than spending silently.
- Human output:

```
questions: 5
target:    openai / <model>
condition: stage=smoke repeat=1 session=2026-11-15
calls:     5 planned, 0 already recorded (skipped)
run: calls=5 success=5 failed=0 cancelled=0 skipped=0 not_run=0
```

- When every recorded call failed, the plan adds one line so a resumed run does not
  look like a run with nothing to do:

```
note:      2 of the recorded calls failed and are not resent in this session; pass --session <label> to measure them again
```

- `--json` output: `{"calls":5,"success":5,"failed":0,"cancelled":0,"skipped":0,"not_run":0,"exit_kind":"ok"}`.

## report

```
aicm report [--period 30d|A:B|YYYY-MM-DD|all] [--provider P] [--model M] [--stage S]
            [--question-set-version V] [--question-set-sha256 HASH]
            [--compare previous|A:B] [--out DIR] [--stdout]
```

The file name carries the period and every group condition, so reports for
different conditions never overwrite each other:

```
report-2026-11-12_2026-11-12-openai-gpt-6-luna-smoke-qs-2eee65141222.md
```

The `qs-` part names every question set hash the report aggregated. A report that
mixes two sets lists both (`qs-2eee65141222+bc35338185f5`) instead of naming one of
them, and a run that recorded no question set contributes `unrecorded`
(`qs-2eee65141222+unrecorded`). A single-set report keeps the one hash, so its name
is unchanged (D32).

The report language is `[report] language` (`en` default, `ja`). Rates always
carry `n`; `n = 0` prints `— (not measured)`. Without `--stdout` the file is written
to `report_dir` (default `reports/`).

`--question-set-version` matches the version label recorded on the runs.
`--question-set-sha256` takes the full hash or a prefix that identifies one
recorded hash (8 hexadecimal characters or more, case insensitive) — the twelve
characters a report name and the conditions table print are enough. The two flags
are ANDed and narrow where `--provider` / `--model` / `--stage` narrow: the runs
are filtered in SQL before grouping, so the rates describe that question set alone
and `mixed_conditions` no longer lists the set. A filter that matches no recorded
run gives the same "no runs" report any other filter gives. A prefix that matches
two recorded hashes exits 2 (`question_set_ambiguous`) with the candidates, rather
than reporting another set; a value that cannot be a hash exits 2 (`usage`). The
group key stays `provider x model x stage` (`docs/metrics.md`).

`--json` writes `{period, groups, totals, conditions, publication_destinations}`.
The top-level `publication_destinations` is the configured aggregation contract;
each group also carries its own derived `publication_destinations` rows. Each group carries its rates
with `n` and `d`, its `competitor_rate` rows (counted per site — the registered domain
or its registrable domain; per host when `subdomains = false`), its `domain_share`
rows (counted per host), its `publication_destinations` rows (see below), and
`mixed_conditions`: the measurement conditions that differ inside the group. An empty
list means the group is one measurement. When it is not empty, the Markdown report
prints the same fields under **Conditions** and says the rate is an average over them,
not one measurement; when a question set is what differs, it also names
`--question-set-version` / `--question-set-sha256` as the way to read one set
(`docs/metrics.md`). `conditions` also carries `question_set_unrecorded`: true when
at least one run recorded no question set hash.

### Publication destinations

A publication destination is a candidate venue (note.com, X, ...), not a
competitor. Register it in `aicm.toml`; the report is the only consumer:

```toml
[[publication_destinations]]
id = "note"
label = "note.com"
hosts = ["note.com"]

[[publication_destinations]]
id = "x"
label = "X"
hosts = ["x.com", "twitter.com"]  # explicit aliases; t.co is not automatic
```

Keep all top-level `key = value` lines before the first
`[[publication_destinations]]` block: a TOML array of tables changes the current
table, so a later `store_answer_body = ...` would belong to the last destination.
`id` must be unique and start with a lower-case letter; `label` defaults to it.
`hosts` match themselves and their subdomains on a label boundary, so `www.note.com`
is grouped under `note.com`. Different registrable domains are never merged
automatically. Public suffixes and overlapping destinations are rejected (exit 2)
before a report is rendered. Raw citation URLs/hosts are not rewritten.

The Markdown report adds a **Publication destinations** section per group: cited
answers / judgeable answers with `n`, citation count, citation share (all citations
in the group), a question-level breakdown, and an **Observed hosts** evidence table.
A destination with judgeable runs but no citation is `0.0% (n=0/D)`; `n=0/0` is
unmeasured. Unknown runs (citation metadata not observed, including failed calls)
are excluded from `n` and shown separately. One answer
can cite several destinations, so the rates are not exclusive and do not sum to
100%. The section is an observation of the sample, not a causal effect of
publishing there. See [metric definitions](metrics.md#publication-destinations).

## compare

```
aicm compare [--period 30d] [--baseline previous|A:B] [--provider P] [--model M]
             [--stage S] [--question-set-version V] [--question-set-sha256 HASH]
             [--comparable-only]
```

One row per group: citation rate and brand mention rate in both periods, the
difference in percentage points, and a note when the numbers are not comparable
(different conditions, different `n`, or one side unmeasured).

`--question-set-version` / `--question-set-sha256` narrow both periods to one
question set (same rules as `report`), so a stage reassigned to a new set can still
be compared with its own past while the unfiltered row keeps saying `conditions
differ`.

The delta is the difference between the two rates the table prints, to the tenth:
`81.2% - 20.0%` is `+61.2pt`, so subtracting the rows gives the delta column. In
`--json` output, `cited_delta_text` / `brand_delta_text` are the value of record;
`cited_delta` / `brand_delta` are the same tenth divided by ten, and carry no
finer precision than the text.

## trends

```
aicm trends [--interval daily|weekly|monthly] [--period 90d] [--provider P] [--model M] [--stage S]
            [--question-set-version V] [--question-set-sha256 HASH]
```

One table per group. Buckets are JST. The first bucket says `— (no history)`.
When a bucket's `n` differs from the previous bucket's, the delta is still printed
but the row carries the same note `compare` uses (`n differs (2 vs 1)`), because the
same percentage points over a different sample size are not the same comparison. A
bucket with no measurement (`n = 0`) prints no delta at all. The delta has the same
unit and precision as `compare`: tenths of a point, the difference between the two
rates the table prints.

`--question-set-version` / `--question-set-sha256` narrow every bucket to one
question set (same rules as `report`), so each bucket's `identities` names that one
set and a set change inside the period is no longer a `conditions_differ` boundary.

When a bucket's measurement conditions differ from the previous bucket's
(`api_endpoint_version`, `question_set_sha256` or `tool_version`), the delta is not
printed: the row says `conditions differ, so no delta (…)`, the same rule and wording
as `compare`. The rate and its `n` stay, because they describe that bucket. `--json`
carries `identities` (the distinct measurement identities recorded in the bucket) and
`mixed_conditions` (the identity fields that differ inside one bucket) on every point;
both are additions and the existing fields keep their meaning.

## competitors

```
aicm competitors add <domain> [--label NAME]
aicm competitors list
aicm competitors remove <domain>
```

Registered competitors are stored in the database and merged with the ones in the
configuration. They are applied at report time, so adding one does not invalidate
existing measurements.

`add` canonicalises the value (lower case, no scheme or path, no trailing dot, IDN
labels in punycode) before storing it, and refuses a public suffix such as `github.io`
or `co.jp`: a competitor row stands for its whole site, so registering a shared suffix
would count every customer under it as one competitor. Use the registrable domain (or
your own subdomain under a hosted suffix).

The same check applies to the configuration: a public suffix in `competitors` or in
`aicm init --competitors` is a configuration error (exit 2), so a measurement cannot
start with a value that would over-match every report (D26). Existing rows are never
deleted — the table is a management record — and `list` shows them with
`public suffix: every site under it would count as this competitor`. In `--json`,
`invalid` lists those values next to the unchanged `competitors` object. Commands that
only read (`report`, `trends`, `compare`, `export`, `verify`) keep working, so existing
data stays readable; fix the value before the next `run`.

## export

```
aicm export [--format csv|json|jsonl] [--out FILE] [--period all|30d|A:B]
            [--provider P] [--model M] [--stage S]
            [--with-answer] [--with-queries]
```

- `csv` — one flat row per run (spreadsheet friendly).
- `jsonl` — one JSON object per run, with its citations nested.
- `json` — one document with metadata and the rows.
- By default a row carries `answer_sha256` and never the answer text or the search
  queries. `--with-answer` adds `answer_text`; `--with-queries` adds
  `search_queries` (an array). Either flag also adds `body_stored`. The answer body
  is large and may contain private or sensitive text, so it stays out unless asked
  for.
- `body_stored: false` means the run was recorded hash-only (`--store hash-only`):
  `answer_text` is empty and `search_queries` is `[]`, which is "not stored", not
  "no queries were sent". `body_stored: true` with empty fields means the body was
  stored and contained no text/queries.
- In CSV the evidence columns are appended at the end, in the order `answer_text`,
  `search_queries`, `body_stored` (only the columns whose flag was passed, plus
  `body_stored` with either flag). `search_queries` is one JSON array cell.
- Search queries are read from `responses.raw_response_json` by the provider's own
  adapter parser: `output[].type == "web_search_call"` `action.queries` (or
  `action.query`) for openai and grok, `groundingMetadata.webSearchQueries` for
  gemini, `output[].type == "search_results"` `queries` for perplexity, and
  `server_tool_use` (`name == "web_search"`) `input.query` for anthropic. A
  provider/body without queries yields `[]`.

Exports are derived: the database stays the source of truth and every export can
be regenerated.

## show

```
aicm show --run <id>
```

Prints one recorded run: its question, condition, status, timestamps, answer hash,
answer text, search queries, citations and usage (tokens and tool calls). Asking
for one run is explicit, so the human output includes the stored answer; a
hash-only run says the body was not stored instead of showing an empty answer. A
failed run still opens and shows its error code and message.

`--json` emits the same run object as `export --format jsonl` (always including
`answer_text`, `body_stored`, `search_queries` and `citations`) plus a top-level
`total_tokens`. `--run` must be a positive id; an unknown id is `run_not_found`
(exit 2). The command reads the database only; it needs no credential and calls no
provider.

## verify

```
aicm verify [--json]
```

Checks the database against itself and exits 1 when anything is found:

| Kind | Meaning |
|---|---|
| `run_without_response` | the run exists but its answer and raw response are gone |
| `response_without_run`, `citation_without_response`, `mention_without_run`, `usage_without_run` | a child row points at a missing parent |
| `citation_run_mismatch` | a citation belongs to a different run than its response |
| `citation_count_mismatch` | `runs.citation_count` disagrees with the citation rows |
| `answer_sha256_mismatch` | the stored text was edited after it was recorded |
| `success_with_empty_answer` | a successful run has no answer text |
| `success_without_completed_at` | a successful run has no completion time |
| `question_version_missing` | the run refers to a question version that is not stored |

## version

```
aicm version [--json]
```

Prints the build, the normaliser version, the supported providers (`openai`,
`gemini`, `anthropic`, `perplexity`, `grok`) and their endpoint versions, and
says which model and date were observed live for each provider:

```
providers: openai (responses/v1+web_search), gemini (generateContent/v1beta+google_search), anthropic (messages/v1+web_search_20250305+api_2026-10-21), perplexity (agent/v1+web_search), grok (responses/v1+web_search+xai)
live API: observed once per provider (openai: gpt-6.1-sol, 2026-11-15; gemini: gemini-3.1-pro-preview, 2026-11-15; anthropic: claude-sonnet-5-5, 2026-11-15; perplexity: openai/gpt-5.6-sol, 2026-11-28; grok: grok-4.7, 2026-11-28)
tests:    never call a provider; CI uses fixtures and httptest only
```

`--json` adds `live_observations` (the providers actually observed once, with the
model and date) and `live_not_observed` (the adapters this build speaks but has
never called against the real service).
