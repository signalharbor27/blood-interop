# Blood vs External Head-to-Head Benchmarks

- **Blood toolchain:** `blood 0.0.28` (`BLOOD_CPU=native --release --opt 3`)
- **External builds:** Rust/C `RUSTFLAGS="-C target-cpu=native" cargo build --locked --release`; Go `GOAMD64=v3 go build`
- **Host:** AMD EPYC 9354P 32-Core Processor (64 vCPU, Linux 5.4.0-216-generic; pin: single=c26, srv=c27, par8=c8-15)
- **Methodology:** Shared byte-exact fixtures, verified output checksum parity (FNV-1a 64 or structural DOM/row checksum), pinned single-core (`taskset`) and 8-core (`taskset`) affinity across all engines, 120 ms warmup, 9 × 180 ms samples, CV > 5.0% flagged `NOISY`, compressed sizes shown side-by-side.
- **Correctness parity:** PASS (100% checksum parity across 34 pairs)
- **Noisy pairs (CV > 5.0%):** 12

## Head-to-Head Summary

| Workload | Blood | External | Blood Median (Throughput) | External Median (Throughput) | Ratio | Out Bytes (Blood / Ext) | CV% (B / E) | Checksum |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L1` (C (libzstd)) | 223.0 us (310.5 MiB/s) | 169.9 us (407.4 MiB/s) | 1.32x Ext (0.76x) | 5919 / 5186 | 0.9% / 0.7% | MATCH |
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L3` (C (libzstd)) | 223.0 us (310.5 MiB/s) | 182.9 us (378.5 MiB/s) | 1.22x Ext (0.82x) | 5919 / 5852 | 0.9% / 0.9% | MATCH |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | `c-liblz4-1.10.0` (C (liblz4)) | 132.5 us (522.7 MiB/s) | 137.8 us (502.4 MiB/s) | **1.04x Blood** | 10671 / 10675 | 0.8% / 0.4% | MATCH |
| `gzip-64k-roundtrip` | `blood-std-gzip` | `rust-flate2-zlib-rs-1.2.0` (Rust (flate2/zlib-rs)) | 428.1 us (161.7 MiB/s) | 700.4 us (98.8 MiB/s) | **1.64x Blood** | 5770 / 6041 | 1.4% / 0.7% | MATCH |
| `xz-64k-roundtrip` | `blood-pkg-xz` | `c-liblzma-xz2` (C (liblzma)) | 1.25 ms (55.4 MiB/s) | 2.08 ms (33.3 MiB/s) | **1.66x Blood** | 5088 / 3964 | 0.9% / 1.4% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-serde_json-1.0` (Rust (serde_json)) | 21.0 us (345.8 MiB/s) | 70.7 us (102.6 MiB/s) | **3.37x Blood** | 7607 / 7607 | 2.1% / 2.4% | MATCH |
| `json-8k-parse` | `blood-std-json` | `go-encoding-json` (Go (stdlib)) | 21.0 us (345.8 MiB/s) | 238.5 us (30.4 MiB/s) | **11.37x Blood** | 7607 / 7607 | 2.1% / 2.0% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-sonic-rs-0.5` (Rust (sonic-rs SIMD)) | 21.0 us (345.8 MiB/s) | 14.7 us (494.2 MiB/s) | 1.43x Ext (0.70x) | 7607 / 7607 | 2.1% / 1.7% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-serde_json-derive` (Rust (serde_json)) | 7.2 us (1002.4 MiB/s) | 30.9 us (234.7 MiB/s) | **4.27x Blood** | 7607 / 7607 | 2.1% / 2.3% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `go-encoding-json-struct` (Go (stdlib)) | 7.2 us (1002.4 MiB/s) | 74.8 us (96.9 MiB/s) | **10.34x Blood** | 7607 / 7607 | 2.1% / 2.5% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-sonic-rs-0.5-derive` (Rust (sonic-rs SIMD)) | 7.2 us (1002.4 MiB/s) | 22.4 us (324.4 MiB/s) | **3.09x Blood** | 7607 / 7607 | 2.1% / 2.0% | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `rust-toml-1.2` (Rust (toml crate)) | 12.9 us (269.4 MiB/s) | 97.4 us (35.7 MiB/s) | **7.53x Blood** | 3654 / 3654 | 2.3% / 1.3% | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `go-BurntSushi-toml` (Go (BurntSushi)) | 12.9 us (269.4 MiB/s) | 269.4 us (12.9 MiB/s) | **20.83x Blood** | 3654 / 3654 | 2.3% / 1.3% | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `rust-yaml-rust2-0.13` (Rust (yaml-rust2)) | 13.4 us (322.4 MiB/s) | 198.2 us (21.7 MiB/s) | **14.80x Blood** | 4525 / 4525 | 2.0% / 1.9% | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `go-yaml-v3.0.1` (Go (gopkg.in/yaml.v3)) | 13.4 us (322.4 MiB/s) | 412.7 us (10.4 MiB/s) | **30.83x Blood** | 4525 / 4525 | 2.0% / 3.8% | MATCH |
| `url-256-corpus` | `blood-std-url` | `rust-url-2.5` (Rust (Servo url)) | 33.0 us (678.5 MiB/s) | 143.8 us (155.7 MiB/s) | **4.36x Blood** | 256 / 256 | 1.2% / 2.5% | MATCH |
| `url-256-corpus` | `blood-std-url` | `go-net-url` (Go (net/url)) | 33.0 us (678.5 MiB/s) | 105.1 us (213.0 MiB/s) | **3.19x Blood** | 256 / 256 | 1.2% / 3.2% | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `go-goldmark-1.7.8` (Go (goldmark)) | 326.8 us (43.5 MiB/s) | 2.99 ms (4.7 MiB/s) | **9.16x Blood** | 27572 / 27572 | 1.9% / 1.1% | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `rust-comrak-1.5` (Rust (comrak / cmark)) | 326.8 us (43.5 MiB/s) | 1.29 ms (11.0 MiB/s) | **3.95x Blood** | 27572 / 27572 | 1.9% / 1.2% | MATCH |
| `parquet-4096-zstd` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 666.0 us (123.1 MiB/s) | 558.1 us (146.9 MiB/s) | 1.19x Ext (0.84x) | 14774 / 12974 | 2.0% / 0.8% | MATCH |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 120.8 us (8278 q/s) | 122.1 us (8188 q/s) | **1.01x Blood** | 82 / 82 | 1.3% / 1.7% | MATCH |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | `rust-arrow-rs-60.3.0` (Rust (arrow-rs)) | 101.8 us (614.1 MiB/s) | 208.3 us (300.0 MiB/s) | **2.05x Blood** | 17544 / 17544 | 0.8% / 1.4% | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-serde_json-par8` (Rust (8-thread pool)) | 348.1 us (2667.3 MiB/s) | 1.42 ms (654.9 MiB/s) | **4.07x Blood** | 973696 / 973696 | 6.1% / 16.5% NOISY | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-sonic-rs-par8` (Rust (sonic-rs 8-thread pool)) | 348.1 us (2667.3 MiB/s) | 1.07 ms (870.6 MiB/s) | **3.06x Blood** | 973696 / 973696 | 6.1% / 9.1% NOISY | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `go-encoding-json-par8` (Go (8-worker pool)) | 348.1 us (2667.3 MiB/s) | 4.84 ms (191.8 MiB/s) | **13.90x Blood** | 973696 / 973696 | 6.1% / 7.5% NOISY | MATCH |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | `c-libzstd-1.6.0-L3-par8` (C (libzstd 8-thread pool)) | 4.87 ms (910.6 MiB/s) | 4.02 ms (1101.1 MiB/s) | 1.20x Ext (0.83x) | 378816 / 374528 | 11.8% / 7.2% NOISY | MATCH |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 42.72 ms (23408 RPC/s) | 58.56 ms (17077 RPC/s) | **1.37x Blood** | 256000 / 256000 | 8.8% / 9.4% NOISY | MATCH |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 36.89 ms (27109 RPC/s) | 48.61 ms (20571 RPC/s) | **1.32x Blood** | 256000 / 256000 | 11.0% / 10.4% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 27.80 ms (57562 RPC/s) | 32.28 ms (49563 RPC/s) | **1.16x Blood** | 409600 / 409600 | 9.6% / 4.5% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 27.80 ms (57562 RPC/s) | 28.09 ms (56957 RPC/s) | **1.01x Blood** | 409600 / 409600 | 9.6% / 13.2% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 49.02 ms (20398 RPC/s) | 49.96 ms (20014 RPC/s) | **1.02x Blood** | 256000 / 256000 | 13.9% / 4.8% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 49.02 ms (20398 RPC/s) | 51.53 ms (19404 RPC/s) | **1.05x Blood** | 256000 / 256000 | 13.9% / 15.9% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `go-net-http-server` (Go (net/http)) | 62.23 ms (64275 req/s) | 61.35 ms (65197 req/s) | 1.01x Ext (0.99x) | 1024000 / 1024000 | 5.4% / 5.2% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `rust-hyper-1.13-server` (Rust (hyper 1.13)) | 62.23 ms (64275 req/s) | 62.58 ms (63913 req/s) | **1.01x Blood** | 1024000 / 1024000 | 5.4% / 8.7% NOISY | MATCH |

## Comparison Notes

- `rust-flate2-zlib-rs-1.2.0` uses the SIMD-accelerated `zlib-rs` backend with reusable `Compress`/`Decompress` state.
- `blood-pkg-xz` produces larger compressed output than `c-liblzma` L1 (see Out Bytes column) and both allocate fresh encoder/decoder state per iteration.
- `json-8k-parse` uses the same `f64` numeric checksum across all engines; Blood stores objects as flat key/value arrays (`serde_json` uses `BTreeMap`, `sonic-rs` uses SIMD lazy/flat values, Go uses `map[string]any`). `json-8k-typed` compares `@derive(std.Json)` against `sonic-rs` SIMD, `serde_json`, and Go struct unmarshaling.
- `yaml-4k-parse` allocates fresh docs per iteration on every engine (`ParseScratch`/`Doc` zero-copy scalar slices in Blood vs `yaml-rust2` DOM in Rust and `yaml.Node` in Go).
- `grpc-server-*` and `http1-keepalive-4000` run clean echo-only servers with no inspection middleware and are timed from the client process (Peak RSS shown as `n/a`). Sequential single-process workloads share process `VmHWM`.

## Footprint & Cold-Start (Native Binaries)

| Binary | Lang | Binary Size | Cold-Start Median | Peak RSS (Benchmark) | Scope |
|---|---|---|---|---|---|
| `blood-interop` | Blood (pure) | 6.0 MiB | 516.0 us | 11.9 MiB | 15 conformance suites + 20 head-to-head workloads |
| `grpc-go-oracle` | Go (grpc-go) | 17.7 MiB | 2.60 ms | 18.9 MiB | gRPC server/client oracle + Spanner supervisor |
| `commonmark-oracle` | Go (goldmark) | 6.6 MiB | 1.07 ms | 11.5 MiB | CommonMark 0.31.2 spec oracle + goldmark |
| `yaml-test-oracle` | Go (yaml.v3) | 5.2 MiB | 749.0 us | 9.3 MiB | YAML 1.2.2 test-suite oracle + yaml.v3 |
| `compress-rs` | Rust/C (libzstd/zlib-rs/SOTA parsers) | 4.6 MiB | 464.0 us | 8.4 MiB | C compression + sonic-rs/comrak/toml/url/yaml-rust2 oracle |
| `parquet-arrow-rs` | Rust (parquet-rs/arrow-rs) | 15.3 MiB | 717.0 us | 9.7 MiB | Apache Parquet + Arrow IPC oracle |

## Raw Engine Details & Peak RSS

| Workload | Engine | Lang | Samples x Iters | Median | p95 | CV% | Peak RSS | Note |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | Blood (pure) | 9 x 784 | 223.0 us | 225.6 us | 0.9% | 6.2 MiB | standard (wlog=17), checksum=on, reusable scratch |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | Blood (pure) | 9 x 1338 | 132.5 us | 135.4 us | 0.8% | 6.2 MiB | default FrameOptions, checksum=on, reusable scratch |
| `gzip-64k-roundtrip` | `blood-std-gzip` | Blood (pure) | 9 x 424 | 428.1 us | 433.6 us | 1.4% | 6.3 MiB | level=6 default, reusable compress scratch |
| `xz-64k-roundtrip` | `blood-pkg-xz` | Blood (pure) | 9 x 142 | 1.25 ms | 1.27 ms | 0.9% | 9.3 MiB | default LZMA2 + CRC64 (fresh compress per iter) |
| `json-8k-parse` | `blood-std-json` | Blood (pure) | 9 x 8622 | 21.0 us | 22.1 us | 2.1% | 9.3 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `blood-std-json-derive` | Blood (pure) | 9 x 24281 | 7.2 us | 7.7 us | 2.1% | 9.3 MiB | @derive(std.Json) typed struct decode + field checksum |
| `toml-3k-parse` | `blood-pkg-toml` | Blood (pure) | 9 x 14256 | 12.9 us | 13.5 us | 2.3% | 9.9 MiB | full TOML DOM decode + structural checksum |
| `yaml-4k-parse` | `blood-pkg-yaml` | Blood (pure) | 9 x 13289 | 13.4 us | 13.9 us | 2.0% | 9.9 MiB | fresh ParseScratch/Doc parse + node checksum |
| `url-256-corpus` | `blood-std-url` | Blood (pure) | 9 x 5451 | 33.0 us | 33.9 us | 1.2% | 9.9 MiB | 256 realistic URLs via std.url.parse + 6-component checksum |
| `commonmark-652-corpus` | `blood-pkg-md` | Blood (pure) | 9 x 580 | 326.8 us | 332.5 us | 1.9% | 9.9 MiB | all 652 official CommonMark 0.31.2 examples, reused Renderer |
| `parquet-4096-zstd` | `blood-pkg-parquet` | Blood (pure) | 9 x 272 | 666.0 us | 700.0 us | 2.0% | 9.9 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | Blood (pure) | 9 x 1491 | 120.8 us | 124.3 us | 1.3% | 9.9 MiB | 65536 rows (8 RGs, 7 pruned) WHERE k=542 SUM(v), direct column scan |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | Blood (pure) | 9 x 1776 | 101.8 us | 103.1 us | 0.8% | 10.8 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `par8-json-typed-128` | `blood-std-json-par8` | Blood (pure) | 9 x 511 | 348.1 us | 385.9 us | 6.1% | 5.5 MiB | 8-core std.tasks.par_map x 16 @derive(std.Json) parses (128 docs/batch) |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | Blood (pure) | 9 x 30 | 4.87 ms | 5.78 ms | 11.8% | 11.9 MiB | 8-core std.tasks.par_map x 8 64KiB Zstd roundtrips (per-worker scratch) |
| `commonmark-652-corpus` | `go-goldmark-1.7.8` | Go (goldmark) | 9 x 57 | 2.99 ms | 3.04 ms | 1.1% | 11.5 MiB | all 652 official CommonMark 0.31.2 examples, reused buffer |
| `par8-json-typed-128` | `rust-serde_json-par8` | Rust (8-thread pool) | 9 x 121 | 1.42 ms | 1.99 ms | 16.5% | 3.3 MiB | 8-core persistent Barrier pool x 16 serde_json derive parses (128 docs/batch) |
| `par8-json-typed-128` | `rust-sonic-rs-par8` | Rust (sonic-rs 8-thread pool) | 9 x 164 | 1.07 ms | 1.36 ms | 9.1% | 3.7 MiB | 8-core persistent Barrier pool x 16 sonic-rs SIMD parses (128 docs/batch) |
| `par8-zstd-64k-64` | `c-libzstd-1.6.0-L3-par8` | C (libzstd 8-thread pool) | 9 x 49 | 4.02 ms | 4.64 ms | 7.2% | 8.4 MiB | 8-core persistent Barrier pool x 8 64KiB libzstd L3 roundtrips (reusable ctx) |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L1` | C (libzstd) | 9 x 2052 | 169.9 us | 171.9 us | 0.7% | 3.1 MiB | level=1, checksum=on, reusable ctx |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L3` | C (libzstd) | 9 x 1747 | 182.9 us | 186.9 us | 0.9% | 3.9 MiB | level=3, checksum=on, reusable ctx |
| `lz4-frame-64k-roundtrip` | `c-liblz4-1.10.0` | C (liblz4) | 9 x 1299 | 137.8 us | 139.1 us | 0.4% | 3.9 MiB | level=0, 64KB blocks, checksum=on, reusable LZ4F ctx |
| `gzip-64k-roundtrip` | `rust-flate2-zlib-rs-1.2.0` | Rust (flate2/zlib-rs) | 9 x 256 | 700.4 us | 708.6 us | 0.7% | 4.3 MiB | level=6 (SIMD zlib-rs backend, reusable Compress+Decompress state) |
| `xz-64k-roundtrip` | `c-liblzma-xz2` | C (liblzma) | 9 x 87 | 2.08 ms | 2.13 ms | 1.4% | 6.6 MiB | level=1, check=crc64 (fresh stream per iter) |
| `json-8k-parse` | `rust-serde_json-1.0` | Rust (serde_json) | 9 x 2563 | 70.7 us | 75.1 us | 2.4% | 6.6 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `rust-serde_json-derive` | Rust (serde_json) | 9 x 5315 | 30.9 us | 32.1 us | 2.3% | 6.6 MiB | #[derive(Deserialize)] typed struct decode + field checksum |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | Blood (pure) | 9 x 4 | 42.72 ms | 51.57 ms | 8.8% | 5.2 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | Blood (pure) | 9 x 4 | 36.89 ms | 48.07 ms | 11.0% | 5.2 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-go` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 2 | 58.56 ms | 67.18 ms | 9.4% | 18.8 MiB | 1000 seq 256B unary Echo RPCs vs clean typed grpc-go server |
| `grpc-unary-1000-vs-tonic` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 48.61 ms | 61.10 ms | 10.4% | 18.9 MiB | 1000 seq 256B unary Echo RPCs vs clean Rust tonic server |
| `grpc-server-mux-16x100` | `blood-grpc-server` | Blood (pure) | 9 x 6 | 27.80 ms | 30.67 ms | 9.6% | n/a | 16 concurrent H2 streams x 100 RPCs served by Blood ServerConnection |
| `grpc-server-unary-1000` | `blood-grpc-server` | Blood (pure) | 9 x 3 | 49.02 ms | 65.94 ms | 13.9% | n/a | 1000 seq 256B Echo RPCs served by Blood ServerConnection |
| `grpc-server-mux-16x100` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 5 | 32.28 ms | 35.87 ms | 4.5% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean typed grpc-go |
| `grpc-server-unary-1000` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 3 | 49.96 ms | 55.97 ms | 4.8% | n/a | 1000 seq 256B Echo RPCs served by clean typed grpc-go |
| `grpc-server-mux-16x100` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 6 | 28.09 ms | 39.19 ms | 13.2% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean Rust tonic |
| `grpc-server-unary-1000` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 3 | 51.53 ms | 69.48 ms | 15.9% | n/a | 1000 seq 256B Echo RPCs served by clean Rust tonic |
| `http1-keepalive-4000` | `blood-pkg-http-server` | Blood (pure) | 9 x 2 | 62.23 ms | 71.93 ms | 5.4% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Blood BoundServer |
| `http1-keepalive-4000` | `go-net-http-server` | Go (net/http) | 9 x 2 | 61.35 ms | 70.66 ms | 5.2% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Go net/http |
| `http1-keepalive-4000` | `rust-hyper-1.13-server` | Rust (hyper 1.13) | 9 x 2 | 62.58 ms | 79.45 ms | 8.7% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Rust hyper |
| `par8-json-typed-128` | `go-encoding-json-par8` | Go (8-worker pool) | 9 x 42 | 4.84 ms | 5.09 ms | 7.5% | 12.1 MiB | 8-core persistent goroutine pool x 16 typed json.Unmarshal (128 docs/batch) |
| `json-8k-parse` | `go-encoding-json` | Go (stdlib) | 9 x 796 | 238.5 us | 244.1 us | 2.0% | 8.6 MiB | DOM Value Unmarshal + structural checksum (eager float) |
| `json-8k-typed` | `go-encoding-json-struct` | Go (stdlib) | 9 x 2344 | 74.8 us | 76.4 us | 2.5% | 8.8 MiB | typed struct Unmarshal + field checksum |
| `parquet-4096-zstd` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 314 | 558.1 us | 567.7 us | 0.8% | 9.6 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col direct ColumnReader scan |
| `arrow-ipc-4096-lz4` | `rust-arrow-rs-60.3.0` | Rust (arrow-rs) | 9 x 866 | 208.3 us | 214.5 us | 1.4% | 9.7 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `parquet-64k-filter-sum` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 1444 | 122.1 us | 126.8 us | 1.7% | 9.7 MiB | 65536 rows (8 RGs, 7 pruned via stats) direct ColumnReader WHERE k=542 SUM(v) |
| `json-8k-parse` | `rust-sonic-rs-0.5` | Rust (sonic-rs SIMD) | 9 x 12219 | 14.7 us | 15.1 us | 1.7% | 1.0 MiB | SIMD DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `rust-sonic-rs-0.5-derive` | Rust (sonic-rs SIMD) | 9 x 8446 | 22.4 us | 23.2 us | 2.0% | 1.0 MiB | SIMD #[derive(Deserialize)] typed struct decode + field checksum |
| `toml-3k-parse` | `rust-toml-1.2` | Rust (toml crate) | 9 x 1848 | 97.4 us | 100.4 us | 1.3% | 3.6 MiB | full TOML 1.1 DOM decode + structural checksum |
| `yaml-4k-parse` | `rust-yaml-rust2-0.13` | Rust (yaml-rust2) | 9 x 919 | 198.2 us | 201.0 us | 1.9% | 3.6 MiB | fresh YAML 1.2 DOM load + structural node checksum |
| `url-256-corpus` | `rust-url-2.5` | Rust (Servo url) | 9 x 1294 | 143.8 us | 152.3 us | 2.5% | 3.6 MiB | 256 realistic URLs via url::Url::parse + 6-component checksum |
| `commonmark-652-corpus` | `rust-comrak-1.5` | Rust (comrak / cmark) | 9 x 139 | 1.29 ms | 1.31 ms | 1.2% | 4.4 MiB | all 652 official CommonMark 0.31.2 examples, reused String buffer |
| `toml-3k-parse` | `go-BurntSushi-toml` | Go (BurntSushi) | 9 x 669 | 269.4 us | 277.2 us | 1.3% | 8.9 MiB | full TOML DOM decode + structural checksum |
| `url-256-corpus` | `go-net-url` | Go (net/url) | 9 x 1647 | 105.1 us | 114.2 us | 3.2% | 8.2 MiB | 256 realistic URLs via net/url.Parse + 6-component checksum |
| `yaml-4k-parse` | `go-yaml-v3.0.1` | Go (gopkg.in/yaml.v3) | 9 x 465 | 412.7 us | 433.2 us | 3.8% | 9.3 MiB | yaml.Node full parse + structural node checksum |
