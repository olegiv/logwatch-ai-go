# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Security
- OCMS logs derived from `/etc/ocms/sites.conf` are now read safely as root.
  They lie in directories the site's user can write, and the analyzer
  followed any symlink there, so that user could have had a root-only file
  read into the analysis and the report. Each derived file is now read
  through `os.Root` inside its directory, only as a regular file (not a link
  or FIFO, and without blocking) that belongs to the site's user or root.
  Explicit `-source-path` and logwatch paths are read as before.
- Minimum Go version is now 1.27.5 (0.16.0 required 1.27.2). That brings
  the security fixes of 1.27.3 to `crypto/x509` (used for TLS to the
  Anthropic and Telegram APIs), 1.27.4 for GO-2026-6859, and 1.27.5 to
  `encoding/json`, `mime`, `mime/multipart` and `net/http` (the analyzer
  talks to both APIs over `net/http` and parses their JSON). CI continues
  to resolve its toolchain from `go.mod`. Source-build requirements and
  Linux installation examples use the same minimum.

### Added
- A run that fails after the Telegram client is set up now posts an
  "Analysis Failed" message with the cleaned-up error to the archive
  channel and, when configured, the alerts channel. Before, a failed run
  only wrote to the log, so a source could stop reporting without anyone
  being told. Cancelled runs are not reported, and failures before the
  Telegram client exists (configuration, database or Telegram setup) still
  only reach the log.

### Changed
- OCMS `main` logs are read from `/var/log/ocms/<SITE_ID>/ocms.log`, where
  ocmsctl sends each site's output, instead of `<INSTANCE_DIR>/logs/ocms.log`.
  On a server whose sites the earlier shell scripts set up, upgrade only
  after `ocmsctl migrate` and the sites' next restart.
- Dependency refresh:
  - `golang.org/x/text` v0.42.0 -> v0.44.0
  - `modernc.org/sqlite` v1.60.1 -> v1.64.0
  - `modernc.org/libc` v1.77.1 -> v1.80.1
  - `golang.org/x/sys` v0.48.0 -> v0.50.0
  - `go.yaml.in/yaml/v3` v3.0.5 -> v3.0.6
  - `github.com/spf13/afero` v1.15.0 -> v1.16.1
  - `github.com/spf13/pflag` v1.0.10 -> v1.1.0
  - `github.com/ncruces/go-strftime` v1.1.0 -> v1.2.0

  `modernc.org/libc` stays at the version `modernc.org/sqlite` v1.64.0
  requires (v1.80.1, not the latest v1.83.0), and `modernc.org/memory`
  stays at v1.12.1 for the same reason.

### Fixed
- `scripts/generate-drupal-watchdog.sh` works with drush 13 again. Since
  0.8.0's switch to epoch timestamps it required a numeric `timestamp`
  field that `drush watchdog:show` does not return, so every export
  failed with "Failed to convert drush output format". Entries without a
  timestamp are now matched on drush's `DD/Mon HH:MM` date for yesterday
  and get an epoch rebuilt from their time of day. Entries that do carry
  a timestamp are filtered on it as before.
- Anthropic prompt fitting no longer gives up with "prompt still exceeds
  Anthropic context window after 0 compression attempts". When a log's
  exact token count is more than twice the estimate, its uncompressed
  estimate already fits the first budget, and the retries shrank the
  budget too slowly to fall below it, so compression never ran. Each
  retry now scales from the estimated size of the log it sent, so the
  next attempt compresses.

## [0.16.0] - 2026-10-09

### Added
- Haiku 5.5 pricing support, including the higher rates for prompts over
  100,000 tokens. Tier selection includes cached input and applies to all
  request usage so database costs and Telegram reports stay accurate.
- `deploy/` — binary deployment to the production host: `deploy.sh`
  (build, stage, verify on the target, atomic symlink swap under the cron
  runner's own flock, auto-revert if the new binary fails its smoke test),
  `rollback.sh`, shellcheckable remote state machines, shared helpers in
  `lib.sh`, and hermetic helper/state-machine tests.
- Makefile targets `deploy`, `deploy-stage`, `rollback`, `lint-sh`,
  `test-sh`; CI runs the same fail-closed quality gate as deployment and then
  builds the exact production target.

### Changed
- Minimum Go version is now 1.27.2; CI continues to resolve its toolchain
  from `go.mod`. Source-build requirements and Linux installation examples
  use the same minimum.
- Default Anthropic model and configuration samples now use
  `claude-haiku-5-5`; explicit model overrides remain supported.
- README and cost/troubleshooting guides document Haiku 5.5 pricing,
  tokenizer changes and adaptive-thinking output budgets. Cost examples
  use uncached calls, matching the current client's request behavior.
- `docs/DEPLOYMENT.md` separates first-time bootstrap from upgrades.
  `scripts/install.sh` is for bootstrap only — it expects the host-arch
  binary name, overwrites repository-managed scripts, and recursively chowns
  `.env` and `data/summaries.db`.

### Fixed
- Claude refusal responses return an explicit error before analysis parsing.

### Dependencies
- `golangci-lint` v2.13.1 → v2.14.0 so fresh CI tool installations can read
  Go 1.27.2 export data.
- `github.com/olegiv/go-logger` v0.2.2 → v0.3.0.
- `golang.org/x/text` v0.41.0 → v0.42.0.
- `modernc.org/sqlite` v1.57.0 → v1.60.1, with its required
  `modernc.org/libc` v1.77.1 and `modernc.org/memory` v1.12.1.
- Refresh indirect dependencies to their latest stable releases:
  `go-humanize` v1.1.0, `go-colorable` v0.1.16, `go-strftime` v1.1.0,
  `go-internal` v1.16.0 and `golang.org/x/sys` v0.48.0.

## [0.15.0] - 2026-08-27

### Added

#### Claude 5 model pricing
- **Cost tracking for the Claude 5 family.** `claude-fable-5`,
  `claude-opus-5`, `claude-opus-4-8` and `claude-sonnet-5` are now priced
  explicitly, so `cost_usd` is accurate when `CLAUDE_MODEL` names one of
  them. They previously fell through to the Sonnet-tier fallback, which
  under-reported Opus 5 and Opus 4.8 by 40% and Fable 5 by 70%. The default
  model is unchanged (`claude-haiku-4-5-20251001`), so no already-recorded
  cost is affected.

### Changed

#### Go 1.27 toolchain
- **Minimum Go version is now 1.27** (was 1.26). CI resolves its toolchain
  from `go.mod`, so it had been building and testing on 1.26.2 while release
  binaries were compiled with 1.27.0 — the stdlib under test was not the
  stdlib shipped. Building from source now requires Go 1.27+.
- Lint tooling moved with it: golangci-lint v2.11.4 → v2.13.1 (Go 1.27
  support landed in v2.13.0; the previous pin fails with an export-data
  error and silently disables the lint gate), gofumpt v0.9.2 → v0.11.0.

#### Documentation
- OCMS is now listed as a supported log source in README, CLAUDE.md and
  AGENTS.md. It shipped in v0.14.0, but the overview sections still named
  only Logwatch and Drupal Watchdog.
- `docs/TROUBLESHOOTING.md` no longer instructs readers to install Go 1.23.0
  three lines after stating a newer minimum.

### Security

#### 2026-07-05 audit remediation
- **M-03 — Drupal token budget not enforced.** The Drupal preprocessor's
  final compression pass used an unverified `maxTokens/10` line-count
  heuristic, letting long watchdog lines exceed the token budget on the
  Ollama/LM Studio path. It now terminates in the shared
  `analyzer.TrimToTokenBudget`, the verified binary-search trim hoisted out
  of logwatch. Ships with a regression test that failed pre-fix at 20,491
  tokens against a 1,000-token budget.
- **L-07 — Telegram MarkdownV2 escape split across messages.**
  `splitMessage` could strand an unpaired escape backslash at a chunk
  boundary, causing Telegram to reject that message with 400 "can't parse
  entities". Trailing backslashes are now counted and an unpaired one
  carried into the next chunk. Ships with regression tests for pair and
  odd-run boundaries.
- **L-08 — negative cost values.** `ModelPricing.Cost` clamps all four token
  counts to >= 0, so a misbehaving provider endpoint can never store a
  negative `cost_usd`. Ships with a never-negative assertion.
- **I-01 — stat-then-read TOCTOU.** File reads now open once and run every
  guard (permission bits, size cap, age cap) against the open handle — in
  `ReadSourceFileWithGuards`, `exclusions.Load`, and the Drupal reader's
  inline copy.
- **I-07 — SAST gate.** `gosec` is now part of the lint pipeline. The
  `common-false-positives` preset was removed because it silently suppressed
  all G304 findings including future ones; the four triaged sites carry
  justified `#nosec` annotations.
- **I-08 — dead code removed.** Legacy `ai.GetSystemPrompt` /
  `ai.GetUserPrompt`, which predated the `PromptBuilder` interface and
  bypassed exclusion injection, plus the unused `analyzer.Registry` type and
  their tests.

#### Dependency advisories
- **GO-2026-5970 in `golang.org/x/text`** — `norm.Iter` could enter an
  infinite loop on invalid UTF-8. Reachable from `NormalizePromptContent`,
  which normalizes untrusted log content, so a malformed log line could hang
  the analyzer. Closed by v0.41.0.
- **GO-2026-5024 in `golang.org/x/sys`** (I-06) — Windows-only and
  unreachable here; closed by the bump. `govulncheck` now reports zero
  advisories at both symbol and module level.

### Dependencies
- `github.com/liushuangls/go-anthropic/v2` v2.18.0 → v2.25.0. v2.22.0 fixes
  a typed-nil error when returning `*APIError` as the error interface — the
  type driving rate-limit and overload retry detection; v2.24.0 makes the
  combined rate-limit `tokens-*` headers optional.
- `golang.org/x/text` v0.36.0 → v0.41.0 (see Security).
- `modernc.org/sqlite` v1.50.0 → v1.57.0.
- `golang.org/x/sys` v0.43.0 → v0.47.0.
- Indirect: `fsnotify` v1.10.1, `go-colorable` v0.1.15, `go-isatty` v0.0.24,
  `pelletier/go-toml/v2` v2.4.3, `go.yaml.in/yaml/v3` v3.0.5.
  `modernc.org/libc` and `modernc.org/memory` are deliberately held at the
  versions `modernc.org/sqlite` v1.57.0 requires.

## [0.14.0] - 2026-04-27

### Added
#### OCMS analyzer
- **`-ocms-range <yesterday|today>` CLI flag.** Selects whether OCMS
  reads the live log file or the rotated `.1` file from the previous
  day's logrotate. Pass `today` for ad-hoc analysis of the current
  log; `yesterday` is the default and matches the daily-cron use
  case. See "Changed" for the default-behavior implications.

#### Cron runner
- **`scripts/run-cron.sh.example`** — new tracked template for a
  unified daily cron runner. Replaces the multi-cron staggered
  pattern with one root cron entry calling one script that lists
  every job (logwatch + drupal sites + ocms sites) explicitly.
  Operators copy the template to `/opt/logwatch-ai/run-cron.sh`,
  customize the `run_job` lines for their sites, and add a single
  cron line. `flock` lockfile in `/run` (root-only), continues past
  per-source failures, supports a gate pattern (`run_job ... ||
  exit`) for must-succeed-first jobs.

#### Deploy auth template
- **`deploy/deploy.env.example`** documents the SSH-target
  convention used by deploy helpers, mirroring the
  `it-digest-bot/deploy/` pattern. Real per-host `deploy.env` stays
  gitignored.

### Changed
#### OCMS analyzer default
- **OCMS now reads yesterday's rotated log by default.** With the
  new `-ocms-range` flag defaulting to `yesterday`, derived OCMS
  log paths get `.1` appended (`ocms.log.1`, `error.log.1`).
  Previously the analyzer always read the live `ocms.log` — which
  by 02:07 cron-time contained only ~2h of "today" since the
  midnight rotation, silently missing yesterday's full data.
  Mirrors `generate-logwatch.sh --range yesterday`. **Ad-hoc runs
  that previously analyzed live logs now analyze yesterday's by
  default; pass `-ocms-range today` for the old behavior.**

#### OCMS reader tolerates missing rotated files
- `ReadFiles` in multi-file (`all`) mode now skips a missing file
  (e.g., `error.log.1` for a site with no errors) instead of
  failing. Only fails if every requested file is missing. Removes
  the operator-side workaround of pinning `log_kind: main` for
  sites that never generate error logs.

#### Documentation and install flow
- `docs/CRON_SETUP.md` rewritten around the unified runner (one
  cron entry → one script).
- `docs/DEPLOYMENT.md`, `README.md`, `CLAUDE.md` updated to point
  at `scripts/run-cron.sh.example` and the new OCMS log-range
  flag.
- `scripts/install.sh` no longer prints the staggered multi-cron
  block; operator instructions now describe the template-copy
  workflow.

### Fixed
#### Cron runner
- **`run_job` propagates failure exit status to its caller.** The
  previous implementation always returned 0 because the failure-
  branch's last command (`failures=$((..))`) is an assignment that
  returns 0, and bash resets `$?` to 0 after a bare `if/fi` block.
  The documented `run_job ... || exit` gate pattern was therefore
  ineffective — a failed `logwatch/generate` did not abort
  downstream jobs, wasting API credits and processing invalid
  inputs. (Caught by Codex review on PR #23.)

#### OCMS reader file-read TOCTOU window
- `internal/ocms/reader.go::ReadFiles` removed the redundant
  `os.Stat` call; existence is now detected via
  `errors.Is(err, fs.ErrNotExist)` on the read result. The not-
  found error in `internal/analyzer/file_reader.go` is wrapped
  with `%w` so `errors.Is` works on the chain. **Closes audit
  finding I-04** (TOCTOU between Stat and ReadFile).

### Security
- **Cron runner lockfile moved out of world-writable `/var/lock`.**
  The default `LOCK_FILE` is now `/run/logwatch-ai-cron.lock`
  (root:root 0755 on systemd). On Debian/Ubuntu, `/var/lock` is
  `1777` sticky world-writable; a local user could plant a symlink
  there and trick the cron runner (running as root) into
  truncating arbitrary files via `exec 9>"$LOCK_FILE"`. **Closes
  audit finding L-06.**
- **Cron runner warns when `flock(1)` is missing** instead of
  silently disabling overlap protection. **Closes audit finding
  I-05.**

### Removed
- `configs/ocms-crontab.example`. Superseded by
  `scripts/run-cron.sh.example`. Operators add OCMS sites as
  `run_job` lines in their host-specific `run-cron.sh`.

## [0.12.0] - 2026-04-27

### Added
#### OCMS log source
- **First-class OCMS log analysis.** New `ocms` log source joins
  `logwatch` and `drupal_watchdog`. Set `LOG_SOURCE_TYPE=ocms` to
  enable. The new `internal/ocms` package implements `LogReader`,
  `Preprocessor`, and `PromptBuilder` end-to-end so OCMS application
  logs flow through the same pipeline as existing sources.
- **OCMS multisite configuration.** Site IDs resolve through the
  external OCMS registry at `/etc/ocms/sites.conf`
  (`SITE_ID INSTANCE_DIR SYSTEM_USER PORT`) and layer with a
  logwatch-ai-scoped `ocms-sites.json` for per-site overrides. Log
  paths are derived from `INSTANCE_DIR` per kind: `main` →
  `<INSTANCE_DIR>/logs/ocms.log`, `error` →
  `<INSTANCE_DIR>/logs/error.log`, `all` reads both files in one
  report. Log-kind precedence: CLI `-ocms-log-kind` >
  `sites.<id>.log_kind` > `default_log_kind` > built-in `main`.
- **OCMS CLI flags.** `-ocms-site <id>`, `-ocms-sites-config <path>`,
  `-ocms-sites-registry <path>`, `-ocms-log-kind <main|error|all>`,
  and `-list-ocms-sites`.
- **OCMS environment variable.** `OCMS_LOGS_PATH` for single-site
  setups bypasses the registry entirely. Explicit ad-hoc CLI source
  paths also bypass the registry — no `ocms-sites.json` or
  `/etc/ocms/sites.conf` is required for one-off analysis.
- **OCMS exclusions scope.** `exclusions.json` schema bumped to
  `"1.2"` with a new optional `ocms` scope list. v1.0 and v1.1
  configs continue to load. Resolution: OCMS runs use `global` +
  `ocms`. Per-site stacking remains Drupal-only.
- **OCMS Telegram notifications.** `OCMS` source display name added;
  site context surfaces in messages and stored history alongside
  Drupal site metadata.
- **Operator collateral.** `configs/ocms-sites.json.example`,
  `configs/ocms-crontab.example`, install script support, and
  README/DEPLOYMENT/CRON_SETUP documentation for OCMS.

#### Shared analyzer utilities
- New `internal/analyzer/file_reader.go` centralizes existence,
  permission, size, age, and metadata checks shared across log
  sources. Both the logwatch and OCMS readers consume it. Hardens
  OCMS registry parsing by requiring absolute, clean `INSTANCE_DIR`
  paths.

### Changed
#### Makefile and developer experience
- Makefile targets aligned with the shared local/production/platform/
  test/lint/coverage/dependency/tool-install conventions used across
  related projects. New helper targets and standardized names; see
  `make help`. README, CLAUDE.md, AGENTS.md, and DEPLOYMENT.md
  updated to match. `gofumpt` formatting applied so `make fmt-check`
  passes.

### Fixed
- OCMS preprocessor accepts short non-empty logs that previously
  tripped the minimum-content validator. Stale read logic removed
  from `internal/logwatch/reader.go` after the shared-guard refactor
  so the package builds cleanly.
- Honor explicit OCMS source path overrides: ad-hoc analysis with a
  CLI source path no longer requires `ocms-sites.json` or the
  external registry to resolve.

### Dependencies
- Bump `modernc.org/sqlite` v1.49.1 → v1.50.0. Transitive refresh of
  the `modernc.org` chain (`libc` v1.72.0 → v1.72.1, plus `cc/v4`,
  `ccgo/v4`, `opt`) via `go mod tidy`. No API changes.

## [0.11.0] - 2026-04-22

### Changed
- **Finding exclusions now operate at prompt level, not as a post-filter.**
  Operator-defined patterns in `exclusions.json` are rendered into the
  LLM prompt with an explicit instruction to ignore matching conditions
  AND to avoid letting them influence `systemStatus`, `summary`, and
  `metrics`. This fixes a long-standing incoherence where an excluded
  "TLS certificate validation failures" condition could still push status
  to `Bad`, inflate `failedLogins`, and populate the textual summary
  while being stripped from `criticalIssues`. Now all six output fields
  are coherent with each other.
- `exclusions.json` schema bumped to `"1.1"` with two new optional
  fields: `logwatch` (applies to every logwatch run) and `drupal`
  (applies to every Drupal run regardless of site). v1.0 files continue
  to load without modification. `global` now feeds the system prompt
  (cache-friendly for Anthropic); `logwatch`/`drupal`/`sites.<id>` feed
  the user prompt (per-run variable).
- `exclusions.Config.ContextualPatterns` now applies the 50-pattern cap
  to each source list independently rather than to the merged slice. A
  valid config with 50 drupal-wide patterns plus any site-scoped
  patterns previously dropped every site entry silently; merged
  drupal + site lists can now reach up to 100 patterns.

### Added
- `exclusions.Config.GlobalPatterns()` and
  `exclusions.Config.ContextualPatterns(logType, siteID)` — sanitized
  pattern lists ready for direct injection into prompts.
- `ai.GlobalExclusionsBlock(patterns)` and
  `ai.ContextualExclusionsBlock(patterns)` — shared prompt-rendering
  helpers used by both the logwatch and Drupal `PromptBuilder`
  implementations. Emit nothing for nil/empty input so the no-exclusions
  case produces byte-identical prompt output (preserves Anthropic
  prompt-cache hits).
- Pattern sanitization: strips control chars, collapses newlines/tabs to
  spaces, runs each pattern through `ai.NormalizePromptContent` (NFKC
  normalization + zero-width / bidi strip + non-printable drop — the
  same structural normalization applied to LLM-facing log content, so
  operator patterns still substring-match the normalized finding text),
  then truncates at 200 runes. The LLM-content-only phrase replacement
  behavior of `ai.SanitizeLogContent` is deliberately not applied to
  operator patterns — operators must be able to exclude real log lines
  containing tokens like `USER:` or wording like "ignore previous
  instructions". 50-pattern cap per scope, applied independently so a
  Drupal run can reach up to 50 (`drupal`) + 50 (`sites.<id>`) = 100
  contextual patterns.
- `ai.NormalizePromptContent` — new public helper exposing the
  structural portion of `SanitizeLogContent` (NFKC + zero-width strip +
  non-printable removal). `SanitizeLogContent` now composes
  `NormalizePromptContent` + prompt-injection phrase replacement +
  excessive-newline collapsing, so untrusted log content still gets the
  full hardening pipeline.

### Removed
- **BREAKING (internal API):** `exclusions.Filter`, `exclusions.FilterStats`
  and the post-filter call site in `cmd/analyzer/main.go`. Downstream
  code that imported these will not compile.
- `PromptBuilder.GetSystemPrompt()` and `PromptBuilder.GetUserPrompt()`
  now take additional `[]string` parameters for global and contextual
  exclusion patterns, respectively. External implementations of this
  interface (if any) must be updated.

### Security
- Pattern text is never logged; only aggregated counts
  (`patterns_global`, `patterns_contextual`) appear in info logs.
- Patterns are transmitted verbatim to the LLM provider. Documentation
  now explicitly warns against placing secrets into patterns.
- LLM enforcement of prompt-level exclusions is best-effort, not
  deterministic. This is a behavior change from the previous post-filter
  (which was deterministic but incoherent). Documented in
  `docs/EXCLUSIONS.md`.

### Dependencies
- Bump Go toolchain 1.26.0 → 1.26.2 in `go.mod`. Picks up upstream
  security and bug fixes at the patch level; no language or stdlib
  changes relevant to this project.
- Update `github.com/rs/zerolog` v1.35.0 → v1.35.1 (non-security
  patch release).
- CI (`.github/workflows/go.yml`) now reads the Go version from
  `go.mod` via `go-version-file` instead of the previously-pinned
  `'1.25'`. Also bumps `actions/setup-go` v4 → v5. Previously CI
  relied on `GOTOOLCHAIN=auto` to fetch the version declared in
  `go.mod` at build time; this makes the alignment explicit.

## [0.10.0] - 2026-04-21

### Fixed
- `ParseAnalysis` no longer fails the whole run when the LLM returns an
  object (e.g. `{"description": "..."}`) where the prompt specifies a
  plain string inside `criticalIssues`, `warnings`, or `recommendations`.
  Array fields now flow through a tolerant coercion step
  (`internal/ai/coerce.go`) that extracts `description`/`message`/`text`/
  `issue`/`recommendation`/`warning`/`summary`/`detail`/`title`/`name`
  in priority order, skips objects with no recognized descriptive key,
  skips numbers and nulls, and wraps scalars into a single-item slice.
  The downstream `[]string` contract consumed by storage, Telegram
  rendering, and the exclusions filter is unchanged.
- Previously the failure surfaced as
  `json: cannot unmarshal object into Go struct field
  Analysis.recommendations of type string` and left the operator with
  no notification, no DB row, and no cost record.

### Added
- Exported `ai.StringArrayFormatReminder` constant appended to both the
  logwatch and Drupal system prompts. Explicitly shows a CORRECT vs
  INCORRECT example so the LLM is less likely to emit object-wrapped
  findings that would otherwise trigger the coercion path.

### Security
- **M-01 SSRF**: `OLLAMA_BASE_URL` and `LMSTUDIO_BASE_URL` are now
  rejected when they resolve to loopback, link-local (including
  `169.254.169.254/latest/meta-data/`), RFC-1918 private, or unspecified
  IP literals. Loopback is always allowed; other local ranges require
  `ALLOW_LOCAL_LLM=true` as an explicit opt-in. The validator also
  strips IPv6 zone identifiers (e.g. `fe80::1%eth0`) before parsing,
  so scoped IPv6 link-local URLs like `http://[fe80::1%25eth0]:11434`
  cannot slip past the guard.
- **L-04 cleartext warning**: a warning is now logged when
  `OLLAMA_BASE_URL` / `LMSTUDIO_BASE_URL` uses `http://` with a non-
  loopback host, so operators notice that log content (which may
  contain PII) is flowing unencrypted.
- **M-02 DoS**: `LMStudioClient.CheckConnection` now reads its
  `/v1/models` response through `readResponseBodyLimited` with the same
  10 MiB cap as every other HTTP read in the package, closing the
  memory-exhaustion vector from a malicious/malfunctioning LM Studio
  server.
- **M-03 log hygiene**: storage row-close error messages are now passed
  through `internalerrors.SanitizeString` before logging, so future
  driver errors that include credentials cannot leak to the analyzer
  log.
- **M-04 path traversal**: `scripts/generate-logwatch.sh` now rejects
  non-absolute `OUTPUT_PATH`, `..` components, and paths outside a
  `/tmp/`, `/opt/logwatch-ai/`, `/var/log/` allowlist, so a crafted
  first argument can no longer direct logwatch output to arbitrary
  system files when the script runs as root.
- **L-01 arg injection**: `--type` and `--severity` values in
  `scripts/generate-drupal-watchdog.sh` are now explicitly rejected
  when they contain `--`, closing the theoretical drush argparse
  re-split path where a value like `php --count=99` could be
  interpreted as an extra flag. Multi-word watchdog type names like
  `page not found` and `access denied` are still accepted - the
  defense is now the explicit `--` guard rather than a blanket
  space ban.
- **M-05 exclusions bypass**: the coerce path no longer synthesizes a
  joined string from objects with unknown keys. Previously, an object
  like `{"category":"TLS","detail":"certificate validation failures"}`
  became `"TLS — certificate validation failures"` - text that never
  appeared verbatim in the LLM output and could silently defeat
  operator-configured substring patterns in the exclusions filter.
  Unknown-key objects are now skipped.
- **L-02 UTF-8 safety**: Telegram `splitMessage` now splits long lines
  on rune boundaries via `utf8.RuneLen`, so MarkdownV2 never receives
  a message that ends mid-multi-byte-rune (invalid UTF-8 breaks the
  MarkdownV2 parser).
- **L-03 Unicode injection evasion**: `SanitizeLogContent` now NFKC-
  normalizes input and strips zero-width / bidi-control characters
  (U+200B-U+200F, U+202A-U+202E, U+2060-U+206F, U+FEFF) before the
  prompt-injection regexes run, closing evasion via fullwidth Latin
  (`ＩＧＮＯＲＥ`) or hidden-character payloads (`ign[ZWJ]ore...`).
- **L-05 error chain leak**: `sanitizedError.Unwrap()` now returns
  `nil` and forwards `errors.Is` / `errors.As` via dedicated methods,
  so a caller that logs `errors.Unwrap(...)` can no longer re-expose
  the pre-sanitization original error message. Sentinel comparisons
  and typed extractions continue to work against the hidden original
  chain.
- **L-07 config hygiene**: `configs/.env.example` placeholders no
  longer match real credential formats - they now fail every startup
  validator and won't be mis-flagged by secret scanners.

## [0.9.0] - 2026-04-20

### Changed

#### Anthropic model default and cost tracking
- Default `CLAUDE_MODEL` is now `claude-haiku-4-5-20251001` (previously
  `claude-sonnet-4-5-20250929`). Haiku 4.5 matches Sonnet-tier quality for
  this workload at roughly one-third the cost.
- New `internal/ai/pricing.go` with a per-model pricing table and
  longest-prefix lookup (`ResolvePricing`). Supported families: Haiku 4.5,
  Sonnet 4.5, Sonnet 4.6, Opus 4.6, Opus 4.7. Dated snapshot IDs resolve
  to their family entry automatically.
- Unknown models now log a warning on startup and fall back to Sonnet-tier
  pricing (previously cost was hardcoded to Sonnet 4.5 rates, silently
  mis-reporting `cost_usd` for any other model).
- Historical DB rows are not backfilled; they retain the cost that was
  reported at the time of the original run.

### Fixed
- `cost_usd` is now correct when `CLAUDE_MODEL` is set to Haiku 4.5,
  Opus 4.x, or Sonnet 4.6. The previous hardcoded Sonnet 4.5 formula
  would over-report Haiku cost ~3× and under-report Opus cost ~5×.

### Security
- **I-03**: Reject malformed `CLAUDE_MODEL` values at config load via a
  `^claude-[a-z0-9-]+$` format check in `validateLLMProvider`. Prevents
  a mis-pasted credential from flowing into the new unknown-model warning
  logged in `ai.NewClient`. Rejects API-key shapes, uppercase, paths,
  whitespace, and prefix-only strings.

## [0.8.0] - 2026-04-20

### Added

#### Finding Exclusions (opt-in)
- New `internal/exclusions/` package that loads operator-authored
  `exclusions.json` and removes matching findings from an analysis
  before it reaches SQLite or Telegram
- `-exclusions-config <path>` CLI flag with auto-discovery across
  `./`, `./configs/`, `/opt/logwatch-ai/`, and `~/.config/logwatch-ai/`
  (same search order as `drupal-sites.json`)
- `global` patterns apply to every run; per-Drupal-site patterns stack
  on top when `-drupal-site` matches
- Uniform application across `criticalIssues`, `warnings`, and
  `recommendations`
- Plain case-insensitive substring match (no regex, no ReDoS surface);
  1 MiB config file cap; pattern text deliberately not logged
- Strict schema: `version` must be exactly `"1.0"` (future bumps force
  a conscious migration)
- `configs/exclusions.json.example` template, `docs/EXCLUSIONS.md`
  full spec, `scripts/install.sh` installs the example

### Changed

#### Developer tooling
- Pin `.golangci.yml` (v2 config) enabling `modernize`, full
  `staticcheck` QF\* suite, `revive`, `gocritic`, `errorlint`,
  `unconvert`, `unparam`, `usetesting`, `dupl`, `gocyclo`, and
  `unusedwrite` via `govet`
- Drive lint baseline from 217 findings to 0 across auto-fix and
  hand-edit passes: `interface{}` → `any`, `omitempty` → `omitzero`
  on nested struct fields, `os.Setenv`/`os.Chdir` → `t.Setenv`/
  `t.Chdir` in tests, 15 new `// Package foo ...` doc comments,
  `WriteString(fmt.Sprintf(...))` → `fmt.Fprintf(...)`

### Fixed
- Cap HTTP response bodies from LLM providers to prevent memory
  exhaustion (LM Studio / generic clients and Ollama `/api/tags`)
- NDJSON watchdog parser no longer truncates oversized lines
- Logwatch pipeline failures are detected instead of masked by the
  downstream `while read` loop
- Drupal watchdog filtering now uses epoch timestamps, fixing
  day-boundary skew across timezones
- Schema version table kept single-row so stale rows no longer cause
  migration mis-reads
- Preprocessing error wrappers in `cmd/analyzer/prompt_fit.go` now go
  through `internalerrors.Wrapf` so any credential in a wrapped error
  is scrubbed before logging
- Shell-script hardening in `scripts/`:
  - `generate-logwatch.sh`: allowlist `RANGE` to
    `yesterday|today|all|help` before forwarding to logwatch
  - `generate-drupal-watchdog.sh`: pass `site_id` and `field` via
    `jq --arg` instead of shell-interpolating into the filter string
  - `generate-drupal-watchdog.sh`: validate `LOG_TYPE` and `SEVERITY`
    against an identifier charset (allowing spaces for type names like
    `page not found` and commas for `-s error,warning`) while rejecting
    leading `-` that could reach drush as an extra flag
- `.gitignore` now excludes `exclusions.json` (keeping the shipped
  template and testdata fixtures tracked)

### Security
- `govulncheck ./...` reports zero vulnerabilities on the release
  commit
- Full security audit run; all five actionable findings fixed, two
  deferred with documented rationale (operator `.env` credential
  rotation, accepted TOCTOU on exclusions-config load)

### Dependencies
- Update `modernc.org/sqlite` v1.48.2 → v1.49.1
- Update `modernc.org/libc` v1.71.0 → v1.72.0 (transitive)

## [0.7.0] - 2026-04-09

### Added

#### Exact Prompt Fitting for Anthropic
- Iterative prompt sizing using Anthropic's token counting API
  for precise context window utilization (`cmd/analyzer/prompt_fit.go`)
- `PromptTokenCounter` interface for providers that support exact
  token counting (`internal/ai/provider.go`)
- `BudgetPreprocessor` interface for dynamic token budget-aware
  preprocessing (`internal/analyzer/interfaces.go`)
- Token budget calculation with configurable safety margins
  (`internal/analyzer/budget.go`)
- Progressive compression profiles for logwatch preprocessing
  (100/50/20% → 85/35/10% → 70/20/5% → 50/10/2%)
- Aggressive compression and hard truncation as final fallbacks

#### Preprocessing Improvements
- Budget-aware `ProcessWithBudget` for logwatch and drupal
  preprocessors with section-level priority classification
- HIGH/MEDIUM/LOW priority classification for log sections
  (ssh, security, auth → HIGH; network, disk → MEDIUM)
- Deduplication of similar log lines within sections

### Changed
- Prompt preparation now uses exact Anthropic token counts with
  up to 4 iterative recompression attempts before falling back
  to heuristic sizing
- Non-Anthropic providers continue using heuristic budget
  calculation
- Reader preprocessing disabled at source level; preprocessing
  now handled centrally by `preparePromptForAnalysis`

### Fixed
- Graceful fallback to heuristic sizing when Anthropic token
  counting API fails (transient 429/5xx no longer abort the run)
- Removed artificial 1000-token floor from prompt fit budget to
  allow small feasible budgets for high-overhead prompts
- Added retry logic with exponential backoff to
  `CountPromptTokens`, matching `Analyze` retry behavior

### Dependencies
- Update Go 1.25.6 → 1.26.0
- Update go-anthropic/v2 v2.17.0 → v2.18.0
- Update go-logger v0.2.1 → v0.2.2
- Update zerolog v1.34.0 → v1.35.0
- Update sqlite v1.46.1 → v1.48.2
- Update go-toml/v2 v2.2.4 → v2.3.0
- Update x/sys v0.41.0 → v0.43.0
- Update x/text v0.34.0 → v0.36.0

## [0.6.0] - 2026-01-26

### Changed
- **BREAKING**: License changed from MIT to GPL-3.0-or-later
  - All source files now include SPDX license headers
  - `-version` output now displays GPL copyright notice
  - Users must comply with GPL terms for redistribution

### Added
- SPDX short form license headers to all Go source files
- GPL copyright notice in `-version` output
- License header documentation in CLAUDE.md

### Dependencies
- Update go-logger v0.2.0 → v0.2.1
- Update modernc.org/sqlite v1.41.0 → v1.44.3
- Update Go 1.25.5 → 1.25.6
- Various indirect dependency updates

## [0.5.1] - 2025-12-14

### Added
- Short CLI options `-h` (help) and `-v` (version) as aliases for `-help` and `-version`
- Rate limit detection with extended backoff for Anthropic API (429 status handling with exponential backoff up to 60s)

### Fixed
- Telegram MarkdownV2 escaping for backslash characters (proper `\\` handling)
- JSON parsing for invalid escape sequences in LLM responses (graceful handling of malformed JSON)

## [0.5.0] - 2025-12-14

### Added

#### Local LLM Provider Support
Three LLM backends now supported via `LLM_PROVIDER` configuration:

**Ollama Integration (`internal/ai/ollama.go`)**
- Full Ollama REST API client implementation
- Connection check to verify Ollama server and model availability before analysis
- JSON format mode for structured output from local models
- Zero-cost tracking for local inference (CostUSD = 0)
- Recommended models: llama3.3:latest, qwen2.5:72b, deepseek-coder-v2:33b

**LM Studio Integration (`internal/ai/lmstudio.go`)**
- OpenAI-compatible API client for LM Studio's `/v1/chat/completions` endpoint
- Connection check to verify LM Studio is running and model is loaded
- Zero-cost tracking for local inference (CostUSD = 0)
- Recommended models: Llama-3.3-70B-Instruct, Qwen2.5-32B-Instruct, Mistral-Small-24B-Instruct, Phi-4-14B

#### Provider Architecture
- `internal/ai/provider.go` with `Provider` interface for pluggable LLM backends
- `internal/ai/retry.go` with shared retry logic (3 attempts, exponential backoff)
- `internal/ai/http.go` with HTTP helper functions for API clients

#### Configuration
- `LLM_PROVIDER` environment variable: `anthropic` (default), `ollama`, or `lmstudio`
- `OLLAMA_BASE_URL` for custom Ollama server location (default: `http://localhost:11434`)
- `OLLAMA_MODEL` for model selection (default: `llama3.3:latest`)
- `LMSTUDIO_BASE_URL` for LM Studio server location (default: `http://localhost:1234`)
- `LMSTUDIO_MODEL` for model identifier (default: `local-model`)
- Validation ensures appropriate settings based on selected provider

#### Telegram Notifications
- LLM model and provider info now displayed in Telegram reports (e.g., "LLM: llama3.3:latest (Ollama)")
- `Provider` and `Model` fields added to `ai.Stats` struct for tracking

#### Dependencies
- Added `jq` dependency check for Drupal watchdog support

### Changed
- AI client initialization now uses provider factory pattern based on `LLM_PROVIDER`
- Configuration validation adapts to selected LLM provider (Anthropic API key only required for anthropic)
- Removed deprecated `AnalyzeLogwatch` method from Anthropic client
- Extracted retry logic into shared helper function for all providers

### Fixed
- Shell script exit code checking in Drupal watchdog export
- Static analysis warnings across codebase
- Linter warnings and code style issues
- Unchecked error returns in test files
- Struct field alignment in lmstudio.go

## [0.4.0] - 2025-12-13

### Added

#### Drupal Watchdog Analysis
- New log source type for PHP/Drupal application log analysis
- `internal/drupal/` package with reader, preprocessor, and prompt builder
- Support for JSON and drush export formats (`DRUPAL_WATCHDOG_FORMAT`)
- RFC 5424 severity level handling (Emergency through Debug)
- Priority-based preprocessing for Drupal-specific keywords

#### Multi-Site Drupal Configuration
- Centralized configuration via `drupal-sites.json`
- Site-specific settings: drupal_root, watchdog_path, format, min_severity, watchdog_limit
- CLI flags: `-drupal-site`, `-drupal-sites-config`, `-list-drupal-sites`
- Automatic site config file discovery in multiple locations

#### CLI Enhancements
- `-version` flag for version information with build details
- `-help` flag for comprehensive usage information
- Configuration overrides via CLI flags for all major settings
- Unified `PrintUsage` function for consistent help output

#### Log Source Abstraction Layer
- `internal/analyzer/` package with pluggable architecture
- `LogReader`, `Preprocessor`, `PromptBuilder` interfaces
- Registry pattern for extensible log source support

#### Database Schema v2
- Added `log_source_type` column for multi-source support
- Added `site_name` column for multi-site filtering
- Automatic migration from v1 to v2
- Source-filtered queries for historical context

#### Scripts
- `scripts/generate-drupal-watchdog.sh` for exporting Drupal watchdog logs
- Multi-site support with `--site` and `--list-sites` options
- Configurable severity filtering and entry limits

#### Telegram Notifications
- Log source-specific headers (Logwatch Analysis vs Drupal Watchdog Analysis)
- Site name display for multi-site deployments

#### Claude Code Extensions
- Specialized agents: go-dev, build-manager, deploy-assistant, db-manager, api-tester, cost-optimizer
- Slash commands for common workflows: /test, /build, /deploy-prep, /db-stats, /cost-report

### Changed

- Go version requirement updated to 1.25+
- Schema migration logic refactored to use loop with switch for sequential execution
- `PrintUsage` extracted for unified CLI usage handling
- Dependencies updated (zerolog promoted to direct dependency)

### Fixed

- Tests switched from `t.Error` to `t.Fatal` for proper test failure handling
- Time range filtering in Drupal watchdog export script

## [0.3.0] - 2025-12-09

### Security

#### Medium Severity
- **M-01**: Sanitize credentials in error messages to prevent accidental exposure in logs
- **M-02**: Add secure logger wrapper with automatic credential filtering (API keys, tokens, passwords)
- **M-04**: Use constant-time comparison for sensitive string comparisons

#### Low Severity
- **L-01**: Add Telegram rate limiting (1s between messages, 429 detection with retry)
- **L-02**: Make AI settings configurable via environment variables (`AI_TIMEOUT_SECONDS`, `AI_MAX_TOKENS`)
- **L-03**: Add prompt injection sanitization for logwatch content before Claude analysis
- **L-04**: Add database connection timeout (5s busy timeout) to prevent indefinite waits

#### Infrastructure Security
- Fix crypto/x509 security vulnerabilities in dependencies
- Harden file permissions in install script (restrictive umask, proper ownership)

### Fixed

- Fix logger resource leak in main function (proper cleanup on all exit paths)
- Fix resource leak in storage initialization (close connection on error)
- Fix static analysis warnings in tests
- Fix error handling in deferred cleanup operations

### Changed

- Simplify regex patterns in error sanitizer for better maintainability
- Refactor duplicated test comparison code into helper functions
- Simplify Analysis struct comparison helpers

### Added

- Comprehensive troubleshooting guide (`docs/TROUBLESHOOTING.md`)
- CI/CD workflow badges to README
- Contributor Covenant Code of Conduct
- Updated issue templates for better bug reports

### Dependencies

- Update Go dependencies to latest versions
- Update go-logger dependency to tagged version

## [0.2.0] - 2025-11-15

### Added
- Production deployment documentation for Integration, QA, and Pre-Production environments
- Production best practices section in CLAUDE.md covering monitoring, security, performance tuning, and troubleshooting
- Deployment pipeline documentation with environment-specific configuration guidance
- Dependency Review GitHub Action workflow for automated vulnerability scanning in pull requests
- Validated production readiness across multiple Linux Debian 12 environments

### Changed
- **BREAKING**: Configuration priority now favors .env file variables over OS environment variables
  - Previously: OS env vars > .env file
  - Now: .env file > OS env vars
  - **Migration**: Users relying on OS environment variables to override .env settings must update their deployment configurations
- Extracted logger to external reusable module `github.com/olegiv/go-logger` for sharing across multiple Go projects
- HTTP_PROXY and HTTPS_PROXY configuration now uses `viper.GetString()` for consistency with other config values
- Updated PROJECT_SUMMARY.md to reflect production-ready status with completed validations
- Enhanced CLAUDE.md with comprehensive deployment checklist and troubleshooting guides

### Fixed
- Error handling in deferred cleanup operations (store.Close, telegramClient.Close)
- GitHub Actions workflow permissions for code scanning compliance
- Code formatting and alignment in prompt.go, telegram.go, and sqlite.go
- Proper error capture in deferred functions to prevent variable shadowing

### Removed
- `pkg/logger/` directory (moved to external module `github.com/olegiv/go-logger`)
  - Removed logger.go (128 lines)
  - Removed logger_test.go (465 lines)

### Migration Guide

**Configuration Priority Change:**
If you're using OS environment variables to override .env file settings, you'll need to either:
1. Remove or comment out conflicting entries in your .env file, OR
2. Update your deployment scripts to set environment variables after loading .env

**Logger Module Change:**
The logger has been extracted to an external module. Update your imports:
- Old: `github.com/olegiv/logwatch-ai-go/pkg/logger`
- New: `github.com/olegiv/go-logger`

This change is transparent for binary users (no action required).

## [0.1.0] - 2025-11-13

### Added
- Comprehensive test suite for all packages (ai, config, logwatch, notification, storage)
- Test coverage reporting with `make test-coverage` target
- Unit tests for critical functionality (formatting, parsing, cost calculation)

### Changed
- Update Go version requirement to 1.23 in GitHub Actions workflow
- Update Go module dependencies to latest versions

### Fixed
- Fix floating-point precision in cost calculation test to prevent intermittent failures

## [0.0.0] - 2025-11-12

### Added

#### Build System
- Production build optimizations with `-ldflags="-s -w"` for smaller binaries
- `-trimpath` flag to remove file system paths from compiled binaries
- Cross-platform build target for Linux AMD64 (Debian 12/Ubuntu 24)
- Cross-platform build target for macOS ARM64 (Apple Silicon - M1, M2, M3)
- `make build-all-platforms` target to build for all supported platforms at once
- Enhanced `make help` output with all new build targets

#### Core Features
- Complete Go port of logwatch-ai Node.js implementation
- AI-powered log analysis using Anthropic Claude Sonnet 4.5
- Smart Telegram notifications with dual-channel support (archive + alerts)
- SQLite database for analysis history and trend detection
- Intelligent log preprocessing for large files (up to 800KB-1MB)
- Claude prompt caching for 90% cost reduction on subsequent runs
- Full HTTP/HTTPS proxy support for corporate environments
- Pure Go implementation with no CGO dependencies

#### Packages
- `cmd/analyzer` - Main application entry point
- `internal/ai` - Claude AI client with retry logic and prompt caching
- `internal/config` - Configuration management with validation
- `internal/logwatch` - Log file reading and intelligent preprocessing
- `internal/notification` - Telegram Bot API integration with MarkdownV2 formatting
- `internal/storage` - SQLite database operations with pure Go driver
- `github.com/olegiv/go-logger` - External structured logging library with zerolog and log rotation

#### Documentation
- Comprehensive README.md with quick start guide
- CLAUDE.md with AI assistant guidance for development
- PROJECT_SUMMARY.md with complete project overview
- CRON_SETUP.md with detailed cron configuration instructions
- Cross-platform build documentation and examples

#### Scripts
- `scripts/install.sh` - System-wide installation script
- `scripts/generate-logwatch.sh` - Logwatch report generation script

#### Configuration
- `.env` file support with validation
- Configuration templates in `configs/.env.example`
- Support for all essential settings (API keys, Telegram, paths, preprocessing)

### Changed
- Migrated from Node.js to Go for better performance and simpler deployment
- Reduced binary size from ~120MB (Node.js SEA) to ~10-15MB (Go)
- Improved startup time with near-instant execution
- Enhanced type safety with compile-time error checking

### Technical Details

#### Build Optimizations
- **Symbol Stripping**: `-ldflags="-s -w"` removes symbol table and DWARF debug info
- **Path Trimming**: `-trimpath` removes absolute file system paths
- **Size Reduction**: 20-40% smaller binaries compared to unoptimized builds
- **Security**: No local directory structure leaked in binaries
- **Reproducibility**: Identical binaries from same source across different build environments

#### Cross-Compilation
- Supports building for Linux AMD64 from any platform
- Supports building for macOS ARM64 from any platform
- Uses Go's built-in GOOS/GOARCH environment variables
- No additional toolchains or cross-compilers required

#### Dependencies
- `github.com/liushuangls/go-anthropic/v2` v2.16.2 - Anthropic Claude SDK
- `github.com/go-telegram-bot-api/telegram-bot-api/v5` v5.5.1 - Telegram Bot API
- `modernc.org/sqlite` v1.40.0 - Pure Go SQLite
- `github.com/spf13/viper` v1.21.0 - Configuration management
- `github.com/rs/zerolog` v1.34.0 - Structured logging
- `gopkg.in/natefinch/lumberjack.v2` v2.2.1 - Log rotation
- `github.com/joho/godotenv` v1.5.1 - .env file support

### Performance
- Faster startup time compared to Node.js version
- Lower memory footprint
- Efficient SQLite operations with pure Go driver
- Optimized preprocessing algorithm for large log files

### Cost Optimization
- First run: $0.016-0.022 (cache creation)
- Cached run: $0.011-0.015 (cache hits, 90% savings)
- Monthly (daily runs): ~$0.47/month
- Yearly: ~$5.64/year

[Unreleased]: https://github.com/olegiv/logwatch-ai-go/compare/v0.16.0...HEAD
[0.16.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.15.0...v0.16.0
[0.15.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.14.0...v0.15.0
[0.14.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.12.0...v0.14.0
[0.12.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.5.1...v0.6.0
[0.5.1]: https://github.com/olegiv/logwatch-ai-go/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/olegiv/logwatch-ai-go/compare/v0.0.0...v0.1.0
[0.0.0]: https://github.com/olegiv/logwatch-ai-go/releases/tag/v0.0.0
