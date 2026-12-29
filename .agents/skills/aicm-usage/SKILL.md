---
name: aicm-usage
description: Use AI Citation Monitor to plan, run, and interpret sample-based AI citation measurements. Use when an agent is asked to configure aicm, manage question sets, collect provider answers, or inspect reports and evidence.
---

# Use AI Citation Monitor

Use `aicm` as a sample-based measurement tool, not as a source of general AI search rankings. Follow the repository's [CLI reference](../../../docs/cli-reference.md), [metrics definitions](../../../docs/metrics.md), [provider notes](../../../docs/providers.md), and [configuration example](../../../examples/config.toml) when details matter.

## Before changing or measuring anything

1. Inspect the available command and version with `aicm --help` and `aicm version`. Do not assume a model name or provider capability; consult the provider's current documentation or ask the user to choose a supported model.
2. Confirm the intended site, own domain, language/market, brand terms, competitor domains, question set, database path, and report destination from user-provided or project-owned sources. Treat `examples/` as samples, not production inputs. Do not invent business facts.
3. Do not overwrite an existing `aicm.toml`, database, question set, or report. Inspect first and ask before replacing or initializing project data.
4. Keep API keys out of config files, command history, logs, issues, and Git. Configuration stores only environment-variable names. Never print or request the secret value in chat; if a key is missing, tell the user which provider variable they need to supply. `aicm` resolves a key from the process environment first, then `.env` in the current directory (never a parent); `--no-dotenv` / `AICM_NO_DOTENV=1` disables the file. `aicm init` asks for keys with hidden input and writes only the entered values to a new `.env` with 0600 (existing modes are preserved and warned about); an existing `.env` needs `--dotenv-append` or `--dotenv-replace`, and a tracked or symbolic-link `.env` is refused. Never echo a value while inspecting or editing `.env`.
5. Publication destinations (`[[publication_destinations]]` in `aicm.toml`) are candidate venues, not competitors. Report rates are observational: one answer can cite several destinations, so rates do not sum to 100%, and publishing there is not shown to cause citations. Never merge `x.com` / `twitter.com` / `t.co` without listing them explicitly; raw citation URLs and hosts stay as evidence.
6. A live run sends prompts and site/business context to a third-party provider and may incur charges. **Never make live provider calls unless the user has explicitly authorized the specific provider/model, question scope, and run.** A configured key or a previous approval is not authorization for a new run.

## Setup through init

`aicm init` writes the initial configuration through the database project row. In a terminal it also asks for the first questions (text and category), writes `questions.yml`, and imports it, so `aicm questions list` and a dry-run with a chosen provider/model (`aicm run --provider PROVIDER --model MODEL --dry-run`) work immediately. The prompts show a fictional Wiki as `(e.g. ...)` and the current/default value in `[...]`; an example is never a default and is saved only if the user types it. The flow is local: it needs no provider key and makes no network call.

For automation, pass the site flags and make the question half explicit: `--questions-file questions.yml` imports an existing YAML set, or `--no-questions` skips it. With neither, init skips questions and never invents sample questions. Both an existing configuration (`--force`) and an existing generated question file (`--force-questions`) require explicit opt-in before replacement; a generated path that is the configuration or database is rejected, and a changed replacement bumps `set_version` (or use `--set-version`). Re-importing upserts questions: questions already stored but absent from the new set stay active, and init warns about them. When replacing a set, `aicm questions import --prune` deactivates the missing questions (rows and past runs stay), and `questions deactivate <id>` / `activate <id>` change one at a time. `questions list --all` shows inactive questions.

## Safe measurement workflow

1. Review the question set and confirm that edits to question text also update its `version` or `set_version`; changing wording changes the measurement identity.
2. Validate before importing or running:

   ```sh
   aicm questions import --file questions.yml --check --strict
   ```

   `--check` writes nothing. Use `--dry-run` on import if you need to inspect the proposed write; do not persist a question-set change without user approval.
3. Plan the exact run without network access or credentials:

   ```sh
   aicm run --provider openai --model MODEL --stage smoke --repeat 1 --dry-run
   ```

   Replace `MODEL` only with a user-selected or verified supported model. Review the target, planned calls, conditions, and storage mode. If the planned calls or storage differ from the user's authorization, stop and ask. `--stage` is a recorded label, not a question filter: use `--question-id Q01,Q02` (comma separated or repeated) to plan specific active questions, and `--limit` applies after that selection. Unknown or inactive ids exit 2.
4. Only after explicit authorization, run the approved scope. Keep the provider, model, stage, repeat count, and session deliberate. Prefer a small smoke run first; use `--limit` when the user has asked for a subset. `--yes` bypasses the interactive confirmation only; it does not grant authorization.
5. Inspect the result, then verify recorded evidence:

   ```sh
   aicm report --period 30d
   aicm verify
   ```

   Use `aicm compare` or `aicm trends` only with comparable measurement conditions. Keep provider/model/stage consistent when evaluating changes. When one stage carries more than one question set (the set was updated and the stage reused), narrow to one set with `aicm report --question-set-version VERSION` or `--question-set-sha256 HASH` (`compare` and `trends` take the same flags); the twelve-character hash a report name prints is enough.

## Data, retries, and interpretation

- Full storage is the default and retains answer text and provider JSON (with credential redaction). If the database will be committed, shared, or otherwise must not retain response bodies, use `--store hash-only` or set `store_answer_body = false` before the run. Hash-only preserves aggregate metrics but prevents later inspection of answer text and verification of the hash against the body.
- Runs are resumable: the same recorded conditions and session are skipped, including failures. Do not rerun casually. After fixing a failed call, use a new `--session` only when the user authorizes a new measurement; this creates a new measurement condition and may incur another charge.
- Keep exports and reports derived from the database. Do not overwrite existing outputs without approval. Use `aicm export --format json|jsonl|csv` when structured data is requested. Default exports omit the answer text and search queries; `aicm show --run ID` or `export --with-answer` / `--with-queries` include them explicitly (the body may be large or sensitive; `body_stored: false` means a hash-only run).
- Rates describe only the configured questions, providers, models, stages, settings, and observed runs. Always retain denominators: `n = 0` means “not measured,” not 0% visibility. Do not present samples as rankings, benchmarks, causal evidence, or guaranteed provider behavior. Mention `mixed_conditions` and other comparability warnings rather than collapsing incompatible groups.
- A recorded failure and citation observability are separate; an answer without observable citation metadata is not proof that a provider searched and rejected the site.

## Common commands

```sh
aicm init --non-interactive --site-id SITE --own-domain example.com --brand-terms "Brand" --no-questions
# or: --questions-file questions.yml (an existing YAML set)
# interactive init also asks for provider keys (hidden input) and writes .env
aicm questions import --file questions.yml --check --strict
aicm questions list
aicm run --provider openai --model MODEL --stage smoke --repeat 1 --dry-run
aicm report --period 30d
aicm compare --period 30d --baseline previous
aicm trends --interval weekly --period 90d
aicm verify
aicm export --format jsonl --out export.jsonl
aicm show --run 1
```

`init` writes configuration/database state. Confirm paths and existing files before using it. See `aicm --help` and `docs/cli-reference.md` for exact flags and exit codes.
