# blood-interop

External-oracle conformance suites, differential fuzzing, formal models (`pkg/verify`), and head-to-head benchmarks for non-audit packages in [`anomalyco/blood`](https://github.com/anomalyco/blood) (pinned to Blood `0.0.27`).

## Conformance Suites (15 suites, 3,977/3,986 passing in ~195 ms)

| Suite | Blood target | External oracle | Coverage |
|---|---|---|---|
| `grpc` (Go) | `pkg/grpc` + `bproto --grpc` client | `grpc-go v1.86.0` | 15 cases: unary, streaming, ASCII/`-bin` metadata, server-observed `grpc-timeout`, `gzip`/`deflate`/`zstd` wire compression, Trailers-Only status details, `RST_STREAM(CANCEL)` + channel reuse |
| `grpc` (Rust) | `pkg/grpc` + `bproto --grpc` client | `tonic 0.14.11` / `hyper` / `h2` | Same 15 cases against Rust HTTP/2 + gRPC, checking asymmetric outbound compression and RFC 9113 §8.2.1 `grpc-message` percent-encoding |
| `grpc-server` | `pkg/grpc` `ServerConnection` | `grpc-go v1.86.0` client | 14 reverse-interop cases running Blood as a live `h2c` gRPC server |
| `h2spec` | `pkg/http` `H2Socket` (`h2c`) | `h2spec v2.2.1` (4 parallel shards) | All 145 RFC 7540/9113 HTTP/2 + HPACK cases and a same-connection `PRIORITY` probe |
| `http1-framing` | `pkg/http` `BoundServer` | Go `net/http` + Rust `hyper 1.13` | 36-case 3-way RFC 9112 framing and request-smuggling differential (`CL+TE`, bare LF, `obs-fold`, chunk headers, Host rules) |
| `redis` | `pkg/redis` `Client` + `Pipeline` + `RespTape` | Live `redis-server 7.4.12` | 10 cases: RESP3 `HELLO 3` & RESP2 parity, binary/NUL payloads, collections, 1,000-cmd >16 KiB interleaved pipeline + `RespTape`, `MULTI`/`EXEC`/`WATCH`, Lua RESP3 Map/Set/Verbatim/BigNumber, Pub/Sub push inbox, `SCAN` |
| `spanner` | `pkg/grpc` `Channel` (`h2c`) | Cloud Spanner Emulator (`grpc++`, C++) | 6 cases: `InstanceAdmin`, `DatabaseAdmin` DDL, Sessions, RW Txn + gzip DML + `Commit`, streaming `BatchWrite`, 4-way concurrent gzip `ExecuteStreamingSql`, `NotFound` + reuse |
| `toml` | `pkg/toml` | `toml-test v2.2.0` | 1,360 valid + invalid cases across TOML 1.0.0 and 1.1.0 |
| `md` | `pkg/md` | CommonMark 0.31.2 `spec.json` | 652 official spec examples (self-tested 652/652 against `goldmark`) |
| `yaml` | `pkg/yaml` | `yaml-test-suite data-2022-01-17` | 402 cases (308 valid `test.event` + 94 invalid rejections) |
| `json` | `std/json` `decode_value_bytes` | `nst/JSONTestSuite` | 318 RFC 8259 cases (`95 y_`, `188 n_`, `35 i_`) |
| `url` | `std/url` | WPT `urltestdata.json` | 987 WHATWG URL cases across all 11 components |
| `compress` | `std.compress.{zstd,gzip}`, `pkg/{lz4,xz}` | C `libzstd`, `liblz4`, `liblzma`, `flate2` | Bidirectional multi-level corpus, bomb/truncation & gzip zero-padding guards, parallel `std.Tape` mutant fuzzing |
| `parquet` | `pkg/parquet` writer & reader | Apache `parquet-rs 60.3.0` | 4 codecs, PLAIN/dict/fallback/multi-page, strict Thrift CRC-32, 24 logical types, 12 reader parity files, 3-RG pruning matrix, parallel `std.Tape` fuzzing, `--replay` |
| `arrow` | `pkg/arrow` IPC Stream & File | Apache `arrow-rs 60.3.0` | Stream & Feather v2, `None`/`Lz4Frame`/`Zstd`, 8/64 alignment, nested/dict types, zero-copy slicing, parallel `std.Tape` fuzzing, `--replay` |

The 9 non-passing cases in `all` are known spec-ambiguity cases (3 RFC 9113 vs RFC 7540 differences, 6 Go `net/http` vs Rust `hyper` HTTP/1.1 disagreements), all withheld by default until explicitly cleared.

## Head-to-Head Benchmarks (27/27 checksums matched)

Run on an AMD EPYC 9354P (Linux 5.4) with native CPU tuning on every engine (`BLOOD_CPU=native --release --opt 3`, `RUSTFLAGS="-C target-cpu=native"`, `GOAMD64=v3`), `taskset` core pinning, reusable contexts/buffers and persistent 8-thread worker pools on both sides, 120 ms warmup, and 9 × 180 ms samples. Full tables, raw CV%, and notes are in [benchmarks/BENCHMARK_REPORT.md](benchmarks/BENCHMARK_REPORT.md).

| Workload | Blood | External | Ratio | Out bytes (B / E) |
|---|---|---|---|---|
| `json-8k-typed` (`@derive(std.Json)`) | 6.4 us (1,141 MiB/s) | Rust `serde_json` derive: 26.1 us / Go struct: 60.2 us | 4.10x / 9.48x Blood | 7,607 / 7,607 |
| `par8-json-typed-128` (8 cores) | 279.8 us (3,319 MiB/s) | Rust 8-thread pool: 1.29 ms / Go 8 goroutines: 3.69 ms | 4.61x / 13.20x Blood | 973,696 / 973,696 |
| `json-8k-parse` (DOM) | 17.7 us (410 MiB/s) | Rust `serde_json`: 61.0 us / Go `encoding/json`: 225.3 us | 3.45x / 12.72x Blood | 7,607 / 7,607 |
| `yaml-4k-parse` (`ParseScratch`/`Doc`) | 11.3 us (381 MiB/s) | Go `gopkg.in/yaml.v3`: 333.9 us | 29.52x Blood | 4,525 / 4,525 |
| `toml-3k-parse` | 10.7 us (324 MiB/s) | Go `BurntSushi/toml`: 209.5 us | 19.50x Blood | 3,654 / 3,654 |
| `url-256-corpus` | 30.8 us (727 MiB/s) | Go `net/url.Parse`: 103.7 us | 3.37x Blood | 23,489 / 23,489 |
| `commonmark-652-corpus` | 234.2 us (61 MiB/s) | Go `goldmark` 1.7.8: 2.64 ms | 11.29x Blood | 27,572 / 27,572 |
| `lz4-frame-64k-roundtrip` | 128.6 us (538 MiB/s) | C `liblz4` 1.10.0 (reusable `LZ4F` ctx): 132.3 us | 1.03x Blood | 10,671 / 10,675 |
| `zstd-64k-roundtrip` | 198.5 us (349 MiB/s) | C `libzstd` 1.6.0 L1: 157.9 us / L3: 170.5 us | 1.25x / 1.16x Ext | 5,919 / 5,186, 5,852 |
| `par8-zstd-64k-64` (8 cores) | 4.15 ms (1,067 MiB/s) | C `libzstd` 1.6.0 L3 8-thread pool: 4.00 ms | 1.04x Ext | 378,816 / 374,528 |
| `gzip-64k-roundtrip` | 372.6 us (186 MiB/s) | Rust `flate2/miniz_oxide` L6: 820.2 us | 2.20x Blood | 5,770 / 5,219 |
| `xz-64k-roundtrip` | 1.12 ms (62 MiB/s) | C `liblzma` L1: 1.87 ms | 1.66x Blood | 5,088 / 3,964 |
| `parquet-64k-filter-sum` (8 RGs, 7 pruned) | 110.9 us (9,015 q/s) | Rust `parquet-rs` (stats pruning + projection): 114.9 us | 1.04x Blood | 82 / 82 rows |
| `parquet-4096-zstd` (write + 3-col scan) | 564.9 us (145 MiB/s) | Rust `parquet-rs` 60.3.0: 418.3 us | 1.35x Ext | 14,774 / 12,974 |
| `arrow-ipc-4096-lz4` | 95.1 us (657 MiB/s) | Rust `arrow-rs` 60.3.0: 192.8 us | 2.03x Blood | 17,544 / 17,544 |
| `http1-keepalive-4000` (8×500 GET) | 68.08 ms (58,755 req/s) | Go `net/http`: 57.76 ms / Rust `hyper 1.13`: 53.32 ms | 1.18x / 1.28x Ext | 1,024,000 / 1,024,000 |
| `grpc-server-mux-16x100` (16 H2 streams) | 23.45 ms (68,223 RPC/s) | Rust `tonic`: 25.93 ms / Go `grpc-go`: 54.81 ms | 1.11x / 2.34x Blood | 409,600 / 409,600 |
| `grpc-unary-1000-vs-tonic` (client) | 35.97 ms (27,803 RPC/s) | Go `grpc-go` client: 50.07 ms | 1.39x Blood | 256,000 / 256,000 |

Single native `blood-interop` binary: `6.0 MiB`, `449 us` cold-start, `5.2 MiB` peak RSS on `par8-json-typed-128` vs `26.6 MiB` for Go (`5.1x` less RAM) and `4.9 MiB` in gRPC client mode vs `18.7 MiB` for `grpc-go-oracle`.

## Formal & Empirical Verification

- **14/14 Blood packages formally verified** using Blood’s full verification stack (see [.agents/skills/verify-blood-interop/SKILL.md](.agents/skills/verify-blood-interop/SKILL.md)): 22 `pkg/verify` models (`space.is_exhausted()`, `ReachTracker` non-vacuity, 17 live production `verify.Sut` bindings including 3 `Snapshot` + `Spec.refine_out`, `Spec.fold()` symmetry reduction, `Spec.linearizable` Wing-Gong concurrency check, 3 `@derive(verify.Statechart)` diagrams, 3 `verify.Temporal` liveness proofs, and 32 `verify.breaks` mutation kills), 5 compiler `ensures` contracts, and 6 `@budget(max_heap_allocs: 0)` / `max_buffer_copies: 0` proofs — all run uncached under `BLOOD_NO_VERDICT_CACHE=1` and `BLOOD_RT_SCRUB=1`.
- `scripts/prove-empirical.sh` tests the compiled binaries under injected wrong answers, dead oracles, bad `--replay` tokens, `SIGINT` process-group cleanup, and 3x determinism across all 15 suites.

## Quickstart

Needs Blood `0.0.27`, Clang 16+ (`BLOOD_CC`), Go 1.26+, and Rust 1.88+ (plus optional `/usr/bin/redis-server` for `redis` and `/tmp/cloud-spanner-emulator/emulator_main` for `spanner`).

```sh
# Full check gate (hygiene, blood check/lint, 78 uncached native + scrub tests, Go -race & Rust --locked oracle tests, --opt 3 build)
BLOOD_CC=clang-18 sh scripts/check.sh

# Run all 15 suites in parallel (public stdout fails closed; raw output in results/private/all.json)
sh scripts/run-all.sh

# Run a subset of suites, fuzzing, or bt1_ replay
./target/blood-interop all --only md,yaml
./target/blood-interop toml --toml-test-bin ./target/toml-test-oracle
./target/blood-interop parquet --rs-oracle-bin ./target/parquet-arrow-rs --trials 2000 --jobs 4
./target/blood-interop parquet --replay bt1_...

# Benchmarks and empirical proof
BLOOD_CC=clang-18 sh scripts/bench-vs.sh
ONLY=json,yaml,parquet BLOOD_CC=clang-18 sh scripts/bench-vs.sh
BLOOD_CC=clang-18 blood bench
sh scripts/prove-empirical.sh
```

See [docs/ADDING_A_TARGET.md](docs/ADDING_A_TARGET.md) to add a new conformance suite or benchmark.

## Disclosure & Upstream Policy

Raw runs write to `results/private/` (gitignored), and public stdout fails closed via `SuiteReport.redact_for_public`. Crashes, traps, hangs, resource exhaustion, or untrusted-input parsing bugs go to `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`. Cleared semantic mismatches are filed individually with minimal single-file reproductions and no patches per `anomalyco/blood`'s `CONTRIBUTING.md`.
