# blood-interop

External-oracle conformance, formal verification (`pkg/verify`), and differential fuzzing platform for [`anomalyco/blood`](https://github.com/anomalyco/blood) non-audit packages (pinned to Blood `0.0.27`).

## Multi-Oracle Coverage

| Suite | Blood Target | External Oracle(s) | Scope |
|---|---|---|---|
| `grpc` (Go) | `pkg/grpc` + `bproto --grpc` client | `grpc-go v1.86.0` (Go) | 15 scenarios: unary, streaming, ASCII + `-bin` metadata, server-observed `grpc-timeout`, `gzip`/`deflate`/`zstd` wire compression, Trailers-Only status details, wire `RST_STREAM(CANCEL)` + channel reuse |
| `grpc` (Rust) | `pkg/grpc` + `bproto --grpc` client | `tonic 0.14.11` / `hyper` / `h2` (Rust) | Same 15 scenarios against an independent Rust HTTP/2+gRPC stack, cross-checking RFC 9113 §8.2.1 `grpc-message` edge-space percent-encoding |
| `grpc-server` | `pkg/grpc` `ServerConnection` | `grpc-go v1.86.0` client (Go) | 14 reverse-interop scenarios verifying Blood as a live HTTP/2 gRPC server |
| `h2spec` | `pkg/http` `H2Socket` (`h2c`) | `h2spec v2.2.1` (Go) | Full 145-case RFC 7540/9113 HTTP/2 + HPACK conformance suite |
| `spanner` | `pkg/grpc` `Channel` (`h2c`) | Google Cloud Spanner Emulator `v1.5.50` (`grpc++`, C++) | Real C++ `grpc++` wire interop: `InstanceAdmin`, `DatabaseAdmin` DDL, Sessions, RW Transaction + gzip DML + `Commit`, gzip `ExecuteStreamingSql`, C++ `NotFound` + channel reuse |
| `parquet` | `pkg/parquet` writer & reader | Apache `parquet-rs 60.3.0` (Rust) | 10 deterministic + `std.Tape` differential fuzz suites: 4 codecs × PLAIN/dict/fallback/multi-page, strict IEEE CRC-32 + depth-bounded Thrift `PageHeader` verification, 24 logical types, 12 `parquet-rs` V1/V2/`DELTA_BINARY_PACKED` reader parity files, 3-RG pruning matrix (`Eq`/`Ne`/`Lt`/`Le`/`Gt`/`Ge`), negative bounds, `--replay` |
| `arrow` | `pkg/arrow` IPC Stream & File | Apache `arrow-rs 60.3.0` (Rust) | 8 bidirectional + `std.Tape` differential fuzz suites: Stream & Feather v2 File, `None`/`Lz4Frame`/`Zstd`, 8/64 alignment, flat + nested (`List`/`FixedSizeList`/`Struct`/`Dictionary`), zero-copy `BatchLayout` & `into_slice`, negative bounds, `--replay` |
| Formal (`pkg/verify`) | `pkg/interop`, `pkg/parquet_interop` | Built-in `pkg/verify` BFS + `conform` + `breaks` | Exhaustive BFS `explore`, temporal `liveness`, production `verify.Sut` `conform` (144 states of `SuiteReport.redact_for_public`), and 8 fail-first mutation kills (`BLOOD_NO_VERDICT_CACHE=1`) |

## Quickstart

Prerequisites: Blood `0.0.27`, Clang 16+ (`BLOOD_CC`), Go 1.26+, and Rust 1.88+ (plus optional `/tmp/cloud-spanner-emulator/emulator_main` for the C++ `spanner` suite).

```sh
# 1. Full local gate (hygiene, blood check/lint, uncached pkg/verify + scrub tests, Go -race & Rust --locked self-tests, builds)
BLOOD_CC=clang-18 sh scripts/check.sh

# 2. Run the entire multi-oracle conformance matrix (stdout fails closed; raw output in results/private/all.json)
sh scripts/run-all.sh

# 3. Run individual suites or replay a bt1_ differential token
./target/blood-interop grpc --server-bin ./target/grpc-tonic-rs --oracle-name tonic-rs
./target/blood-interop h2spec --private-json results/private/h2spec.json
./target/blood-interop spanner --private-json results/private/spanner.json
./target/blood-interop parquet --replay bt1_...
```

## Responsible Disclosure & Upstream Policy

- **Private first:** Raw test runs write to `results/private/` (gitignored). Public stdout fails closed via `SuiteReport.redact_for_public`. Crashes, traps, hangs, resource exhaustion, or untrusted-input parsing defects go to `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`.
- **Clean upstream issues:** Cleared semantic/interop mismatches are filed individually with minimal single-file reproductions and no patches or fix prescriptions per `anomalyco/blood`'s `CONTRIBUTING.md`.
