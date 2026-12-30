# Blood vs External Head-to-Head Benchmarks

- **Blood toolchain:** `blood 0.0.27` (`BLOOD_CPU=native --release --opt 3`)
- **External builds:** Rust/C `RUSTFLAGS="-C target-cpu=native" cargo build --locked --release`; Go `GOAMD64=v3 go build`
- **Host:** AMD EPYC 9354P 32-Core Processor (64 vCPU, Linux 5.4.0-216-generic)
- **Methodology:** Shared byte-exact fixtures, verified output checksum parity (FNV-1a 64 or structural DOM/row checksum), `taskset` core pinning, 120 ms warmup, 9 × 180 ms samples, CV > 5.0% flagged `NOISY`, reusable buffers/contexts on both sides (including C `libzstd` and `LZ4F`), compressed sizes shown side-by-side.
- **Correctness parity:** PASS (100% checksum parity across 21 pairs)
- **Noisy pairs (CV > 5.0%):** 6

## Head-to-Head Summary

| Workload | Blood | External | Blood Median (Throughput) | External Median (Throughput) | Ratio | Out Bytes (Blood / Ext) | CV% (B / E) | Checksum |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L1` (C (libzstd)) | 198.5 us (348.7 MiB/s) | 157.9 us (438.5 MiB/s) | 1.25x Ext (0.80x) | 5919 / 5186 | 1.3% / 5.2% NOISY | MATCH |
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L3` (C (libzstd)) | 198.5 us (348.7 MiB/s) | 170.5 us (406.1 MiB/s) | 1.16x Ext (0.86x) | 5919 / 5852 | 1.3% / 1.3% | MATCH |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | `c-liblz4-1.10.0` (C (liblz4)) | 128.6 us (538.4 MiB/s) | 132.3 us (523.3 MiB/s) | **1.03x Blood** | 10671 / 10675 | 0.8% / 2.8% | MATCH |
| `gzip-64k-roundtrip` | `blood-std-gzip` | `rust-flate2-1.2.0` (Rust (flate2/miniz_oxide)) | 372.6 us (185.8 MiB/s) | 820.2 us (84.4 MiB/s) | **2.20x Blood** | 5770 / 5219 | 3.4% / 1.1% | MATCH |
| `xz-64k-roundtrip` | `blood-pkg-xz` | `c-liblzma-xz2` (C (liblzma)) | 1.12 ms (61.6 MiB/s) | 1.87 ms (37.0 MiB/s) | **1.66x Blood** | 5088 / 3964 | 2.7% / 1.2% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-serde_json-1.0` (Rust (serde_json)) | 17.7 us (409.6 MiB/s) | 61.0 us (118.8 MiB/s) | **3.45x Blood** | 7607 / 7607 | 3.2% / 0.7% | MATCH |
| `json-8k-parse` | `blood-std-json` | `go-encoding-json` (Go (stdlib)) | 17.7 us (409.6 MiB/s) | 225.3 us (32.2 MiB/s) | **12.72x Blood** | 7607 / 7607 | 3.2% / 1.5% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-serde_json-derive` (Rust (serde_json)) | 6.4 us (1141.0 MiB/s) | 26.1 us (278.2 MiB/s) | **4.10x Blood** | 7607 / 7607 | 2.1% / 2.4% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `go-encoding-json-struct` (Go (stdlib)) | 6.4 us (1141.0 MiB/s) | 60.2 us (120.4 MiB/s) | **9.48x Blood** | 7607 / 7607 | 2.1% / 1.9% | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `go-BurntSushi-toml` (Go (BurntSushi)) | 10.7 us (324.4 MiB/s) | 209.5 us (16.6 MiB/s) | **19.50x Blood** | 3654 / 3654 | 1.5% / 3.6% | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `go-yaml-v3.0.1` (Go (gopkg.in/yaml.v3)) | 11.3 us (381.4 MiB/s) | 333.9 us (12.9 MiB/s) | **29.52x Blood** | 4525 / 4525 | 5.4% / 7.3% NOISY | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `go-goldmark-1.7.8` (Go (goldmark)) | 234.2 us (60.7 MiB/s) | 2.64 ms (5.3 MiB/s) | **11.29x Blood** | 27572 / 27572 | 4.5% / 2.2% | MATCH |
| `parquet-4096-zstd` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 564.9 us (145.2 MiB/s) | 418.3 us (196.1 MiB/s) | 1.35x Ext (0.74x) | 14774 / 12974 | 2.7% / 1.7% | MATCH |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 110.9 us (9015 q/s) | 114.9 us (8700 q/s) | **1.04x Blood** | 82 / 82 | 0.7% / 0.8% | MATCH |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | `rust-arrow-rs-60.3.0` (Rust (arrow-rs)) | 95.1 us (657.3 MiB/s) | 192.8 us (324.1 MiB/s) | **2.03x Blood** | 17544 / 17544 | 1.0% / 1.8% | MATCH |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 53.61 ms (18652 RPC/s) | 72.24 ms (13843 RPC/s) | **1.35x Blood** | 256000 / 256000 | 3.0% / 4.3% | MATCH |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 35.97 ms (27803 RPC/s) | 50.07 ms (19973 RPC/s) | **1.39x Blood** | 256000 / 256000 | 5.3% / 13.5% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 23.45 ms (68223 RPC/s) | 54.81 ms (29191 RPC/s) | **2.34x Blood** | 409600 / 409600 | 2.8% / 8.5% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 23.45 ms (68223 RPC/s) | 25.93 ms (61697 RPC/s) | **1.11x Blood** | 409600 / 409600 | 2.8% / 2.3% | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 50.55 ms (19780 RPC/s) | 77.85 ms (12845 RPC/s) | **1.54x Blood** | 256000 / 256000 | 6.2% / 5.8% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 50.55 ms (19780 RPC/s) | 52.95 ms (18885 RPC/s) | **1.05x Blood** | 256000 / 256000 | 6.2% / 3.7% NOISY | MATCH |

## Comparison Notes

- `rust-flate2-1.2.0` uses its default pure-Rust `miniz_oxide` backend (not `zlib-ng`/`zlib-rs`).
- `blood-pkg-xz` trades larger compressed output (5,088 B vs `c-liblzma` L1's 3,964 B) for lower roundtrip latency.
- `blood-std-json` stores DOM objects as flat key/value arrays with lazy number strings; `json-8k-typed` compares `@derive(std.Json)` against `serde_derive` and Go struct unmarshaling on the same 8 KiB file.
- `grpc-server-*` rows are timed from the same `grpc-go` client process; its RSS is attributed to `grpc-go-oracle`, not `blood-interop`.

## Footprint & Cold-Start (Native Binaries)

| Binary | Lang | Binary Size | Cold-Start Median | Peak RSS (Benchmark) | Scope |
|---|---|---|---|---|---|
| `blood-interop` | Blood (pure) | 5.0 MiB | 449.0 us | 10.1 MiB | 13 conformance suites + 12 head-to-head benchmarks |
| `grpc-go-oracle` | Go (grpc-go) | 17.6 MiB | 2.04 ms | 18.7 MiB | gRPC server/client oracle + Spanner supervisor |
| `commonmark-oracle` | Go (goldmark) | 6.6 MiB | 880.0 us | 12.2 MiB | CommonMark 0.31.2 spec oracle + goldmark |
| `yaml-test-oracle` | Go (yaml.v3) | 5.2 MiB | 675.0 us | 9.4 MiB | YAML 1.2.2 test-suite oracle + yaml.v3 |
| `compress-rs` | Rust/C (libzstd/lz4/lzma) | 2.1 MiB | 420.0 us | 5.9 MiB | C compression + serde_json oracle |
| `parquet-arrow-rs` | Rust (parquet-rs/arrow-rs) | 15.2 MiB | 521.0 us | 10.1 MiB | Apache Parquet + Arrow IPC oracle |

## Raw Engine Details & Peak RSS

| Workload | Engine | Lang | Samples x Iters | Median | p95 | CV% | Peak RSS | Note |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | Blood (pure) | 9 x 899 | 198.5 us | 204.3 us | 1.3% | 5.4 MiB | standard (wlog=17), checksum=on, reusable scratch |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | Blood (pure) | 9 x 1391 | 128.6 us | 130.9 us | 0.8% | 5.4 MiB | default FrameOptions, checksum=on, reusable scratch |
| `gzip-64k-roundtrip` | `blood-std-gzip` | Blood (pure) | 9 x 481 | 372.6 us | 412.2 us | 3.4% | 5.8 MiB | level=6 default, reusable compress scratch |
| `xz-64k-roundtrip` | `blood-pkg-xz` | Blood (pure) | 9 x 151 | 1.12 ms | 1.20 ms | 2.7% | 8.9 MiB | default LZMA2 + CRC64 |
| `json-8k-parse` | `blood-std-json` | Blood (pure) | 9 x 9746 | 17.7 us | 19.2 us | 3.2% | 8.9 MiB | DOM Value parse + structural checksum |
| `json-8k-typed` | `blood-std-json-derive` | Blood (pure) | 9 x 28666 | 6.4 us | 6.7 us | 2.1% | 8.9 MiB | @derive(std.Json) typed struct decode + field checksum |
| `toml-3k-parse` | `blood-pkg-toml` | Blood (pure) | 9 x 17165 | 10.7 us | 11.0 us | 1.5% | 9.5 MiB | full TOML DOM decode + structural checksum |
| `yaml-4k-parse` | `blood-pkg-yaml` | Blood (pure) | 9 x 15857 | 11.3 us | 12.8 us | 5.4% | 9.5 MiB | zero-copy ParseScratch/Doc arena parse + node checksum |
| `commonmark-652-corpus` | `blood-pkg-md` | Blood (pure) | 9 x 738 | 234.2 us | 249.0 us | 4.5% | 9.5 MiB | all 652 official CommonMark 0.31.2 examples, reused Renderer |
| `parquet-4096-zstd` | `blood-pkg-parquet` | Blood (pure) | 9 x 323 | 564.9 us | 600.0 us | 2.7% | 9.5 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | Blood (pure) | 9 x 1631 | 110.9 us | 112.5 us | 0.7% | 9.5 MiB | 65536 rows (8 RGs, 7 pruned) WHERE k=542 SUM(v), direct column scan |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | Blood (pure) | 9 x 1928 | 95.1 us | 96.0 us | 1.0% | 10.1 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `commonmark-652-corpus` | `go-goldmark-1.7.8` | Go (goldmark) | 9 x 68 | 2.64 ms | 2.75 ms | 2.2% | 12.2 MiB | all 652 official CommonMark 0.31.2 examples, reused buffer |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L1` | C (libzstd) | 9 x 2058 | 157.9 us | 178.1 us | 5.2% | 2.7 MiB | level=1, checksum=on, reusable ctx |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L3` | C (libzstd) | 9 x 1957 | 170.5 us | 174.4 us | 1.3% | 3.4 MiB | level=3, checksum=on, reusable ctx |
| `lz4-frame-64k-roundtrip` | `c-liblz4-1.10.0` | C (liblz4) | 9 x 1347 | 132.3 us | 144.1 us | 2.8% | 3.4 MiB | level=0, 64KB blocks, checksum=on, reusable LZ4F ctx |
| `gzip-64k-roundtrip` | `rust-flate2-1.2.0` | Rust (flate2/miniz_oxide) | 9 x 219 | 820.2 us | 841.9 us | 1.1% | 3.7 MiB | level=6 (miniz_oxide backend, matches Blood default) |
| `xz-64k-roundtrip` | `c-liblzma-xz2` | C (liblzma) | 9 x 95 | 1.87 ms | 1.90 ms | 1.2% | 5.9 MiB | level=1, check=crc64 |
| `json-8k-parse` | `rust-serde_json-1.0` | Rust (serde_json) | 9 x 2981 | 61.0 us | 61.4 us | 0.7% | 5.9 MiB | DOM Value parse + structural checksum |
| `json-8k-typed` | `rust-serde_json-derive` | Rust (serde_json) | 9 x 7037 | 26.1 us | 27.5 us | 2.4% | 5.9 MiB | #[derive(Deserialize)] typed struct decode + field checksum |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | Blood (pure) | 9 x 3 | 53.61 ms | 57.22 ms | 3.0% | 4.9 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | Blood (pure) | 9 x 3 | 35.97 ms | 40.61 ms | 5.3% | 5.0 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-go` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 2 | 72.24 ms | 80.51 ms | 4.3% | 18.7 MiB | 1000 seq 256B unary Echo RPCs vs grpc-go server |
| `grpc-unary-1000-vs-tonic` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 50.07 ms | 67.72 ms | 13.5% | 18.2 MiB | 1000 seq 256B unary Echo RPCs vs Rust tonic server |
| `grpc-server-mux-16x100` | `blood-grpc-server` | Blood (pure) | 9 x 7 | 23.45 ms | 24.54 ms | 2.8% | 19.1 MiB | 16 concurrent H2 streams x 100 RPCs served by Blood ServerConnection |
| `grpc-server-unary-1000` | `blood-grpc-server` | Blood (pure) | 9 x 3 | 50.55 ms | 56.48 ms | 6.2% | 18.5 MiB | 1000 seq 256B Echo RPCs served by Blood ServerConnection |
| `grpc-server-mux-16x100` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 3 | 54.81 ms | 66.90 ms | 8.5% | 18.7 MiB | 16 concurrent H2 streams x 100 RPCs served by grpc-go |
| `grpc-server-unary-1000` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 2 | 77.85 ms | 87.81 ms | 5.8% | 18.7 MiB | 1000 seq 256B Echo RPCs served by grpc-go |
| `grpc-server-mux-16x100` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 6 | 25.93 ms | 27.08 ms | 2.3% | 19.1 MiB | 16 concurrent H2 streams x 100 RPCs served by Rust tonic |
| `grpc-server-unary-1000` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 3 | 52.95 ms | 55.54 ms | 3.7% | 18.3 MiB | 1000 seq 256B Echo RPCs served by Rust tonic |
| `json-8k-parse` | `go-encoding-json` | Go (stdlib) | 9 x 799 | 225.3 us | 231.4 us | 1.5% | 8.8 MiB | DOM Value decode + structural checksum |
| `json-8k-typed` | `go-encoding-json-struct` | Go (stdlib) | 9 x 3072 | 60.2 us | 62.0 us | 1.9% | 8.8 MiB | typed struct Unmarshal + field checksum |
| `parquet-4096-zstd` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 413 | 418.3 us | 429.6 us | 1.7% | 9.9 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `arrow-ipc-4096-lz4` | `rust-arrow-rs-60.3.0` | Rust (arrow-rs) | 9 x 910 | 192.8 us | 201.1 us | 1.8% | 10.1 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `parquet-64k-filter-sum` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 1595 | 114.9 us | 116.3 us | 0.8% | 10.1 MiB | 65536 rows (8 RGs, 7 pruned via stats) + ProjectionMask[k,v] WHERE k=542 SUM(v) |
| `toml-3k-parse` | `go-BurntSushi-toml` | Go (BurntSushi) | 9 x 857 | 209.5 us | 230.0 us | 3.6% | 9.3 MiB | full TOML DOM decode + structural checksum |
| `yaml-4k-parse` | `go-yaml-v3.0.1` | Go (gopkg.in/yaml.v3) | 9 x 588 | 333.9 us | 411.0 us | 7.3% | 9.4 MiB | yaml.Node full parse + structural node checksum |
