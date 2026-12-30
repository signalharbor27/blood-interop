# Blood vs External Head-to-Head Benchmarks

- **Blood toolchain:** `blood 0.0.27` (`BLOOD_CPU=native --release --opt 3`)
- **External builds:** Rust/C `RUSTFLAGS="-C target-cpu=native" cargo build --locked --release`; Go `GOAMD64=v3 go build`
- **Host:** AMD EPYC 9354P 32-Core Processor (64 vCPU, Linux 5.4.0-216-generic)
- **Methodology:** Shared byte-exact fixtures, verified output checksum parity (FNV-1a 64 or structural DOM/row checksum), `taskset` core pinning, 120 ms warmup, 9 × 180 ms samples, CV > 5.0% flagged `NOISY`, reusable buffers/contexts on both sides (including C `libzstd` and `LZ4F`), compressed sizes shown side-by-side.
- **Correctness parity:** PASS (100% checksum parity across 27 pairs)
- **Noisy pairs (CV > 5.0%):** 16

## Head-to-Head Summary

| Workload | Blood | External | Blood Median (Throughput) | External Median (Throughput) | Ratio | Out Bytes (Blood / Ext) | CV% (B / E) | Checksum |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L1` (C (libzstd)) | 199.5 us (347.1 MiB/s) | 158.2 us (437.7 MiB/s) | 1.27x Ext (0.79x) | 5919 / 5186 | 2.1% / 1.0% | MATCH |
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L3` (C (libzstd)) | 199.5 us (347.1 MiB/s) | 170.8 us (405.5 MiB/s) | 1.16x Ext (0.86x) | 5919 / 5852 | 2.1% / 2.3% | MATCH |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | `c-liblz4-1.10.0` (C (liblz4)) | 130.0 us (532.8 MiB/s) | 132.2 us (524.0 MiB/s) | **1.02x Blood** | 10671 / 10675 | 0.7% / 1.1% | MATCH |
| `gzip-64k-roundtrip` | `blood-std-gzip` | `rust-flate2-1.2.0` (Rust (flate2/miniz_oxide)) | 377.5 us (183.4 MiB/s) | 821.5 us (84.2 MiB/s) | **2.18x Blood** | 5770 / 5219 | 3.1% / 7.8% NOISY | MATCH |
| `xz-64k-roundtrip` | `blood-pkg-xz` | `c-liblzma-xz2` (C (liblzma)) | 1.13 ms (61.1 MiB/s) | 1.85 ms (37.4 MiB/s) | **1.63x Blood** | 5088 / 3964 | 1.6% / 2.7% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-serde_json-1.0` (Rust (serde_json)) | 17.6 us (413.3 MiB/s) | 62.2 us (116.6 MiB/s) | **3.54x Blood** | 7607 / 7607 | 2.0% / 7.0% NOISY | MATCH |
| `json-8k-parse` | `blood-std-json` | `go-encoding-json` (Go (stdlib)) | 17.6 us (413.3 MiB/s) | 220.7 us (32.8 MiB/s) | **12.57x Blood** | 7607 / 7607 | 2.0% / 6.1% NOISY | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-serde_json-derive` (Rust (serde_json)) | 6.5 us (1115.0 MiB/s) | 26.2 us (276.9 MiB/s) | **4.03x Blood** | 7607 / 7607 | 8.4% / 8.1% NOISY | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `go-encoding-json-struct` (Go (stdlib)) | 6.5 us (1115.0 MiB/s) | 65.5 us (110.7 MiB/s) | **10.06x Blood** | 7607 / 7607 | 8.4% / 7.5% NOISY | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `go-BurntSushi-toml` (Go (BurntSushi)) | 10.7 us (326.1 MiB/s) | 220.5 us (15.8 MiB/s) | **20.64x Blood** | 3654 / 3654 | 16.5% / 2.9% NOISY | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `go-yaml-v3.0.1` (Go (gopkg.in/yaml.v3)) | 13.9 us (310.7 MiB/s) | 325.1 us (13.2 MiB/s) | **23.41x Blood** | 4525 / 4525 | 1.3% / 1.9% | MATCH |
| `url-256-corpus` | `blood-std-url` | `go-net-url` (Go (net/url)) | 30.8 us (727.4 MiB/s) | 103.7 us (215.9 MiB/s) | **3.37x Blood** | 256 / 256 | 4.1% / 2.2% | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `go-goldmark-1.7.8` (Go (goldmark)) | 242.6 us (58.6 MiB/s) | 2.62 ms (5.4 MiB/s) | **10.78x Blood** | 27572 / 27572 | 5.0% / 3.2% | MATCH |
| `parquet-4096-zstd` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 574.1 us (142.8 MiB/s) | 431.7 us (190.0 MiB/s) | 1.33x Ext (0.75x) | 14774 / 12974 | 2.3% / 1.2% | MATCH |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 113.4 us (8818 q/s) | 124.4 us (8037 q/s) | **1.10x Blood** | 82 / 82 | 0.9% / 8.9% NOISY | MATCH |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | `rust-arrow-rs-60.3.0` (Rust (arrow-rs)) | 95.1 us (656.9 MiB/s) | 192.6 us (324.4 MiB/s) | **2.02x Blood** | 17544 / 17544 | 1.0% / 1.6% | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-serde_json-par8` (Rust (8-thread pool)) | 279.8 us (3319.2 MiB/s) | 1.29 ms (719.3 MiB/s) | **4.61x Blood** | 973696 / 973696 | 3.5% / 4.2% | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `go-encoding-json-par8` (Go (8 goroutines)) | 279.8 us (3319.2 MiB/s) | 3.69 ms (251.5 MiB/s) | **13.20x Blood** | 973696 / 973696 | 3.5% / 6.8% NOISY | MATCH |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | `c-libzstd-1.6.0-L3-par8` (C (libzstd 8-thread pool)) | 4.15 ms (1067.4 MiB/s) | 4.00 ms (1108.7 MiB/s) | 1.04x Ext (0.96x) | 378816 / 374528 | 3.9% / 4.2% | MATCH |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 59.92 ms (16688 RPC/s) | 74.46 ms (13429 RPC/s) | **1.24x Blood** | 256000 / 256000 | 8.2% / 10.6% NOISY | MATCH |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 36.88 ms (27111 RPC/s) | 63.71 ms (15697 RPC/s) | **1.73x Blood** | 256000 / 256000 | 6.8% / 7.8% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 22.78 ms (70249 RPC/s) | 53.06 ms (30155 RPC/s) | **2.33x Blood** | 409600 / 409600 | 9.1% / 16.7% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 22.78 ms (70249 RPC/s) | 26.31 ms (60808 RPC/s) | **1.16x Blood** | 409600 / 409600 | 9.1% / 12.7% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 47.49 ms (21057 RPC/s) | 72.79 ms (13738 RPC/s) | **1.53x Blood** | 256000 / 256000 | 5.3% / 16.5% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 47.49 ms (21057 RPC/s) | 51.28 ms (19499 RPC/s) | **1.08x Blood** | 256000 / 256000 | 5.3% / 5.1% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `go-net-http-server` (Go (net/http)) | 68.08 ms (58755 req/s) | 57.76 ms (69246 req/s) | 1.18x Ext (0.85x) | 1024000 / 1024000 | 19.0% / 11.9% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `rust-hyper-1.13-server` (Rust (hyper 1.13)) | 68.08 ms (58755 req/s) | 53.32 ms (75025 req/s) | 1.28x Ext (0.78x) | 1024000 / 1024000 | 19.0% / 3.7% NOISY | MATCH |

## Comparison Notes

- `rust-flate2-1.2.0` uses its default pure-Rust `miniz_oxide` backend (not `zlib-ng`/`zlib-rs`).
- `blood-pkg-xz` trades larger compressed output (5,088 B vs `c-liblzma` L1's 3,964 B) for lower roundtrip latency.
- `blood-std-json` stores DOM objects as flat key/value arrays with lazy number strings; `json-8k-typed` compares `@derive(std.Json)` against `serde_derive` and Go struct unmarshaling on the same 8 KiB file.
- `grpc-server-*` rows are timed from the same `grpc-go` client process; its RSS is attributed to `grpc-go-oracle`, not `blood-interop`.

## Footprint & Cold-Start (Native Binaries)

| Binary | Lang | Binary Size | Cold-Start Median | Peak RSS (Benchmark) | Scope |
|---|---|---|---|---|---|
| `blood-interop` | Blood (pure) | 5.5 MiB | 483.0 us | 13.8 MiB | 13 conformance suites + 12 head-to-head benchmarks |
| `grpc-go-oracle` | Go (grpc-go) | 17.6 MiB | 2.33 ms | 19.3 MiB | gRPC server/client oracle + Spanner supervisor |
| `commonmark-oracle` | Go (goldmark) | 6.6 MiB | 936.0 us | 12.7 MiB | CommonMark 0.31.2 spec oracle + goldmark |
| `yaml-test-oracle` | Go (yaml.v3) | 5.2 MiB | 657.0 us | 9.4 MiB | YAML 1.2.2 test-suite oracle + yaml.v3 |
| `compress-rs` | Rust/C (libzstd/lz4/lzma) | 2.2 MiB | 387.0 us | 8.3 MiB | C compression + serde_json oracle |
| `parquet-arrow-rs` | Rust (parquet-rs/arrow-rs) | 15.2 MiB | 541.0 us | 10.2 MiB | Apache Parquet + Arrow IPC oracle |

## Raw Engine Details & Peak RSS

| Workload | Engine | Lang | Samples x Iters | Median | p95 | CV% | Peak RSS | Note |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | Blood (pure) | 9 x 884 | 199.5 us | 209.1 us | 2.1% | 5.7 MiB | standard (wlog=17), checksum=on, reusable scratch |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | Blood (pure) | 9 x 1390 | 130.0 us | 132.1 us | 0.7% | 5.7 MiB | default FrameOptions, checksum=on, reusable scratch |
| `gzip-64k-roundtrip` | `blood-std-gzip` | Blood (pure) | 9 x 470 | 377.5 us | 403.5 us | 3.1% | 6.1 MiB | level=6 default, reusable compress scratch |
| `xz-64k-roundtrip` | `blood-pkg-xz` | Blood (pure) | 9 x 155 | 1.13 ms | 1.14 ms | 1.6% | 9.2 MiB | default LZMA2 + CRC64 |
| `json-8k-parse` | `blood-std-json` | Blood (pure) | 9 x 10101 | 17.6 us | 18.5 us | 2.0% | 9.4 MiB | DOM Value parse + structural checksum |
| `json-8k-typed` | `blood-std-json-derive` | Blood (pure) | 9 x 28089 | 6.5 us | 8.1 us | 8.4% | 9.4 MiB | @derive(std.Json) typed struct decode + field checksum |
| `toml-3k-parse` | `blood-pkg-toml` | Blood (pure) | 9 x 11052 | 10.7 us | 16.6 us | 16.5% | 9.4 MiB | full TOML DOM decode + structural checksum |
| `yaml-4k-parse` | `blood-pkg-yaml` | Blood (pure) | 9 x 12444 | 13.9 us | 14.4 us | 1.3% | 9.4 MiB | zero-copy ParseScratch/Doc arena parse + node checksum |
| `url-256-corpus` | `blood-std-url` | Blood (pure) | 9 x 5680 | 30.8 us | 32.4 us | 4.1% | 9.4 MiB | 256 realistic URLs via std.url.parse + 6-component checksum |
| `commonmark-652-corpus` | `blood-pkg-md` | Blood (pure) | 9 x 689 | 242.6 us | 278.5 us | 5.0% | 9.4 MiB | all 652 official CommonMark 0.31.2 examples, reused Renderer |
| `parquet-4096-zstd` | `blood-pkg-parquet` | Blood (pure) | 9 x 322 | 574.1 us | 595.6 us | 2.3% | 9.4 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | Blood (pure) | 9 x 1610 | 113.4 us | 116.1 us | 0.9% | 9.4 MiB | 65536 rows (8 RGs, 7 pruned) WHERE k=542 SUM(v), direct column scan |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | Blood (pure) | 9 x 1915 | 95.1 us | 97.0 us | 1.0% | 10.6 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `par8-json-typed-128` | `blood-std-json-par8` | Blood (pure) | 9 x 623 | 279.8 us | 301.1 us | 3.5% | 5.2 MiB | 8-core std.tasks.par_map x 16 @derive(std.Json) parses (128 docs/batch) |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | Blood (pure) | 9 x 35 | 4.15 ms | 4.59 ms | 3.9% | 11.5 MiB | 8-core std.tasks.par_map x 8 64KiB Zstd roundtrips (per-worker scratch) |
| `commonmark-652-corpus` | `go-goldmark-1.7.8` | Go (goldmark) | 9 x 67 | 2.62 ms | 2.82 ms | 3.2% | 12.7 MiB | all 652 official CommonMark 0.31.2 examples, reused buffer |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L1` | C (libzstd) | 9 x 2109 | 158.2 us | 161.1 us | 1.0% | 2.7 MiB | level=1, checksum=on, reusable ctx |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L3` | C (libzstd) | 9 x 1958 | 170.8 us | 181.5 us | 2.3% | 3.5 MiB | level=3, checksum=on, reusable ctx |
| `lz4-frame-64k-roundtrip` | `c-liblz4-1.10.0` | C (liblz4) | 9 x 1352 | 132.2 us | 136.5 us | 1.1% | 3.5 MiB | level=0, 64KB blocks, checksum=on, reusable LZ4F ctx |
| `gzip-64k-roundtrip` | `rust-flate2-1.2.0` | Rust (flate2/miniz_oxide) | 9 x 191 | 821.5 us | 1.03 ms | 7.8% | 3.8 MiB | level=6 (miniz_oxide backend, matches Blood default) |
| `xz-64k-roundtrip` | `c-liblzma-xz2` | C (liblzma) | 9 x 97 | 1.85 ms | 1.97 ms | 2.7% | 6.0 MiB | level=1, check=crc64 |
| `json-8k-parse` | `rust-serde_json-1.0` | Rust (serde_json) | 9 x 2899 | 62.2 us | 74.9 us | 7.0% | 6.0 MiB | DOM Value parse + structural checksum |
| `json-8k-typed` | `rust-serde_json-derive` | Rust (serde_json) | 9 x 7057 | 26.2 us | 31.6 us | 8.1% | 6.0 MiB | #[derive(Deserialize)] typed struct decode + field checksum |
| `par8-json-typed-128` | `rust-serde_json-par8` | Rust (8-thread pool) | 9 x 105 | 1.29 ms | 1.41 ms | 4.2% | 6.0 MiB | 8-core persistent Barrier pool x 16 serde_json derive parses (128 docs/batch) |
| `par8-zstd-64k-64` | `c-libzstd-1.6.0-L3-par8` | C (libzstd 8-thread pool) | 9 x 44 | 4.00 ms | 4.32 ms | 4.2% | 8.3 MiB | 8-core persistent Barrier pool x 8 64KiB libzstd L3 roundtrips (reusable ctx) |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | Blood (pure) | 9 x 2 | 59.92 ms | 70.56 ms | 8.2% | 5.1 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | Blood (pure) | 9 x 4 | 36.88 ms | 42.60 ms | 6.8% | 5.2 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-go` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 2 | 74.46 ms | 90.90 ms | 10.6% | 18.6 MiB | 1000 seq 256B unary Echo RPCs vs grpc-go server |
| `grpc-unary-1000-vs-tonic` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 2 | 63.71 ms | 71.27 ms | 7.8% | 18.8 MiB | 1000 seq 256B unary Echo RPCs vs Rust tonic server |
| `grpc-server-mux-16x100` | `blood-grpc-server` | Blood (pure) | 9 x 6 | 22.78 ms | 29.19 ms | 9.1% | 19.3 MiB | 16 concurrent H2 streams x 100 RPCs served by Blood ServerConnection |
| `grpc-server-unary-1000` | `blood-grpc-server` | Blood (pure) | 9 x 3 | 47.49 ms | 53.08 ms | 5.3% | 18.9 MiB | 1000 seq 256B Echo RPCs served by Blood ServerConnection |
| `grpc-server-mux-16x100` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 3 | 53.06 ms | 77.70 ms | 16.7% | 19.3 MiB | 16 concurrent H2 streams x 100 RPCs served by grpc-go |
| `grpc-server-unary-1000` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 1 | 72.79 ms | 108.90 ms | 16.5% | 18.3 MiB | 1000 seq 256B Echo RPCs served by grpc-go |
| `grpc-server-mux-16x100` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 6 | 26.31 ms | 37.08 ms | 12.7% | 19.2 MiB | 16 concurrent H2 streams x 100 RPCs served by Rust tonic |
| `grpc-server-unary-1000` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 2 | 51.28 ms | 55.85 ms | 5.1% | 18.6 MiB | 1000 seq 256B Echo RPCs served by Rust tonic |
| `http1-keepalive-4000` | `blood-pkg-http-server` | Blood (pure) | 9 x 2 | 68.08 ms | 109.06 ms | 19.0% | 13.8 MiB | 8 keep-alive conns x 500 GET /bench (256B) served by Blood BoundServer |
| `http1-keepalive-4000` | `go-net-http-server` | Go (net/http) | 9 x 2 | 57.76 ms | 76.37 ms | 11.9% | 13.7 MiB | 8 keep-alive conns x 500 GET /bench (256B) served by Go net/http |
| `http1-keepalive-4000` | `rust-hyper-1.13-server` | Rust (hyper 1.13) | 9 x 3 | 53.32 ms | 58.13 ms | 3.7% | 13.3 MiB | 8 keep-alive conns x 500 GET /bench (256B) served by Rust hyper |
| `json-8k-parse` | `go-encoding-json` | Go (stdlib) | 9 x 883 | 220.7 us | 250.1 us | 6.1% | 14.2 MiB | DOM Value decode + structural checksum |
| `json-8k-typed` | `go-encoding-json-struct` | Go (stdlib) | 9 x 2632 | 65.5 us | 74.2 us | 7.5% | 14.2 MiB | typed struct Unmarshal + field checksum |
| `par8-json-typed-128` | `go-encoding-json-par8` | Go (8 goroutines) | 9 x 48 | 3.69 ms | 3.95 ms | 6.8% | 26.6 MiB | 8-core goroutines x 16 typed json.Unmarshal (128 docs/batch) |
| `parquet-4096-zstd` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 413 | 431.7 us | 440.4 us | 1.2% | 10.1 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `arrow-ipc-4096-lz4` | `rust-arrow-rs-60.3.0` | Rust (arrow-rs) | 9 x 945 | 192.6 us | 199.4 us | 1.6% | 10.2 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `parquet-64k-filter-sum` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 1552 | 124.4 us | 154.4 us | 8.9% | 10.2 MiB | 65536 rows (8 RGs, 7 pruned via stats) + ProjectionMask[k,v] WHERE k=542 SUM(v) |
| `toml-3k-parse` | `go-BurntSushi-toml` | Go (BurntSushi) | 9 x 747 | 220.5 us | 239.9 us | 2.9% | 9.0 MiB | full TOML DOM decode + structural checksum |
| `url-256-corpus` | `go-net-url` | Go (net/url) | 9 x 1804 | 103.7 us | 106.0 us | 2.2% | 8.3 MiB | 256 realistic URLs via net/url.Parse + 6-component checksum |
| `yaml-4k-parse` | `go-yaml-v3.0.1` | Go (gopkg.in/yaml.v3) | 9 x 590 | 325.1 us | 336.0 us | 1.9% | 9.4 MiB | yaml.Node full parse + structural node checksum |
