<div align="center">

# blood-interop

**External-oracle conformance suites, differential fuzzers, and head-to-head benchmarks for [`anomalyco/blood`](https://github.com/anomalyco/blood).**

[![CI](https://github.com/signalharbor27/blood-interop/actions/workflows/ci.yml/badge.svg)](https://github.com/signalharbor27/blood-interop/actions/workflows/ci.yml)
![Blood 0.0.28](https://img.shields.io/badge/blood-0.0.28-black)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[Get started](#get-started) · [Conformance](docs/CONFORMANCE.md) · [Benchmarks](benchmarks/BENCHMARK_REPORT.md) · [Verification](#verification) · [Disclosure](#disclosure)

</div>

`blood-interop` tests Blood `0.0.28` packages against pinned Go, Rust, and C reference implementations and official test suites (`4,086/4,093` passing across 24 suites in ~0.38 s, with 7 known spec ambiguities withheld by default). Parallel `std.Tape` fuzzers emit deterministic `bt1_` replay tokens and cold-confirm shrunk failures in fresh oracle processes. Raw outputs write to gitignored `results/private/`; public stdout fails closed until cases are cleared by `<suite>:<oracle>:<case_id>`.

## Get started

Requires Blood `0.0.28`, Clang 16+ (`BLOOD_CC`), Go 1.27.3+, and Rust 1.89+. `redis-server` 7.4+ and the Linux Cloud Spanner Emulator are optional and skipped as documented non-goals when absent.

```sh
BLOOD_CC=clang-18 sh scripts/check.sh          # build, lint, self-test oracles, formal checks
sh scripts/run-all.sh                          # run all 24 conformance suites
BLOOD_CC=clang-18 sh scripts/bench-vs.sh       # head-to-head benchmarks (use ONLY=crypto,tls to filter)
sh scripts/prove-empirical.sh                  # fault-injection, SIGINT-reap, and 3x determinism proofs
```

Targeted runs: `./target/blood-interop all --only tls,tls-server,x509`, `./target/blood-interop parquet --trials 2000 --jobs 4`, `./target/blood-interop parquet --replay bt1_...`. See [docs/ADDING_A_TARGET.md](docs/ADDING_A_TARGET.md) to plug in a new suite or benchmark.

## Highlights

- **Conformance ([docs/CONFORMANCE.md](docs/CONFORMANCE.md)):** 24 suites covering live TLS 1.3 (`tls.Unaudited` + `tls.awslc.Live` client/server vs Go `crypto/tls` + Rust `rustls 0.23.49`), RFC 5280 X.509 (`go-x509`, 18/18 incl. `GHSA-xgp8-3hg3-c2mh` and EKU), gRPC (`grpc-go` + Rust `tonic` + Blood server), HTTP/2 (`h2spec`), HTTP/1.1 framing (Go `net/http` + Rust `hyper`), Redis (`redis-server`), Cloud Spanner (`grpc++` emulator), TOML (`toml-test`), CommonMark 0.31.2, YAML (`yaml-test-suite`), JSON (`JSONTestSuite`), WHATWG URL (`WPT`), compression (`libzstd`/`liblz4`/`liblzma`/`zlib-rs`), Parquet (`parquet-rs`), and Arrow IPC (`arrow-rs`).
- **Benchmarks ([benchmarks/BENCHMARK_REPORT.md](benchmarks/BENCHMARK_REPORT.md)):** 55 checksum-verified pairs across 27 workloads on AMD EPYC 9354P (`BLOOD_CPU=native --release --opt 3`, `RUSTFLAGS="-C target-cpu=native"`, `GOAMD64=v3`, `taskset`-pinned `single=c26, srv=c27, par8=c8-15`, 120 ms warmup, 9 × 180 ms samples). Selected non-noisy (`CV <= 5.0%`) pairs below; the full report includes Go, 8-core, `json-8k-typed`, `lz4`/`gzip`, Parquet/Arrow, `argon2id-4m`, gRPC, HTTP/1.1, footprint (`10.3 MiB` binary incl. AWS-LC, `523.0 us` cold-start), setup disclosures, and every `NOISY` (`CV > 5.0%`) flag (`30/55` pairs on shared host load):

| Workload | Blood | Reference opponent | Ratio | CV% (B / E) |
|---|---|---|---|---|
| `json-8k-parse` (DOM) | 18.7 us | Rust `sonic-rs` SIMD: 12.1 us / `serde_json`: 62.2 us | 1.54x Ext / 3.32x Blood | 2.4% / 1.3%, 2.8% |
| `toml-3k-parse` | 11.0 us | Rust `toml` 1.2: 85.3 us | 7.74x Blood | 3.9% / 1.9% |
| `yaml-4k-parse` | 11.2 us | Rust `yaml-rust2` 0.13: 172.9 us | 15.39x Blood | 3.9% / 1.2% |
| `url-256-corpus` | 29.4 us | Rust `Servo url` 2.5: 124.9 us | 4.25x Blood | 2.9% / 4.3% |
| `commonmark-652-corpus` | 234.4 us | Rust `comrak` 1.5: 1.13 ms | 4.83x Blood | 5.0% / 3.0% |
| `zstd-64k-roundtrip` | 197.8 us | C `libzstd` 1.6.0 L3: 166.9 us | 1.19x Ext | 2.1% / 1.3% |
| `xz-64k-roundtrip` | 1.14 ms | C `liblzma`: 1.90 ms | 1.67x Blood | 3.8% / 2.2% |
| `sha256-64k` | 34.9 us | Rust `aws-lc-rs` 1.20: 34.9 us | 1.00x Blood | 0.1% / 0.1% |
| `chacha20-poly1305-64k` | 174.9 us | Rust `aws-lc-rs` 1.20: 189.9 us | 1.09x Blood | 0.2% / 4.9% |
| `aes256-gcm-64k` (`crypto.awslc`) | 152.4 us | Rust `aws-lc-rs` 1.20: 151.8 us / Go: 164.8 us | 1.00x / 1.08x Blood | 0.4% / 0.1%, 0.6% |
| `ed25519-sign-verify` (pure) | 55.2 us | Rust `aws-lc-rs` 1.20: 49.0 us / Go: 75.9 us | 1.12x Ext / 1.37x Blood | 0.8% / 1.4%, 2.2% |
| `tls13-server-echo-100x16k` | 6.83 ms (`tls.awslc`) / 7.19 ms (pure) | Go `crypto/tls`: 6.46 ms | 1.06x / 1.11x Ext | 3.7%, 2.6% / 4.3% |

## Verification

`pkg/verify` checks ([verify-blood-interop](.agents/skills/verify-blood-interop/SKILL.md), [COVERAGE.md](.agents/skills/verify-blood-interop/COVERAGE.md)) run uncached under `BLOOD_NO_VERDICT_CACHE=1` and `BLOOD_RT_SCRUB=1` across 17 finite state-space models, 32 `verify.breaks` mutation kills, 5 `ensures` postconditions, and 6 `@budget(max_heap_allocs: 0)` proofs:

- **8 models verify Blood packages directly:** `grpc.Deframer` (envelope framing, chunk splits, sticky poison), `http.H2Conn` (Sans-I/O RFC 9113 client/server streams, cancel, drain), `http.ws_decode_frame` (RFC 6455 framing/rejection), `tls.Tls` (TLS 1.3 record layer, `KeyUpdate`, post-update send, `close_notify`, sticky tamper fail-closed), `redis.Decoder` (chunk-split RESP3), and scratch/renderer reuse on `std.compress`, `pkg/yaml`, and `pkg/md`.
- **9 models verify `blood-interop` harness gates:** fail-closed redaction, scoreboard clearance scoping, `h2spec` RFC 9113 waiver classifier, NDJSON worker framing, parallel shard merge, worker/shrink liveness, compression mutant classification, and benchmark parity/noise gating.

`scripts/prove-empirical.sh` tests the compiled binaries against 7 injected faults, `SIGINT` process-group reaping, 3x consecutive determinism across all 24 suites, and zero leaked oracle processes across all 15 binaries.

## Disclosure

Raw runs stay in gitignored `results/private/`, and public stdout goes through `SuiteReport.redact_for_public`.

- Crashes, traps, hangs, resource exhaustion, or untrusted-input parsing bugs go to `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`.
- Cleared semantic mismatches are filed individually with minimal single-file reproductions and no patches per `anomalyco/blood`'s `CONTRIBUTING.md`.
