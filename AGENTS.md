# blood-interop

External-oracle conformance, formal verification (`pkg/verify`), and differential test harnesses for pure-Blood packages in `anomalyco/blood`.

## Architecture & Owners

| Path | Role | Authority |
|---|---|---|
| `pkg/interop/` | Canonical conformance model (`Outcome`, `CaseResult`, `SuiteReport`, `MultiSuiteScoreboard`), fail-closed redaction gate, JSON/Markdown renderers, and `pkg/verify` formal `DisclosureGateModel` + production `conform` | pure (`caps: []`) |
| `pkg/grpc_interop/` | Generated `bproto --grpc` client/server stubs (`proto/interop/v1/interop.proto`), cleartext `h2c` client scenarios (run against both `grpc-go` and `tonic-rs`), and Blood `grpc.ServerConnection` target | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/h2_interop/` | Concurrent cleartext `h2c` server pool over Blood `http.H2Socket` + narrow RFC 7540 vs RFC 9113 classification for `h2spec v2.2.1` | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/spanner_interop/` | Pure-Blood gRPC cleartext `h2c` client exercising Google's C++ `grpc++` Cloud Spanner Emulator (`v1.5.50`: InstanceAdmin, DatabaseAdmin DDL, Sessions, RW Txn + gzip DML + Commit, gzip `ExecuteStreamingSql`, C++ `NotFound` + channel reuse) | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/parquet_interop/` | Parquet writer/reader + Arrow IPC bidirectional conformance, row-group pruning matrix, negative-bounds tests, `std.Tape` + `ShrinkCursor` differential fuzzers, `--replay`, and `pkg/verify` formal models (`OracleWorkerProtocolModel`, `ShrinkColdConfirmModel`) | `Process` (canonical/formal helpers pure `caps: []`) |
| `apps/blood-interop/` | CLI entrypoint (`blood_interop.main`, `@derive(cli.Command)`) running `all`, `grpc`, `grpc-server`, `h2spec`, `spanner`, `parquet`, `arrow`, and `--replay <bt1_token>` | `Clock`, `Env`, `Fs`, `Net`, `Process`, `Random`, `Scheduler`, `Stdio` |
| `oracles/grpc-go/` | Pinned `grpc-go v1.86.0` cleartext `h2c` reference server & client with `dynamicpb`, wire-compression stats, and passive TCP `RST_STREAM(CANCEL)` inspector | Go 1.26+ |
| `oracles/grpc-tonic-rs/` | Pinned Rust `tonic 0.14.11` (`hyper` / `h2`) cleartext `h2c` reference server with `gzip`/`deflate`/`zstd`, wire-byte counter, and passive TCP `RST_STREAM(CANCEL)` inspector | Rust 1.88+ |
| `oracles/h2spec-go/` | Pinned `h2spec v2.2.1` official RFC 7540/9113 HTTP/2 + HPACK conformance oracle (145 cases) self-tested against `golang.org/x/net/http2/h2c` | Go 1.26+ |
| `oracles/parquet-arrow-rs/` | Pinned Apache `parquet 60.3.0` (with `crc`) + `arrow-ipc 60.3.0` (`lz4`, `zstd`) persistent NDJSON oracle with strict depth-bounded Thrift `PageHeader` CRC verification | Rust 1.88+ |
| `scripts/check.sh` | Single local gate (hygiene, `blood check`, `blood lint`, uncached `BLOOD_NO_VERDICT_CACHE=1` + `BLOOD_RT_SCRUB=1` tests, Go `-race` & Rust `--locked` oracle self-tests, builds) | POSIX `sh` |

## Invariants

- **Blood house style:** Follow `anomalyco/blood`'s `docs/style.md` and `skills/blood/SKILL.md`. `blood-lint.json` enforces `{"lexicon": true, "allow": []}` with zero warnings and zero advice. Keep hand-written `.blood` files under 800 lines, flat package roots (no `src/`), sibling plural `*_tests.blood`, `pub` on exported items/fields and `priv` on hidden ones, zero `unsafe`, zero `/* */` comments, no trailing `;`.
- **Zero Python in repo tooling:** All harnesses, runners, and checks are written in Blood, pinned reference languages (Go/Rust), and minimal POSIX `sh`.
- **Pure domain & formal core:** `pkg/interop` stays `caps: []` with zero I/O or FFI so redaction, exit-code, and `pkg/verify` formal proofs remain deterministic and run uncached (`BLOOD_NO_VERDICT_CACHE=1`).
- **Private-first disclosure gate (`anomalyco/blood/.github/SECURITY.md`):** Never run raw fuzzers or unscreened suites in public CI, and never commit `results/private/`. `SuiteReport.redact_for_public` keeps `Pass` and `DocumentedNonGoal` visible, strips id/detail/oracle_ref from uncleared `Divergence`/`SpecAmbiguous`/`OracleBug`, and redacts `Withheld` unconditionally. In `all` mode, clearances must be qualified as `<suite>:<oracle>:<case_id>`.
- **Upstream issue etiquette (`anomalyco/blood/CONTRIBUTING.md`):** Never open PRs against `anomalyco/blood`, never paste patches or fix prescriptions, never bulk-file, deduplicate against open and closed issues, and require agreement from an authoritative spec or >=2 independent oracles before calling a mismatch a Blood bug.
- **Oracle self-verification:** Every external reference oracle must pass its own native client/self-test suite (`go test -count=1 -race ./...`, `cargo test --locked`) before blaming Blood.

## Local Gate

```sh
BLOOD_CC="${BLOOD_CC:-clang-18}" sh scripts/check.sh
sh scripts/run-all.sh
```
