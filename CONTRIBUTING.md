# Contributing

Thanks for taking a look. This is a measurement tool: the numbers it prints are
only worth something if the way they are produced stays honest and reproducible.
Changes are judged against that first.

## Before you start

- **Bug reports and questions about how aicm counts**: open an issue with the
  template. For a wrong number, include the database row (or the exported JSONL
  line) that produced it, plus the command you ran. For the free LLMO diagnosis
  or a consultation, use the [contact form](https://docs.google.com/forms/d/e/1FAIpQLSdrRx7DsRy71qEi0jacw_cmLV_hH2Fd_TL22KZT7IpZzG7CDQ/viewform).
- **Security problems**: do not open an issue. Follow [SECURITY.md](SECURITY.md).

## Setting up

```bash
git clone https://github.com/routeflags/ai-citation-monitor
cd ai-citation-monitor
go build ./...
go test ./...
```

Requirements: Go (the version in `go.mod`), no C compiler (SQLite is CGO-free).

## What a change must keep true

These are invariants, not preferences. Each one has a test; if you change the
behaviour, change the test in the same commit and say why.

1. **Rates always carry `n`.** `n = 0` prints “— (not measured)”, never `0.0%`. A
   failure or an answer without citation metadata is counted, then excluded from
   the denominator; it is never treated as “no citation”.
2. **No totals across provider, model or stage.** A rate divides inside one
   group. If you need a new grouping, add it to the group key and to the report
   header; do not sum across the existing groups.
3. **Measurements are append-only.** `runs`, `responses`, `citations`, `mentions`
   and `usage_records` are only ever inserted. Re-running a plan skips calls that
   are already recorded.
4. **Citations come from provider metadata only.** A URL that appears in the
   answer text is not a citation. Absent metadata is `unknown`, not zero.
5. **A failed call is still recorded**, with its error, and stays out of the
   denominators.
6. **No credential value is stored, logged or written to the database.** The
   configuration names environment variables; adapters redact anything that looks
   like the key from errors and from the stored raw JSON.
7. **The tool has no cost feature.** It does not price a call, and there is no
   budget stop (see D11 in `documents/decisions/`).

## Tests

```bash
gofmt -l .          # must print nothing
go build ./...
go vet ./...
go test ./...         # no network, no credential, no API key
go test -race ./...   # on Linux
```

`make check` runs the same list (plus `golangci-lint` and `govulncheck`) in one
command; `make tools` installs the pinned versions of both.

`make proof` checks the arithmetic of the report against the Lean proofs in `proofs/`,
and checks that the model and `NewRate` reproduce the same `proofs/rate-vectors.csv`.
It needs Lean 4, installed once with elan
(`curl -sSf https://elan.lean-lang.org/elan-init.sh | sh -s -- -y`).
`proofs/lean-toolchain` pins the version. The tool, the test suite and the release build
never need it, so `proof` is not part of `make check`.

- No test may call a real provider. Adapters are tested with `httptest` and
  fixtures that copy the shape of captured responses.
- If you add a provider, add fixtures for: cited, not cited, provider error, empty
  answer, and a response without citation metadata.
- A timestamp in a record comes from the injected clock (`App.Now`), never from a
  `time.Now` call inside an adapter. A test pins a date; a stray wall-clock read
  makes it start failing on a later day instead of the day the bug landed.
- The exported surface (`export --format json|csv|jsonl`) is part of the contract;
  changing a column is a breaking change and needs a decision record entry.

## Code layout

See [docs/architecture.md](docs/architecture.md). Two rules keep it coherent:

- Provider-specific JSON never leaves `internal/providers/<name>`.
- Every rate is defined in `internal/analysis` only. Nothing else divides.

## Commits and pull requests

- Small commits, imperative subject (`fix(domain): ...`, `docs: ...`), and a body
  that says why. Say what is unverified when something is.
- One behaviour change per PR. Update the docs that state the behaviour, and the
  decision record when a product rule changes.
- Do not commit a database (`*.db`), recorded answers, cassettes or `.env`. They
  are in `.gitignore`; keep them there.
- If a change alters an invariant above, call it out in the PR description so it
  can be reviewed as a decision, not as a detail.

## Documentation language

- `README.md`, `docs/`, CLI help, error messages and code comments: **English**.
- `README.ja.md` is a translation and must be updated in the same commit.
- `documents/` (decision record, plan, the original instruction) stays in
  Japanese.

- `.github/workflows/homebrew-acceptance.yml` taps, trusts, installs and tests the
  published Homebrew formula. It runs weekly and on demand (`gh workflow run
  "Homebrew acceptance"`), never on a push: the tap changes independently of this
  repository, and a pull request must not execute a third-party tap.
