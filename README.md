<div align="center">

# blood-interop

**External-oracle conformance suites, differential fuzzers, and head-to-head benchmarks for [`anomalyco/blood`](https://github.com/anomalyco/blood).**

[Get started](#get-started) · [Conformance](#conformance) · [Benchmarks](#benchmarks) · [Verification](#verification) · [Disclosure](#disclosure)

</div>

`blood-interop` tests non-audit packages in Blood `0.0.27` against pinned Go, Rust, and C reference implementations and official test suites (`3,980/3,987` passing across 15 suites in ~0.35 s). Parallel `std.Tape` fuzzers emit deterministic `bt1_` replay tokens and cold-confirm shrunk failures in fresh oracle processes. Raw runs write to gitignored `results/private/`; public stdout withholds uncleared failures until cleared by `<suite>:<oracle>:<case_id>`.

## Get started

Requires Blood `0.0.27`, Clang 16+ (`BLOOD_CC`), Go 1.26+, and Rust 1.88+. `redis-server` 7.4+ and the Linux Cloud Spanner Emulator are optional and skipped as documented non-goals when absent.

```sh
# build, self-test every oracle, run lint + formal checks
BLOOD_CC=clang-18 sh scripts/check.sh

# run all 15 conformance suites
sh scripts/run-all.sh

# targeted suites, heavier fuzzing, or failure replay
./target/blood-interop all --only md,yaml
./target/blood-interop parquet --rs-oracle-bin ./target/parquet-arrow-rs --trials 2000 --jobs 4
./target/blood-interop parquet --replay bt1_...

# head-to-head benchmarks (full or filtered), microbenchmarks, empirical proofs
BLOOD_CC=clang-18 sh scripts/bench-vs.sh
ONLY=json,yaml,parquet BLOOD_CC=clang-18 sh scripts/bench-vs.sh
BLOOD_CC=clang-18 blood bench
sh scripts/prove-empirical.sh
```

See [docs/ADDING_A_TARGET.md](docs/ADDING_A_TARGET.md) to add a suite or benchmark.

## Conformance

| Suite | Blood target | External oracle | Result | Scope |
|---|---|---|---:|---|
| `grpc` (Go) | `pkg/grpc` + `bproto --grpc` | `grpc-go v1.86.0` | 14/15 | Unary, streaming, metadata, server deadlines, `gzip`/`deflate`/`zstd`, Trailers-Only, `RST_STREAM(CANCEL)` |
| `grpc` (Rust) | `pkg/grpc` + `bproto --grpc` | `tonic 0.14.11` / `hyper` / `h2` | 15/15 | Same 15 cases plus asymmetric compression and RFC 9113 `grpc-message` percent-encoding |
| `grpc-server` | `pkg/grpc` `ServerConnection` | `grpc-go v1.86.0` client | 15/15 | Blood as live `h2c` gRPC server (including timeout and cancel reuse) |
| `h2spec` | `pkg/http` `H2Socket` (`h2c`) | `h2spec v2.2.1` (5 shards) | 143/145 | RFC 7540/9113 HTTP/2 + HPACK cases and same-connection `PRIORITY` probe |
| `http1-framing` | `pkg/http` `BoundServer` | Go `net/http` + Rust `hyper 1.13` | 32/36 | 3-way RFC 9112 framing and smuggling differential (`CL+TE`, bare LF, `obs-fold`, Host, chunks) |
| `redis` | `pkg/redis` | `redis-server 7.4.12` | 10/10 | RESP2/RESP3, binary/NUL, collections, 1,000-cmd `RespTape` pipeline, `MULTI`/`EXEC`/`WATCH`, Lua, Pub/Sub, `SCAN` |
| `spanner` | `pkg/grpc` `Channel` (`h2c`) | Cloud Spanner Emulator (`grpc++`) | 6/6 | DDL, sessions, RW txn + gzip DML, streaming `BatchWrite`, 4-way concurrent SQL, `NotFound` reuse |
| `toml` | `pkg/toml` | `toml-test v2.2.0` | 1,360/1,360 | Valid and invalid TOML 1.0.0 and 1.1.0 cases |
| `md` | `pkg/md` | CommonMark 0.31.2 `spec.json` | 652/652 | Official spec examples (self-checked against `goldmark`) |
| `yaml` | `pkg/yaml` | `yaml-test-suite data-2022-01-17` | 402/402 | 308 valid `test.event` matches and 94 invalid rejections |
| `json` | `std/json` `decode_value_bytes` | `nst/JSONTestSuite` | 318/318 | RFC 8259 (`95 y_`, `188 n_`, `35 i_`) |
| `url` | `std/url` | WPT `urltestdata.json` | 987/987 | WHATWG URL parser across all 11 components |
| `compress` | `std.compress.{zstd,gzip}`, `pkg/{lz4,xz}` | C `libzstd`, `liblz4`, `liblzma`, `flate2` | 8/8 | Bidirectional corpus, bomb/truncation guards, parallel `std.Tape` mutant fuzzing |
| `parquet` | `pkg/parquet` writer & reader | Apache `parquet-rs 60.3.0` | 10/10 | 4 codecs, PLAIN/dict/multi-page, Thrift CRC-32, 24 types, reader stats parity, 3-RG pruning, fuzz + `--replay` |
| `arrow` | `pkg/arrow` IPC Stream & File | Apache `arrow-rs 60.3.0` | 8/8 | Stream & Feather v2, `None`/`Lz4Frame`/`Zstd`, 8/64 alignment, nested/dict, slicing, fuzz + `--replay` |

The 7 non-passing cases in `all` are known spec ambiguities: 1 gRPC (`grpc-go` trailers-only edge-space message), 2 HTTP/2 (`h2spec` RFC 7540 §5.3.1 vs RFC 9113 §5.3 `PRIORITY` deprecation), and 4 HTTP/1.1 (Go `net/http` vs Rust `hyper` RFC 9112 disagreements). All 7 stay withheld until explicitly cleared.

## Benchmarks

AMD EPYC 9354P (Linux 5.4), `BLOOD_CPU=native --release --opt 3`, `RUSTFLAGS="-C target-cpu=native"`, `GOAMD64=v3`. Single-core runs pin to `taskset -c 2` and 8-core runs pin to `taskset -c 0-7` (120 ms warmup, 9 × 180 ms samples). All 27 pairs matched checksums; 10 pairs exceeded `CV > 5.0%` (`NOISY`, shared host load). Full tables, p95, CV%, and footprint numbers are in [benchmarks/BENCHMARK_REPORT.md](benchmarks/BENCHMARK_REPORT.md).

| Workload | Blood | External | Ratio | Out bytes (B / E) |
|---|---|---|---|---|
| `json-8k-typed` | 6.8 us (1,072.8 MiB/s) | Rust `serde_json`: 29.5 us / Go `encoding/json`: 73.2 us | 4.36x / 10.83x Blood | 7,607 / 7,607 |
| `par8-json-typed-128` (8 cores) | 314.6 us (2,951.7 MiB/s) | Rust 8-thread pool: 1.46 ms / Go 8-worker pool: 3.76 ms | 4.63x / 11.95x Blood | 973,696 / 973,696 |
| `json-8k-parse` (DOM, `f64` checksum) | 20.8 us (349.5 MiB/s) | Rust `serde_json`: 71.0 us / Go `encoding/json`: 233.1 us | 3.42x / 11.23x Blood | 7,607 / 7,607 |
| `yaml-4k-parse` (fresh doc) | 13.1 us (328.2 MiB/s) | Go `gopkg.in/yaml.v3`: 398.2 us | 30.29x Blood | 4,525 / 4,525 |
| `toml-3k-parse` | 12.6 us (276.7 MiB/s) | Go `BurntSushi/toml`: 265.3 us | 21.06x Blood | 3,654 / 3,654 |
| `url-256-corpus` | 32.7 us (684.9 MiB/s) | Go `net/url.Parse`: 156.6 us | 4.79x Blood | 256 / 256 |
| `commonmark-652-corpus` | 309.7 us (45.9 MiB/s) | Go `goldmark` 1.7.8: 3.06 ms | 9.88x Blood | 27,572 / 27,572 |
| `lz4-frame-64k-roundtrip` | 132.5 us (522.6 MiB/s) | C `liblz4` 1.10.0: 137.9 us | 1.04x Blood | 10,671 / 10,675 |
| `zstd-64k-roundtrip` | 220.6 us (313.9 MiB/s) | C `libzstd` 1.6.0 L1: 170.7 us / L3: 183.8 us | 1.30x / 1.20x Ext | 5,919 / 5,186, 5,852 |
| `par8-zstd-64k-64` (8 cores) | 4.93 ms (898.6 MiB/s) | C `libzstd` 1.6.0 L3 8-thread pool: 4.36 ms | 1.14x Ext | 378,816 / 374,528 |
| `gzip-64k-roundtrip` | 418.9 us (165.3 MiB/s) | Rust `flate2/miniz_oxide` 1.2.0 L6: 830.9 us | 1.98x Blood | 5,770 / 5,219 |
| `xz-64k-roundtrip` | 1.22 ms (56.6 MiB/s) | C `liblzma` L1: 2.06 ms | 1.69x Blood | 5,088 / 3,964 |
| `parquet-64k-filter-sum` (8 RGs, 7 pruned) | 120.8 us (8,275 q/s) | Rust `parquet-rs` direct `ColumnReader`: 123.6 us | 1.02x Blood | 82 / 82 |
| `parquet-4096-zstd` (write + 3-col scan) | 660.5 us (124.1 MiB/s) | Rust `parquet-rs` direct `ColumnReader`: 537.9 us | 1.23x Ext | 14,774 / 12,974 |
| `arrow-ipc-4096-lz4` | 103.7 us (602.4 MiB/s) | Rust `arrow-rs` 60.3.0: 207.2 us | 2.00x Blood | 17,544 / 17,544 |
| `http1-keepalive-4000` (8×500 GET) | 61.39 ms (65,162 req/s) | Go `net/http`: 59.24 ms / Rust `hyper 1.13`: 60.21 ms | 1.03x / 1.02x Ext | 1,024,000 / 1,024,000 |
| `grpc-server-mux-16x100` (16 H2 streams) | 21.33 ms (74,996 RPC/s) | Rust `tonic`: 28.93 ms / Go `grpc-go`: 36.57 ms | 1.36x / 1.71x Blood | 409,600 / 409,600 |
| `grpc-server-unary-1000` | 44.81 ms (22,315 RPC/s) | Rust `tonic`: 49.39 ms / Go `grpc-go`: 64.96 ms | 1.10x / 1.45x Blood | 256,000 / 256,000 |
| `grpc-unary-1000-vs-tonic` (client) | 36.84 ms (27,145 RPC/s) | Go typed `grpc-go` client: 50.22 ms | 1.36x Blood | 256,000 / 256,000 |
| `grpc-unary-1000-vs-go` (client) | 44.39 ms (22,527 RPC/s) | Go typed `grpc-go` client: 56.21 ms | 1.27x Blood | 256,000 / 256,000 |

Notes: `grpc-server-*` and `grpc-unary-*` use clean echo-only servers with typed structs, `TCP_NODELAY`, and no inspection middleware. `rust-flate2-1.2.0` uses its default pure-Rust `miniz_oxide` backend with reusable `Compress`/`Decompress` state. `blood-pkg-xz` emits larger output (`5,088 B` vs `3,964 B`). `json-8k-parse` runs the same `f64` numeric checksum across all three engines; Blood converts number strings during the timed walk and stores objects as flat key/value arrays (`BTreeMap` in Rust, `map[string]any` in Go). `yaml-4k-parse` allocates fresh docs per iteration on both sides (zero-copy scalar slices in Blood vs owned strings in Go `yaml.Node`).

Footprint: `blood-interop` is `6.0 MiB` with `483.0 us` cold-start (`--help`) and `5.0 MiB` peak RSS on `grpc-unary-1000-vs-tonic` (`5.3 MiB` on `grpc-unary-1000-vs-go`) vs `18.4 MiB` for `grpc-go-oracle`.

## Verification

Formal checks ([verify-blood-interop](.agents/skills/verify-blood-interop/SKILL.md)) cover 13 `pkg/verify` state-space models (11 live `verify.Sut` bindings, 2 `@derive(verify.Statechart)`, 2 `verify.Temporal` liveness proofs, 24 `verify.breaks` mutation kills), `verify.property` and `verify.compare` checks, 5 `ensures` postconditions, 6 `@budget(max_heap_allocs: 0)` proofs, and `MemFs`/`Clock.Test` tests, all run uncached under `BLOOD_NO_VERDICT_CACHE=1` and `BLOOD_RT_SCRUB=1`.

`scripts/prove-empirical.sh` checks the compiled binaries against 6 injected faults (lying JSON, Markdown, YAML, and URL workers, bad `--replay` token, dead gRPC oracle), `SIGINT` process-group reaping, 3x consecutive determinism across all 15 suites, and zero leaked oracle processes.

## Disclosure

Raw runs stay in gitignored `results/private/`, and public stdout goes through `SuiteReport.redact_for_public`.

- Crashes, traps, hangs, resource exhaustion, or untrusted-input parsing bugs go to `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`.
- Cleared semantic mismatches are filed individually with minimal single-file reproductions and no patches per `anomalyco/blood`'s `CONTRIBUTING.md`.
