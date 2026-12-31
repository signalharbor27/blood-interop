# Blood vs External Head-to-Head Benchmarks

- **Blood toolchain:** `blood 0.0.28` (`BLOOD_CPU=native --release --opt 3`)
- **External builds:** Rust/C `RUSTFLAGS="-C target-cpu=native" cargo build --locked --release`; Go `GOAMD64=v3 go build`
- **Host:** AMD EPYC 9354P 32-Core Processor (64 vCPU, Linux 5.4.0-216-generic; pin: single=c26, srv=c27, par8=c8-15)
- **Methodology:** Shared byte-exact fixtures, verified output checksum parity (FNV-1a 64 or structural DOM/row checksum), pinned single-core (`taskset`) and 8-core (`taskset`) affinity across all engines, 120 ms warmup, 9 × 180 ms samples, CV > 5.0% flagged `NOISY`, compressed sizes shown side-by-side.
- **Correctness parity:** PASS (100% checksum parity across 55 pairs)
- **Noisy pairs (CV > 5.0%):** 30

## Head-to-Head Summary

| Workload | Blood | External | Blood Median (Throughput) | External Median (Throughput) | Ratio | Out Bytes (Blood / Ext) | CV% (B / E) | Checksum |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L1` (C (libzstd)) | 197.8 us (350.1 MiB/s) | 156.1 us (443.4 MiB/s) | 1.27x Ext (0.79x) | 5919 / 5186 | 2.1% / 1.4% | MATCH |
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L3` (C (libzstd)) | 197.8 us (350.1 MiB/s) | 166.9 us (414.9 MiB/s) | 1.19x Ext (0.84x) | 5919 / 5852 | 2.1% / 1.3% | MATCH |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | `c-liblz4-1.10.0` (C (liblz4)) | 129.2 us (535.8 MiB/s) | 132.3 us (523.4 MiB/s) | **1.02x Blood** | 10671 / 10675 | 8.6% / 0.4% NOISY | MATCH |
| `gzip-64k-roundtrip` | `blood-std-gzip` | `rust-flate2-zlib-rs-1.2.0` (Rust (flate2/zlib-rs)) | 389.9 us (177.5 MiB/s) | 652.6 us (106.1 MiB/s) | **1.67x Blood** | 5770 / 6041 | 14.5% / 0.9% NOISY | MATCH |
| `xz-64k-roundtrip` | `blood-pkg-xz` | `c-liblzma-xz2` (C (liblzma)) | 1.14 ms (60.7 MiB/s) | 1.90 ms (36.3 MiB/s) | **1.67x Blood** | 5088 / 3964 | 3.8% / 2.2% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-serde_json-1.0` (Rust (serde_json)) | 18.7 us (387.4 MiB/s) | 62.2 us (116.6 MiB/s) | **3.32x Blood** | 7607 / 7607 | 2.4% / 2.8% | MATCH |
| `json-8k-parse` | `blood-std-json` | `go-encoding-json` (Go (stdlib)) | 18.7 us (387.4 MiB/s) | 199.1 us (36.4 MiB/s) | **10.64x Blood** | 7607 / 7607 | 2.4% / 1.9% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-sonic-rs-0.5` (Rust (sonic-rs SIMD)) | 18.7 us (387.4 MiB/s) | 12.1 us (599.9 MiB/s) | 1.54x Ext (0.65x) | 7607 / 7607 | 2.4% / 1.3% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-serde_json-derive` (Rust (serde_json)) | 6.6 us (1098.5 MiB/s) | 25.9 us (279.8 MiB/s) | **3.93x Blood** | 7607 / 7607 | 5.9% / 1.9% NOISY | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `go-encoding-json-struct` (Go (stdlib)) | 6.6 us (1098.5 MiB/s) | 62.7 us (115.6 MiB/s) | **9.50x Blood** | 7607 / 7607 | 5.9% / 3.0% NOISY | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-sonic-rs-0.5-derive` (Rust (sonic-rs SIMD)) | 6.6 us (1098.5 MiB/s) | 19.0 us (381.1 MiB/s) | **2.88x Blood** | 7607 / 7607 | 5.9% / 0.8% NOISY | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `rust-toml-1.2` (Rust (toml crate)) | 11.0 us (316.1 MiB/s) | 85.3 us (40.8 MiB/s) | **7.74x Blood** | 3654 / 3654 | 3.9% / 1.9% | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `go-BurntSushi-toml` (Go (BurntSushi)) | 11.0 us (316.1 MiB/s) | 219.4 us (15.8 MiB/s) | **19.91x Blood** | 3654 / 3654 | 3.9% / 5.7% NOISY | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `rust-yaml-rust2-0.13` (Rust (yaml-rust2)) | 11.2 us (384.1 MiB/s) | 172.9 us (24.9 MiB/s) | **15.39x Blood** | 4525 / 4525 | 3.9% / 1.2% | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `go-yaml-v3.0.1` (Go (gopkg.in/yaml.v3)) | 11.2 us (384.1 MiB/s) | 329.3 us (13.1 MiB/s) | **29.32x Blood** | 4525 / 4525 | 3.9% / 4.7% | MATCH |
| `url-256-corpus` | `blood-std-url` | `rust-url-2.5` (Rust (Servo url)) | 29.4 us (762.7 MiB/s) | 124.9 us (179.2 MiB/s) | **4.25x Blood** | 256 / 256 | 2.9% / 4.3% | MATCH |
| `url-256-corpus` | `blood-std-url` | `go-net-url` (Go (net/url)) | 29.4 us (762.7 MiB/s) | 91.4 us (244.9 MiB/s) | **3.11x Blood** | 256 / 256 | 2.9% / 2.9% | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `go-goldmark-1.7.8` (Go (goldmark)) | 234.4 us (60.7 MiB/s) | 2.57 ms (5.5 MiB/s) | **10.95x Blood** | 27572 / 27572 | 5.0% / 2.3% | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `rust-comrak-1.5` (Rust (comrak / cmark)) | 234.4 us (60.7 MiB/s) | 1.13 ms (12.5 MiB/s) | **4.83x Blood** | 27572 / 27572 | 5.0% / 3.0% | MATCH |
| `parquet-4096-zstd` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 615.1 us (133.3 MiB/s) | 482.0 us (170.1 MiB/s) | 1.28x Ext (0.78x) | 14774 / 12974 | 11.4% / 1.5% NOISY | MATCH |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 113.0 us (8848 q/s) | 109.9 us (9097 q/s) | 1.03x Ext (0.97x) | 82 / 82 | 12.8% / 1.0% NOISY | MATCH |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | `rust-arrow-rs-60.3.0` (Rust (arrow-rs)) | 94.4 us (661.9 MiB/s) | 188.5 us (331.6 MiB/s) | **2.00x Blood** | 17544 / 17544 | 1.4% / 5.9% NOISY | MATCH |
| `aes256-gcm-64k` | `blood-crypto-pure-aes256gcm` | `go-crypto-aes256gcm` (Go (crypto/aes+gcm)) | 170.5 us (366.6 MiB/s) | 164.8 us (379.3 MiB/s) | 1.03x Ext (0.97x) | 65552 / 65552 | 5.2% / 0.6% NOISY | MATCH |
| `aes256-gcm-64k` | `blood-crypto-pure-aes256gcm` | `rust-awslc-aes256gcm` (Rust (aws-lc-rs 1.20)) | 170.5 us (366.6 MiB/s) | 151.8 us (411.6 MiB/s) | 1.12x Ext (0.89x) | 65552 / 65552 | 5.2% / 0.1% NOISY | MATCH |
| `ed25519-sign-verify` | `blood-crypto-pure-ed25519` | `go-crypto-ed25519` (Go (crypto/ed25519)) | 55.2 us (18104 op/s) | 75.9 us (13182 op/s) | **1.37x Blood** | 64 / 64 | 0.8% / 2.2% | MATCH |
| `ed25519-sign-verify` | `blood-crypto-pure-ed25519` | `rust-awslc-ed25519` (Rust (aws-lc-rs 1.20)) | 55.2 us (18104 op/s) | 49.0 us (20396 op/s) | 1.12x Ext (0.89x) | 64 / 64 | 0.8% / 1.4% | MATCH |
| `argon2id-4m` | `blood-crypto-pure-argon2id` | `rust-argon2-0.5` (Rust (argon2 crate)) | 1.46 ms (682 op/s) | 1.16 ms (860 op/s) | 1.27x Ext (0.79x) | 32 / 32 | 4.5% / 0.8% | MATCH |
| `aes256-gcm-64k` | `blood-crypto-awslc-aes256gcm` | `go-crypto-aes256gcm` (Go (crypto/aes+gcm)) | 152.4 us (410.2 MiB/s) | 164.8 us (379.3 MiB/s) | **1.08x Blood** | 65552 / 65552 | 0.4% / 0.6% | MATCH |
| `aes256-gcm-64k` | `blood-crypto-awslc-aes256gcm` | `rust-awslc-aes256gcm` (Rust (aws-lc-rs 1.20)) | 152.4 us (410.2 MiB/s) | 151.8 us (411.6 MiB/s) | **1.00x Blood** | 65552 / 65552 | 0.4% / 0.1% | MATCH |
| `ed25519-sign-verify` | `blood-crypto-awslc-ed25519` | `go-crypto-ed25519` (Go (crypto/ed25519)) | 57.0 us (17544 op/s) | 75.9 us (13182 op/s) | **1.33x Blood** | 64 / 64 | 9.5% / 2.2% NOISY | MATCH |
| `ed25519-sign-verify` | `blood-crypto-awslc-ed25519` | `rust-awslc-ed25519` (Rust (aws-lc-rs 1.20)) | 57.0 us (17544 op/s) | 49.0 us (20396 op/s) | 1.16x Ext (0.86x) | 64 / 64 | 9.5% / 1.4% NOISY | MATCH |
| `argon2id-4m` | `blood-crypto-awslc-argon2id` | `rust-argon2-0.5` (Rust (argon2 crate)) | 1.62 ms (616 op/s) | 1.16 ms (860 op/s) | 1.39x Ext (0.72x) | 32 / 32 | 1.1% / 0.8% | MATCH |
| `chacha20-poly1305-64k` | `blood-std-chacha20` | `rust-awslc-chacha20` (Rust (aws-lc-rs 1.20)) | 174.9 us (357.2 MiB/s) | 189.9 us (329.1 MiB/s) | **1.09x Blood** | 65552 / 65552 | 0.2% / 4.9% | MATCH |
| `sha256-64k` | `blood-std-sha256` | `go-crypto-sha256` (Go (crypto/sha256)) | 34.9 us (1788.8 MiB/s) | 35.0 us (1784.1 MiB/s) | **1.00x Blood** | 32 / 32 | 0.1% / 0.1% | MATCH |
| `sha256-64k` | `blood-std-sha256` | `rust-awslc-sha256` (Rust (aws-lc-rs 1.20)) | 34.9 us (1788.8 MiB/s) | 34.9 us (1788.7 MiB/s) | **1.00x Blood** | 32 / 32 | 0.1% / 0.1% | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-serde_json-par8` (Rust (8-thread pool)) | 270.6 us (3431.5 MiB/s) | 1.28 ms (724.1 MiB/s) | **4.74x Blood** | 973696 / 973696 | 15.9% / 16.3% NOISY | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-sonic-rs-par8` (Rust (sonic-rs 8-thread pool)) | 270.6 us (3431.5 MiB/s) | 882.8 us (1051.8 MiB/s) | **3.26x Blood** | 973696 / 973696 | 15.9% / 7.3% NOISY | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `go-encoding-json-par8` (Go (8-worker pool)) | 270.6 us (3431.5 MiB/s) | 3.21 ms (289.5 MiB/s) | **11.85x Blood** | 973696 / 973696 | 15.9% / 13.3% NOISY | MATCH |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | `c-libzstd-1.6.0-L3-par8` (C (libzstd 8-thread pool)) | 3.97 ms (1116.1 MiB/s) | 3.13 ms (1415.5 MiB/s) | 1.27x Ext (0.79x) | 378816 / 374528 | 4.5% / 11.4% NOISY | MATCH |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 38.19 ms (26187 RPC/s) | 46.40 ms (21552 RPC/s) | **1.22x Blood** | 256000 / 256000 | 5.6% / 9.6% NOISY | MATCH |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 33.07 ms (30243 RPC/s) | 39.01 ms (25631 RPC/s) | **1.18x Blood** | 256000 / 256000 | 4.1% / 11.5% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 19.25 ms (83137 RPC/s) | 28.45 ms (56248 RPC/s) | **1.48x Blood** | 409600 / 409600 | 1.8% / 4.1% | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 19.25 ms (83137 RPC/s) | 25.67 ms (62333 RPC/s) | **1.33x Blood** | 409600 / 409600 | 1.8% / 11.0% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 37.61 ms (26592 RPC/s) | 42.95 ms (23284 RPC/s) | **1.14x Blood** | 256000 / 256000 | 7.8% / 6.1% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 37.61 ms (26592 RPC/s) | 41.21 ms (24267 RPC/s) | **1.10x Blood** | 256000 / 256000 | 7.8% / 8.7% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `go-net-http-server` (Go (net/http)) | 59.75 ms (66941 req/s) | 57.50 ms (69563 req/s) | 1.04x Ext (0.96x) | 1024000 / 1024000 | 12.3% / 4.2% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `rust-hyper-1.13-server` (Rust (hyper 1.13)) | 59.75 ms (66941 req/s) | 54.97 ms (72761 req/s) | 1.09x Ext (0.92x) | 1024000 / 1024000 | 12.3% / 7.4% NOISY | MATCH |
| `tls13-echo-100x16k` | `blood-tls-awslc` | `go-crypto-tls` (Go (crypto/tls)) | 8.01 ms (195.0 MiB/s) | 6.60 ms (236.6 MiB/s) | 1.22x Ext (0.82x) | 1638400 / 1638400 | 13.7% / 5.6% NOISY | MATCH |
| `tls13-echo-100x16k` | `blood-tls-awslc` | `rust-rustls-0.23` (Rust (rustls 0.23)) | 8.01 ms (195.0 MiB/s) | 6.16 ms (253.6 MiB/s) | 1.30x Ext (0.77x) | 1638400 / 1638400 | 13.7% / 7.5% NOISY | MATCH |
| `tls13-echo-100x16k` | `blood-tls-pure` | `go-crypto-tls` (Go (crypto/tls)) | 7.08 ms (220.7 MiB/s) | 6.60 ms (236.6 MiB/s) | 1.08x Ext (0.93x) | 1638400 / 1638400 | 9.6% / 5.6% NOISY | MATCH |
| `tls13-echo-100x16k` | `blood-tls-pure` | `rust-rustls-0.23` (Rust (rustls 0.23)) | 7.08 ms (220.7 MiB/s) | 6.16 ms (253.6 MiB/s) | 1.15x Ext (0.87x) | 1638400 / 1638400 | 9.6% / 7.5% NOISY | MATCH |
| `tls13-server-echo-100x16k` | `blood-tls-awslc-server` | `go-crypto-tls-server` (Go (crypto/tls server)) | 6.83 ms (228.6 MiB/s) | 6.46 ms (241.9 MiB/s) | 1.06x Ext (0.94x) | 1638400 / 1638400 | 3.7% / 4.3% | MATCH |
| `tls13-server-echo-100x16k` | `blood-tls-awslc-server` | `rust-rustls-0.23-server` (Rust (rustls 0.23 server)) | 6.83 ms (228.6 MiB/s) | 6.52 ms (239.6 MiB/s) | 1.05x Ext (0.95x) | 1638400 / 1638400 | 3.7% / 6.1% NOISY | MATCH |
| `tls13-server-echo-100x16k` | `blood-tls-pure-server` | `go-crypto-tls-server` (Go (crypto/tls server)) | 7.19 ms (217.4 MiB/s) | 6.46 ms (241.9 MiB/s) | 1.11x Ext (0.90x) | 1638400 / 1638400 | 2.6% / 4.3% | MATCH |
| `tls13-server-echo-100x16k` | `blood-tls-pure-server` | `rust-rustls-0.23-server` (Rust (rustls 0.23 server)) | 7.19 ms (217.4 MiB/s) | 6.52 ms (239.6 MiB/s) | 1.10x Ext (0.91x) | 1638400 / 1638400 | 2.6% / 6.1% NOISY | MATCH |

## Comparison Notes

- `rust-flate2-zlib-rs-1.2.0` uses the SIMD-accelerated `zlib-rs` backend with reusable `Compress`/`Decompress` state.
- `blood-pkg-xz` produces larger compressed output than `c-liblzma` L1 (see Out Bytes column) and both allocate fresh encoder/decoder state per iteration.
- `json-8k-parse` uses the same `f64` numeric checksum across all engines; Blood stores objects as flat key/value arrays (`serde_json` uses `BTreeMap`, `sonic-rs` uses SIMD lazy/flat values, Go uses `map[string]any`). `json-8k-typed` compares `@derive(std.Json)` against `sonic-rs` SIMD, `serde_json`, and Go struct unmarshaling.
- `yaml-4k-parse` allocates fresh docs per iteration on every engine (`ParseScratch`/`Doc` zero-copy scalar slices in Blood vs `yaml-rust2` DOM in Rust and `yaml.Node` in Go).
- `grpc-server-*`, `http1-keepalive-4000`, and `tls13-server-*` run clean echo-only servers with no inspection middleware and are timed from the client process (Peak RSS shown as `n/a`). Sequential single-process workloads share process `VmHWM`.
- `aes256-gcm-64k` and `ed25519-sign-verify` invoke Blood's stateless `crypto.Crypto` service (per-call AES context init / Ed25519 seed expansion), whereas Go and Rust prepare reusable cipher/keypair handles outside the timed loop.

## Footprint & Cold-Start (Native Binaries)

| Binary | Lang | Binary Size | Cold-Start Median | Peak RSS (Benchmark) | Scope |
|---|---|---|---|---|---|
| `blood-interop` | Blood (pure + awslc) | 10.3 MiB | 523.0 us | 17.5 MiB | 24 conformance suites + 27 head-to-head workloads |
| `grpc-go-oracle` | Go (grpc-go) | 17.7 MiB | 2.10 ms | 18.5 MiB | gRPC server/client oracle + Spanner supervisor |
| `tls-oracle` | Go (crypto/tls + x509) | 9.2 MiB | 1.00 ms | 13.0 MiB | TLS 1.3 + RFC 5280 X.509 + crypto oracle |
| `tls-rustls-rs` | Rust (rustls 0.23 + aws-lc-rs) | 4.8 MiB | 397.0 us | 36.1 MiB | rustls TLS 1.3 + aws-lc-rs/argon2 crypto oracle |
| `commonmark-oracle` | Go (goldmark) | 6.6 MiB | 908.0 us | 10.7 MiB | CommonMark 0.31.2 spec oracle + goldmark |
| `yaml-test-oracle` | Go (yaml.v3) | 5.2 MiB | 649.0 us | 9.1 MiB | YAML 1.2.2 test-suite oracle + yaml.v3 |
| `compress-rs` | Rust/C (libzstd/zlib-rs/SOTA parsers) | 4.6 MiB | 417.0 us | 8.4 MiB | C compression + sonic-rs/comrak/toml/url/yaml-rust2 oracle |
| `parquet-arrow-rs` | Rust (parquet-rs/arrow-rs) | 15.3 MiB | 570.0 us | 9.6 MiB | Apache Parquet + Arrow IPC oracle |

## Raw Engine Details & Peak RSS

| Workload | Engine | Lang | Samples x Iters | Median | p95 | CV% | Peak RSS | Note |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | Blood (pure) | 9 x 897 | 197.8 us | 210.5 us | 2.1% | 7.2 MiB | standard (wlog=17), checksum=on, reusable scratch |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | Blood (pure) | 9 x 1418 | 129.2 us | 157.1 us | 8.6% | 7.2 MiB | default FrameOptions, checksum=on, reusable scratch |
| `gzip-64k-roundtrip` | `blood-std-gzip` | Blood (pure) | 9 x 293 | 389.9 us | 552.7 us | 14.5% | 7.6 MiB | level=6 default, reusable compress scratch |
| `xz-64k-roundtrip` | `blood-pkg-xz` | Blood (pure) | 9 x 159 | 1.14 ms | 1.26 ms | 3.8% | 10.6 MiB | default LZMA2 + CRC64 (fresh compress per iter) |
| `json-8k-parse` | `blood-std-json` | Blood (pure) | 9 x 9525 | 18.7 us | 19.7 us | 2.4% | 10.6 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `blood-std-json-derive` | Blood (pure) | 9 x 26181 | 6.6 us | 7.7 us | 5.9% | 10.6 MiB | @derive(std.Json) typed struct decode + field checksum |
| `toml-3k-parse` | `blood-pkg-toml` | Blood (pure) | 9 x 16931 | 11.0 us | 12.1 us | 3.9% | 11.2 MiB | full TOML DOM decode + structural checksum |
| `yaml-4k-parse` | `blood-pkg-yaml` | Blood (pure) | 9 x 16133 | 11.2 us | 12.5 us | 3.9% | 11.2 MiB | fresh ParseScratch/Doc parse + node checksum |
| `url-256-corpus` | `blood-std-url` | Blood (pure) | 9 x 6187 | 29.4 us | 31.1 us | 2.9% | 11.2 MiB | 256 realistic URLs via std.url.parse + 6-component checksum |
| `commonmark-652-corpus` | `blood-pkg-md` | Blood (pure) | 9 x 587 | 234.4 us | 258.5 us | 5.0% | 11.2 MiB | all 652 official CommonMark 0.31.2 examples, reused Renderer |
| `parquet-4096-zstd` | `blood-pkg-parquet` | Blood (pure) | 9 x 314 | 615.1 us | 830.4 us | 11.4% | 11.2 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | Blood (pure) | 9 x 1187 | 113.0 us | 151.6 us | 12.8% | 11.2 MiB | 65536 rows (8 RGs, 7 pruned) WHERE k=542 SUM(v), direct column scan |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | Blood (pure) | 9 x 1893 | 94.4 us | 98.3 us | 1.4% | 12.3 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `aes256-gcm-64k` | `blood-crypto-pure-aes256gcm` | Blood (pure) | 9 x 1046 | 170.5 us | 197.5 us | 5.2% | 12.3 MiB | 64KiB crypto.Unaudited AES-256-GCM seal+open (per-call stateless key schedule) |
| `ed25519-sign-verify` | `blood-crypto-pure-ed25519` | Blood (pure) | 9 x 3237 | 55.2 us | 56.0 us | 0.8% | 12.3 MiB | 1KiB crypto.Unaudited Ed25519 sign+verify (per-call seed expansion) |
| `argon2id-4m` | `blood-crypto-pure-argon2id` | Blood (pure) | 9 x 121 | 1.46 ms | 1.59 ms | 4.5% | 16.4 MiB | Argon2id v0x13 m=4096KiB t=1 p=1 (crypto.Unaudited) |
| `aes256-gcm-64k` | `blood-crypto-awslc-aes256gcm` | Blood (crypto.awslc) | 9 x 1182 | 152.4 us | 153.7 us | 0.4% | 16.4 MiB | 64KiB crypto.awslc.Live AES-256-GCM seal+open (per-call stateless EVP_AEAD_CTX) |
| `ed25519-sign-verify` | `blood-crypto-awslc-ed25519` | Blood (crypto.awslc) | 9 x 2965 | 57.0 us | 74.3 us | 9.5% | 16.4 MiB | 1KiB crypto.awslc.Live Ed25519 sign+verify (per-call seed expansion) |
| `argon2id-4m` | `blood-crypto-awslc-argon2id` | Blood (crypto.awslc) | 9 x 106 | 1.62 ms | 1.65 ms | 1.1% | 17.5 MiB | Argon2id v0x13 m=4096KiB t=1 p=1 (crypto.awslc.Live) |
| `chacha20-poly1305-64k` | `blood-std-chacha20` | Blood (pure) | 9 x 1023 | 174.9 us | 175.6 us | 0.2% | 17.5 MiB | 64KiB std.crypto ChaCha20-Poly1305 seal+open with reusable buffers |
| `sha256-64k` | `blood-std-sha256` | Blood (pure) | 9 x 5149 | 34.9 us | 35.0 us | 0.1% | 17.5 MiB | 64KiB std.crypto SHA-256 digest |
| `par8-json-typed-128` | `blood-std-json-par8` | Blood (pure) | 9 x 582 | 270.6 us | 396.5 us | 15.9% | 7.0 MiB | 8-core std.tasks.par_map x 16 @derive(std.Json) parses (128 docs/batch) |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | Blood (pure) | 9 x 46 | 3.97 ms | 4.31 ms | 4.5% | 13.2 MiB | 8-core std.tasks.par_map x 8 64KiB Zstd roundtrips (per-worker scratch) |
| `commonmark-652-corpus` | `go-goldmark-1.7.8` | Go (goldmark) | 9 x 70 | 2.57 ms | 2.64 ms | 2.3% | 10.7 MiB | all 652 official CommonMark 0.31.2 examples, reused buffer |
| `par8-json-typed-128` | `rust-serde_json-par8` | Rust (8-thread pool) | 9 x 110 | 1.28 ms | 1.57 ms | 16.3% | 3.1 MiB | 8-core persistent Barrier pool x 16 serde_json derive parses (128 docs/batch) |
| `par8-json-typed-128` | `rust-sonic-rs-par8` | Rust (sonic-rs 8-thread pool) | 9 x 183 | 882.8 us | 935.3 us | 7.3% | 3.5 MiB | 8-core persistent Barrier pool x 16 sonic-rs SIMD parses (128 docs/batch) |
| `par8-zstd-64k-64` | `c-libzstd-1.6.0-L3-par8` | C (libzstd 8-thread pool) | 9 x 59 | 3.13 ms | 4.23 ms | 11.4% | 8.4 MiB | 8-core persistent Barrier pool x 8 64KiB libzstd L3 roundtrips (reusable ctx) |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L1` | C (libzstd) | 9 x 2300 | 156.1 us | 162.4 us | 1.4% | 3.1 MiB | level=1, checksum=on, reusable ctx |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L3` | C (libzstd) | 9 x 2012 | 166.9 us | 172.2 us | 1.3% | 3.9 MiB | level=3, checksum=on, reusable ctx |
| `lz4-frame-64k-roundtrip` | `c-liblz4-1.10.0` | C (liblz4) | 9 x 1351 | 132.3 us | 133.2 us | 0.4% | 3.9 MiB | level=0, 64KB blocks, checksum=on, reusable LZ4F ctx |
| `gzip-64k-roundtrip` | `rust-flate2-zlib-rs-1.2.0` | Rust (flate2/zlib-rs) | 9 x 279 | 652.6 us | 667.3 us | 0.9% | 4.1 MiB | level=6 (SIMD zlib-rs backend, reusable Compress+Decompress state) |
| `xz-64k-roundtrip` | `c-liblzma-xz2` | C (liblzma) | 9 x 95 | 1.90 ms | 2.02 ms | 2.2% | 6.4 MiB | level=1, check=crc64 (fresh stream per iter) |
| `json-8k-parse` | `rust-serde_json-1.0` | Rust (serde_json) | 9 x 2837 | 62.2 us | 66.2 us | 2.8% | 6.4 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `rust-serde_json-derive` | Rust (serde_json) | 9 x 6828 | 25.9 us | 26.8 us | 1.9% | 6.4 MiB | #[derive(Deserialize)] typed struct decode + field checksum |
| `aes256-gcm-64k` | `go-crypto-aes256gcm` | Go (crypto/aes+gcm) | 9 x 1096 | 164.8 us | 167.5 us | 0.6% | 6.8 MiB | 64KiB AES-256-GCM seal+open with reusable cipher & buffers |
| `sha256-64k` | `go-crypto-sha256` | Go (crypto/sha256) | 9 x 5135 | 35.0 us | 35.1 us | 0.1% | 6.8 MiB | 64KiB SHA-256 digest |
| `ed25519-sign-verify` | `go-crypto-ed25519` | Go (crypto/ed25519) | 9 x 2340 | 75.9 us | 78.9 us | 2.2% | 6.8 MiB | 1KiB Ed25519 RFC 8032 sign+verify |
| `aes256-gcm-64k` | `rust-awslc-aes256gcm` | Rust (aws-lc-rs 1.20) | 9 x 1184 | 151.8 us | 152.0 us | 0.1% | 3.3 MiB | 64KiB AES-256-GCM seal+open with reusable key & buffer |
| `chacha20-poly1305-64k` | `rust-awslc-chacha20` | Rust (aws-lc-rs 1.20) | 9 x 941 | 189.9 us | 213.5 us | 4.9% | 3.3 MiB | 64KiB ChaCha20-Poly1305 seal+open with reusable key & buffer |
| `sha256-64k` | `rust-awslc-sha256` | Rust (aws-lc-rs 1.20) | 9 x 5136 | 34.9 us | 35.0 us | 0.1% | 3.3 MiB | 64KiB SHA-256 digest |
| `ed25519-sign-verify` | `rust-awslc-ed25519` | Rust (aws-lc-rs 1.20) | 9 x 3665 | 49.0 us | 50.8 us | 1.4% | 3.3 MiB | 1KiB Ed25519 RFC 8032 sign+verify |
| `argon2id-4m` | `rust-argon2-0.5` | Rust (argon2 crate) | 9 x 143 | 1.16 ms | 1.18 ms | 0.8% | 36.1 MiB | Argon2id v0x13 m=4096KiB t=1 p=1 -> 32B |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | Blood (pure) | 9 x 4 | 38.19 ms | 40.75 ms | 5.6% | 7.0 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | Blood (pure) | 9 x 5 | 33.07 ms | 36.78 ms | 4.1% | 7.0 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-go` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 46.40 ms | 57.71 ms | 9.6% | 18.5 MiB | 1000 seq 256B unary Echo RPCs vs clean typed grpc-go server |
| `grpc-unary-1000-vs-tonic` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 39.01 ms | 49.83 ms | 11.5% | 18.5 MiB | 1000 seq 256B unary Echo RPCs vs clean Rust tonic server |
| `grpc-server-mux-16x100` | `blood-grpc-server` | Blood (pure) | 9 x 8 | 19.25 ms | 19.81 ms | 1.8% | n/a | 16 concurrent H2 streams x 100 RPCs served by Blood ServerConnection |
| `grpc-server-unary-1000` | `blood-grpc-server` | Blood (pure) | 9 x 4 | 37.61 ms | 45.64 ms | 7.8% | n/a | 1000 seq 256B Echo RPCs served by Blood ServerConnection |
| `grpc-server-mux-16x100` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 5 | 28.45 ms | 31.49 ms | 4.1% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean typed grpc-go |
| `grpc-server-unary-1000` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 4 | 42.95 ms | 48.81 ms | 6.1% | n/a | 1000 seq 256B Echo RPCs served by clean typed grpc-go |
| `grpc-server-mux-16x100` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 5 | 25.67 ms | 32.75 ms | 11.0% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean Rust tonic |
| `grpc-server-unary-1000` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 4 | 41.21 ms | 45.48 ms | 8.7% | n/a | 1000 seq 256B Echo RPCs served by clean Rust tonic |
| `http1-keepalive-4000` | `blood-pkg-http-server` | Blood (pure) | 9 x 3 | 59.75 ms | 77.61 ms | 12.3% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Blood BoundServer |
| `http1-keepalive-4000` | `go-net-http-server` | Go (net/http) | 9 x 2 | 57.50 ms | 63.35 ms | 4.2% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Go net/http |
| `http1-keepalive-4000` | `rust-hyper-1.13-server` | Rust (hyper 1.13) | 9 x 2 | 54.97 ms | 65.98 ms | 7.4% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Rust hyper |
| `par8-json-typed-128` | `go-encoding-json-par8` | Go (8-worker pool) | 9 x 49 | 3.21 ms | 3.59 ms | 13.3% | 11.4 MiB | 8-core persistent goroutine pool x 16 typed json.Unmarshal (128 docs/batch) |
| `json-8k-parse` | `go-encoding-json` | Go (stdlib) | 9 x 889 | 199.1 us | 206.0 us | 1.9% | 9.0 MiB | DOM Value Unmarshal + structural checksum (eager float) |
| `json-8k-typed` | `go-encoding-json-struct` | Go (stdlib) | 9 x 2776 | 62.7 us | 67.6 us | 3.0% | 9.1 MiB | typed struct Unmarshal + field checksum |
| `parquet-4096-zstd` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 364 | 482.0 us | 498.8 us | 1.5% | 9.4 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col direct ColumnReader scan |
| `arrow-ipc-4096-lz4` | `rust-arrow-rs-60.3.0` | Rust (arrow-rs) | 9 x 922 | 188.5 us | 225.1 us | 5.9% | 9.6 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `parquet-64k-filter-sum` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 1598 | 109.9 us | 110.9 us | 1.0% | 9.6 MiB | 65536 rows (8 RGs, 7 pruned via stats) direct ColumnReader WHERE k=542 SUM(v) |
| `json-8k-parse` | `rust-sonic-rs-0.5` | Rust (sonic-rs SIMD) | 9 x 14368 | 12.1 us | 12.6 us | 1.3% | 1.0 MiB | SIMD DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `rust-sonic-rs-0.5-derive` | Rust (sonic-rs SIMD) | 9 x 9790 | 19.0 us | 19.2 us | 0.8% | 1.0 MiB | SIMD #[derive(Deserialize)] typed struct decode + field checksum |
| `toml-3k-parse` | `rust-toml-1.2` | Rust (toml crate) | 9 x 2080 | 85.3 us | 89.6 us | 1.9% | 3.6 MiB | full TOML 1.1 DOM decode + structural checksum |
| `yaml-4k-parse` | `rust-yaml-rust2-0.13` | Rust (yaml-rust2) | 9 x 1049 | 172.9 us | 176.5 us | 1.2% | 3.6 MiB | fresh YAML 1.2 DOM load + structural node checksum |
| `url-256-corpus` | `rust-url-2.5` | Rust (Servo url) | 9 x 1460 | 124.9 us | 139.3 us | 4.3% | 3.6 MiB | 256 realistic URLs via url::Url::parse + 6-component checksum |
| `commonmark-652-corpus` | `rust-comrak-1.5` | Rust (comrak / cmark) | 9 x 161 | 1.13 ms | 1.20 ms | 3.0% | 4.2 MiB | all 652 official CommonMark 0.31.2 examples, reused String buffer |
| `tls13-echo-100x16k` | `blood-tls-awslc` | Blood (tls.awslc) | 9 x 20 | 8.01 ms | 9.01 ms | 13.7% | 9.0 MiB | 100 x 16KiB framed echo over warm loopback TLS 1.3 (tls.awslc.Live) |
| `tls13-echo-100x16k` | `blood-tls-pure` | Blood (pure) | 9 x 26 | 7.08 ms | 9.07 ms | 9.6% | 6.8 MiB | 100 x 16KiB framed echo over warm loopback TLS 1.3 (tls.Unaudited) |
| `tls13-echo-100x16k` | `go-crypto-tls` | Go (crypto/tls) | 9 x 28 | 6.60 ms | 7.51 ms | 5.6% | 13.0 MiB | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-echo-100x16k` | `rust-rustls-0.23` | Rust (rustls 0.23) | 9 x 28 | 6.16 ms | 7.51 ms | 7.5% | 5.1 MiB | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-server-echo-100x16k` | `blood-tls-awslc-server` | Blood (tls.awslc) | 9 x 26 | 6.83 ms | 7.49 ms | 3.7% | n/a | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-server-echo-100x16k` | `blood-tls-pure-server` | Blood (pure) | 9 x 24 | 7.19 ms | 7.45 ms | 2.6% | n/a | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-server-echo-100x16k` | `go-crypto-tls-server` | Go (crypto/tls server) | 9 x 27 | 6.46 ms | 7.04 ms | 4.3% | n/a | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-server-echo-100x16k` | `rust-rustls-0.23-server` | Rust (rustls 0.23 server) | 9 x 27 | 6.52 ms | 7.69 ms | 6.1% | n/a | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `toml-3k-parse` | `go-BurntSushi-toml` | Go (BurntSushi) | 9 x 845 | 219.4 us | 254.2 us | 5.7% | 9.4 MiB | full TOML DOM decode + structural checksum |
| `url-256-corpus` | `go-net-url` | Go (net/url) | 9 x 1966 | 91.4 us | 97.7 us | 2.9% | 8.4 MiB | 256 realistic URLs via net/url.Parse + 6-component checksum |
| `yaml-4k-parse` | `go-yaml-v3.0.1` | Go (gopkg.in/yaml.v3) | 9 x 559 | 329.3 us | 368.8 us | 4.7% | 9.1 MiB | yaml.Node full parse + structural node checksum |
