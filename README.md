# blood-interop

External-oracle conformance suites, differential fuzzing, formal models (`pkg/verify`), and head-to-head benchmarks for non-audit packages in [`anomalyco/blood`](https://github.com/anomalyco/blood) (pinned to Blood `0.0.27`).

## Conformance Suites (15 suites, 3,979/3,986 passing in ~130 ms)

| Suite | Blood target | External oracle | Coverage |
|---|---|---|---|
| `grpc` (Go) | `pkg/grpc` + `bproto --grpc` client | `grpc-go v1.86.0` | 15 cases: unary, streaming, ASCII/`-bin` metadata, server-observed `grpc-timeout`, `gzip`/`deflate`/`zstd` wire compression, Trailers-Only status details, `RST_STREAM(CANCEL)` + channel reuse |
| `grpc` (Rust) | `pkg/grpc` + `bproto --grpc` client | `tonic 0.14.11` / `hyper` / `h2` | Same 15 cases against Rust HTTP/2 + gRPC, checking asymmetric outbound compression and RFC 9113 §8.2.1 `grpc-message` percent-encoding |
| `grpc-server` | `pkg/grpc` `ServerConnection` | `grpc-go v1.86.0` client | 14 reverse-interop cases running Blood as a live `h2c` gRPC server |
| `h2spec` | `pkg/http` `H2Socket` (`h2c`) | `h2spec v2.2.1` (5 parallel shards) | All 145 RFC 7540/9113 HTTP/2 + HPACK cases and a same-connection `PRIORITY` probe |
| `http1-framing` | `pkg/http` `BoundServer` | Go `net/http` + Rust `hyper 1.13` | 36-case 3-way RFC 9112 framing and request-smuggling differential (`CL+TE`, bare LF, `obs-fold`, chunk headers, Host rules) |
| `redis` | `pkg/redis` `Client` + `Pipeline` + `RespTape` | Live `redis-server` (version reported via `HELLO 3`) | 10 cases: RESP3 `HELLO 3` & RESP2 parity, binary/NUL payloads, collections, 1,000-cmd >16 KiB interleaved pipeline + `RespTape`, `MULTI`/`EXEC`/`WATCH`, Lua RESP3 Map/Set/Verbatim/BigNumber, Pub/Sub push inbox, `SCAN` |
| `spanner` | `pkg/grpc` `Channel` (`h2c`) | Cloud Spanner Emulator (`grpc++`, C++) | 6 cases: `InstanceAdmin`, `DatabaseAdmin` DDL, Sessions, RW Txn + gzip DML + `Commit`, streaming `BatchWrite`, 4-way concurrent gzip `ExecuteStreamingSql`, `NotFound` + reuse |
| `toml` | `pkg/toml` | `toml-test v2.2.0` | 1,360 valid + invalid cases across TOML 1.0.0 and 1.1.0 |
| `md` | `pkg/md` | CommonMark 0.31.2 `spec.json` | 652 official spec examples (self-tested 652/652 against `goldmark`) |
| `yaml` | `pkg/yaml` | `yaml-test-suite data-2022-01-17` | 402 cases (308 valid `test.event` + 94 invalid rejections) |
| `json` | `std/json` `decode_value_bytes` | `nst/JSONTestSuite` | 318 RFC 8259 cases (`95 y_`, `188 n_`, `35 i_`) |
| `url` | `std/url` | WPT `urltestdata.json` | 987 WHATWG URL cases across all 11 components |
| `compress` | `std.compress.{zstd,gzip}`, `pkg/{lz4,xz}` | C `libzstd`, `liblz4`, `liblzma`, `flate2` | Bidirectional multi-level corpus, bomb/truncation & gzip zero-padding guards, parallel `std.Tape` mutant fuzzing |
| `parquet` | `pkg/parquet` writer & reader | Apache `parquet-rs 60.3.0` | 4 codecs, PLAIN/dict/fallback/multi-page, strict Thrift CRC-32, 24 logical types, 12 reader parity files, 3-RG pruning matrix, parallel `std.Tape` fuzzing, `--replay` |
| `arrow` | `pkg/arrow` IPC Stream & File | Apache `arrow-rs 60.3.0` | Stream & Feather v2, `None`/`Lz4Frame`/`Zstd`, 8/64 alignment, nested/dict types, zero-copy slicing, parallel `std.Tape` fuzzing, `--replay` |

The 7 non-passing cases in `all` are known spec-ambiguity cases (3 RFC 9113 vs RFC 7540 differences, 4 Go `net/http` vs Rust `hyper` HTTP/1.1 disagreements), all withheld by default until explicitly cleared.

## Head-to-Head Benchmarks (27/27 checksums matched; 16/27 pairs flagged `NOISY`)

Run on an AMD EPYC 9354P (Linux 5.4) with native CPU tuning on every engine (`BLOOD_CPU=native --release --opt 3`, `RUSTFLAGS="-C target-cpu=native"`, `GOAMD64=v3`), `taskset` core pinning, reusable contexts/buffers and persistent 8-thread worker pools on both sides, 120 ms warmup, and 9 × 180 ms samples. Sixteen pairs exceeded `CV > 5.0%` (`NOISY`, mostly loopback-IPC and short-loop workloads); full tables, raw CV%, and notes are in [benchmarks/BENCHMARK_REPORT.md](benchmarks/BENCHMARK_REPORT.md).

| Workload | Blood | External | Ratio | Out bytes (B / E) |
|---|---|---|---|---|
| `json-8k-typed` (`@derive(std.Json)`) | 6.5 us (1,115.0 MiB/s) | Rust `serde_json` derive: 26.2 us / Go struct: 65.5 us | 4.03x / 10.06x Blood | 7,607 / 7,607 |
| `par8-json-typed-128` (8 cores) | 279.8 us (3,319.2 MiB/s) | Rust 8-thread pool: 1.29 ms / Go 8 goroutines: 3.69 ms | 4.61x / 13.20x Blood | 973,696 / 973,696 |
| `json-8k-parse` (DOM) | 17.6 us (413.3 MiB/s) | Rust `serde_json`: 62.2 us / Go `encoding/json`: 220.7 us | 3.54x / 12.57x Blood | 7,607 / 7,607 |
| `yaml-4k-parse` (`ParseScratch`/`Doc`) | 13.9 us (310.7 MiB/s) | Go `gopkg.in/yaml.v3`: 325.1 us | 23.41x Blood | 4,525 / 4,525 |
| `toml-3k-parse` | 10.7 us (326.1 MiB/s) | Go `BurntSushi/toml`: 220.5 us | 20.64x Blood | 3,654 / 3,654 |
| `url-256-corpus` | 30.8 us (727.4 MiB/s) | Go `net/url.Parse`: 103.7 us | 3.37x Blood | 256 / 256 URLs |
| `commonmark-652-corpus` | 242.6 us (58.6 MiB/s) | Go `goldmark` 1.7.8: 2.62 ms | 10.78x Blood | 27,572 / 27,572 |
| `lz4-frame-64k-roundtrip` | 130.0 us (532.8 MiB/s) | C `liblz4` 1.10.0 (reusable `LZ4F` ctx): 132.2 us | 1.02x Blood | 10,671 / 10,675 |
| `zstd-64k-roundtrip` | 199.5 us (347.1 MiB/s) | C `libzstd` 1.6.0 L1: 158.2 us / L3: 170.8 us | 1.27x / 1.16x Ext | 5,919 / 5,186, 5,852 |
| `par8-zstd-64k-64` (8 cores) | 4.15 ms (1,067.4 MiB/s) | C `libzstd` 1.6.0 L3 8-thread pool: 4.00 ms | 1.04x Ext | 378,816 / 374,528 |
| `gzip-64k-roundtrip` | 377.5 us (183.4 MiB/s) | Rust `flate2/miniz_oxide` L6: 821.5 us | 2.18x Blood | 5,770 / 5,219 |
| `xz-64k-roundtrip` | 1.13 ms (61.1 MiB/s) | C `liblzma` L1: 1.85 ms | 1.63x Blood | 5,088 / 3,964 |
| `parquet-64k-filter-sum` (8 RGs, 7 pruned) | 113.4 us (8,818 q/s) | Rust `parquet-rs` (stats pruning + projection): 124.4 us | 1.10x Blood | 82 / 82 rows |
| `parquet-4096-zstd` (write + 3-col scan) | 574.1 us (142.8 MiB/s) | Rust `parquet-rs` 60.3.0: 431.7 us | 1.33x Ext | 14,774 / 12,974 |
| `arrow-ipc-4096-lz4` | 95.1 us (656.9 MiB/s) | Rust `arrow-rs` 60.3.0: 192.6 us | 2.02x Blood | 17,544 / 17,544 |
| `http1-keepalive-4000` (8×500 GET) | 68.08 ms (58,755 req/s) | Go `net/http`: 57.76 ms / Rust `hyper 1.13`: 53.32 ms | 1.18x / 1.28x Ext | 1,024,000 / 1,024,000 |
| `grpc-server-mux-16x100` (16 H2 streams) | 22.78 ms (70,249 RPC/s) | Rust `tonic`: 26.31 ms / Go `grpc-go`: 53.06 ms | 1.16x / 2.33x Blood | 409,600 / 409,600 |
| `grpc-unary-1000-vs-tonic` (client) | 36.88 ms (27,111 RPC/s) | Go `grpc-go` client: 63.71 ms | 1.73x Blood | 256,000 / 256,000 |

Single native `blood-interop` binary (from `benchmarks/BENCHMARK_REPORT.md`): `5.5 MiB`, `483.0 us` cold-start, `5.2 MiB` peak RSS on `par8-json-typed-128` vs `26.6 MiB` for Go (`5.1x` less RAM), and `5.1 MiB` in gRPC client mode vs `18.6 MiB` for `grpc-go-oracle`.

## Formal & Empirical Verification

- **State-space models & contracts** (see [.agents/skills/verify-blood-interop/SKILL.md](.agents/skills/verify-blood-interop/SKILL.md)): 13 `pkg/verify` models (`space.is_exhausted()`, `ReachTracker` non-vacuity, 11 live production `verify.Sut` bindings including 3 `Snapshot` + `Spec.refine_out`, 2 `@derive(verify.Statechart)` diagrams, 2 `verify.Temporal` liveness proofs, and 24 `verify.breaks` mutation kills), `verify.property` / `verify.compare` checks on parser/codec adapters, 5 `ensures` postconditions, 6 `@budget(max_heap_allocs: 0)` proofs, and deterministic `std.sys.MemFs` + `std.sys.Clock.Test` lifecycle tests — all run uncached under `BLOOD_NO_VERDICT_CACHE=1` and `BLOOD_RT_SCRUB=1`.
- `scripts/prove-empirical.sh` tests the compiled binaries under injected wrong answers, dead oracles, bad `--replay` tokens, `SIGINT` process-group cleanup, and 3x determinism across all 15 suites.

## Quickstart

Needs Blood `0.0.27`, Clang 16+ (`BLOOD_CC`), Go 1.26+, and Rust 1.88+ (plus optional `/usr/bin/redis-server` for `redis` and `/tmp/cloud-spanner-emulator/emulator_main` for `spanner`).

```sh
# Full check gate (hygiene, blood check/lint, uncached native + scrub tests, Go -race & Rust --locked oracle tests, --opt 3 build)
BLOOD_CC=clang-18 sh scripts/check.sh

# Run all 15 suites in parallel (public stdout fails closed; raw output in results/private/all.json)
sh scripts/run-all.sh

# Run a subset of suites, fuzzing, or bt1_ replay
./target/blood-interop all --only md,yaml
./target/blood-interop toml --toml-test-bin ./target/toml-test-oracle
./target/blood-interop parquet --rs-oracle-bin ./target/parquet-arrow-rs --trials 2000 --jobs 4
./target/blood-interop parquet --replay bt1_...

# Benchmarks (full writes benchmarks/*; ONLY=... writes target/bench-filtered.{md,json}) and empirical proof
BLOOD_CC=clang-18 sh scripts/bench-vs.sh
ONLY=json,yaml,parquet BLOOD_CC=clang-18 sh scripts/bench-vs.sh
BLOOD_CC=clang-18 blood bench
sh scripts/prove-empirical.sh
```

See [docs/ADDING_A_TARGET.md](docs/ADDING_A_TARGET.md) to add a new conformance suite or benchmark.

## Disclosure & Upstream Policy

Raw runs write to `results/private/` (gitignored), and public stdout fails closed via `SuiteReport.redact_for_public`. Crashes, traps, hangs, resource exhaustion, or untrusted-input parsing bugs go to `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`. Cleared semantic mismatches are filed individually with minimal single-file reproductions and no patches per `anomalyco/blood`'s `CONTRIBUTING.md`.
