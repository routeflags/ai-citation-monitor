# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- An end-to-end demo video (`docs/assets/aicm-demo-full.gif`, MP4 and the VHS
  tape beside it): `init`, a dry run, one live run of two calls, and the report.
  The recording uses a fictional domain, so its citation rates are zero by
  construction.
- `aicm run --question-id Q01,Q02` (comma separated and repeatable) selects
  specific stored active questions. Unknown or inactive ids exit 2 before any
  call is sent; the selected set keeps `question_key` order and `--limit` takes
  the first N of it. `--stage` remains a recorded label and does not filter;
  stage membership is not stored in the database (D29).
- `aicm questions deactivate <id>` / `activate <id>` flip `questions.active`
  without deleting the row, its versions or the runs that reference it, and are
  idempotent. `aicm questions import --prune` deactivates active questions that
  are not in the imported set (YAML or CSV; it cannot be combined with
  `--stage`, and `--check`/`--dry-run` prune nothing). `aicm questions list
  --all` shows inactive questions. Re-importing or adding a deactivated id
  activates it again (D30).
- `aicm export --with-answer` adds `answer_text`, and `--with-queries` adds the
  search queries the model sent plus `body_stored` (hash-only runs say the body
  was not stored). The default export is unchanged; in CSV the extra columns
  are appended only when requested, with `search_queries` as one JSON array
  cell. `aicm show --run <id>` shows one run's answer text, queries, citations
  and usage in human or JSON form (D31).
- Search-query extraction lives in each provider adapter (`SearchQueries`):
  openai/grok `web_search_call.action.queries` or `action.query`, gemini
  `groundingMetadata.webSearchQueries`, perplexity `search_results.queries`, and
  anthropic `server_tool_use` `input.query`.
- `aicm report`, `aicm compare` and `aicm trends` accept `--question-set-version`
  and `--question-set-sha256` and narrow the runs before grouping, so one question
  set can be read on its own when a stage was reused after the set changed. The
  hash takes the full sha256 or a prefix that identifies one recorded hash (8+
  hexadecimal characters; the twelve characters a report name prints are enough).
  The group key stays provider × model × stage: the filter is applied in the run
  query, next to the period and the provider / model / stage filters. An ambiguous
  prefix exits 2 (`question_set_ambiguous`) with the candidates, a value that
  cannot be a hash exits 2 (`usage`), and a filter that matches nothing is the
  same "no runs" report any other filter gives (D32).

### Changed

- The report file name names every question set hash the report aggregated
  (`qs-<hash>+<hash>`, and `unrecorded` for runs that recorded no question set)
  instead of the first hash in value order. A report that mixes question sets no
  longer carries a single set's name; a report of one set keeps the same name as
  before (D32).
- `report --json` `conditions` carries `question_set_unrecorded` (true when at
  least one run recorded no question set hash). It is an addition; the existing
  fields keep their meaning. The Markdown mixed-conditions warning points at
  `--question-set-version` / `--question-set-sha256` when a question set is what
  differs.
- `aicm questions import` and `questions add` reactivate a stored question that
  was deactivated; the init warning about questions missing from a replacement
  set now points at `questions import --prune`. `aicm run` with no active
  questions names `questions activate <id>` as the recovery.
- New error reasons: `question_not_found` (deactivate/activate an unknown
  question id) and `run_not_found` (`show --run` an unknown id).
- The required Go version is 1.27.5 (per `go.mod`; older installs switch to it
  automatically) and `golang.org/x/net` is v0.65.0 with `x/sys`, `x/term` and
  `x/text` at the versions it requires. This clears the govulncheck findings on
  the standard library (GO-2026-7049, GO-2026-7038, GO-2026-7051, GO-2026-7052)
  and on `x/net` that made `make check`'s `vuln` step fail on the previous pins.

## [0.4.0] - 2026-12-04

### Added

- Document the Homebrew install (`brew install routeflags/tap/aicm`), which
  installs the published prebuilt archive from `routeflags/homebrew-tap`. No
  apt/dnf, Scoop or container package yet.
- Add an AI-agent usage skill and link it from the README, covering safe setup,
  explicit authorization for live provider calls, evidence handling, and
  interpretation limits.
- `aicm --help` points AI agents to the usage skill with the source checkout
  path and a stable GitHub URL, so an installed binary can find the guide too.
  A test pins the root help text.
- `aicm init` now creates the first question set in the same flow. Interactive
  prompts show a fictional Wiki as `(e.g. ...)` and keep examples separate from
  defaults, then ask for question text/category, write `questions.yml`, validate
  it, and import it. New flags: `--questions-file`, `--questions-out`,
  `--no-questions`, `--force-questions`, and `--set-version`. A non-interactive
  init without question data skips the set explicitly and never creates sample
  questions.
- `init` rejects a generated question path that is the configuration or the
  database, and only writes `.yml`/`.yaml`. Replacing a changed set bumps an
  existing numeric `set_version` by one patch unless `--set-version` says
  otherwise. If the new set omits questions already stored, init warns that they
  stay active and `aicm run` still plans them. `--questions-file` warns when the
  set's `site_id`, `own_domain`, `market` or `language` differs from the project.
- `aicm init --json` reports `question_set_status`, `set_version`,
  `questions_sha256`, and `brand_terms_status`.
- `aicm init` asks for each provider API key with hidden input (Enter skips) and
  writes only entered values to a new `.env` with `0600` (existing modes are
  preserved and warned about); `aicm.toml` keeps only `api_key_env` names. Existing files require `--dotenv-append` or
  `--dotenv-replace`, tracked or symbolic-link `.env` files are refused, and
  `.env` is added to `.gitignore`. `--non-interactive` never asks for keys.
- `aicm` reads `.env` from the current directory only. The process environment
  always wins; `--no-dotenv` and `AICM_NO_DOTENV=1` disable the file. Values are
  never printed or stored in reports/errors. The parser accepts `KEY=VALUE`,
  optional `export `, full-line `#` comments and matching quotes; malformed lines
  are reported by line number only. Other-readable `.env` files produce a
  warning (the mode is not changed).
- `.env` writes are atomic (temp file + rename), re-check the target is not a
  symbolic link before replacing it, and preserve an existing file's mode with a
  warning when it is other-readable. The Git-index reader handles v3
  extended-flag entries (skip-worktree / intent-to-add), so a tracked `.env` is
  still refused.
- Publication destinations: `[[publication_destinations]]` in `aicm.toml`
  (`id`, `label`, `hosts`) registers candidate publishing venues separately from
  competitors. Hosts include their subdomains; `x.com`/`twitter.com`/`t.co` are
  merged only when listed together, and public suffixes or overlapping
  destinations are refused. The report adds per-group and per-question cited
  answers / judgeable answers with `n`, citation counts, citation share, an
  observed-host evidence table, and explicit unknown/no-citation/unmeasured
  wording. Raw citation URLs/hosts are unchanged; the table is observational,
  not a causal effect of publishing there. `report --json` also carries the
  configured contract at the top level and `[]` (not `null`) when empty.

### Changed

- `aicm run` resolves provider keys from the process environment and then the
  current directory's `.env`; the missing-credential error names both routes.
- `aicm report`, `compare` and `trends` reject invalid publication-destination
  configuration (overlap, public suffix, duplicate id) with exit 2.

- `aicm init --non-interactive` keeps its existing success behavior, but now
  reports the question-set outcome (`questions: ...`) and whether it was
  created, imported, or skipped. No sample questions are generated.
- The category prompt shows `[definition]` as a default (not as an example), so
  pressing Enter accepts a real default instead of saving an example. A
  `--skip-db` init with typed questions now prints a working recovery command
  that creates the database and imports the generated set.

### Fixed

- A binary built with `go install` or `go build` reports its own version instead
  of a stale hardcoded release number: `aicm version` falls back to the module
  version in the Go build info, and to `dev` when there is none. Release builds
  still carry the tag.

## [0.3.1] - 2026-12-03

### Changed

- Documentation and assets only: the README carries the CodeHype badge, and
  the CLI logo ships as `docs/assets/AI Citation Monitor CLI Logo.png`. No
  behavior, output, or stored data changes.

## [0.3.0] - 2026-11-28

### Added

- Styled human-readable terminal output with `--no-color`, `NO_COLOR`, and
  `TERM=dumb` support. JSON and stderr remain unstyled.
- `aicm trends --json` now includes each bucket's distinct `identities` and
  `mixed_conditions`; `aicm competitors list --json` adds `invalid` without
  changing the existing `competitors` object.
- Permanent exhaustive rounding coverage for all 4,504,500 `(n, d)` pairs with
  `n ≤ d ≤ 3000`, checked against an independent integer oracle.

### Changed

- **Competitor citation rates are attributed per site, not per cited host.** A
  registered domain now includes its subdomains when configured; citation share
  remains host-based. This changes the values in
  `aicm report --json` `competitor_rate[].domain` (for example,
  `www.rival.example` may now be attributed to `rival.example`).
- Reports expose `mixed_conditions` when a group contains different measurement
  identities rather than presenting the average as one measurement.
- A public suffix in `competitors` is a configuration error (exit 2). Existing
  database rows are preserved; `competitors list` marks invalid values and
  read-only commands remain usable.
- `aicm trends` suppresses deltas across adjacent buckets when
  `api_endpoint_version`, `question_set_sha256`, or `tool_version` differs,
  using `reason = conditions_differ`. `n_differs` is unchanged when conditions
  match.
- Error status and citation observability are explicitly separate dimensions;
  failed and unobserved runs may appear in both counts.

### Fixed

- Detect provider response bodies exceeding the 16 MiB limit instead of passing
  truncated JSON to adapters.
- Correct trend denominators when failed and citation-unknown runs share a bucket.
- Use `int64` for rate-rounding arithmetic to match the proof model's integer
  range.

## [0.2.0] - 2026-11-28

### Added

- **Perplexity Agent API provider** (`perplexity`, `agent/v1+web_search`). It
  sends `POST {base_url}/agent` with the server-side `web_search` tool and
  records the `search_results` entries together with any `url_citation`
  annotations, counting each URL once. The published web-search documentation
  names `search_results` as the source of truth for citations, so an answer with
  an empty `annotations` array still records the sources it used.
- **xAI Grok Responses API provider** (`grok`, `responses/v1+web_search+xai`).
  It sends `POST {base_url}/responses` with `web_search` and records only
  `url_citation` annotations that carry a non-empty span in the answer. The
  top-level `citations` list (and an annotation with a `0..0` span) is the set of
  sources the search saw, not an attribution, and is not counted.
- `[providers.perplexity]` and `[providers.grok]` configuration blocks,
  `PERPLEXITY_API_KEY` / `XAI_API_KEY` defaults, `aicm init` output and
  `--provider perplexity|grok` support.
- Adapter fixtures and `httptest` tests for cited / not cited / error / empty /
  no-metadata / unpositioned shapes, plus one CLI end-to-end test per provider.
- One live single-question observation per new provider, recorded in
  `providers.LiveObservation`: Perplexity `openai/gpt-5.6-sol` and Grok
  `grok-4.7`, both on 2026-11-28.

### Changed

- Provider docs, architecture, CLI reference, README (English and Japanese) and
  the example configuration list the two new surfaces.
- `aicm version` reports the live observation for every supported provider.

## [0.1.3] - 2026-11-16

### Fixed

- The database-directory error no longer names the directory twice.

### Documentation

- Installation paths, a smallest question-file example, the project philosophy
  and the owner's debug-verification runbook.

## [0.1.2] - 2026-11-16

### Added

- `--store hash-only` / `store_answer_body = false`, for a database that is
  committed without answer bodies.
- `make check`, mirroring the CI gate (gofmt, vet, build, test, race, lint,
  govulncheck).

### Fixed

- The report language follows the site language instead of always writing
  English, and the Japanese report typo is fixed.
- `aicm version` states which providers were observed live.
- Integrity checks are pinned to broken rows.

### Documentation

- Three installation paths for the release archives.

## [0.1.1] - 2026-11-15

### Fixed

- Gemini grounding redirects record the site named in the chunk, not the
  redirect URL, so an own citation is no longer hidden behind a Google host.

## [0.1.0] - 2026-11-15

### Added

- `aicm`, a Go CLI for measuring AI answer citations: questions, run, report,
  compare, trends, export and verify.
- OpenAI Responses, Gemini `generateContent` and Anthropic Messages adapters,
  each with its server-side web search tool.

### Changed

- The cost and budget feature was removed. The tool records the usage the
  provider reports but does not price a call.

### Fixed

- Brand terms match on word boundaries rather than by length.

[0.3.0]: https://github.com/routeflags/ai-citation-monitor/releases/tag/v0.3.0
[0.2.0]: https://github.com/routeflags/ai-citation-monitor/releases/tag/v0.2.0
[0.1.3]: https://github.com/routeflags/ai-citation-monitor/releases/tag/v0.1.3
[0.1.2]: https://github.com/routeflags/ai-citation-monitor/releases/tag/v0.1.2
[0.1.1]: https://github.com/routeflags/ai-citation-monitor/releases/tag/v0.1.1
[0.1.0]: https://github.com/routeflags/ai-citation-monitor/releases/tag/v0.1.0
