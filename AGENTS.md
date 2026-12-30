# blood-interop

External-oracle conformance, formal verification (`pkg/verify`), statistical microbenchmarks (`blood bench`), and parallel differential fuzzing for pure-Blood packages in `anomalyco/blood`.

## Architecture & Owners

| Path | Role | Authority |
|---|---|---|
| `pkg/interop/` | Canonical conformance model (`Outcome`, `CaseResult`, `SuiteReport`, `MultiSuiteScoreboard` with `duration_ms`/`wall_ms`), fail-closed redaction gate, single-pass `@budget(0)` Markdown escaper + JSON renderers, `benches.blood`, and `pkg/verify` formal models (`DisclosureGateModel`, `ScoreboardGateModel`) + `ReachTracker` + production `conform` | pure (`caps: []`) |
| `pkg/grpc_interop/` | Generated `bproto --grpc` client/server stubs (`proto/interop/v1/interop.proto`), cleartext `h2c` client scenarios (run against both `grpc-go` and `tonic-rs`), and Blood `grpc.ServerConnection` target | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/h2_interop/` | Concurrent cleartext `h2c` server pool over Blood `http.H2Socket`, narrow RFC 7540 vs RFC 9113 classification for 4-shard parallel `h2spec v2.2.1`, and `pkg/verify` formal `H2ClassifyModel` + `ReachTracker` + production `conform` | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/spanner_interop/` | Pure-Blood gRPC cleartext `h2c` client exercising Google's C++ `grpc++` Cloud Spanner Emulator (`InstanceAdmin`, `DatabaseAdmin` DDL, Sessions, RW Txn + gzip DML + Commit, gzip `ExecuteStreamingSql`, C++ `NotFound` + channel reuse) + `@budget(max_heap_allocs: 0)` hot-varint proof | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/toml_interop/` | Official `toml-test v2.2.0` (TOML 1.0 + 1.1) adapter encoding Blood `toml.Value` to canonical `toml-test` tagged JSON (`benches.blood`, `verify.property` non-trap proof) | pure (`caps: []`) |
| `pkg/md_interop/` | Official CommonMark 0.31.2 adapter reusing `md.Renderer.html` + output buffer (`benches.blood`, `verify.property` reset-isolation & non-trap proofs) | pure (`caps: []`) |
| `pkg/yaml_interop/` | Official `yaml-test-suite` (`data-2022-01-17`) zero-copy adapter reusing `yaml.ParseScratch` + `yaml.Doc` (`Doc.parse_all_view_into` + `to_events_with`, `benches.blood`, `verify.property` reuse & non-trap proofs) | pure (`caps: []`) |
| `pkg/parquet_interop/` | Parquet writer/reader + Arrow IPC bidirectional conformance, row-group pruning matrix, negative-bounds tests, `shards.blood` + `std.tasks.par_map` deterministic multi-worker `std.Tape` + `ShrinkCursor` differential fuzzers, `--replay`, `benches.blood`, `verify.compare` bit-oracle proof, and `pkg/verify` formal models (`OracleWorkerProtocolModel`, `ShrinkColdConfirmModel`) | `Process` (canonical/formal helpers pure `caps: []`) |
| `apps/blood-interop/` | Thin CLI entrypoint (`main.blood`) + concurrent `scope { fork }` runners, SIMD-scanned shared NDJSON worker loop, & process supervision (`runners.blood`) for `all`, `grpc`, `grpc-server`, `h2spec`, `spanner`, `toml`, `md`, `yaml`, `parquet`, `arrow`, and `--replay <bt1_token>` | `Clock`, `Env`, `Fs`, `Net`, `Process`, `Random`, `Scheduler`, `Stdio` |
| `oracles/grpc-go/` | Pinned `grpc-go v1.86.0` cleartext `h2c` reference server & client with `dynamicpb`, pre-write HTTP/2 DATA wire-compression stats, passive TCP `RST_STREAM(CANCEL)` inspector, and Spanner emulator supervisor (`Setpgid`, `Pdeathsig`, stdin-EOF reap, SHA-256 provenance) | Go 1.26+ |
| `oracles/grpc-tonic-rs/` | Pinned Rust `tonic 0.14.11` (`hyper` / `h2`) cleartext `h2c` reference server (`main.rs` + `inspect.rs`) with `gzip`/`deflate`/`zstd`, pre-write HTTP/2 DATA envelope inspection, and passive TCP `RST_STREAM(CANCEL)` inspector | Rust 1.88+ |
| `oracles/h2spec-go/` | Pinned `h2spec v2.2.1` official RFC 7540/9113 HTTP/2 + HPACK conformance oracle (145 cases) self-tested against `golang.org/x/net/http2/h2c` | Go 1.26+ |
| `oracles/toml-test-go/` | Pinned `github.com/toml-lang/toml-test/v2 v2.2.0` official TOML 1.0 + 1.1 runner (1,360 cases) driving a 4-worker NDJSON pool of `blood-interop toml-worker`, self-tested against `BurntSushi/toml` | Go 1.26+ |
| `oracles/commonmark-go/` | Embedded SHA-256-pinned CommonMark 0.31.2 `spec.json` (652 examples) driving a 4-worker NDJSON pool of `blood-interop md-worker`, self-tested against `yuin/goldmark` (652/652) | Go 1.26+ |
| `oracles/yaml-test-go/` | Embedded SHA-256-pinned `yaml-test-suite data-2022-01-17` (402 cases: 308 valid + 94 invalid) driving a 4-worker NDJSON pool of `blood-interop yaml-worker` | Go 1.26+ |
| `oracles/parquet-arrow-rs/` | Pinned Apache `parquet 60.3.0` (with `crc`) + `arrow-ipc 60.3.0` (`lz4`, `zstd`) persistent NDJSON oracle with strict depth-bounded Thrift `PageHeader` CRC verification | Rust 1.88+ |
| `scripts/check.sh` | Single local gate (hygiene, `blood check`, `blood lint`, uncached `BLOOD_NO_VERDICT_CACHE=1` + `BLOOD_RT_SCRUB=1` tests, Go `-race` & Rust `--locked` oracle self-tests, `--opt 3` build) | POSIX `sh` |

## Invariants

- **Blood house style:** Follow `anomalyco/blood`'s `docs/style.md` and `skills/blood/SKILL.md`. `blood-lint.json` enforces `{"lexicon": true, "allow": []}` with zero warnings, zero advice, and zero dead hand-written definitions (`blood lint --dead`). Keep hand-written `.blood` files under 800 lines, flat package roots (no `src/`), sibling plural `*_tests.blood`, `verify` strictly in `test_deps` (never runtime `deps`), `pub` on exported items/fields and `priv` on hidden ones, zero `unsafe`, zero `/* */` comments, no trailing `;`.
- **Zero Python in repo tooling:** All harnesses, runners, and checks are written in Blood, pinned reference languages (Go/Rust), and minimal POSIX `sh`.
- **Pure domain & formal core:** `pkg/interop` and `pkg/toml_interop` stay `caps: []` with zero I/O or FFI so redaction, exit-code, TOML canonicalization, and `pkg/verify` formal proofs remain deterministic and run uncached (`BLOOD_NO_VERDICT_CACHE=1`).
- **Private-first disclosure gate (`anomalyco/blood/.github/SECURITY.md`):** Never run raw fuzzers or unscreened suites in public CI, and never commit `results/private/`. `SuiteReport.redact_for_public` keeps `Pass` and `DocumentedNonGoal` visible, strips id/detail/oracle_ref from uncleared `Divergence`/`SpecAmbiguous`/`OracleBug`, and redacts `Withheld` unconditionally. In `all` mode, clearances must be qualified as `<suite>:<oracle>:<case_id>`.
- **Upstream issue etiquette (`anomalyco/blood/CONTRIBUTING.md`):** Never open PRs against `anomalyco/blood`, never paste patches or fix prescriptions, never bulk-file, deduplicate against open and closed issues, and require agreement from an authoritative spec or >=2 independent oracles before calling a mismatch a Blood bug.
- **Oracle self-verification:** Every external reference oracle must pass its own native client/self-test suite (`go test -count=1 -race ./...`, `cargo test --locked`) before blaming Blood.

## Local Gate

```sh
BLOOD_CC="${BLOOD_CC:-clang-18}" sh scripts/check.sh
BLOOD_CC="${BLOOD_CC:-clang-18}" blood bench
sh scripts/run-all.sh
```
