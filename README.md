# blood-interop

External-oracle conformance, formal verification (`pkg/verify`), statistical microbenchmarks (`blood bench`), and parallel differential fuzzing platform for [`anomalyco/blood`](https://github.com/anomalyco/blood) non-audit packages (pinned to Blood `0.0.27`).

## Multi-Oracle Coverage

| Suite | Blood Target | External Oracle(s) | Scope |
|---|---|---|---|
| `grpc` (Go) | `pkg/grpc` + `bproto --grpc` client | `grpc-go v1.86.0` (Go) | 15 scenarios: unary, streaming, ASCII + `-bin` metadata, server-observed `grpc-timeout`, asymmetric `gzip`/`deflate`/`zstd` wire compression, Trailers-Only status details, wire `RST_STREAM(CANCEL)` + channel reuse |
| `grpc` (Rust) | `pkg/grpc` + `bproto --grpc` client | `tonic 0.14.11` / `hyper` / `h2` (Rust) | Same 15 scenarios against an independent Rust HTTP/2+gRPC stack, verifying asymmetric outbound DATA frame compression and RFC 9113 §8.2.1 `grpc-message` edge-space percent-encoding |
| `grpc-server` | `pkg/grpc` `ServerConnection` | `grpc-go v1.86.0` client (Go) | 14 reverse-interop scenarios verifying Blood as a live HTTP/2 gRPC server |
| `h2spec` | `pkg/http` `H2Socket` (`h2c`) | `h2spec v2.2.1` (Go) | Full 145-case RFC 7540/9113 HTTP/2 + HPACK conformance suite + same-connection RFC 9113 `PRIORITY` probe |
| `spanner` | `pkg/grpc` `Channel` (`h2c`) | Google Cloud Spanner Emulator (`grpc++`, C++) | 6 real C++ `grpc++` wire interop cases: `InstanceAdmin`, `DatabaseAdmin` DDL, Sessions, RW Txn + gzip DML + `Commit`, server-streaming `BatchWrite` (3 `MutationGroup`s), 4-way concurrent gzip `ExecuteStreamingSql`, C++ `NotFound` + channel reuse |
| `toml` | `pkg/toml` parser | `toml-test v2.2.0` (Go, 4-worker persistent NDJSON pool) | Full official TOML 1.0.0 + TOML 1.1.0 conformance suite (1,360 valid + invalid cases, zero per-case exec) |
| `md` | `pkg/md` CommonMark renderer | CommonMark 0.31.2 `spec.json` (SHA-256 pinned, self-tested 652/652 vs `goldmark`) | Full official CommonMark 0.31.2 specification (652 examples over persistent reusable `md.Renderer` pool) |
| `yaml` | `pkg/yaml` zero-copy parser & emitter | `yaml-test-suite data-2022-01-17` (SHA-256 pinned, 4-worker persistent NDJSON pool) | Full official YAML 1.2.2 test suite (402 cases: 308 valid `test.event` + 94 invalid rejection, zero-copy `ParseScratch`/`Doc` reuse) |
| `json` | `std/json` `decode_value_bytes` | `nst/JSONTestSuite` (SHA-256 pinned, 4-worker persistent NDJSON pool) | Full official RFC 8259 parsing suite (318 cases: 95 `y_`, 188 `n_`, 35 `i_`) |
| `url` | `std/url` WHATWG `parse` & `resolve` | WPT `urltestdata.json` (SHA-256 pinned, 4-worker persistent NDJSON pool) | Full official WHATWG URL Standard test suite (987 cases checking all 11 URL components & failure cases) |
| `compress` | `std.compress.{zstd,gzip}`, `pkg/{lz4,xz}` | C `libzstd`, C `liblz4`, C `liblzma`, `flate2` (`oracles/compress-rs`) | Bidirectional multi-level corpus matrix + bomb/truncation guards + parallel `std.Tape` roundtrip & Frostbyrne-style adversarial mutant differential fuzzing |
| `parquet` | `pkg/parquet` writer & reader | Apache `parquet-rs 60.3.0` (Rust) | 10 deterministic + parallel `--jobs` `std.Tape` differential fuzz suites: 4 codecs × PLAIN/dict/fallback/multi-page, strict IEEE CRC-32 + depth-bounded Thrift `PageHeader` verification, 24 logical types, 12 `parquet-rs` V1/V2/`DELTA_BINARY_PACKED` reader parity files, 3-RG pruning matrix (`Eq`/`Ne`/`Lt`/`Le`/`Gt`/`Ge`), negative bounds, `--replay` |
| `arrow` | `pkg/arrow` IPC Stream & File | Apache `arrow-rs 60.3.0` (Rust) | 8 bidirectional + parallel `--jobs` `std.Tape` differential fuzz suites: Stream & Feather v2 File, `None`/`Lz4Frame`/`Zstd`, 8/64 alignment, flat + nested (`List`/`FixedSizeList`/`Struct`/`Dictionary`), zero-copy `BatchLayout` & `into_slice`, negative bounds, `--replay` |
| Formal (`pkg/verify`) | `pkg/{interop,h2_interop,parquet_interop,compress_interop,spanner_interop,toml_interop,md_interop,yaml_interop,json_interop,url_interop}` + `apps/blood-interop` (`MemFs`) | Built-in `pkg/verify` + `@budget(0)` + `MemFs` | 10 exhaustive BFS models (`DisclosureGate`, `ScoreboardGate`, `H2Classify`, `OracleWorkerProtocol`, `ShrinkColdConfirm`, `ParallelShardConfluence`, `CompressMutantVerdict`, plus N×N live-SUT `MdRendererReuse`, `YamlScratchReuse`, `CompressScratchReuse`) with `space.is_exhausted()`, `ReachTracker` non-vacuity, 8 production `verify.Sut` `conform` harnesses, 2 temporal `liveness` proofs, 18 `verify.breaks` mutation kills, 2 `verify.compare` proofs, `std.sys.MemFs` private-JSON proof, and 5 `@budget(max_heap_allocs: 0)` proofs (`BLOOD_NO_VERDICT_CACHE=1`) |
| Empirical (`scripts/prove-empirical.sh`) | All compiled `--opt 3` + Go/Rust/C++ binaries | Live fault injection + SIGINT + 3x determinism | Proves real binaries catch injected wrong answers & fail closed on stdout, reject bad `--replay` / dead oracles without hanging, reap child process groups on SIGINT, and match counts identically across 3x consecutive 13-suite runs (~163–196 ms wall time) |
| Head-to-Head Benchmarks (`scripts/bench-vs.sh`) | Pure-Blood `zstd`, `lz4`, `gzip`, `xz`, `json` (DOM + `@derive`), `toml`, `yaml`, `md`, `parquet` (write+scan & 64k pruning), `arrow`, `grpc` (client + 3-way server + 16-stream H2 mux) | C `libzstd`/`liblz4`/`liblzma`, Rust `flate2`/`serde_json`/`parquet-rs`/`arrow-rs`/`tonic`, Go `encoding/json`/`BurntSushi/toml`/`yaml.v3`/`goldmark`/`grpc-go` | Apples-to-apples native-tuned (`BLOOD_CPU=native --opt 3`, `-C target-cpu=native`, `GOAMD64=v3`), CPU-pinned (`taskset`), 9x180 ms samples, 100% verified output checksum parity across 21 pairs + binary footprint & cold-start ([`benchmarks/BENCHMARK_REPORT.md`](benchmarks/BENCHMARK_REPORT.md), [`docs/ADDING_A_TARGET.md`](docs/ADDING_A_TARGET.md)) |

## Quickstart

Prerequisites: Blood `0.0.27`, Clang 16+ (`BLOOD_CC`), Go 1.26+, and Rust 1.88+ (plus optional `/tmp/cloud-spanner-emulator/emulator_main` for the C++ `spanner` suite).

```sh
# 1. Full local gate (hygiene, blood check/lint, uncached pkg/verify + scrub tests, Go -race & Rust --locked self-tests, --opt 3 build)
BLOOD_CC=clang-18 sh scripts/check.sh

# 2. Run statistical -O3 microbenchmarks & fair Blood vs C/Rust/Go head-to-head benchmarks
BLOOD_CC=clang-18 blood bench
BLOOD_CC=clang-18 sh scripts/bench-vs.sh

# 3. Run the entire 13-suite parallel multi-oracle matrix (stdout fails closed; raw output in results/private/all.json)
sh scripts/run-all.sh

# 4. Run individual suites, parallel fuzzing, or replay a bt1_ differential token
./target/blood-interop toml --toml-oracle-bin ./target/toml-test-oracle
./target/blood-interop parquet --rs-oracle-bin ./target/parquet-arrow-rs --trials 2000 --jobs 4
./target/blood-interop grpc --server-bin ./target/grpc-tonic-rs --oracle-name tonic-rs
./target/blood-interop parquet --replay bt1_...
```

## Responsible Disclosure & Upstream Policy

- **Private first:** Raw test runs write to `results/private/` (gitignored). Public stdout fails closed via `SuiteReport.redact_for_public`. Crashes, traps, hangs, resource exhaustion, or untrusted-input parsing defects go to `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`.
- **Clean upstream issues:** Cleared semantic/interop mismatches are filed individually with minimal single-file reproductions and no patches or fix prescriptions per `anomalyco/blood`'s `CONTRIBUTING.md`.
