# Blood vs External Head-to-Head Benchmarks

- **Blood toolchain:** `blood 0.0.27` (`BLOOD_CPU=native --release --opt 3`)
- **External builds:** Rust/C `RUSTFLAGS="-C target-cpu=native" cargo build --locked --release`; Go `GOAMD64=v3 go build`
- **Host:** AMD EPYC 9354P 32-Core Processor (64 vCPU, Linux 5.4.0-216-generic; pin: single=c26, srv=c27, par8=c8-15)
- **Methodology:** Shared byte-exact fixtures, verified output checksum parity (FNV-1a 64 or structural DOM/row checksum), pinned single-core (`taskset`) and 8-core (`taskset`) affinity across all engines, 120 ms warmup, 9 × 180 ms samples, CV > 5.0% flagged `NOISY`, compressed sizes shown side-by-side.
- **Correctness parity:** PASS (100% checksum parity across 34 pairs)
- **Noisy pairs (CV > 5.0%):** 19

## Head-to-Head Summary

| Workload | Blood | External | Blood Median (Throughput) | External Median (Throughput) | Ratio | Out Bytes (Blood / Ext) | CV% (B / E) | Checksum |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L1` (C (libzstd)) | 205.7 us (336.6 MiB/s) | 159.7 us (433.6 MiB/s) | 1.28x Ext (0.78x) | 5919 / 5186 | 2.0% / 1.1% | MATCH |
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L3` (C (libzstd)) | 205.7 us (336.6 MiB/s) | 170.9 us (405.3 MiB/s) | 1.20x Ext (0.83x) | 5919 / 5852 | 2.0% / 2.2% | MATCH |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | `c-liblz4-1.10.0` (C (liblz4)) | 128.7 us (538.2 MiB/s) | 134.1 us (516.3 MiB/s) | **1.04x Blood** | 10671 / 10675 | 0.6% / 0.8% | MATCH |
| `gzip-64k-roundtrip` | `blood-std-gzip` | `rust-flate2-zlib-rs-1.2.0` (Rust (flate2/zlib-rs)) | 406.0 us (170.5 MiB/s) | 666.8 us (103.8 MiB/s) | **1.64x Blood** | 5770 / 6041 | 9.1% / 2.9% NOISY | MATCH |
| `xz-64k-roundtrip` | `blood-pkg-xz` | `c-liblzma-xz2` (C (liblzma)) | 1.12 ms (61.7 MiB/s) | 2.04 ms (33.9 MiB/s) | **1.82x Blood** | 5088 / 3964 | 1.5% / 2.8% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-serde_json-1.0` (Rust (serde_json)) | 18.0 us (402.1 MiB/s) | 64.3 us (112.8 MiB/s) | **3.56x Blood** | 7607 / 7607 | 2.1% / 2.3% | MATCH |
| `json-8k-parse` | `blood-std-json` | `go-encoding-json` (Go (stdlib)) | 18.0 us (402.1 MiB/s) | 208.1 us (34.8 MiB/s) | **11.53x Blood** | 7607 / 7607 | 2.1% / 3.7% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-sonic-rs-0.5` (Rust (sonic-rs SIMD)) | 18.0 us (402.1 MiB/s) | 12.3 us (588.7 MiB/s) | 1.47x Ext (0.68x) | 7607 / 7607 | 2.1% / 4.8% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-serde_json-derive` (Rust (serde_json)) | 6.2 us (1176.1 MiB/s) | 27.2 us (266.3 MiB/s) | **4.42x Blood** | 7607 / 7607 | 2.7% / 2.2% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `go-encoding-json-struct` (Go (stdlib)) | 6.2 us (1176.1 MiB/s) | 65.8 us (110.2 MiB/s) | **10.67x Blood** | 7607 / 7607 | 2.7% / 9.9% NOISY | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-sonic-rs-0.5-derive` (Rust (sonic-rs SIMD)) | 6.2 us (1176.1 MiB/s) | 19.5 us (372.4 MiB/s) | **3.16x Blood** | 7607 / 7607 | 2.7% / 1.8% | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `rust-toml-1.2` (Rust (toml crate)) | 11.2 us (312.0 MiB/s) | 87.1 us (40.0 MiB/s) | **7.80x Blood** | 3654 / 3654 | 3.4% / 1.4% | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `go-BurntSushi-toml` (Go (BurntSushi)) | 11.2 us (312.0 MiB/s) | 252.3 us (13.8 MiB/s) | **22.59x Blood** | 3654 / 3654 | 3.4% / 13.0% NOISY | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `rust-yaml-rust2-0.13` (Rust (yaml-rust2)) | 11.7 us (368.3 MiB/s) | 175.6 us (24.5 MiB/s) | **14.99x Blood** | 4525 / 4525 | 3.1% / 1.1% | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `go-yaml-v3.0.1` (Go (gopkg.in/yaml.v3)) | 11.7 us (368.3 MiB/s) | 325.9 us (13.2 MiB/s) | **27.82x Blood** | 4525 / 4525 | 3.1% / 5.5% NOISY | MATCH |
| `url-256-corpus` | `blood-std-url` | `rust-url-2.5` (Rust (Servo url)) | 28.7 us (780.2 MiB/s) | 125.1 us (178.9 MiB/s) | **4.36x Blood** | 256 / 256 | 4.0% / 1.9% | MATCH |
| `url-256-corpus` | `blood-std-url` | `go-net-url` (Go (net/url)) | 28.7 us (780.2 MiB/s) | 104.5 us (214.2 MiB/s) | **3.64x Blood** | 256 / 256 | 4.0% / 4.0% | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `go-goldmark-1.7.8` (Go (goldmark)) | 265.4 us (53.6 MiB/s) | 2.73 ms (5.2 MiB/s) | **10.28x Blood** | 27572 / 27572 | 5.1% / 3.0% NOISY | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `rust-comrak-1.5` (Rust (comrak / cmark)) | 265.4 us (53.6 MiB/s) | 1.13 ms (12.6 MiB/s) | **4.25x Blood** | 27572 / 27572 | 5.1% / 1.7% NOISY | MATCH |
| `parquet-4096-zstd` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 613.3 us (133.7 MiB/s) | 488.7 us (167.8 MiB/s) | 1.25x Ext (0.80x) | 14774 / 12974 | 5.7% / 1.7% NOISY | MATCH |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 116.8 us (8565 q/s) | 111.7 us (8954 q/s) | 1.04x Ext (0.96x) | 82 / 82 | 4.0% / 1.2% | MATCH |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | `rust-arrow-rs-60.3.0` (Rust (arrow-rs)) | 95.2 us (656.2 MiB/s) | 196.7 us (317.6 MiB/s) | **2.07x Blood** | 17544 / 17544 | 2.0% / 0.9% | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-serde_json-par8` (Rust (8-thread pool)) | 283.0 us (3281.2 MiB/s) | 1.25 ms (744.9 MiB/s) | **4.40x Blood** | 973696 / 973696 | 6.5% / 10.3% NOISY | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-sonic-rs-par8` (Rust (sonic-rs 8-thread pool)) | 283.0 us (3281.2 MiB/s) | 1.12 ms (830.0 MiB/s) | **3.95x Blood** | 973696 / 973696 | 6.5% / 13.9% NOISY | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `go-encoding-json-par8` (Go (8-worker pool)) | 283.0 us (3281.2 MiB/s) | 3.77 ms (246.0 MiB/s) | **13.34x Blood** | 973696 / 973696 | 6.5% / 12.6% NOISY | MATCH |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | `c-libzstd-1.6.0-L3-par8` (C (libzstd 8-thread pool)) | 4.03 ms (1100.8 MiB/s) | 3.43 ms (1291.5 MiB/s) | 1.18x Ext (0.85x) | 378816 / 374528 | 4.8% / 14.6% NOISY | MATCH |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 39.15 ms (25543 RPC/s) | 43.65 ms (22911 RPC/s) | **1.11x Blood** | 256000 / 256000 | 12.7% / 5.0% NOISY | MATCH |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 39.15 ms (25541 RPC/s) | 47.78 ms (20928 RPC/s) | **1.22x Blood** | 256000 / 256000 | 9.3% / 12.5% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 20.70 ms (77287 RPC/s) | 31.17 ms (51328 RPC/s) | **1.51x Blood** | 409600 / 409600 | 11.0% / 15.5% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 20.70 ms (77287 RPC/s) | 25.40 ms (62993 RPC/s) | **1.23x Blood** | 409600 / 409600 | 11.0% / 9.2% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 42.66 ms (23443 RPC/s) | 44.39 ms (22528 RPC/s) | **1.04x Blood** | 256000 / 256000 | 15.8% / 4.5% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 42.66 ms (23443 RPC/s) | 43.92 ms (22769 RPC/s) | **1.03x Blood** | 256000 / 256000 | 15.8% / 18.1% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `go-net-http-server` (Go (net/http)) | 56.10 ms (71302 req/s) | 57.98 ms (68992 req/s) | **1.03x Blood** | 1024000 / 1024000 | 16.8% / 5.6% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `rust-hyper-1.13-server` (Rust (hyper 1.13)) | 56.10 ms (71302 req/s) | 63.57 ms (62925 req/s) | **1.13x Blood** | 1024000 / 1024000 | 16.8% / 9.6% NOISY | MATCH |

## Comparison Notes

- `rust-flate2-zlib-rs-1.2.0` uses the SIMD-accelerated `zlib-rs` backend with reusable `Compress`/`Decompress` state.
- `blood-pkg-xz` produces larger compressed output than `c-liblzma` L1 (see Out Bytes column) and both allocate fresh encoder/decoder state per iteration.
- `json-8k-parse` uses the same `f64` numeric checksum across all engines; Blood stores objects as flat key/value arrays (`serde_json` uses `BTreeMap`, `sonic-rs` uses SIMD lazy/flat values, Go uses `map[string]any`). `json-8k-typed` compares `@derive(std.Json)` against `sonic-rs` SIMD, `serde_json`, and Go struct unmarshaling.
- `yaml-4k-parse` allocates fresh docs per iteration on every engine (`ParseScratch`/`Doc` zero-copy scalar slices in Blood vs `yaml-rust2` DOM in Rust and `yaml.Node` in Go).
- `grpc-server-*` and `http1-keepalive-4000` run clean echo-only servers with no inspection middleware and are timed from the client process (Peak RSS shown as `n/a`). Sequential single-process workloads share process `VmHWM`.

## Footprint & Cold-Start (Native Binaries)

| Binary | Lang | Binary Size | Cold-Start Median | Peak RSS (Benchmark) | Scope |
|---|---|---|---|---|---|
| `blood-interop` | Blood (pure) | 6.0 MiB | 548.0 us | 12.1 MiB | 15 conformance suites + 20 head-to-head workloads |
| `grpc-go-oracle` | Go (grpc-go) | 17.7 MiB | 2.52 ms | 18.8 MiB | gRPC server/client oracle + Spanner supervisor |
| `commonmark-oracle` | Go (goldmark) | 6.6 MiB | 1.21 ms | 11.1 MiB | CommonMark 0.31.2 spec oracle + goldmark |
| `yaml-test-oracle` | Go (yaml.v3) | 5.2 MiB | 729.0 us | 9.2 MiB | YAML 1.2.2 test-suite oracle + yaml.v3 |
| `compress-rs` | Rust/C (libzstd/zlib-rs/SOTA parsers) | 4.6 MiB | 448.0 us | 8.2 MiB | C compression + sonic-rs/comrak/toml/url/yaml-rust2 oracle |
| `parquet-arrow-rs` | Rust (parquet-rs/arrow-rs) | 14.9 MiB | 600.0 us | 9.4 MiB | Apache Parquet + Arrow IPC oracle |

## Raw Engine Details & Peak RSS

| Workload | Engine | Lang | Samples x Iters | Median | p95 | CV% | Peak RSS | Note |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | Blood (pure) | 9 x 876 | 205.7 us | 211.1 us | 2.0% | 6.1 MiB | standard (wlog=17), checksum=on, reusable scratch |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | Blood (pure) | 9 x 1390 | 128.7 us | 130.5 us | 0.6% | 6.1 MiB | default FrameOptions, checksum=on, reusable scratch |
| `gzip-64k-roundtrip` | `blood-std-gzip` | Blood (pure) | 9 x 452 | 406.0 us | 489.2 us | 9.1% | 6.4 MiB | level=6 default, reusable compress scratch |
| `xz-64k-roundtrip` | `blood-pkg-xz` | Blood (pure) | 9 x 163 | 1.12 ms | 1.16 ms | 1.5% | 9.4 MiB | default LZMA2 + CRC64 (fresh compress per iter) |
| `json-8k-parse` | `blood-std-json` | Blood (pure) | 9 x 9811 | 18.0 us | 19.2 us | 2.1% | 9.4 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `blood-std-json-derive` | Blood (pure) | 9 x 29895 | 6.2 us | 6.6 us | 2.7% | 9.8 MiB | @derive(std.Json) typed struct decode + field checksum |
| `toml-3k-parse` | `blood-pkg-toml` | Blood (pure) | 9 x 15882 | 11.2 us | 11.9 us | 3.4% | 9.8 MiB | full TOML DOM decode + structural checksum |
| `yaml-4k-parse` | `blood-pkg-yaml` | Blood (pure) | 9 x 15371 | 11.7 us | 12.7 us | 3.1% | 9.8 MiB | fresh ParseScratch/Doc parse + node checksum |
| `url-256-corpus` | `blood-std-url` | Blood (pure) | 9 x 6044 | 28.7 us | 32.1 us | 4.0% | 9.8 MiB | 256 realistic URLs via std.url.parse + 6-component checksum |
| `commonmark-652-corpus` | `blood-pkg-md` | Blood (pure) | 9 x 684 | 265.4 us | 290.8 us | 5.1% | 9.8 MiB | all 652 official CommonMark 0.31.2 examples, reused Renderer |
| `parquet-4096-zstd` | `blood-pkg-parquet` | Blood (pure) | 9 x 307 | 613.3 us | 699.9 us | 5.7% | 9.8 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | Blood (pure) | 9 x 1579 | 116.8 us | 128.1 us | 4.0% | 9.8 MiB | 65536 rows (8 RGs, 7 pruned) WHERE k=542 SUM(v), direct column scan |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | Blood (pure) | 9 x 1912 | 95.2 us | 100.0 us | 2.0% | 10.9 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `par8-json-typed-128` | `blood-std-json-par8` | Blood (pure) | 9 x 641 | 283.0 us | 332.1 us | 6.5% | 6.0 MiB | 8-core std.tasks.par_map x 16 @derive(std.Json) parses (128 docs/batch) |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | Blood (pure) | 9 x 41 | 4.03 ms | 4.31 ms | 4.8% | 12.1 MiB | 8-core std.tasks.par_map x 8 64KiB Zstd roundtrips (per-worker scratch) |
| `commonmark-652-corpus` | `go-goldmark-1.7.8` | Go (goldmark) | 9 x 65 | 2.73 ms | 2.85 ms | 3.0% | 11.1 MiB | all 652 official CommonMark 0.31.2 examples, reused buffer |
| `par8-json-typed-128` | `rust-serde_json-par8` | Rust (8-thread pool) | 9 x 124 | 1.25 ms | 1.50 ms | 10.3% | 3.1 MiB | 8-core persistent Barrier pool x 16 serde_json derive parses (128 docs/batch) |
| `par8-json-typed-128` | `rust-sonic-rs-par8` | Rust (sonic-rs 8-thread pool) | 9 x 159 | 1.12 ms | 1.30 ms | 13.9% | 3.6 MiB | 8-core persistent Barrier pool x 16 sonic-rs SIMD parses (128 docs/batch) |
| `par8-zstd-64k-64` | `c-libzstd-1.6.0-L3-par8` | C (libzstd 8-thread pool) | 9 x 48 | 3.43 ms | 4.60 ms | 14.6% | 8.2 MiB | 8-core persistent Barrier pool x 8 64KiB libzstd L3 roundtrips (reusable ctx) |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L1` | C (libzstd) | 9 x 2239 | 159.7 us | 161.7 us | 1.1% | 3.2 MiB | level=1, checksum=on, reusable ctx |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L3` | C (libzstd) | 9 x 2027 | 170.9 us | 178.2 us | 2.2% | 4.0 MiB | level=3, checksum=on, reusable ctx |
| `lz4-frame-64k-roundtrip` | `c-liblz4-1.10.0` | C (liblz4) | 9 x 1353 | 134.1 us | 136.6 us | 0.8% | 4.0 MiB | level=0, 64KB blocks, checksum=on, reusable LZ4F ctx |
| `gzip-64k-roundtrip` | `rust-flate2-zlib-rs-1.2.0` | Rust (flate2/zlib-rs) | 9 x 269 | 666.8 us | 705.0 us | 2.9% | 4.3 MiB | level=6 (SIMD zlib-rs backend, reusable Compress+Decompress state) |
| `xz-64k-roundtrip` | `c-liblzma-xz2` | C (liblzma) | 9 x 94 | 2.04 ms | 2.10 ms | 2.8% | 6.6 MiB | level=1, check=crc64 (fresh stream per iter) |
| `json-8k-parse` | `rust-serde_json-1.0` | Rust (serde_json) | 9 x 2857 | 64.3 us | 66.6 us | 2.3% | 6.6 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `rust-serde_json-derive` | Rust (serde_json) | 9 x 6869 | 27.2 us | 28.0 us | 2.2% | 6.6 MiB | #[derive(Deserialize)] typed struct decode + field checksum |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | Blood (pure) | 9 x 4 | 39.15 ms | 54.22 ms | 12.7% | 5.3 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | Blood (pure) | 9 x 5 | 39.15 ms | 43.17 ms | 9.3% | 5.3 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-go` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 4 | 43.65 ms | 49.71 ms | 5.0% | 18.8 MiB | 1000 seq 256B unary Echo RPCs vs clean typed grpc-go server |
| `grpc-unary-1000-vs-tonic` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 47.78 ms | 57.92 ms | 12.5% | 18.7 MiB | 1000 seq 256B unary Echo RPCs vs clean Rust tonic server |
| `grpc-server-mux-16x100` | `blood-grpc-server` | Blood (pure) | 9 x 9 | 20.70 ms | 26.86 ms | 11.0% | n/a | 16 concurrent H2 streams x 100 RPCs served by Blood ServerConnection |
| `grpc-server-unary-1000` | `blood-grpc-server` | Blood (pure) | 9 x 4 | 42.66 ms | 59.46 ms | 15.8% | n/a | 1000 seq 256B Echo RPCs served by Blood ServerConnection |
| `grpc-server-mux-16x100` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 6 | 31.17 ms | 44.62 ms | 15.5% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean typed grpc-go |
| `grpc-server-unary-1000` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 4 | 44.39 ms | 47.87 ms | 4.5% | n/a | 1000 seq 256B Echo RPCs served by clean typed grpc-go |
| `grpc-server-mux-16x100` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 6 | 25.40 ms | 32.46 ms | 9.2% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean Rust tonic |
| `grpc-server-unary-1000` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 3 | 43.92 ms | 69.44 ms | 18.1% | n/a | 1000 seq 256B Echo RPCs served by clean Rust tonic |
| `http1-keepalive-4000` | `blood-pkg-http-server` | Blood (pure) | 9 x 2 | 56.10 ms | 79.26 ms | 16.8% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Blood BoundServer |
| `http1-keepalive-4000` | `go-net-http-server` | Go (net/http) | 9 x 2 | 57.98 ms | 64.05 ms | 5.6% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Go net/http |
| `http1-keepalive-4000` | `rust-hyper-1.13-server` | Rust (hyper 1.13) | 9 x 2 | 63.57 ms | 81.70 ms | 9.6% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Rust hyper |
| `par8-json-typed-128` | `go-encoding-json-par8` | Go (8-worker pool) | 9 x 50 | 3.77 ms | 4.63 ms | 12.6% | 11.6 MiB | 8-core persistent goroutine pool x 16 typed json.Unmarshal (128 docs/batch) |
| `json-8k-parse` | `go-encoding-json` | Go (stdlib) | 9 x 859 | 208.1 us | 219.2 us | 3.7% | 8.7 MiB | DOM Value Unmarshal + structural checksum (eager float) |
| `json-8k-typed` | `go-encoding-json-struct` | Go (stdlib) | 9 x 2687 | 65.8 us | 87.1 us | 9.9% | 8.8 MiB | typed struct Unmarshal + field checksum |
| `parquet-4096-zstd` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 372 | 488.7 us | 503.7 us | 1.7% | 9.3 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col direct ColumnReader scan |
| `arrow-ipc-4096-lz4` | `rust-arrow-rs-60.3.0` | Rust (arrow-rs) | 9 x 831 | 196.7 us | 199.9 us | 0.9% | 9.4 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `parquet-64k-filter-sum` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 1616 | 111.7 us | 114.8 us | 1.2% | 9.4 MiB | 65536 rows (8 RGs, 7 pruned via stats) direct ColumnReader WHERE k=542 SUM(v) |
| `json-8k-parse` | `rust-sonic-rs-0.5` | Rust (sonic-rs SIMD) | 9 x 14426 | 12.3 us | 13.8 us | 4.8% | 1.0 MiB | SIMD DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `rust-sonic-rs-0.5-derive` | Rust (sonic-rs SIMD) | 9 x 9333 | 19.5 us | 20.2 us | 1.8% | 1.0 MiB | SIMD #[derive(Deserialize)] typed struct decode + field checksum |
| `toml-3k-parse` | `rust-toml-1.2` | Rust (toml crate) | 9 x 2128 | 87.1 us | 89.5 us | 1.4% | 3.9 MiB | full TOML 1.1 DOM decode + structural checksum |
| `yaml-4k-parse` | `rust-yaml-rust2-0.13` | Rust (yaml-rust2) | 9 x 1026 | 175.6 us | 180.2 us | 1.1% | 3.9 MiB | fresh YAML 1.2 DOM load + structural node checksum |
| `url-256-corpus` | `rust-url-2.5` | Rust (Servo url) | 9 x 1481 | 125.1 us | 129.8 us | 1.9% | 3.9 MiB | 256 realistic URLs via url::Url::parse + 6-component checksum |
| `commonmark-652-corpus` | `rust-comrak-1.5` | Rust (comrak / cmark) | 9 x 160 | 1.13 ms | 1.15 ms | 1.7% | 3.9 MiB | all 652 official CommonMark 0.31.2 examples, reused String buffer |
| `toml-3k-parse` | `go-BurntSushi-toml` | Go (BurntSushi) | 9 x 782 | 252.3 us | 346.6 us | 13.0% | 10.0 MiB | full TOML DOM decode + structural checksum |
| `url-256-corpus` | `go-net-url` | Go (net/url) | 9 x 1835 | 104.5 us | 111.7 us | 4.0% | 8.4 MiB | 256 realistic URLs via net/url.Parse + 6-component checksum |
| `yaml-4k-parse` | `go-yaml-v3.0.1` | Go (gopkg.in/yaml.v3) | 9 x 560 | 325.9 us | 363.4 us | 5.5% | 9.2 MiB | yaml.Node full parse + structural node checksum |
