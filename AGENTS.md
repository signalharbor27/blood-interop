# blood-interop

External-oracle conformance and differential test harnesses for pure-Blood packages in `anomalyco/blood`.

## Architecture & Owners

| Path | Role | Authority |
|---|---|---|
| `pkg/interop/` | Canonical conformance model (`Outcome`, `CaseResult`, `SuiteReport`), fail-closed pre-publication redaction gate, JSON/Markdown renderers | pure (`caps: []`) |
| `pkg/grpc_interop/` | Generated `bproto --grpc` client/server stubs (`proto/interop/v1/interop.proto`), cleartext `h2c` client scenarios, and Blood `grpc.ServerConnection` target | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/parquet_interop/` | Parquet writer/reader + Arrow IPC bidirectional conformance and `std.Tape` + `ShrinkCursor` differential fuzzers | `Process` (canonical/diff helpers pure `caps: []`) |
| `apps/blood-interop/` | CLI entrypoint (`blood_interop.main`, `@derive(cli.Command)`) running `grpc`, `grpc-server`, `parquet`, and `arrow` suites | `Clock`, `Env`, `Fs`, `Net`, `Process`, `Random`, `Scheduler`, `Stdio` |
| `oracles/grpc-go/` | Pinned `grpc-go v1.86.0` cleartext `h2c` reference server & client with `dynamicpb` self-tests | Go 1.26+ |
| `oracles/parquet-arrow-rs/` | Pinned Apache `parquet 60.3.0` (with `crc`) + `arrow-ipc 60.3.0` (`lz4`, `zstd`) persistent NDJSON oracle with self-tests | Rust 1.88+ |
| `proto/` | Source `.proto` contracts shared by `bproto --grpc` and external oracles | data |
| `scripts/check.sh` | Single local gate (hygiene, `blood check`, `blood lint`, `blood test --engine native`, `BLOOD_RT_SCRUB=1`, Go & Rust oracle self-tests) | POSIX `sh` |

## Invariants

- **Blood house style:** Follow `anomalyco/blood`'s `docs/style.md` and `skills/blood/SKILL.md`. `blood-lint.json` enforces `{"lexicon": true, "allow": []}` with zero warnings and zero advice. Keep `.blood` files under 800 lines, flat package roots (no `src/`), sibling plural `*_tests.blood`, `pub` on exported items/fields and `priv` on hidden ones, zero `unsafe`, zero `/* */` comments, no trailing `;`.
- **Zero Python in repo tooling:** All harnesses, runners, and checks are written in Blood, pinned reference languages (Go/Rust), and minimal POSIX `sh`.
- **Pure domain core:** `pkg/interop` stays `caps: []` with zero I/O or FFI so redaction, exit-code, and report-rendering invariants remain fast and deterministic to test.
- **Private-first disclosure gate (`anomalyco/blood/.github/SECURITY.md`):** Never run raw fuzzers or unscreened suites in public CI, and never commit `results/private/`. `interop.redact_for_public` strips detail/repro/oracle strings from `Outcome.Withheld` cases before any public JSON or Markdown emission. Crashes, traps, hangs, memory growth, stream desync, or untrusted-input parser defects go to private GitHub Security Advisories first.
- **Upstream issue etiquette (`anomalyco/blood/CONTRIBUTING.md`):** Never open PRs against `anomalyco/blood`, never paste patches or fix prescriptions, never bulk-file, deduplicate against open and closed issues, and require agreement from an authoritative spec or >=2 independent oracles before calling a mismatch a Blood bug.
- **Oracle self-verification:** Every external reference server (e.g. `oracles/grpc-go`) must pass its own native client test suite (`go test ./...`) so oracle bugs are ruled out before blaming Blood.

## Local Gate

```sh
BLOOD_CC="${BLOOD_CC:-clang-18}" sh scripts/check.sh
```
