# Blood vs External Head-to-Head Benchmarks

- **Blood toolchain:** `blood 0.0.27` (`BLOOD_CPU=native --release --opt 3`)
- **External builds:** Rust/C `RUSTFLAGS="-C target-cpu=native" cargo build --locked --release`; Go `GOAMD64=v3 go build`
- **Host:** AMD EPYC 9354P 32-Core Processor (64 vCPU, Linux 5.4.0-216-generic)
- **Methodology:** Shared byte-exact fixtures, verified output checksum parity (FNV-1a 64 or structural DOM/row checksum), `taskset -c 2` single-core and `taskset -c 0-7` 8-core pinning across all engines, 120 ms warmup, 9 × 180 ms samples, CV > 5.0% flagged `NOISY`, compressed sizes shown side-by-side.
- **Correctness parity:** PASS (100% checksum parity across 27 pairs)
- **Noisy pairs (CV > 5.0%):** 10

## Head-to-Head Summary

| Workload | Blood | External | Blood Median (Throughput) | External Median (Throughput) | Ratio | Out Bytes (Blood / Ext) | CV% (B / E) | Checksum |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L1` (C (libzstd)) | 220.6 us (313.9 MiB/s) | 170.7 us (405.7 MiB/s) | 1.30x Ext (0.77x) | 5919 / 5186 | 0.9% / 0.5% | MATCH |
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L3` (C (libzstd)) | 220.6 us (313.9 MiB/s) | 183.8 us (376.8 MiB/s) | 1.20x Ext (0.83x) | 5919 / 5852 | 0.9% / 0.8% | MATCH |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | `c-liblz4-1.10.0` (C (liblz4)) | 132.5 us (522.6 MiB/s) | 137.9 us (502.1 MiB/s) | **1.04x Blood** | 10671 / 10675 | 0.7% / 0.7% | MATCH |
| `gzip-64k-roundtrip` | `blood-std-gzip` | `rust-flate2-1.2.0` (Rust (flate2/miniz_oxide)) | 418.9 us (165.3 MiB/s) | 830.9 us (83.3 MiB/s) | **1.98x Blood** | 5770 / 5219 | 3.0% / 0.7% | MATCH |
| `xz-64k-roundtrip` | `blood-pkg-xz` | `c-liblzma-xz2` (C (liblzma)) | 1.22 ms (56.6 MiB/s) | 2.06 ms (33.5 MiB/s) | **1.69x Blood** | 5088 / 3964 | 1.9% / 1.9% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-serde_json-1.0` (Rust (serde_json)) | 20.8 us (349.5 MiB/s) | 71.0 us (102.2 MiB/s) | **3.42x Blood** | 7607 / 7607 | 2.0% / 1.9% | MATCH |
| `json-8k-parse` | `blood-std-json` | `go-encoding-json` (Go (stdlib)) | 20.8 us (349.5 MiB/s) | 233.1 us (31.1 MiB/s) | **11.23x Blood** | 7607 / 7607 | 2.0% / 2.3% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-serde_json-derive` (Rust (serde_json)) | 6.8 us (1072.8 MiB/s) | 29.5 us (246.1 MiB/s) | **4.36x Blood** | 7607 / 7607 | 2.8% / 1.5% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `go-encoding-json-struct` (Go (stdlib)) | 6.8 us (1072.8 MiB/s) | 73.2 us (99.0 MiB/s) | **10.83x Blood** | 7607 / 7607 | 2.8% / 5.6% NOISY | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `go-BurntSushi-toml` (Go (BurntSushi)) | 12.6 us (276.7 MiB/s) | 265.3 us (13.1 MiB/s) | **21.06x Blood** | 3654 / 3654 | 1.3% / 4.1% | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `go-yaml-v3.0.1` (Go (gopkg.in/yaml.v3)) | 13.1 us (328.2 MiB/s) | 398.2 us (10.8 MiB/s) | **30.29x Blood** | 4525 / 4525 | 6.1% / 2.0% NOISY | MATCH |
| `url-256-corpus` | `blood-std-url` | `go-net-url` (Go (net/url)) | 32.7 us (684.9 MiB/s) | 156.6 us (143.0 MiB/s) | **4.79x Blood** | 256 / 256 | 1.8% / 20.1% NOISY | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `go-goldmark-1.7.8` (Go (goldmark)) | 309.7 us (45.9 MiB/s) | 3.06 ms (4.6 MiB/s) | **9.88x Blood** | 27572 / 27572 | 4.9% / 3.9% | MATCH |
| `parquet-4096-zstd` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 660.5 us (124.1 MiB/s) | 537.9 us (152.5 MiB/s) | 1.23x Ext (0.81x) | 14774 / 12974 | 8.9% / 1.1% NOISY | MATCH |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 120.8 us (8275 q/s) | 123.6 us (8092 q/s) | **1.02x Blood** | 82 / 82 | 2.7% / 0.9% | MATCH |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | `rust-arrow-rs-60.3.0` (Rust (arrow-rs)) | 103.7 us (602.4 MiB/s) | 207.2 us (301.5 MiB/s) | **2.00x Blood** | 17544 / 17544 | 3.5% / 1.2% | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-serde_json-par8` (Rust (8-thread pool)) | 314.6 us (2951.7 MiB/s) | 1.46 ms (637.8 MiB/s) | **4.63x Blood** | 973696 / 973696 | 2.5% / 3.0% | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `go-encoding-json-par8` (Go (8-worker pool)) | 314.6 us (2951.7 MiB/s) | 3.76 ms (246.9 MiB/s) | **11.95x Blood** | 973696 / 973696 | 2.5% / 26.1% NOISY | MATCH |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | `c-libzstd-1.6.0-L3-par8` (C (libzstd 8-thread pool)) | 4.93 ms (898.6 MiB/s) | 4.36 ms (1017.6 MiB/s) | 1.14x Ext (0.88x) | 378816 / 374528 | 4.2% / 4.9% | MATCH |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 44.39 ms (22527 RPC/s) | 56.21 ms (17789 RPC/s) | **1.27x Blood** | 256000 / 256000 | 7.9% / 9.1% NOISY | MATCH |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 36.84 ms (27145 RPC/s) | 50.22 ms (19914 RPC/s) | **1.36x Blood** | 256000 / 256000 | 2.5% / 5.9% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 21.33 ms (74996 RPC/s) | 36.57 ms (43752 RPC/s) | **1.71x Blood** | 409600 / 409600 | 4.7% / 15.3% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 21.33 ms (74996 RPC/s) | 28.93 ms (55299 RPC/s) | **1.36x Blood** | 409600 / 409600 | 4.7% / 4.7% | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 44.81 ms (22315 RPC/s) | 64.96 ms (15394 RPC/s) | **1.45x Blood** | 256000 / 256000 | 10.5% / 10.2% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 44.81 ms (22315 RPC/s) | 49.39 ms (20248 RPC/s) | **1.10x Blood** | 256000 / 256000 | 10.5% / 6.1% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `go-net-http-server` (Go (net/http)) | 61.39 ms (65162 req/s) | 59.24 ms (67524 req/s) | 1.03x Ext (0.97x) | 1024000 / 1024000 | 2.0% / 1.6% | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `rust-hyper-1.13-server` (Rust (hyper 1.13)) | 61.39 ms (65162 req/s) | 60.21 ms (66434 req/s) | 1.02x Ext (0.98x) | 1024000 / 1024000 | 2.0% / 1.7% | MATCH |

## Comparison Notes

- `rust-flate2-1.2.0` uses its default pure-Rust `miniz_oxide` backend (reusable `Compress`/`Decompress` state, not `zlib-ng`/`zlib-rs`).
- `blood-pkg-xz` produces larger compressed output than `c-liblzma` L1 (see Out Bytes column) and both allocate fresh encoder/decoder state per iteration.
- `json-8k-parse` uses the same `f64` numeric checksum across all three engines; Blood parses number strings during the timed checksum walk and stores objects as flat key/value arrays, while Rust uses `BTreeMap` and Go uses `map[string]any`. `json-8k-typed` compares `@derive(std.Json)` against `serde_derive` and Go struct unmarshaling.
- `yaml-4k-parse` allocates fresh `ParseScratch`/`Doc` per iteration on Blood (zero-copy scalar slices) vs fresh `yaml.Node` on Go (`gopkg.in/yaml.v3`).
- `grpc-server-*` and `http1-keepalive-4000` run clean echo-only servers with no inspection middleware and are timed from the client process (Peak RSS shown as `n/a`). Sequential single-process workloads share process `VmHWM`.

## Footprint & Cold-Start (Native Binaries)

| Binary | Lang | Binary Size | Cold-Start Median | Peak RSS (Benchmark) | Scope |
|---|---|---|---|---|---|
| `blood-interop` | Blood (pure) | 6.0 MiB | 483.0 us | 11.8 MiB | 15 conformance suites + 20 head-to-head workloads |
| `grpc-go-oracle` | Go (grpc-go) | 17.7 MiB | 2.25 ms | 18.4 MiB | gRPC server/client oracle + Spanner supervisor |
| `commonmark-oracle` | Go (goldmark) | 6.6 MiB | 1.11 ms | 10.8 MiB | CommonMark 0.31.2 spec oracle + goldmark |
| `yaml-test-oracle` | Go (yaml.v3) | 5.2 MiB | 695.0 us | 9.2 MiB | YAML 1.2.2 test-suite oracle + yaml.v3 |
| `compress-rs` | Rust/C (libzstd/lz4/lzma) | 2.1 MiB | 454.0 us | 7.6 MiB | C compression + serde_json oracle |
| `parquet-arrow-rs` | Rust (parquet-rs/arrow-rs) | 14.9 MiB | 709.0 us | 9.0 MiB | Apache Parquet + Arrow IPC oracle |

## Raw Engine Details & Peak RSS

| Workload | Engine | Lang | Samples x Iters | Median | p95 | CV% | Peak RSS | Note |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | Blood (pure) | 9 x 812 | 220.6 us | 222.2 us | 0.9% | 6.4 MiB | standard (wlog=17), checksum=on, reusable scratch |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | Blood (pure) | 9 x 1352 | 132.5 us | 134.8 us | 0.7% | 6.4 MiB | default FrameOptions, checksum=on, reusable scratch |
| `gzip-64k-roundtrip` | `blood-std-gzip` | Blood (pure) | 9 x 423 | 418.9 us | 456.2 us | 3.0% | 6.6 MiB | level=6 default, reusable compress scratch |
| `xz-64k-roundtrip` | `blood-pkg-xz` | Blood (pure) | 9 x 144 | 1.22 ms | 1.27 ms | 1.9% | 9.6 MiB | default LZMA2 + CRC64 (fresh compress per iter) |
| `json-8k-parse` | `blood-std-json` | Blood (pure) | 9 x 8852 | 20.8 us | 21.6 us | 2.0% | 9.6 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `blood-std-json-derive` | Blood (pure) | 9 x 26493 | 6.8 us | 7.3 us | 2.8% | 9.6 MiB | @derive(std.Json) typed struct decode + field checksum |
| `toml-3k-parse` | `blood-pkg-toml` | Blood (pure) | 9 x 14488 | 12.6 us | 12.8 us | 1.3% | 9.6 MiB | full TOML DOM decode + structural checksum |
| `yaml-4k-parse` | `blood-pkg-yaml` | Blood (pure) | 9 x 13362 | 13.1 us | 15.7 us | 6.1% | 10.2 MiB | fresh ParseScratch/Doc parse + node checksum |
| `url-256-corpus` | `blood-std-url` | Blood (pure) | 9 x 5679 | 32.7 us | 33.7 us | 1.8% | 10.2 MiB | 256 realistic URLs via std.url.parse + 6-component checksum |
| `commonmark-652-corpus` | `blood-pkg-md` | Blood (pure) | 9 x 605 | 309.7 us | 355.7 us | 4.9% | 10.2 MiB | all 652 official CommonMark 0.31.2 examples, reused Renderer |
| `parquet-4096-zstd` | `blood-pkg-parquet` | Blood (pure) | 9 x 275 | 660.5 us | 850.5 us | 8.9% | 10.2 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | Blood (pure) | 9 x 1393 | 120.8 us | 129.6 us | 2.7% | 10.2 MiB | 65536 rows (8 RGs, 7 pruned) WHERE k=542 SUM(v), direct column scan |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | Blood (pure) | 9 x 1711 | 103.7 us | 114.7 us | 3.5% | 10.8 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `par8-json-typed-128` | `blood-std-json-par8` | Blood (pure) | 9 x 510 | 314.6 us | 324.5 us | 2.5% | 5.8 MiB | 8-core std.tasks.par_map x 16 @derive(std.Json) parses (128 docs/batch) |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | Blood (pure) | 9 x 38 | 4.93 ms | 5.30 ms | 4.2% | 11.8 MiB | 8-core std.tasks.par_map x 8 64KiB Zstd roundtrips (per-worker scratch) |
| `commonmark-652-corpus` | `go-goldmark-1.7.8` | Go (goldmark) | 9 x 57 | 3.06 ms | 3.37 ms | 3.9% | 10.8 MiB | all 652 official CommonMark 0.31.2 examples, reused buffer |
| `par8-json-typed-128` | `rust-serde_json-par8` | Rust (8-thread pool) | 9 x 120 | 1.46 ms | 1.54 ms | 3.0% | 2.6 MiB | 8-core persistent Barrier pool x 16 serde_json derive parses (128 docs/batch) |
| `par8-zstd-64k-64` | `c-libzstd-1.6.0-L3-par8` | C (libzstd 8-thread pool) | 9 x 38 | 4.36 ms | 4.54 ms | 4.9% | 7.6 MiB | 8-core persistent Barrier pool x 8 64KiB libzstd L3 roundtrips (reusable ctx) |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L1` | C (libzstd) | 9 x 1999 | 170.7 us | 171.5 us | 0.5% | 2.7 MiB | level=1, checksum=on, reusable ctx |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L3` | C (libzstd) | 9 x 1744 | 183.8 us | 185.4 us | 0.8% | 3.5 MiB | level=3, checksum=on, reusable ctx |
| `lz4-frame-64k-roundtrip` | `c-liblz4-1.10.0` | C (liblz4) | 9 x 1302 | 137.9 us | 140.0 us | 0.7% | 3.5 MiB | level=0, 64KB blocks, checksum=on, reusable LZ4F ctx |
| `gzip-64k-roundtrip` | `rust-flate2-1.2.0` | Rust (flate2/miniz_oxide) | 9 x 216 | 830.9 us | 836.8 us | 0.7% | 3.7 MiB | level=6 (miniz_oxide backend, reusable Compress+Decompress state) |
| `xz-64k-roundtrip` | `c-liblzma-xz2` | C (liblzma) | 9 x 88 | 2.06 ms | 2.10 ms | 1.9% | 6.0 MiB | level=1, check=crc64 (fresh stream per iter) |
| `json-8k-parse` | `rust-serde_json-1.0` | Rust (serde_json) | 9 x 2637 | 71.0 us | 73.3 us | 1.9% | 6.0 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `rust-serde_json-derive` | Rust (serde_json) | 9 x 5954 | 29.5 us | 30.4 us | 1.5% | 6.0 MiB | #[derive(Deserialize)] typed struct decode + field checksum |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | Blood (pure) | 9 x 4 | 44.39 ms | 54.99 ms | 7.9% | 5.3 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | Blood (pure) | 9 x 4 | 36.84 ms | 39.18 ms | 2.5% | 5.0 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-go` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 56.21 ms | 69.06 ms | 9.1% | 18.4 MiB | 1000 seq 256B unary Echo RPCs vs clean typed grpc-go server |
| `grpc-unary-1000-vs-tonic` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 50.22 ms | 57.47 ms | 5.9% | 18.4 MiB | 1000 seq 256B unary Echo RPCs vs clean Rust tonic server |
| `grpc-server-mux-16x100` | `blood-grpc-server` | Blood (pure) | 9 x 7 | 21.33 ms | 23.78 ms | 4.7% | n/a | 16 concurrent H2 streams x 100 RPCs served by Blood ServerConnection |
| `grpc-server-unary-1000` | `blood-grpc-server` | Blood (pure) | 9 x 2 | 44.81 ms | 58.79 ms | 10.5% | n/a | 1000 seq 256B Echo RPCs served by Blood ServerConnection |
| `grpc-server-mux-16x100` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 4 | 36.57 ms | 52.88 ms | 15.3% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean typed grpc-go |
| `grpc-server-unary-1000` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 3 | 64.96 ms | 74.31 ms | 10.2% | n/a | 1000 seq 256B Echo RPCs served by clean typed grpc-go |
| `grpc-server-mux-16x100` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 6 | 28.93 ms | 32.37 ms | 4.7% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean Rust tonic |
| `grpc-server-unary-1000` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 3 | 49.39 ms | 56.19 ms | 6.1% | n/a | 1000 seq 256B Echo RPCs served by clean Rust tonic |
| `http1-keepalive-4000` | `blood-pkg-http-server` | Blood (pure) | 9 x 2 | 61.39 ms | 62.51 ms | 2.0% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Blood BoundServer |
| `http1-keepalive-4000` | `go-net-http-server` | Go (net/http) | 9 x 2 | 59.24 ms | 61.94 ms | 1.6% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Go net/http |
| `http1-keepalive-4000` | `rust-hyper-1.13-server` | Rust (hyper 1.13) | 9 x 2 | 60.21 ms | 62.43 ms | 1.7% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Rust hyper |
| `par8-json-typed-128` | `go-encoding-json-par8` | Go (8-worker pool) | 9 x 49 | 3.76 ms | 6.66 ms | 26.1% | 12.0 MiB | 8-core persistent goroutine pool x 16 typed json.Unmarshal (128 docs/batch) |
| `json-8k-parse` | `go-encoding-json` | Go (stdlib) | 9 x 798 | 233.1 us | 243.3 us | 2.3% | 9.1 MiB | DOM Value Unmarshal + structural checksum (eager float) |
| `json-8k-typed` | `go-encoding-json-struct` | Go (stdlib) | 9 x 2473 | 73.2 us | 85.4 us | 5.6% | 9.2 MiB | typed struct Unmarshal + field checksum |
| `parquet-4096-zstd` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 319 | 537.9 us | 551.1 us | 1.1% | 9.0 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col direct ColumnReader scan |
| `arrow-ipc-4096-lz4` | `rust-arrow-rs-60.3.0` | Rust (arrow-rs) | 9 x 859 | 207.2 us | 212.7 us | 1.2% | 9.0 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `parquet-64k-filter-sum` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 1458 | 123.6 us | 124.9 us | 0.9% | 9.0 MiB | 65536 rows (8 RGs, 7 pruned via stats) direct ColumnReader WHERE k=542 SUM(v) |
| `toml-3k-parse` | `go-BurntSushi-toml` | Go (BurntSushi) | 9 x 652 | 265.3 us | 285.0 us | 4.1% | 9.0 MiB | full TOML DOM decode + structural checksum |
| `url-256-corpus` | `go-net-url` | Go (net/url) | 9 x 1086 | 156.6 us | 210.6 us | 20.1% | 8.9 MiB | 256 realistic URLs via net/url.Parse + 6-component checksum |
| `yaml-4k-parse` | `go-yaml-v3.0.1` | Go (gopkg.in/yaml.v3) | 9 x 472 | 398.2 us | 409.6 us | 2.0% | 9.2 MiB | yaml.Node full parse + structural node checksum |
