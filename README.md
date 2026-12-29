# AI Citation Monitor (`aicm`) — a free LLMO / GEO / AEO citation-rate measurement tool

<a href="https://www.codehype.ai/product/ai-citation-monitor?utm_source=codehype_badge" target="_blank" rel="noopener noreferrer">
  <img src="https://www.codehype.ai/badges/ai-citation-monitor.svg?variant=find-us&v=20" alt="Featured on CodeHype" width="180" height="65" loading="lazy" decoding="async" style="display:inline-block;border:0;width:100%;max-width:180px;height:auto;max-height:65px;" />
</a>

![AI Citation Monitor: the CLI title card over its own metrics — citation rate, brand mentions, competitor comparison, trends](docs/assets/hero.png)

**Measure how often AI-generated answers cite your website—reproducibly, from the command line.**

<sub>The image is an illustration; the numbers in it are not a measurement.</sub>

AI Citation Monitor is an open-source, Go-based CLI for measuring **GEO (Generative Engine Optimization)**, **AEO (Answer Engine Optimization)** and **LLMO (Large Language Model Optimization)** outcomes. It runs a versioned set of questions against search-enabled AI APIs, stores citation evidence in SQLite, and reports visibility, competitor comparisons, and changes over time.

[日本語](README.ja.md) · [Free diagnosis](https://docs.google.com/forms/d/e/1FAIpQLSdrRx7DsRy71qEi0jacw_cmLV_hH2Fd_TL22KZT7IpZzG7CDQ/viewform) · [CLI reference](docs/cli-reference.md) · [Metrics](docs/metrics.md) · [Providers](docs/providers.md)

> [!IMPORTANT]
> **These are sample-based observations, not overall AI search rankings.** Results describe the configured questions, providers, models, stages, and runs only. They do not represent every user's ChatGPT, Gemini, or Claude experience. The same disclaimer is mandatory in generated reports.

## Free LLMO diagnosis and consultation

**See how a site earns citations in AI answers, with a free LLMO diagnosis.** We measure the
site with this tool (`aicm`) and return the result — citation rates, brand mentions, and the
questions behind them. Requests for a diagnosis, and questions about designing the measurement
or reading the rates, go through the [contact form](https://docs.google.com/forms/d/e/1FAIpQLSdrRx7DsRy71qEi0jacw_cmLV_hH2Fd_TL22KZT7IpZzG7CDQ/viewform);
write the site's URL in the `内容` (details) field. Allow about a week.

Issues are public — please do not use them for a consultation or a diagnosis request.

## Why use it?

Traditional SEO analytics cannot directly tell you whether a particular AI answer cited your website. `aicm` makes that question testable and auditable:

- **Evidence-based citation tracking:** extract citations from provider response metadata, not URLs guessed from answer text.
- **Brand and question visibility:** track brand mentions, per-question citation rates, and question coverage.
- **Competitor comparisons:** measure competing domains under the same test conditions.
- **Historical trends:** compare periods and display daily, weekly, or monthly changes.
- **Reproducibility:** preserve question versions, model and API conditions, timestamps, answer hashes, and—when enabled—raw responses.
- **Automation-friendly CLI:** JSON output, stable exit codes, and CSV/JSON/JSONL exports; no web UI or hosted account required.

## Installation

`aicm` is one static binary — no C compiler, no runtime dependency — for macOS
and Linux on amd64 and arm64, and for Windows on amd64.

### Homebrew

```bash
brew install routeflags/tap/aicm
```

The formula lives in [routeflags/homebrew-tap](https://github.com/routeflags/homebrew-tap) and installs the published prebuilt archive for macOS (amd64, arm64) or Linux (amd64, arm64). It does not build from source and publishes no bottles. To install by the short name, tap first and trust the single formula (Homebrew 6 requires trust for a non-official tap):

```bash
brew tap routeflags/tap
brew trust --formula routeflags/tap/aicm
brew install aicm
```

Windows is not covered by the formula.

### Prebuilt binary

Download the archive for your platform from the [latest release](https://github.com/routeflags/ai-citation-monitor/releases/latest), together with the `checksums.txt` published beside it:

| Platform | Archive |
|---|---|
| macOS, Apple silicon | `ai-citation-monitor_<version>_darwin_arm64.tar.gz` |
| macOS, Intel | `ai-citation-monitor_<version>_darwin_amd64.tar.gz` |
| Linux, x86-64 | `ai-citation-monitor_<version>_linux_amd64.tar.gz` |
| Linux, arm64 | `ai-citation-monitor_<version>_linux_arm64.tar.gz` |
| Windows, x86-64 | `ai-citation-monitor_<version>_windows_amd64.zip` |

Check the archive against the published checksum before running it:

```bash
VERSION=0.4.0                                       # the release you downloaded
ARCHIVE=ai-citation-monitor_${VERSION}_darwin_arm64.tar.gz   # your platform

grep "$ARCHIVE" checksums.txt | shasum -a 256 -c -  # Linux: ... | sha256sum -c -
tar xzf "$ARCHIVE"
mkdir -p ~/.local/bin && install -m 0755 aicm ~/.local/bin/aicm   # or: sudo install -m 0755 aicm /usr/local/bin/aicm
aicm version
```

The archive has no directory level: it holds `aicm`, `LICENSE`, the READMEs, `docs/` and `examples/`. On Windows, compare `(Get-FileHash .\ai-citation-monitor_0.4.0_windows_amd64.zip -Algorithm SHA256).Hash` with the line in `checksums.txt`, expand the `.zip`, and put the folder on your `PATH`.

### With Go

Go **1.27.5 or newer** (per `go.mod`):

```bash
go install github.com/routeflags/ai-citation-monitor/cmd/aicm@latest
```

`go install` writes to `$(go env GOBIN)`, or to `$(go env GOPATH)/bin` when `GOBIN` is unset; that directory has to be on your `PATH`.

### From source

```bash
git clone https://github.com/routeflags/ai-citation-monitor
cd ai-citation-monitor
make aicm     # ./aicm, stamped with the git version (`go build -o aicm ./cmd/aicm` also works)
make check    # gofmt, vet, build, test, race, lint, govulncheck — what CI runs
```

There is no apt/dnf, Scoop or container package yet; pick one of the ways above.

## Demo

A recorded walkthrough of the whole path: `aicm init` (configuration and the first question set), a dry run, one live run, and the report. The live run made **two calls** to OpenAI, and the recording uses the fictional domain `example-wiki.test`, so every citation rate in it is zero by construction. It shows what an unmeasured site looks like; it is not a benchmark.

![aicm end-to-end demo: init, a live run, and the report](docs/assets/aicm-demo-full.gif)

[MP4](docs/assets/aicm-demo-full.mp4) · [VHS tape](docs/assets/aicm-demo-full.tape) (re-record it with `vhs docs/assets/aicm-demo-full.tape`)

## Quick start

### 1. Create a project and the first questions

Run `aicm init` interactively to create `aicm.toml`, the database project row and
the first question set in one pass:

```bash
aicm init
```

The prompts use a fictional Wiki as an example (`site_id (e.g. example-wiki)`,
`own_domain (e.g. wiki.example.org)`). Values marked `(e.g. ...)` are
illustrations, not defaults; pressing Enter keeps the value in `[...]`. Enter the
first question texts and categories, and init writes `questions.yml`, imports it,
and prints the next steps. Afterwards `aicm questions list` and a dry-run with a
chosen provider/model (`aicm run --provider openai --model MODEL --dry-run`) work
immediately. Init never calls a provider and never generates question text.

For automation, pass the values as flags. This path never invents sample
questions: give it an existing set with `--questions-file`, or skip the question
set explicitly with `--no-questions`:

```bash
aicm init --non-interactive \
  --site-id example-shop \
  --own-domain example.shop \
  --brand-terms "Example" \
  --questions-file examples/questions.yml

# or skip now and import later:
# aicm init --non-interactive ... --no-questions
# aicm questions import --file examples/questions.yml
```

`init` refuses to overwrite an existing `aicm.toml` without `--force` and an
existing generated `questions.yml` without `--force-questions`. Use
`--questions-out FILE` to write the generated set elsewhere; the path must end
in `.yml`/`.yaml` and cannot be the configuration file or the database. Replacing
a changed set bumps its numeric `set_version` (`1.0.0` -> `1.0.1`);
`--set-version` sets it explicitly.

The example question set uses `site_id: example-shop`. For a real project, replace the sample domain, brand terms, and questions with your own and keep their versions stable between comparisons.

### The question file

A question set is a small YAML file. The minimum that works:

```yaml
set_version: "1.0.0"
site_id: example-shop
own_domain: example.shop
market: ja-JP
language: ja

brand_terms:
  - Example
competitors: []

questions:
  - { id: Q01, text: "What is Example?", category: definition }
  - { id: Q02, text: "How does Example compare with Rival?", category: comparison }

stages:
  smoke:
    runs_per_question: 1
    question_ids: [Q01]
  initial:
    runs_per_question: 3
    question_ids: [Q01, Q02]
```

`aicm init` writes a set in this shape from the answers you confirm: `set_version:
1.0.0`, a `smoke` stage with 1 run per question, and an `initial` stage with 3
runs per question. Both stages contain every question you entered. Replacing the
set later upserts questions; questions already stored but absent from the new
set stay active, and init warns about them (`aicm run` still plans them).
`aicm questions import --prune` deactivates the missing questions without deleting
them (past runs still reference them); `aicm questions deactivate <id>` /
`activate <id>` and `aicm questions list --all` manage the active flag.

`aicm questions import --file questions.yml --check` validates the file and writes nothing: the stage nesting (`smoke` ⊆ `initial` ⊆ `regular` when present), `runs_per_question` (1–5), and the round-trip count per stage. Drop `--check` to store the set; `aicm questions list` shows what is stored.

- `set_version` is the identity of the set. Change it in the same edit that changes a question text, or a later comparison reads as a change in citations when only the wording moved.
- `category` is one of `definition`, `comparison`, `regulation`, `effect`, `safety`, `usage`, `purchase`, `list`, `identification`, `dosage`.
- `competitors: []` is allowed. The import warns (`I042`) that the share table will show own / other only.

### Publication destinations

To compare candidate publishing venues (note.com, X, ...), list them in
`aicm.toml`. They are aggregation rules, separate from competitors:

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

Keep all top-level `key = value` lines before these blocks; a TOML array of
tables changes the current table.

Hosts are matched with their subdomains, so `www.note.com` belongs to `note.com`.
Different registrable domains are never merged automatically: `x.com`,
`twitter.com` and `t.co` are one destination only when listed together. The
report shows, per provider × model × stage and per question, cited answers /
judgeable answers, citation counts, and a citation share. One answer can cite
several destinations, so the rates do not sum to 100%. This is a sample
observation, not evidence that publishing on a venue causes citations. Raw
citation URLs and hosts remain unchanged in the database and export.

### 2. Preview the calls before spending money

```bash
aicm run --provider openai --model YOUR_SUPPORTED_MODEL \
  --stage smoke --repeat 1 --dry-run
```

`--dry-run` does not call a provider or require an API key. The tool does not calculate a monetary quote; check provider pricing separately. `--stage` is a recorded label, not a question filter: use `--question-id Q01,Q02` to plan specific active questions (and `--limit` applies after that selection).

### 3. Run a measurement

```bash
# If you did not enter a key during aicm init:
export OPENAI_API_KEY="your-api-key"

aicm run --provider openai --model YOUR_SUPPORTED_MODEL \
  --stage smoke --repeat 1 --yes
```

Models must be specified with `--model` or in `aicm.toml`; the tool does not guess a model. **A real run calls a paid third-party API.** Start with a small question set and `--limit` if needed. Keep API keys out of configuration files and version control.

### Credentials: process environment or `.env`

`aicm init` asks for each provider key with hidden input (Enter skips) and writes
the entered values to a new `.env` with `0600`, never to `aicm.toml` (an existing
file keeps its mode and is warned about when other-readable). An existing
`.env` is left alone unless you pass `--dotenv-append` (update keys and append
new ones) or `--dotenv-replace`. A `.env` tracked by Git or a symbolic link is
refused, and `.env` is added to `.gitignore`.

When a provider key is needed, `aicm` resolves it in this order:

1. the process environment;
2. `.env` in the current directory (it never searches a parent directory).

`--no-dotenv` or `AICM_NO_DOTENV=1` disables the file (and makes `init` skip key
prompts/writes). The syntax is `KEY=VALUE`
and full-line `#` comments, with an optional `export ` prefix. Matching quotes
around a value are removed; there is no variable expansion or command execution;
duplicate keys keep the last value; malformed lines are skipped and reported by
line number only. Values are never printed, stored in reports, or included in
errors. A `.env` readable by other users produces a warning, but aicm does not
change its mode.

### 4. Inspect the results

```bash
aicm report --period 30d
aicm compare --period 30d --baseline previous
aicm trends --interval weekly --period 90d
aicm verify
```

Reports are written to the configured report directory (default `reports/`). For CSV or JSON data use `aicm export`.

## What a report looks like

A recorded report view, generated from saved data without live API calls. The figures shown are sample observations, not a benchmark.

![aicm report terminal demo](docs/assets/aicm-report.gif)

[Static report screenshot](docs/assets/aicm-report.png)

## Question design shapes what you observe

A small observation on **2026-11-28**, using Perplexity (`openai/gpt-5.6-sol`), `--store hash-only`, and the same conditions for both five-question sets, returned different citation counts:

- General-knowledge questions (for example, quantum entanglement, the aurora, and olive-oil production): own-site citations **0.0% (n=0/5)**.
- Questions needing current information (for example, Tokyo's current population, Japan's prime minister, the latest stable Go release, Japan's inflation rate, and G20 membership): own-site citations **60.0% (n=3/5)**.

The report also shows domain citation rates such as **60.0% (n=3/5)** for the own domain and **20.0% (n=1/5)** for other domains; these are figures from that exact sample, not benchmarks.

This is a single small sample, not evidence that changing a question causes more citations or that other providers and models behave the same way. A zero citation count can mean that the provider did not run web retrieval or return citation metadata; it does not necessarily mean the site was searched and rejected. Keep the question set and model fixed when comparing periods.

## Metrics

| Metric | Interpretation |
|---|---|
| **GEO citation rate** | Share of successful answers with judgeable citation metadata that cited your domain at least once |
| **Brand mention rate** | Share of successful answers containing a registered brand term |
| **AEO per-question citation rate** | Citation rate calculated separately for each question |
| **AEO question coverage** | Share of judgeable questions that cited your domain at least once |
| **Competitor citation rate** | Share of judgeable answers citing a competitor's site: the domain you registered, or one of its subdomains when subdomains are included |
| **Citation share** | A domain's share of citations in the stated group and denominator |
| **Publication destination citation rate** | Share of judgeable answers citing one configured venue; hosts are grouped explicitly and the rates are not a partition |
| **Trends** | Time-series measurements and changes in percentage points from the preceding bucket |

**Interpretation matters:** every rate reports its denominator `n`. `n = 0` means *not measured*, never 0% visibility. Failed calls or responses without citation observability are not silently treated as uncited answers, and the status of a call and the observability of its citations are separate dimensions. Rates are grouped by **provider × model × stage**; when a period puts records of different measurement conditions into one group, the report lists the fields that differ (`mixed_conditions`) instead of presenting the average as one measurement, and the report file name lists every question set it aggregated. Read one question set on its own with `aicm report --question-set-version` or `--question-set-sha256` (`compare` and `trends` take the same flags). Competitor citation rates can add up to more than 100% because an answer can cite multiple domains. Citation share counts hosts, so it is read separately from the per-site citation rate. Publication-destination rates are likewise per destination, not exclusive, and are not a causal effect of publishing there. For exact numerators and denominators, see [metrics definitions](docs/metrics.md).

## CLI commands

| Command | Purpose |
|---|---|
| `aicm init` | Initialize project configuration, SQLite storage, optionally the first question set and `.env` keys |
| `aicm questions add\|list\|import\|deactivate\|activate` | Manage and version questions |
| `aicm run` | Execute, preview, and record provider calls |
| `aicm report` | Generate a Markdown report |
| `aicm compare` | Compare periods under recorded conditions |
| `aicm trends` | Display daily, weekly, or monthly trends |
| `aicm competitors add\|list\|remove` | Manage competitor domains |
| `aicm export` | Export CSV, JSON, or JSONL (answer text and search queries only with `--with-answer` / `--with-queries`) |
| `aicm show` | Show one recorded run with its answer, search queries, citations, and usage |
| `aicm verify` | Check stored evidence and referential integrity |
| `aicm version` | Display build and provider API information |

Global `--json` mode keeps stdout machine-readable and sends diagnostics to stderr. See the [complete CLI reference](docs/cli-reference.md) for command flags, output examples, and exit codes.

## Supported providers and validation status

| Provider | Integration | Evidence level |
|---|---|---|
| OpenAI | Responses API + `web_search` | One live single-question observation on **2026-11-15**; offline fixture tests |
| Google Gemini | `generateContent` + `google_search` | One live single-question observation on **2026-11-15**; offline fixture tests |
| Anthropic Claude | Messages API + `web_search_20250305` | One live single-question observation on **2026-11-15**; offline fixture tests |
| Perplexity | Agent API + `web_search` | One live single-question observation on **2026-11-28**; offline fixture tests |
| xAI Grok | Responses API + `web_search` | One live single-question observation on **2026-11-28**; offline fixture tests |

These observations verify specific response shapes, **not universal model support or a completed production measurement**. A full live question-set study has not been performed. Tests also cover citation extraction, retry behavior, rate limits, concurrent calls, and interruption/resume behavior. See [provider details](docs/providers.md).

## Privacy, reliability, and cost

- **Local-first:** SQLite is the source of truth; no hosted backend or external database is required.
- **Evidence retention:** full mode stores answer text and provider JSON for later inspection, with credential redaction. Use `aicm run --store hash-only` or `store_answer_body = false` to omit those bodies; it preserves aggregate metrics but limits later reinspection. Default exports carry only the answer hash; `aicm show --run <id>` or `aicm export --with-answer` / `--with-queries` include the stored answer text and search queries explicitly.
- **Resumable:** previously recorded question/provider/model/repeat/stage/session conditions are skipped on rerun. This includes recorded failures; use a **new `--session`** after fixing a failure if you want to retry it.
- **Free and open source:** `aicm` is free and open source (Apache-2.0). A live measurement uses your own provider API keys, and provider pricing applies.
- **Explicit spending:** interactive runs require confirmation; non-interactive real runs require `--yes`. Retries at the HTTP level may still incur provider charges.
- **No ranking promises:** citation rates depend on question selection, geography/language settings, provider behavior, model versions, and the observation period.

## Scope and project documentation

Phase 1 is a **CLI-only** tool supporting OpenAI, Gemini, Anthropic,
Perplexity, and Grok. It does not include a web UI, server, or scheduler.

- [Architecture](docs/architecture.md) — code structure, data flow, storage
- [Metric definitions](docs/metrics.md) — exact calculation rules
- [Provider integrations](docs/providers.md) — response metadata and API caveats
- [CLI reference](docs/cli-reference.md) — commands, flags, error handling
- [Configuration example](examples/config.toml) and [questions example](examples/questions.yml)
- [Contributing](CONTRIBUTING.md) and [Security](SECURITY.md)
- [Changelog](CHANGELOG.md) — release notes
- [Phase 1 decisions (Japanese)](documents/decisions/)

## Support

- **Bug reports and feature requests:** open an issue with the template.
- **Security problems:** follow [SECURITY.md](SECURITY.md).

`aicm` is maintained by ROUTE FLAGS Co., Ltd. (株式会社旗指物).

## AI agent guidance

When using `aicm` to configure a project, manage question sets, run measurements, or interpret reports, AI agents should read the [aicm usage skill](.agents/skills/aicm-usage/SKILL.md) first. It covers the safe workflow, data-retention choices, interpretation limits, and the requirement to get explicit user authorization before making live provider calls that may send data or incur charges.

`aicm --help` prints the skill's source path and its stable GitHub URL, because the skill is not included in the release archives; an installed binary can open the URL.

## Philosophy

This column outlines the principles that guide how we engage with OSS. These principles are the reason we continue our day-to-day OSS activities and writing. It reframes long-unreviewed social structures as a form of technical debt. We would be glad if you take a look.

- [Engineering Blog: Society Also Has Technical Debt](https://www.thch-vape.shop/guide/column/git-log--oneline--all--society)

## Related Article

- [How to Measure AI SEO Performance: Tracking GEO/AEO Citation Rates](https://blog.routeflags.com/2026/11/16/ai-seoの効果測定方法とは？geo・aeoの引用率を可視化す/) — An in-depth guide to AI citation monitoring, published by ROUTE FLAGS Co., Ltd. (Japanese).

## License

Apache License 2.0. See [LICENSE](LICENSE).
