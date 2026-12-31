<div align="center">

# blood-interop

**External-oracle conformance suites, differential fuzzers, and head-to-head benchmarks for [`anomalyco/blood`](https://github.com/anomalyco/blood).**

[![CI](https://github.com/signalharbor27/blood-interop/actions/workflows/ci.yml/badge.svg)](https://github.com/signalharbor27/blood-interop/actions/workflows/ci.yml)
![Blood 0.0.27](https://img.shields.io/badge/blood-0.0.27-black)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[Get started](#get-started) · [Conformance](docs/CONFORMANCE.md) · [Benchmarks](benchmarks/BENCHMARK_REPORT.md) · [Verification](#verification) · [Disclosure](#disclosure)

</div>

`blood-interop` tests Blood `0.0.27` packages against pinned Go, Rust, and C reference implementations and official test suites (`3,980/3,987` passing across 15 suites in ~0.35 s, with 7 known spec ambiguities withheld by default). Parallel `std.Tape` fuzzers emit deterministic `bt1_` replay tokens and cold-confirm shrunk failures in fresh oracle processes. Raw outputs write to gitignored `results/private/`; public stdout fails closed until cases are cleared by `<suite>:<oracle>:<case_id>`.

## Get started

Requires Blood `0.0.27`, Clang 16+ (`BLOOD_CC`), Go 1.27.3+, and Rust 1.89+. `redis-server` 7.4+ and the Linux Cloud Spanner Emulator are optional and skipped as documented non-goals when absent.

```sh
BLOOD_CC=clang-18 sh scripts/check.sh          # build, lint, self-test oracles, formal checks
sh scripts/run-all.sh                          # run all 15 conformance suites
BLOOD_CC=clang-18 sh scripts/bench-vs.sh       # head-to-head benchmarks (use ONLY=json,parquet to filter)
sh scripts/prove-empirical.sh                  # fault-injection, SIGINT-reap, and 3x determinism proofs
```

Targeted runs: `./target/blood-interop all --only md,yaml`, `./target/blood-interop parquet --trials 2000 --jobs 4`, `./target/blood-interop parquet --replay bt1_...`. See [docs/ADDING_A_TARGET.md](docs/ADDING_A_TARGET.md) to plug in a new suite or benchmark.

## Highlights

- **Conformance ([docs/CONFORMANCE.md](docs/CONFORMANCE.md)):** 15 suites covering gRPC (`grpc-go` + Rust `tonic` + Blood server), HTTP/2 (`h2spec`), HTTP/1.1 framing (Go `net/http` + Rust `hyper`), Redis (`redis-server`), Cloud Spanner (`grpc++` emulator), TOML (`toml-test`), CommonMark 0.31.2, YAML (`yaml-test-suite`), JSON (`JSONTestSuite`), WHATWG URL (`WPT`), compression (`libzstd`/`liblz4`/`liblzma`/`zlib-rs`), Parquet (`parquet-rs`), and Arrow IPC (`arrow-rs`).
- **Benchmarks ([benchmarks/BENCHMARK_REPORT.md](benchmarks/BENCHMARK_REPORT.md)):** 34 checksum-verified pairs on AMD EPYC 9354P (`BLOOD_CPU=native --release --opt 3`, `RUSTFLAGS="-C target-cpu=native"`, `GOAMD64=v3`, `taskset`-pinned `single=c26, srv=c27, par8=c8-15`, 120 ms warmup, 9 × 180 ms samples). Selected non-noisy (`CV <= 5.0%`) C/Rust pairs below; the full report includes Go, 8-core, `flate2/zlib-rs`, `comrak`, gRPC, HTTP/1.1, footprint (`6.0 MiB` binary, `548.0 us` cold-start), and every `NOISY` (`CV > 5.0%`) flag (`19/34` pairs on shared host load):

| Workload | Blood | SOTA C / Rust opponent | Ratio | CV% (B / E) |
|---|---|---|---|---|
| `json-8k-typed` | 6.2 us | Rust `sonic-rs` SIMD: 19.5 us / `serde_json`: 27.2 us | 3.16x / 4.42x Blood | 2.7% / 1.8%, 2.2% |
| `json-8k-parse` (DOM) | 18.0 us | Rust `sonic-rs` SIMD: 12.3 us / `serde_json`: 64.3 us | 1.47x Ext / 3.56x Blood | 2.1% / 4.8%, 2.3% |
| `toml-3k-parse` | 11.2 us | Rust `toml` 1.2: 87.1 us | 7.80x Blood | 3.4% / 1.4% |
| `yaml-4k-parse` | 11.7 us | Rust `yaml-rust2` 0.13: 175.6 us | 14.99x Blood | 3.1% / 1.1% |
| `lz4-frame-64k-roundtrip` | 128.7 us | C `liblz4` 1.10.0: 134.1 us | 1.04x Blood | 0.6% / 0.8% |
| `zstd-64k-roundtrip` | 205.7 us | C `libzstd` 1.6.0 L3: 170.9 us | 1.20x Ext | 2.0% / 2.2% |
| `parquet-64k-filter-sum` | 116.8 us | Rust `parquet-rs` 60.3.0: 111.7 us | 1.04x Ext | 4.0% / 1.2% |
| `arrow-ipc-4096-lz4` | 95.2 us | Rust `arrow-rs` 60.3.0: 196.7 us | 2.07x Blood | 2.0% / 0.9% |

## Verification

`pkg/verify` checks ([verify-blood-interop](.agents/skills/verify-blood-interop/SKILL.md), [COVERAGE.md](.agents/skills/verify-blood-interop/COVERAGE.md)) run uncached under `BLOOD_NO_VERDICT_CACHE=1` and `BLOOD_RT_SCRUB=1` across 16 finite state-space models, 31 `verify.breaks` mutation kills, 5 `ensures` postconditions, and 6 `@budget(max_heap_allocs: 0)` proofs:

- **7 models verify Blood packages directly:** `grpc.Deframer` (envelope framing, chunk splits, sticky poison), `http.H2Conn` (Sans-I/O RFC 9113 client/server streams, cancel, drain), `http.ws_decode_frame` (RFC 6455 framing/rejection), `redis.Decoder` (chunk-split RESP3), and scratch/renderer reuse on `std.compress`, `pkg/yaml`, and `pkg/md`.
- **9 models verify `blood-interop` harness gates:** fail-closed redaction, scoreboard clearance scoping, `h2spec` RFC 9113 waiver classifier, NDJSON worker framing, parallel shard merge, worker/shrink liveness, compression mutant classification, and benchmark parity/noise gating.

`scripts/prove-empirical.sh` tests the compiled binaries against 6 injected faults, `SIGINT` process-group reaping, 3x consecutive determinism across all 15 suites, and zero leaked oracle processes.

## Disclosure

Raw runs stay in gitignored `results/private/`, and public stdout goes through `SuiteReport.redact_for_public`.

- Crashes, traps, hangs, resource exhaustion, or untrusted-input parsing bugs go to `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`.
- Cleared semantic mismatches are filed individually with minimal single-file reproductions and no patches per `anomalyco/blood`'s `CONTRIBUTING.md`.
