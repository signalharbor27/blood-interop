# blood-interop

External-oracle conformance, formal verification (`pkg/verify`), `-O3` microbenchmarks (`blood bench`), and parallel differential fuzzing for pure-Blood packages in `anomalyco/blood`.

## Architecture & Owners

| Path | Role | Authority |
|---|---|---|
| `pkg/interop/` | Canonical model (`Outcome`, `CaseResult`, `SuiteReport`, `MultiSuiteScoreboard` + `duration_ms`/`wall_ms`), fail-closed redaction gate, `@budget(0)` Markdown escaper, `benches.blood`, and `pkg/verify` (`DisclosureGateModel`, `ScoreboardGateModel`) + `ReachTracker` + `conform` | pure (`caps: []`) |
| `pkg/grpc_interop/` | Generated `bproto --grpc` client/server stubs (`proto/interop/v1/interop.proto`), `h2c` client scenarios (`grpc-go` + `tonic-rs`), and Blood `grpc.ServerConnection` target | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/h2_interop/` | Concurrent `h2c` server pool over Blood `http.H2Socket`, narrow RFC 7540 vs 9113 classification for 4-shard `h2spec v2.2.1`, and `H2ClassifyModel` + `ReachTracker` + `conform` | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/spanner_interop/` | Pure-Blood gRPC `h2c` client vs Google C++ `grpc++` Cloud Spanner Emulator (6 cases incl. streaming `BatchWrite` & 4-way concurrent `ExecuteStreamingSql`) + `@budget(0)` hot-varint proof | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/toml_interop/` | Official `toml-test v2.2.0` (TOML 1.0 + 1.1) tagged-JSON adapter (`benches.blood`, `verify.property`) | pure (`caps: []`) |
| `pkg/md_interop/` | Official CommonMark 0.31.2 reusable `md.Renderer.html` adapter (`benches.blood`, reset-isolation & non-trap proofs) | pure (`caps: []`) |
| `pkg/yaml_interop/` | Official `yaml-test-suite data-2022-01-17` zero-copy `ParseScratch`/`Doc` adapter (`benches.blood`, reuse & non-trap proofs) | pure (`caps: []`) |
| `pkg/json_interop/` | Official `nst/JSONTestSuite` RFC 8259 `decode_value_bytes` adapter (`benches.blood`, non-trap proof) | pure (`caps: []`) |
| `pkg/url_interop/` | Official WHATWG WPT `urltestdata.json` adapter extracting all 11 URL components (`benches.blood`, non-trap proof) | pure (`caps: []`) |
| `pkg/compress_interop/` | Bidirectional & Frostbyrne-style adversarial-mutant parallel `std.Tape` fuzzer (`std.compress.{zstd,gzip}`, `pkg/{lz4,xz}`) vs C `libzstd`/`liblz4`/`liblzma`/`flate2` | `Process`, `Scheduler` |
| `pkg/parquet_interop/` | Parquet writer/reader + Arrow IPC bidirectional conformance, pruning matrix, negative bounds, `par_map` `std.Tape` + `ShrinkCursor` fuzzers, `--replay`, `verify.compare`, `OracleWorkerProtocolModel`, `ShrinkColdConfirmModel` | `Process` (pure core `caps: []`) |
| `pkg/bench_vs/` | Fair Blood vs External (C/Rust/Go) head-to-head benchmarks (`BenchTimer`, deterministic shared fixtures, FNV-1a/DOM/typed/columnar checksums, CV noise detector, footprint & report renderer) | `Clock`, `Fs` |
| `apps/blood-interop/` | Thin CLI (`main.blood`, `bench_cli.blood`), modular runners (`runners.blood`, `suites_net.blood`, `suites_data.blood` with `--only`), & SIMD NDJSON workers (`workers.blood`) | `Clock`, `Env`, `Fs`, `Net`, `Process`, `Random`, `Scheduler`, `Stdio` |
| `oracles/benchutil/` | Shared Go timing, RSS, FNV-1a, and `BenchRow` JSON engine used by Go benchmark oracles | Go 1.26+ |
| `docs/ADDING_A_TARGET.md` | 1-page plug-in recipe for adding any new conformance suite or head-to-head benchmark | docs |
| `oracles/*-go/` | 7 pinned Go `-race` oracles: `grpc-go` (`v1.86.0` + Spanner supervisor), `h2spec-go` (`v2.2.1`), `toml-test-go` (`v2.2.0`), `commonmark-go` (`0.31.2`), `yaml-test-go` (`2022-01-17`), `json-suite-go` (`1ef36fa`), `wpt-url-go` (`3a3b289`) | Go 1.26+ |
| `oracles/*-rs/` | 3 pinned Rust `--locked` oracles: `grpc-tonic-rs` (`0.14.11`), `compress-rs` (`libzstd`+`liblz4`+`liblzma`+`flate2`), `parquet-arrow-rs` (`60.3.0` + strict Thrift CRC) | Rust 1.88+ |
| `scripts/check.sh` | Single local gate (hygiene, `blood check/lint`, uncached native + `BLOOD_RT_SCRUB=1` tests, 7 Go `-race` + 3 Rust `--locked` self-tests, `--opt 3` build) | POSIX `sh` |

## Invariants

- **Blood house style:** Follow `anomalyco/blood`'s `docs/style.md` and `skills/blood/SKILL.md`. `blood-lint.json` enforces `{"lexicon": true, "allow": []}` with zero warnings, zero advice, and zero dead hand-written definitions (`blood lint --dead`). Keep hand-written `.blood` files <= 800 lines, flat package roots, sibling `*_tests.blood`, `verify` strictly in `test_deps`, `pub`/`priv` explicit, zero `unsafe`, zero `/* */`, no trailing `;`.
- **Zero Python in repo tooling:** All harnesses, runners, and checks are written in Blood, pinned Go/Rust oracles, and POSIX `sh`.
- **Pure domain & formal core:** `pkg/{interop,toml_interop,md_interop,yaml_interop,json_interop,url_interop}` stay `caps: []` with zero I/O or FFI so redaction, adapters, and `pkg/verify` proofs run deterministically uncached (`BLOOD_NO_VERDICT_CACHE=1`).
- **Private-first disclosure gate (`anomalyco/blood/.github/SECURITY.md`):** Never run raw fuzzers in public CI, and never commit `results/private/`. `SuiteReport.redact_for_public` keeps `Pass` and `DocumentedNonGoal` visible, strips id/detail/oracle_ref from uncleared `Divergence`/`SpecAmbiguous`/`OracleBug`, and redacts `Withheld` unconditionally. In `all` mode, clearances require `<suite>:<oracle>:<case_id>`.
- **Upstream issue etiquette (`anomalyco/blood/CONTRIBUTING.md`):** Never open PRs against `anomalyco/blood`, never paste patches or fix prescriptions, never bulk-file, deduplicate against open/closed issues, and require an authoritative spec or >=2 independent oracles before calling a mismatch a Blood bug.
- **Oracle self-verification:** Every oracle passes its own native suite (`go test -count=1 -race ./...`, `cargo test --locked`) before blaming Blood.

## Local Gate

```sh
BLOOD_CC="${BLOOD_CC:-clang-18}" sh scripts/check.sh
BLOOD_CC="${BLOOD_CC:-clang-18}" blood bench
BLOOD_CC="${BLOOD_CC:-clang-18}" sh scripts/bench-vs.sh
sh scripts/prove-empirical.sh
sh scripts/run-all.sh
```
