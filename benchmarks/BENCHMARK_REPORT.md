# Blood vs External Head-to-Head Benchmarks

- **Blood toolchain:** `blood 0.0.27` (`BLOOD_CPU=native --release --opt 3`)
- **External builds:** Rust/C `RUSTFLAGS="-C target-cpu=native" cargo build --locked --release`; Go `GOAMD64=v3 go build`
- **Host:** AMD EPYC 9354P 32-Core Processor (64 vCPU, Linux 5.4.0-216-generic)
- **Methodology:** Shared byte-exact fixture files, identical verified output checksums (`FNV-1a 64` or structural DOM/row checksum), CPU-pinned (`taskset`), >=120 ms warmup, 9 timed samples auto-calibrated to >=180 ms each, CV > 5.0% flagged `NOISY`, fair buffer/context reuse on both sides (including C `libzstd` & `liblz4` reusable contexts), compressed byte sizes reported side-by-side.
- **Correctness parity:** PASS (100% checksum parity across 13 pairs)
- **Noisy pairs (CV > 5.0%):** 1

## Head-to-Head Summary

| Workload | Blood | External | Blood Median (Throughput) | External Median (Throughput) | Ratio | Out Bytes (Blood / Ext) | CV% (B / E) | Checksum |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L1` (C (libzstd)) | 221.1 us (313.1 MiB/s) | 170.1 us (407.0 MiB/s) | 1.30x Ext (0.77x) | 5919 / 5186 | 1.6% / 0.7% | MATCH |
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L3` (C (libzstd)) | 221.1 us (313.1 MiB/s) | 183.1 us (378.1 MiB/s) | 1.20x Ext (0.83x) | 5919 / 5852 | 1.6% / 0.7% | MATCH |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | `c-liblz4-1.10.0` (C (liblz4)) | 133.3 us (519.3 MiB/s) | 139.2 us (497.3 MiB/s) | **1.04x Blood** | 10671 / 10675 | 0.5% / 2.7% | MATCH |
| `gzip-64k-roundtrip` | `blood-std-gzip` | `rust-flate2-1.2.0` (Rust (flate2/miniz_oxide)) | 424.5 us (163.1 MiB/s) | 898.8 us (77.0 MiB/s) | **2.12x Blood** | 5770 / 5219 | 1.6% / 0.9% | MATCH |
| `xz-64k-roundtrip` | `blood-pkg-xz` | `c-liblzma-xz2` (C (liblzma)) | 1.22 ms (56.5 MiB/s) | 2.07 ms (33.3 MiB/s) | **1.69x Blood** | 5088 / 3964 | 1.3% / 1.4% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-serde_json-1.0` (Rust (serde_json)) | 20.7 us (349.8 MiB/s) | 68.6 us (105.7 MiB/s) | **3.31x Blood** | 7607 / 7607 | 1.0% / 2.0% | MATCH |
| `json-8k-parse` | `blood-std-json` | `go-encoding-json` (Go (stdlib)) | 20.7 us (349.8 MiB/s) | 266.0 us (27.2 MiB/s) | **12.83x Blood** | 7607 / 7607 | 1.0% / 1.9% | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `go-BurntSushi-toml` (Go (BurntSushi)) | 12.1 us (287.4 MiB/s) | 242.8 us (14.3 MiB/s) | **20.02x Blood** | 3654 / 3654 | 1.4% / 2.2% | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `go-goldmark-1.7.8` (Go (goldmark)) | 307.2 us (46.3 MiB/s) | 3.00 ms (4.7 MiB/s) | **9.77x Blood** | 27572 / 27572 | 4.7% / 2.4% | MATCH |
| `parquet-4096-zstd` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 660.5 us (124.1 MiB/s) | 486.7 us (168.5 MiB/s) | 1.35x Ext (0.74x) | 14774 / 12974 | 1.7% / 4.0% | MATCH |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | `rust-arrow-rs-60.3.0` (Rust (arrow-rs)) | 101.9 us (613.4 MiB/s) | 207.6 us (301.0 MiB/s) | **2.04x Blood** | 17544 / 17544 | 0.8% / 1.4% | MATCH |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 66.56 ms (15023 RPC/s) | 91.03 ms (10985 RPC/s) | **1.37x Blood** | 256000 / 256000 | 5.5% / 7.7% NOISY | MATCH |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 40.10 ms (24934 RPC/s) | 61.12 ms (16361 RPC/s) | **1.52x Blood** | 256000 / 256000 | 2.6% / 4.5% | MATCH |

## Raw Engine Details & Peak RSS

| Workload | Engine | Lang | Samples x Iters | Median | p95 | CV% | Peak RSS | Note |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | Blood (pure) | 9 x 788 | 221.1 us | 224.9 us | 1.6% | 5.2 MiB | standard (wlog=17), checksum=on, reusable scratch |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | Blood (pure) | 9 x 1349 | 133.3 us | 134.4 us | 0.5% | 5.2 MiB | default FrameOptions, checksum=on, reusable scratch |
| `gzip-64k-roundtrip` | `blood-std-gzip` | Blood (pure) | 9 x 430 | 424.5 us | 433.8 us | 1.6% | 5.5 MiB | level=6 default, reusable compress scratch |
| `xz-64k-roundtrip` | `blood-pkg-xz` | Blood (pure) | 9 x 146 | 1.22 ms | 1.25 ms | 1.3% | 8.5 MiB | default LZMA2 + CRC64 |
| `json-8k-parse` | `blood-std-json` | Blood (pure) | 9 x 8743 | 20.7 us | 21.0 us | 1.0% | 8.5 MiB | DOM Value parse + structural checksum |
| `toml-3k-parse` | `blood-pkg-toml` | Blood (pure) | 9 x 14814 | 12.1 us | 12.4 us | 1.4% | 8.5 MiB | full TOML DOM decode + structural checksum |
| `commonmark-652-corpus` | `blood-pkg-md` | Blood (pure) | 9 x 623 | 307.2 us | 342.1 us | 4.7% | 9.1 MiB | all 652 official CommonMark 0.31.2 examples, reused Renderer |
| `parquet-4096-zstd` | `blood-pkg-parquet` | Blood (pure) | 9 x 264 | 660.5 us | 682.1 us | 1.7% | 9.1 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | Blood (pure) | 9 x 1787 | 101.9 us | 103.8 us | 0.8% | 9.1 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L1` | C (libzstd) | 9 x 1924 | 170.1 us | 171.4 us | 0.7% | 2.6 MiB | level=1, checksum=on, reusable ctx |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L3` | C (libzstd) | 9 x 1696 | 183.1 us | 186.7 us | 0.7% | 3.3 MiB | level=3, checksum=on, reusable ctx |
| `lz4-frame-64k-roundtrip` | `c-liblz4-1.10.0` | C (liblz4) | 9 x 1297 | 139.2 us | 150.8 us | 2.7% | 3.3 MiB | level=0, 64KB blocks, checksum=on, reusable LZ4F ctx |
| `gzip-64k-roundtrip` | `rust-flate2-1.2.0` | Rust (flate2/miniz_oxide) | 9 x 202 | 898.8 us | 920.7 us | 0.9% | 3.5 MiB | level=6 (miniz_oxide backend, matches Blood default) |
| `xz-64k-roundtrip` | `c-liblzma-xz2` | C (liblzma) | 9 x 86 | 2.07 ms | 2.13 ms | 1.4% | 5.8 MiB | level=1, check=crc64 |
| `json-8k-parse` | `rust-serde_json-1.0` | Rust (serde_json) | 9 x 2629 | 68.6 us | 71.5 us | 2.0% | 5.8 MiB | DOM Value parse + structural checksum |
| `parquet-4096-zstd` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 343 | 486.7 us | 543.5 us | 4.0% | 9.9 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `arrow-ipc-4096-lz4` | `rust-arrow-rs-60.3.0` | Rust (arrow-rs) | 9 x 848 | 207.6 us | 215.2 us | 1.4% | 10.2 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `commonmark-652-corpus` | `go-goldmark-1.7.8` | Go (goldmark) | 9 x 57 | 3.00 ms | 3.20 ms | 2.4% | 10.8 MiB | all 652 official CommonMark 0.31.2 examples, reused buffer |
| `toml-3k-parse` | `go-BurntSushi-toml` | Go (BurntSushi) | 9 x 737 | 242.8 us | 252.0 us | 2.2% | 9.0 MiB | full TOML DOM decode + structural checksum |
| `json-8k-parse` | `go-encoding-json` | Go (stdlib) | 9 x 676 | 266.0 us | 271.1 us | 1.9% | 8.9 MiB | DOM Value decode + structural checksum |
| `grpc-unary-1000-vs-go` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 2 | 91.03 ms | 110.89 ms | 7.7% | 18.3 MiB | 1000 seq 256B unary Echo RPCs vs grpc-go server |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | Blood (pure) | 9 x 2 | 66.56 ms | 72.71 ms | 5.5% | 4.9 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-tonic` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 61.12 ms | 67.70 ms | 4.5% | 18.3 MiB | 1000 seq 256B unary Echo RPCs vs Rust tonic server |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | Blood (pure) | 9 x 4 | 40.10 ms | 40.95 ms | 2.6% | 4.8 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
