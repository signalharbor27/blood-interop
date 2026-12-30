# blood-interop

External-oracle conformance and differential harnesses for [`anomalyco/blood`](https://github.com/anomalyco/blood) non-audit packages (pinned to Blood `0.0.27`).

## What This Tests

- **Slice 1 — Bidirectional `pkg/grpc` over cleartext `pkg/http` `h2c`** (addresses [`anomalyco/blood#9147`](https://github.com/anomalyco/blood/issues/9147)):
  - **`grpc`:** Runs a `bproto --grpc`-generated Blood client against a pinned `grpc-go v1.86.0` cleartext HTTP/2 (`h2c`) reference server over loopback (15 scenarios: unary, streaming, ASCII + `-bin` metadata, server-observed `grpc-timeout`, `gzip`/`deflate`/`zstd` wire compression, Trailers-Only & late status details, wire `RST_STREAM(CANCEL)` + channel reuse).
  - **`grpc-server`:** Runs a stock `grpc-go v1.86.0` client against Blood's `grpc.ServerConnection` over loopback (14 scenarios covering the reverse direction).
- **Slice 2 — `pkg/parquet` & `pkg/arrow` IPC against Apache `parquet-rs` / `arrow-rs` `60.3.0`:**
  - **`parquet`:** Verifies Blood `parquet.Writer` (`DataPageV1`, 4 codecs × PLAIN/dictionary/fallback/multi-page, IEEE CRC-32 verified by `parquet-rs` `crc` feature, 24 logical/physical types incl. `NaN`/`-0.0`/`Uint64.MAX`/`DecimalFixed`, 0-row & multi-row-group streaming, column-chunk statistics parity), Blood `parquet` reader (`sum`/`stats`/`filter_sum` on `parquet-rs` V1/V2/`DELTA_BINARY_PACKED` files), plus a seeded `std.Tape` + `std.tape.ShrinkCursor` differential fuzzer.
  - **`arrow`:** Bidirectional Arrow IPC v5 Stream and File (Feather v2) interop across `None`/`Lz4Frame`/`Zstd`, 8/64-byte alignment, flat + nested (`List`/`FixedSizeList`/`Struct`/`Dictionary`), zero-copy `BatchLayout`, non-zero `into_slice` offsets, plus a seeded `std.Tape` + `ShrinkCursor` differential fuzzer.

## Quickstart

Prerequisites: Blood `0.0.27`, Clang 16+ (`BLOOD_CC`), Go 1.26+, and Rust 1.88+.

```sh
# Run the full local gate (hygiene, blood check/lint/test + BLOOD_RT_SCRUB=1, Go & Rust self-tests, builds)
BLOOD_CC=clang-18 sh scripts/check.sh

# Run live external-oracle suites (stdout fails closed; inspect raw details in results/private/)
mkdir -p results/private
./target/blood-interop grpc --private-json results/private/grpc.json
./target/blood-interop grpc-server --private-json results/private/grpc-server.json
./target/blood-interop parquet --seed 42 --trials 50 --private-json results/private/parquet.json
./target/blood-interop arrow --seed 42 --trials 50 --private-json results/private/arrow.json
```

## Responsible Disclosure & Upstream Policy

- **Private first:** Raw test runs write to `results/private/` (gitignored). Any crash, trap, hang, resource exhaustion, or untrusted-input parsing defect is withheld and reported privately via `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`.
- **Clean upstream issues:** Cleared semantic/interop mismatches are filed individually with minimal single-file reproductions and no patches/fix prescriptions per `anomalyco/blood`'s `CONTRIBUTING.md`.
