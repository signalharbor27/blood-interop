# blood-interop

External-oracle conformance, formal verification (`pkg/verify`), `-O3` microbenchmarks (`blood bench`), head-to-head benchmarks (`scripts/bench-vs.sh`), and differential fuzzing for `anomalyco/blood` packages.

## Layout & Ownership

| Path | Role | Capabilities |
|---|---|---|
| `pkg/interop/` | `Outcome`, `CaseResult`, `SuiteReport`, `MultiSuiteScoreboard`, fail-closed redaction, shared `FuzzShard` planner (`shards.blood`), `@budget(0)` Markdown escaper, `DisclosureGateModel`, `ScoreboardGateModel` | `caps: []` |
| `pkg/grpc_interop/` | Generated `bproto --grpc` stubs (`proto/interop/v1/interop.proto`), `h2c` client scenarios, `ServerConnection` target, unary bench helper, `GrpcDeframerModel` (live Blood `grpc.Deframer` proof) | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/h2_interop/` | Concurrent `h2c` server pool over `http.H2Socket`, narrow RFC 7540 vs 9113 classifier for 5-shard `h2spec`, `H2ClassifyModel`, `H2SansIoModel` (live Blood `http.H2Conn`), `WsFrameDecoderModel` (live Blood `http.ws_decode_frame`) | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/spanner_interop/` | Blood gRPC `h2c` client vs Google C++ `grpc++` Cloud Spanner Emulator (6 cases) + `@budget(0)` varint proof | `Clock`, `Fs`, `Net`, `Process`, `Random`, `Scheduler` |
| `pkg/{toml,md,yaml,json,url}_interop/` | Pure conformance adapters, `benches.blood`, and `pkg/verify` reuse/non-trap proofs for TOML, CommonMark, YAML, JSON, and WHATWG URL | `caps: []` |
| `pkg/compress_interop/` | Bidirectional & adversarial-mutant `std.Tape` fuzzer (`zstd`, `gzip`, `lz4`, `xz`) vs C reference codecs | `Process`, `Scheduler` |
| `pkg/parquet_interop/` | Parquet writer/reader + Arrow IPC conformance, pruning matrix, parallel `std.Tape` fuzzers (`parquet_diff_fuzz.blood`, `arrow_diff_fuzz.blood`), `--replay`, `LiveFrameModel`, `OracleWorkerProtocolModel`, `ShrinkColdConfirmModel` | `Process` (pure core `caps: []`) |
| `pkg/redis_interop/` | Live Redis 7.4+ RESP2/RESP3 conformance suite (10 cases) + `RedisDecModel` chunk-split `Decoder` proof | `Clock`, `Fs`, `Net`, `Random` |
| `pkg/tls_interop/` | Pure-Blood TLS 1.3 client/server transport & 12-case matrix (`tls.Tls`-parameterized for `tls.Unaudited` + `tls.awslc.Live`), X.509 NDJSON worker, `TlsRecModel` (`pkg/verify` record/`KeyUpdate`/tamper fail-closed proof) | `Clock`, `Fs`, `Net`, `Random` |
| `pkg/bsqlite_interop/` | Bidirectional pure-Blood `pkg/bsqlite` vs bundled C `libsqlite3` (`sqlite-rs`) conformance suite (11 cases incl. WAL/FTS5/freelist/alternating handoff/corrupt fail-closed/`std.Tape` SQL fuzz + `--replay`) and `BsqliteTxModel` (`pkg/verify` transaction/savepoint Statechart + `refine_out`) | `Clock`, `Fs`, `Process`, `Random`, `Scheduler`, `Stdio` |
| `pkg/bench_vs/` | `BenchTimer` (`Clock.Test`-verified), deterministic shared fixtures, FNV-1a/DOM/typed/columnar/parallel (`par8`)/crypto/`bsqlite` workloads, CV noise flagger, `BenchGateModel`, footprint/report renderer, and `bench-diff` release regression gate (`diff.blood`) | `Clock`, `Fs`, `Scheduler` |
| `apps/blood-interop/` | CLI (`main.blood`, `bench_cli.blood` incl. `bench-diff`) with root `tls.awslc`/`crypto.awslc` wiring, modular runners (`runners.blood`, `suites_net.blood`, `suites_tls.blood`, `suites_data.blood` with `--only`), NDJSON workers (`workers.blood`), RFC crypto vector tests (`awslc_tests.blood`) | `Clock`, `Env`, `Fs`, `Net`, `Process`, `Random`, `Scheduler`, `Stdio`, FFI (`tls.awslc`, `crypto.awslc`) |
| `apps/native_fixture/` | Release-built C-ABI fixture (`@export("nf_*")`) and standalone observability executable (`native_fixture.main`) exercised by `oracles/native-go` (not imported by `apps/blood-interop`) | `Env`, `Scheduler`, `Stdio`, FFI (`nf_*`) |
| `oracles/benchutil/` | Shared Go timing, RSS, FNV-1a, and `Row` JSON library | Go 1.26+ |
| `oracles/workerpool/` | Shared Go NDJSON batch subprocess pool with mid-batch crash isolation and respawn | Go 1.26+ |
| `oracles/*-go/` | 10 pinned Go `-race` oracles (`grpc-go`, `h2spec-go`, `http1-go`, `tls-go`, `toml-test-go`, `commonmark-go`, `yaml-test-go`, `json-suite-go`, `wpt-url-go`, `native-go`) | Go 1.27.3+ |
| `oracles/*-rs/` | 5 pinned Rust `--locked` oracles (`grpc-tonic-rs` + `hyper 1.13`, `tls-rustls-rs` + `aws-lc-rs 1.20` + `argon2`, `sqlite-rs` bundling C `libsqlite3 3.51.1`, `compress-rs`, `parquet-arrow-rs`) | Rust 1.89+ |
| `scripts/` | Auto-discovering `check.sh` (incl. `blood lint --dead` and `native-oracle --prepare`), `bench-vs.sh` (enforces `GOAMD64=v3` + native sentinel on `SKIP_BUILD=1`; `ONLY=` writes `target/bench-filtered.*`), `run-all.sh`, `prove-empirical.sh` | POSIX `sh` |
| `docs/` | `ADDING_A_TARGET.md` (plug-in guide) and `CONFORMANCE.md` (full 26-suite matrix) | docs |
| `.github/workflows/` | `ci.yml` (pinned Blood release SHA-256 verify, `check.sh`, `run-all.sh` + stale-waiver gate, `prove-empirical.sh`) and `canary.yml` (daily/dispatch canary against latest `anomalyco/blood` release; surfaces newly resolved tracked upstream issues; never auto-files issues) | CI |
| `.agents/skills/verify-blood-interop/SKILL.md` | Use when editing covered Blood packages or triaging `pkg/verify` / `ensures` failures (see sibling `COVERAGE.md` for model map and bounds) | skill |

## Invariants

- Follow `anomalyco/blood` house style (`blood-lint.json` enforces `{"lexicon": true, "allow": ["bool_param_flag", "result_str_return"]}` — exempting only those two `0.0.29` public-library advice lints for internal harness runners — with `0` findings and `0` dead hand-written definitions via `blood lint --dead`). Keep hand-written `.blood` files <= 800 lines, `verify` in `test_deps`, explicit `pub`/`priv`, zero `unsafe`, zero `/* */`, and no trailing `;`.
- Keep repo tooling Python-free (Blood, pinned Go/Rust oracles, POSIX `sh`).
- Keep `pkg/{interop,toml_interop,md_interop,yaml_interop,json_interop,url_interop}` pure (`caps: []`) so tests and `pkg/verify` proofs run deterministically under `BLOOD_NO_VERDICT_CACHE=1`.
- Never run raw fuzzers in public CI or commit `results/private/`. `SuiteReport.redact_for_public` exposes only `Pass` and `DocumentedNonGoal`; uncleared `Divergence`/`SpecAmbiguous`/`OracleBug` are stripped, and `Withheld` is always redacted. Clearances in `all` require `<suite>:<oracle>:<case_id>`.
- Follow `anomalyco/blood/CONTRIBUTING.md` and `.github/SECURITY.md`: no outside PRs, no pasted patches, no bulk filing; deduplicate against existing issues and verify mismatches against an authoritative spec or >=2 independent oracles.
- Every oracle must pass its own test suite (`go test -count=1 -race ./...`, `cargo test --locked`) before blaming Blood.

## Local Checks

```sh
BLOOD_CC="${BLOOD_CC:-clang-18}" sh scripts/check.sh
BLOOD_CC="${BLOOD_CC:-clang-18}" blood bench
BLOOD_CC="${BLOOD_CC:-clang-18}" sh scripts/bench-vs.sh
sh scripts/prove-empirical.sh
sh scripts/run-all.sh
```
