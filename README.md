<div align="center">

# blood-interop

**External-oracle conformance suites, differential fuzzers, and head-to-head benchmarks for [`anomalyco/blood`](https://github.com/anomalyco/blood).**

[![CI](https://github.com/signalharbor27/blood-interop/actions/workflows/ci.yml/badge.svg)](https://github.com/signalharbor27/blood-interop/actions/workflows/ci.yml)
![Blood 0.0.28](https://img.shields.io/badge/blood-0.0.28-black)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[Get started](#get-started) · [Conformance](docs/CONFORMANCE.md) · [Benchmarks](benchmarks/BENCHMARK_REPORT.md) · [Verification](#verification) · [Disclosure](#disclosure)

</div>

`blood-interop` tests Blood `0.0.28` packages and release native-host artifacts against pinned Go, Rust, C, CPython, Node.js, and Bun reference implementations and official test suites (`4,123/4,139` passing across 26 suites in ~2.6 s, with 9 non-goals and 7 known spec ambiguities withheld by default). Parallel `std.Tape` fuzzers emit deterministic `bt1_` replay tokens and cold-confirm shrunk failures in fresh oracle processes. Raw outputs write to gitignored `results/private/`; public stdout fails closed until cases are cleared by `<suite>:<oracle>:<case_id>`. A daily [Release Canary](.github/workflows/canary.yml) workflow checks the latest `anomalyco/blood` release tag, surfaces newly resolved tracked upstream issues, and posts the scoreboard to the workflow summary without filing issues automatically.

## Get started

Requires Blood `0.0.28`, Clang 16+ (`BLOOD_CC`), Go 1.27.3+, Rust 1.89+, Python 3 with headers (`python3-dev`), Node.js 22+, and Bun 1.4+. `redis-server` 7.4+, the Linux Cloud Spanner Emulator, and `gperftools` (`libprofiler`) are optional locally and skipped as documented non-goals when absent (CI installs `libgoogle-perftools-dev` and sets `NATIVE_REQUIRE_PROFILER=1`).

```sh
BLOOD_CC=clang-18 sh scripts/check.sh          # build, lint, dead-def check, self-test oracles, formal checks, prepare native kit
sh scripts/run-all.sh                          # run all 26 conformance suites
BLOOD_CC=clang-18 sh scripts/bench-vs.sh       # head-to-head benchmarks (use ONLY=bsqlite,crypto to filter)
sh scripts/prove-empirical.sh                  # fault-injection, SIGINT-reap, and 3x determinism proofs
```

Targeted runs: `./target/blood-interop all --only native,bsqlite,tls`, `./target/blood-interop native --json`, `./target/blood-interop bsqlite --trials 200`, `./target/blood-interop parquet --replay bt1_...`, `./target/blood-interop bench-diff --diff-base base.json --diff-head head.json`. See [docs/ADDING_A_TARGET.md](docs/ADDING_A_TARGET.md) to plug in a new suite or benchmark.

## Highlights

- **Conformance ([docs/CONFORMANCE.md](docs/CONFORMANCE.md)):** 26 suites covering native-host embedding and Day-2 observability (`native-embed-obs`: release `staticlib`/`cdylib` in C, CPython, Node.js, and Bun; ELF symbol visibility and dynamic TLS; Build-ID/DWARF crash traces; `gperftools` CPU sampling; and tracked upstream gaps), pure-Blood `pkg/bsqlite` vs bundled C `libsqlite3 3.51.1` (bidirectional B-tree/WAL/FTS5/freelist/alternating handoff + `std.Tape` SQL fuzz), live TLS 1.3 (`tls.Unaudited` + `tls.awslc.Live` client/server vs Go `crypto/tls` + Rust `rustls 0.23.49`), RFC 5280 X.509 (`go-x509`, 18/18 incl. `GHSA-xgp8-3hg3-c2mh` and EKU), gRPC (`grpc-go` + Rust `tonic` + Blood server), HTTP/2 (`h2spec`), HTTP/1.1 framing (Go `net/http` + Rust `hyper`), Redis (`redis-server`), Cloud Spanner (`grpc++` emulator), TOML (`toml-test`), CommonMark 0.31.2, YAML (`yaml-test-suite`), JSON (`JSONTestSuite`), WHATWG URL (`WPT`), compression (`libzstd`/`liblz4`/`liblzma`/`zlib-rs`), Parquet (`parquet-rs`), and Arrow IPC (`arrow-rs`).
- **Benchmarks ([benchmarks/BENCHMARK_REPORT.md](benchmarks/BENCHMARK_REPORT.md)):** 58 checksum-verified pairs across 30 workloads on AMD EPYC 9354P (`BLOOD_CPU=native --release --opt 3`, `RUSTFLAGS="-C target-cpu=native"`, `CFLAGS="-O3 -march=native"` for bundled C `libsqlite3`, `GOAMD64=v3`, `taskset`-pinned `single=c28, srv=c29, par8=c16-23`, 120 ms warmup, 9 × 180 ms samples). Selected non-noisy (`CV <= 5.0%`) pairs below; the full report includes Go, `bsqlite-point-lookup-1000`, `bsqlite-range-agg-10k`, `url`/`commonmark`, 8-core `par8`, `zstd`, `argon2id-4m`, gRPC, HTTP/1.1, TLS 1.3, footprint (`15.1 MiB` binary incl. AWS-LC and `bsqlite`, `673.0 us` cold-start), setup disclosures, and every `NOISY` (`CV > 5.0%`) flag (`30/58` pairs on shared host load):

| Workload | Blood | Reference opponent | Ratio | CV% (B / E) |
|---|---|---|---|---|
| `bsqlite-insert-1000` | 390.2 us | C `libsqlite3` 3.51.1 (`NO_MUTEX`, `-march=native`): 449.4 us | 1.15x Blood | 2.4% / 3.1% |
| `json-8k-typed` | 6.9 us | Rust `sonic-rs` SIMD: 22.7 us / `serde_json`: 29.5 us | 3.31x / 4.31x Blood | 2.8% / 2.5%, 2.4% |
| `json-8k-parse` (DOM) | 20.7 us | Rust `sonic-rs` SIMD: 14.1 us / `serde_json`: 69.8 us | 1.47x Ext / 3.38x Blood | 2.3% / 4.0%, 3.3% |
| `toml-3k-parse` | 12.7 us | Rust `toml` 1.2: 100.1 us | 7.91x Blood | 4.4% / 3.2% |
| `yaml-4k-parse` | 13.1 us | Rust `yaml-rust2` 0.13: 204.0 us | 15.56x Blood | 4.8% / 2.4% |
| `lz4-frame-64k-roundtrip` | 141.8 us | C `liblz4` 1.10: 144.6 us | 1.02x Blood | 3.9% / 1.2% |
| `gzip-64k-roundtrip` | 424.7 us | Rust `flate2/zlib-rs` 1.2: 708.7 us | 1.67x Blood | 2.6% / 1.3% |
| `xz-64k-roundtrip` | 1.30 ms | C `liblzma`: 2.17 ms | 1.67x Blood | 1.8% / 2.3% |
| `parquet-64k-filter-sum` | 119.1 us | Rust `parquet-rs` 60.3: 119.8 us | 1.01x Blood | 1.8% / 2.2% |
| `arrow-ipc-4096-lz4` | 103.6 us | Rust `arrow-rs` 60.3: 222.6 us | 2.15x Blood | 1.6% / 3.3% |
| `aes256-gcm-64k` (`crypto.awslc`) | 162.3 us | Rust `aws-lc-rs` 1.20: 163.9 us / Go: 179.8 us | 1.01x / 1.11x Blood | 0.3% / 1.2%, 0.4% |
| `ed25519-sign-verify` (pure) | 60.0 us | Rust `aws-lc-rs` 1.20: 56.5 us / Go: 83.5 us | 1.06x Ext / 1.39x Blood | 1.7% / 3.6%, 1.0% |
| `sha256-64k` | 37.5 us | Rust `aws-lc-rs` 1.20: 37.3 us | 1.00x Blood | 0.5% / 0.2% |

## Verification

`pkg/verify` checks ([verify-blood-interop](.agents/skills/verify-blood-interop/SKILL.md), [COVERAGE.md](.agents/skills/verify-blood-interop/COVERAGE.md)) run uncached under `BLOOD_NO_VERDICT_CACHE=1` and `BLOOD_RT_SCRUB=1` across 18 finite state-space models, 33 `verify.breaks` mutation kills, 5 `ensures` postconditions, and 6 `@budget(max_heap_allocs: 0)` proofs:

- **9 models verify Blood packages directly:** `bsqlite.Database` (transactions, savepoints, `ROLLBACK TO`/`RELEASE`/`COMMIT`/`ROLLBACK` atomicity), `grpc.Deframer` (envelope framing, chunk splits, sticky poison), `http.H2Conn` (Sans-I/O RFC 9113 client/server streams, cancel, drain), `http.ws_decode_frame` (RFC 6455 framing/rejection), `tls.Tls` (TLS 1.3 record layer, `KeyUpdate`, post-update send, `close_notify`, sticky tamper fail-closed), `redis.Decoder` (chunk-split RESP3), and scratch/renderer reuse on `std.compress`, `pkg/yaml`, and `pkg/md`.
- **9 models verify `blood-interop` harness gates:** fail-closed redaction, scoreboard clearance scoping, `h2spec` RFC 9113 waiver classifier, NDJSON worker framing, parallel shard merge, worker/shrink liveness, compression mutant classification, and benchmark parity/noise gating.

`scripts/prove-empirical.sh` tests the compiled binaries against 11 injected faults, bad-replay, and dead-oracle checks (including relinked native symbol leaks and wrong checksums), `SIGINT` process-group and fork-grandchild reaping, 3x consecutive determinism across all 26 suites, and zero leaked oracle processes across all 17 binaries.

## Disclosure

Raw runs stay in gitignored `results/private/`, and public stdout goes through `SuiteReport.redact_for_public`.

- Crashes, traps, hangs, resource exhaustion, or untrusted-input parsing bugs go to `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`.
- Cleared semantic mismatches are filed individually with minimal single-file reproductions and no patches per `anomalyco/blood`'s `CONTRIBUTING.md`.
