# Blood vs External Head-to-Head Benchmarks

- **Blood toolchain:** `blood 0.0.28` (`BLOOD_CPU=native --release --opt 3`)
- **External builds:** Rust/C `RUSTFLAGS="-C target-cpu=native" cargo build --locked --release` (bundled SQLite with `CFLAGS="-O3 -march=native"`); Go `GOAMD64=v3 go build`
- **Host:** AMD EPYC 9354P 32-Core Processor (64 vCPU, Linux 5.4.0-216-generic; pin: single=c28, srv=c29, par8=c16-23)
- **Methodology:** Shared byte-exact fixtures, verified output checksum parity (FNV-1a 64 or structural DOM/row checksum), pinned single-core (`taskset`) and 8-core (`taskset`) affinity across all engines, 120 ms warmup, 9 × 180 ms samples, CV > 5.0% flagged `NOISY`, compressed sizes shown side-by-side.
- **Correctness parity:** PASS (100% checksum parity across 58 pairs)
- **Noisy pairs (CV > 5.0%):** 30

## Head-to-Head Summary

| Workload | Blood | External | Blood Median (Throughput) | External Median (Throughput) | Ratio | Out Bytes (Blood / Ext) | CV% (B / E) | Checksum |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L1` (C (libzstd)) | 247.5 us (279.8 MiB/s) | 170.3 us (406.7 MiB/s) | 1.45x Ext (0.69x) | 5919 / 5186 | 10.8% / 2.2% NOISY | MATCH |
| `zstd-64k-roundtrip` | `blood-std-zstd` | `c-libzstd-1.6.0-L3` (C (libzstd)) | 247.5 us (279.8 MiB/s) | 189.5 us (365.3 MiB/s) | 1.30x Ext (0.77x) | 5919 / 5852 | 10.8% / 1.1% NOISY | MATCH |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | `c-liblz4-1.10.0` (C (liblz4)) | 141.8 us (488.2 MiB/s) | 144.6 us (478.8 MiB/s) | **1.02x Blood** | 10671 / 10675 | 3.9% / 1.2% | MATCH |
| `gzip-64k-roundtrip` | `blood-std-gzip` | `rust-flate2-zlib-rs-1.2.0` (Rust (flate2/zlib-rs)) | 424.7 us (163.0 MiB/s) | 708.7 us (97.7 MiB/s) | **1.67x Blood** | 5770 / 6041 | 2.6% / 1.3% | MATCH |
| `xz-64k-roundtrip` | `blood-pkg-xz` | `c-liblzma-xz2` (C (liblzma)) | 1.30 ms (53.1 MiB/s) | 2.17 ms (31.8 MiB/s) | **1.67x Blood** | 5088 / 3964 | 1.8% / 2.3% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-serde_json-1.0` (Rust (serde_json)) | 20.7 us (351.2 MiB/s) | 69.8 us (103.8 MiB/s) | **3.38x Blood** | 7607 / 7607 | 2.3% / 3.3% | MATCH |
| `json-8k-parse` | `blood-std-json` | `go-encoding-json` (Go (stdlib)) | 20.7 us (351.2 MiB/s) | 222.3 us (32.6 MiB/s) | **10.76x Blood** | 7607 / 7607 | 2.3% / 3.1% | MATCH |
| `json-8k-parse` | `blood-std-json` | `rust-sonic-rs-0.5` (Rust (sonic-rs SIMD)) | 20.7 us (351.2 MiB/s) | 14.1 us (515.8 MiB/s) | 1.47x Ext (0.68x) | 7607 / 7607 | 2.3% / 4.0% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-serde_json-derive` (Rust (serde_json)) | 6.9 us (1058.6 MiB/s) | 29.5 us (245.6 MiB/s) | **4.31x Blood** | 7607 / 7607 | 2.8% / 2.4% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `go-encoding-json-struct` (Go (stdlib)) | 6.9 us (1058.6 MiB/s) | 71.6 us (101.2 MiB/s) | **10.45x Blood** | 7607 / 7607 | 2.8% / 4.6% | MATCH |
| `json-8k-typed` | `blood-std-json-derive` | `rust-sonic-rs-0.5-derive` (Rust (sonic-rs SIMD)) | 6.9 us (1058.6 MiB/s) | 22.7 us (319.5 MiB/s) | **3.31x Blood** | 7607 / 7607 | 2.8% / 2.5% | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `rust-toml-1.2` (Rust (toml crate)) | 12.7 us (275.2 MiB/s) | 100.1 us (34.8 MiB/s) | **7.91x Blood** | 3654 / 3654 | 4.4% / 3.2% | MATCH |
| `toml-3k-parse` | `blood-pkg-toml` | `go-BurntSushi-toml` (Go (BurntSushi)) | 12.7 us (275.2 MiB/s) | 251.9 us (13.8 MiB/s) | **19.90x Blood** | 3654 / 3654 | 4.4% / 3.3% | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `rust-yaml-rust2-0.13` (Rust (yaml-rust2)) | 13.1 us (329.2 MiB/s) | 204.0 us (21.1 MiB/s) | **15.56x Blood** | 4525 / 4525 | 4.8% / 2.4% | MATCH |
| `yaml-4k-parse` | `blood-pkg-yaml` | `go-yaml-v3.0.1` (Go (gopkg.in/yaml.v3)) | 13.1 us (329.2 MiB/s) | 354.2 us (12.1 MiB/s) | **27.02x Blood** | 4525 / 4525 | 4.8% / 1.6% | MATCH |
| `url-256-corpus` | `blood-std-url` | `rust-url-2.5` (Rust (Servo url)) | 30.8 us (726.2 MiB/s) | 137.1 us (163.3 MiB/s) | **4.45x Blood** | 256 / 256 | 17.9% / 1.7% NOISY | MATCH |
| `url-256-corpus` | `blood-std-url` | `go-net-url` (Go (net/url)) | 30.8 us (726.2 MiB/s) | 112.4 us (199.1 MiB/s) | **3.65x Blood** | 256 / 256 | 17.9% / 12.7% NOISY | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `go-goldmark-1.7.8` (Go (goldmark)) | 299.7 us (47.4 MiB/s) | 2.84 ms (5.0 MiB/s) | **9.49x Blood** | 27572 / 27572 | 11.9% / 2.0% NOISY | MATCH |
| `commonmark-652-corpus` | `blood-pkg-md` | `rust-comrak-1.5` (Rust (comrak / cmark)) | 299.7 us (47.4 MiB/s) | 1.25 ms (11.4 MiB/s) | **4.16x Blood** | 27572 / 27572 | 11.9% / 3.7% NOISY | MATCH |
| `parquet-4096-zstd` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 636.8 us (128.8 MiB/s) | 570.6 us (143.7 MiB/s) | 1.11x Ext (0.90x) | 14774 / 12974 | 2.3% / 2.4% | MATCH |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | `rust-parquet-rs-60.3.0` (Rust (parquet-rs)) | 119.1 us (8399 q/s) | 119.8 us (8344 q/s) | **1.01x Blood** | 82 / 82 | 1.8% / 2.2% | MATCH |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | `rust-arrow-rs-60.3.0` (Rust (arrow-rs)) | 103.6 us (603.1 MiB/s) | 222.6 us (280.7 MiB/s) | **2.15x Blood** | 17544 / 17544 | 1.6% / 3.3% | MATCH |
| `aes256-gcm-64k` | `blood-crypto-pure-aes256gcm` | `go-crypto-aes256gcm` (Go (crypto/aes+gcm)) | 182.6 us (342.2 MiB/s) | 179.8 us (347.6 MiB/s) | 1.02x Ext (0.98x) | 65552 / 65552 | 0.8% / 0.4% | MATCH |
| `aes256-gcm-64k` | `blood-crypto-pure-aes256gcm` | `rust-awslc-aes256gcm` (Rust (aws-lc-rs 1.20)) | 182.6 us (342.2 MiB/s) | 163.9 us (381.2 MiB/s) | 1.11x Ext (0.90x) | 65552 / 65552 | 0.8% / 1.2% | MATCH |
| `ed25519-sign-verify` | `blood-crypto-pure-ed25519` | `go-crypto-ed25519` (Go (crypto/ed25519)) | 60.0 us (16666 op/s) | 83.5 us (11978 op/s) | **1.39x Blood** | 64 / 64 | 1.7% / 1.0% | MATCH |
| `ed25519-sign-verify` | `blood-crypto-pure-ed25519` | `rust-awslc-ed25519` (Rust (aws-lc-rs 1.20)) | 60.0 us (16666 op/s) | 56.5 us (17711 op/s) | 1.06x Ext (0.94x) | 64 / 64 | 1.7% / 3.6% | MATCH |
| `argon2id-4m` | `blood-crypto-pure-argon2id` | `rust-argon2-0.5` (Rust (argon2 crate)) | 1.57 ms (636 op/s) | 1.28 ms (779 op/s) | 1.22x Ext (0.82x) | 32 / 32 | 6.9% / 1.1% NOISY | MATCH |
| `aes256-gcm-64k` | `blood-crypto-awslc-aes256gcm` | `go-crypto-aes256gcm` (Go (crypto/aes+gcm)) | 162.3 us (385.0 MiB/s) | 179.8 us (347.6 MiB/s) | **1.11x Blood** | 65552 / 65552 | 0.3% / 0.4% | MATCH |
| `aes256-gcm-64k` | `blood-crypto-awslc-aes256gcm` | `rust-awslc-aes256gcm` (Rust (aws-lc-rs 1.20)) | 162.3 us (385.0 MiB/s) | 163.9 us (381.2 MiB/s) | **1.01x Blood** | 65552 / 65552 | 0.3% / 1.2% | MATCH |
| `ed25519-sign-verify` | `blood-crypto-awslc-ed25519` | `go-crypto-ed25519` (Go (crypto/ed25519)) | 62.8 us (15927 op/s) | 83.5 us (11978 op/s) | **1.33x Blood** | 64 / 64 | 3.1% / 1.0% | MATCH |
| `ed25519-sign-verify` | `blood-crypto-awslc-ed25519` | `rust-awslc-ed25519` (Rust (aws-lc-rs 1.20)) | 62.8 us (15927 op/s) | 56.5 us (17711 op/s) | 1.11x Ext (0.90x) | 64 / 64 | 3.1% / 3.6% | MATCH |
| `argon2id-4m` | `blood-crypto-awslc-argon2id` | `rust-argon2-0.5` (Rust (argon2 crate)) | 1.80 ms (556 op/s) | 1.28 ms (779 op/s) | 1.41x Ext (0.71x) | 32 / 32 | 5.3% / 1.1% NOISY | MATCH |
| `chacha20-poly1305-64k` | `blood-std-chacha20` | `rust-awslc-chacha20` (Rust (aws-lc-rs 1.20)) | 188.5 us (331.4 MiB/s) | 202.1 us (309.2 MiB/s) | **1.07x Blood** | 65552 / 65552 | 0.6% / 1.6% | MATCH |
| `sha256-64k` | `blood-std-sha256` | `go-crypto-sha256` (Go (crypto/sha256)) | 37.5 us (1668.4 MiB/s) | 37.6 us (1663.6 MiB/s) | **1.00x Blood** | 32 / 32 | 0.5% / 0.1% | MATCH |
| `sha256-64k` | `blood-std-sha256` | `rust-awslc-sha256` (Rust (aws-lc-rs 1.20)) | 37.5 us (1668.4 MiB/s) | 37.3 us (1676.5 MiB/s) | **1.00x Blood** | 32 / 32 | 0.5% / 0.2% | MATCH |
| `bsqlite-insert-1000` | `blood-pkg-bsqlite` | `c-sqlite-3.51.1` (C (libsqlite3 3.51.1)) | 390.2 us (2562683 row/s) | 449.4 us (2225303 row/s) | **1.15x Blood** | 1000 / 1000 | 2.4% / 3.1% | MATCH |
| `bsqlite-point-lookup-1000` | `blood-pkg-bsqlite` | `c-sqlite-3.51.1` (C (libsqlite3 3.51.1)) | 151.8 us (6588092 q/s) | 413.0 us (2421418 q/s) | **2.72x Blood** | 12000 / 12000 | 12.1% / 10.1% NOISY | MATCH |
| `bsqlite-range-agg-10k` | `blood-pkg-bsqlite` | `c-sqlite-3.51.1` (C (libsqlite3 3.51.1)) | 1.33 ms (750 q/s) | 1.58 ms (633 q/s) | **1.19x Blood** | 16 / 16 | 5.6% / 2.9% NOISY | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-serde_json-par8` (Rust (8-thread pool)) | 286.5 us (3240.8 MiB/s) | 1.56 ms (595.4 MiB/s) | **5.44x Blood** | 973696 / 973696 | 4.8% / 15.1% NOISY | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `rust-sonic-rs-par8` (Rust (sonic-rs 8-thread pool)) | 286.5 us (3240.8 MiB/s) | 1.25 ms (741.2 MiB/s) | **4.37x Blood** | 973696 / 973696 | 4.8% / 12.4% NOISY | MATCH |
| `par8-json-typed-128` | `blood-std-json-par8` | `go-encoding-json-par8` (Go (8-worker pool)) | 286.5 us (3240.8 MiB/s) | 3.82 ms (243.3 MiB/s) | **13.32x Blood** | 973696 / 973696 | 4.8% / 8.7% NOISY | MATCH |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | `c-libzstd-1.6.0-L3-par8` (C (libzstd 8-thread pool)) | 4.19 ms (1056.5 MiB/s) | 4.02 ms (1101.3 MiB/s) | 1.04x Ext (0.96x) | 378816 / 374528 | 5.5% / 9.9% NOISY | MATCH |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 51.26 ms (19508 RPC/s) | 71.02 ms (14080 RPC/s) | **1.39x Blood** | 256000 / 256000 | 8.8% / 10.3% NOISY | MATCH |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | `go-grpc-go-v1.86.0` (Go (grpc-go)) | 42.24 ms (23675 RPC/s) | 52.76 ms (18953 RPC/s) | **1.25x Blood** | 256000 / 256000 | 7.8% / 6.3% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 21.00 ms (76175 RPC/s) | 35.28 ms (45346 RPC/s) | **1.68x Blood** | 409600 / 409600 | 2.6% / 6.6% NOISY | MATCH |
| `grpc-server-mux-16x100` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 21.00 ms (76175 RPC/s) | 26.10 ms (61308 RPC/s) | **1.24x Blood** | 409600 / 409600 | 2.6% / 5.5% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `go-grpc-go-server` (Go (grpc-go server)) | 49.54 ms (20185 RPC/s) | 60.84 ms (16435 RPC/s) | **1.23x Blood** | 256000 / 256000 | 5.6% / 6.5% NOISY | MATCH |
| `grpc-server-unary-1000` | `blood-grpc-server` | `rust-tonic-0.14-server` (Rust (tonic server)) | 49.54 ms (20185 RPC/s) | 55.49 ms (18021 RPC/s) | **1.12x Blood** | 256000 / 256000 | 5.6% / 16.8% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `go-net-http-server` (Go (net/http)) | 66.00 ms (60601 req/s) | 65.70 ms (60885 req/s) | **1.00x Blood** | 1024000 / 1024000 | 6.5% / 10.1% NOISY | MATCH |
| `http1-keepalive-4000` | `blood-pkg-http-server` | `rust-hyper-1.13-server` (Rust (hyper 1.13)) | 66.00 ms (60601 req/s) | 68.14 ms (58704 req/s) | **1.03x Blood** | 1024000 / 1024000 | 6.5% / 3.5% NOISY | MATCH |
| `tls13-echo-100x16k` | `blood-tls-awslc` | `go-crypto-tls` (Go (crypto/tls)) | 9.94 ms (157.2 MiB/s) | 9.11 ms (171.5 MiB/s) | 1.09x Ext (0.92x) | 1638400 / 1638400 | 9.1% / 11.3% NOISY | MATCH |
| `tls13-echo-100x16k` | `blood-tls-awslc` | `rust-rustls-0.23` (Rust (rustls 0.23)) | 9.94 ms (157.2 MiB/s) | 9.09 ms (171.8 MiB/s) | 1.10x Ext (0.91x) | 1638400 / 1638400 | 9.1% / 14.0% NOISY | MATCH |
| `tls13-echo-100x16k` | `blood-tls-pure` | `go-crypto-tls` (Go (crypto/tls)) | 9.81 ms (159.2 MiB/s) | 9.11 ms (171.5 MiB/s) | 1.08x Ext (0.93x) | 1638400 / 1638400 | 5.9% / 11.3% NOISY | MATCH |
| `tls13-echo-100x16k` | `blood-tls-pure` | `rust-rustls-0.23` (Rust (rustls 0.23)) | 9.81 ms (159.2 MiB/s) | 9.09 ms (171.8 MiB/s) | 1.08x Ext (0.93x) | 1638400 / 1638400 | 5.9% / 14.0% NOISY | MATCH |
| `tls13-server-echo-100x16k` | `blood-tls-awslc-server` | `go-crypto-tls-server` (Go (crypto/tls server)) | 9.45 ms (165.2 MiB/s) | 7.94 ms (196.7 MiB/s) | 1.19x Ext (0.84x) | 1638400 / 1638400 | 8.2% / 4.3% NOISY | MATCH |
| `tls13-server-echo-100x16k` | `blood-tls-awslc-server` | `rust-rustls-0.23-server` (Rust (rustls 0.23 server)) | 9.45 ms (165.2 MiB/s) | 8.91 ms (175.4 MiB/s) | 1.06x Ext (0.94x) | 1638400 / 1638400 | 8.2% / 3.8% NOISY | MATCH |
| `tls13-server-echo-100x16k` | `blood-tls-pure-server` | `go-crypto-tls-server` (Go (crypto/tls server)) | 9.12 ms (171.3 MiB/s) | 7.94 ms (196.7 MiB/s) | 1.15x Ext (0.87x) | 1638400 / 1638400 | 8.5% / 4.3% NOISY | MATCH |
| `tls13-server-echo-100x16k` | `blood-tls-pure-server` | `rust-rustls-0.23-server` (Rust (rustls 0.23 server)) | 9.12 ms (171.3 MiB/s) | 8.91 ms (175.4 MiB/s) | 1.02x Ext (0.98x) | 1638400 / 1638400 | 8.5% / 3.8% NOISY | MATCH |

## Comparison Notes

- `rust-flate2-zlib-rs-1.2.0` uses the SIMD-accelerated `zlib-rs` backend with reusable `Compress`/`Decompress` state.
- `blood-pkg-xz` produces larger compressed output than `c-liblzma` L1 (see Out Bytes column) and both allocate fresh encoder/decoder state per iteration.
- `json-8k-parse` uses the same `f64` numeric checksum across all engines; Blood stores objects as flat key/value arrays (`serde_json` uses `BTreeMap`, `sonic-rs` uses SIMD lazy/flat values, Go uses `map[string]any`). `json-8k-typed` compares `@derive(std.Json)` against `sonic-rs` SIMD, `serde_json`, and Go struct unmarshaling.
- `yaml-4k-parse` allocates fresh docs per iteration on every engine (`ParseScratch`/`Doc` zero-copy scalar slices in Blood vs `yaml-rust2` DOM in Rust and `yaml.Node` in Go).
- `grpc-server-*`, `http1-keepalive-4000`, and `tls13-server-*` run clean echo-only servers with no inspection middleware and are timed from the client process (Peak RSS shown as `n/a`). Sequential single-process workloads share process `VmHWM`.
- `aes256-gcm-64k` and `ed25519-sign-verify` invoke Blood's stateless `crypto.Crypto` service (per-call AES context init / Ed25519 seed expansion), whereas Go and Rust prepare reusable cipher/keypair handles outside the timed loop.
- `bsqlite-*` compares pure-Blood `pkg/bsqlite` directly against bundled official C `libsqlite3` (`sqlite-c-3.51.1`, `SQLITE_OPEN_NO_MUTEX`, zero-copy column reads) on identical `:memory:` tables, prepared statements, and FNV-1a row checksums.

## Footprint & Cold-Start (Native Binaries)

| Binary | Lang | Binary Size | Cold-Start Median | Peak RSS (Benchmark) | Scope |
|---|---|---|---|---|---|
| `blood-interop` | Blood (pure + awslc) | 15.1 MiB | 673.0 us | 20.0 MiB | 25 conformance suites + 30 head-to-head workloads |
| `grpc-go-oracle` | Go (grpc-go) | 17.7 MiB | 2.71 ms | 18.9 MiB | gRPC server/client oracle + Spanner supervisor |
| `tls-oracle` | Go (crypto/tls + x509) | 9.2 MiB | 1.13 ms | 12.8 MiB | TLS 1.3 + RFC 5280 X.509 + crypto oracle |
| `tls-rustls-rs` | Rust (rustls 0.23 + aws-lc-rs) | 4.8 MiB | 442.0 us | 36.3 MiB | rustls TLS 1.3 + aws-lc-rs/argon2 crypto oracle |
| `sqlite-rs` | C/Rust (libsqlite3 3.51.1) | 2.7 MiB | 467.0 us | 4.9 MiB | Bundled official C libsqlite3 conformance + bench oracle |
| `commonmark-oracle` | Go (goldmark) | 6.6 MiB | 1.21 ms | 10.7 MiB | CommonMark 0.31.2 spec oracle + goldmark |
| `yaml-test-oracle` | Go (yaml.v3) | 5.2 MiB | 834.0 us | 9.4 MiB | YAML 1.2.2 test-suite oracle + yaml.v3 |
| `compress-rs` | Rust/C (libzstd/zlib-rs/SOTA parsers) | 4.6 MiB | 514.0 us | 8.2 MiB | C compression + sonic-rs/comrak/toml/url/yaml-rust2 oracle |
| `parquet-arrow-rs` | Rust (parquet-rs/arrow-rs) | 15.3 MiB | 683.0 us | 9.6 MiB | Apache Parquet + Arrow IPC oracle |

## Raw Engine Details & Peak RSS

| Workload | Engine | Lang | Samples x Iters | Median | p95 | CV% | Peak RSS | Note |
|---|---|---|---|---|---|---|---|---|
| `zstd-64k-roundtrip` | `blood-std-zstd` | Blood (pure) | 9 x 762 | 247.5 us | 324.3 us | 10.8% | 8.1 MiB | standard (wlog=17), checksum=on, reusable scratch |
| `lz4-frame-64k-roundtrip` | `blood-pkg-lz4` | Blood (pure) | 9 x 1266 | 141.8 us | 159.4 us | 3.9% | 8.1 MiB | default FrameOptions, checksum=on, reusable scratch |
| `gzip-64k-roundtrip` | `blood-std-gzip` | Blood (pure) | 9 x 421 | 424.7 us | 446.8 us | 2.6% | 8.7 MiB | level=6 default, reusable compress scratch |
| `xz-64k-roundtrip` | `blood-pkg-xz` | Blood (pure) | 9 x 134 | 1.30 ms | 1.34 ms | 1.8% | 11.8 MiB | default LZMA2 + CRC64 (fresh compress per iter) |
| `json-8k-parse` | `blood-std-json` | Blood (pure) | 9 x 8836 | 20.7 us | 21.4 us | 2.3% | 11.8 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `blood-std-json-derive` | Blood (pure) | 9 x 26292 | 6.9 us | 7.2 us | 2.8% | 12.4 MiB | @derive(std.Json) typed struct decode + field checksum |
| `toml-3k-parse` | `blood-pkg-toml` | Blood (pure) | 9 x 14660 | 12.7 us | 13.9 us | 4.4% | 12.4 MiB | full TOML DOM decode + structural checksum |
| `yaml-4k-parse` | `blood-pkg-yaml` | Blood (pure) | 9 x 14273 | 13.1 us | 14.8 us | 4.8% | 12.4 MiB | fresh ParseScratch/Doc parse + node checksum |
| `url-256-corpus` | `blood-std-url` | Blood (pure) | 9 x 4955 | 30.8 us | 49.9 us | 17.9% | 12.4 MiB | 256 realistic URLs via std.url.parse + 6-component checksum |
| `commonmark-652-corpus` | `blood-pkg-md` | Blood (pure) | 9 x 588 | 299.7 us | 407.9 us | 11.9% | 12.4 MiB | all 652 official CommonMark 0.31.2 examples, reused Renderer |
| `parquet-4096-zstd` | `blood-pkg-parquet` | Blood (pure) | 9 x 275 | 636.8 us | 668.9 us | 2.3% | 12.4 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col agg scan |
| `parquet-64k-filter-sum` | `blood-pkg-parquet` | Blood (pure) | 9 x 1544 | 119.1 us | 123.3 us | 1.8% | 12.4 MiB | 65536 rows (8 RGs, 7 pruned) WHERE k=542 SUM(v), direct column scan |
| `arrow-ipc-4096-lz4` | `blood-pkg-arrow` | Blood (pure) | 9 x 1721 | 103.6 us | 107.2 us | 1.6% | 14.7 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `aes256-gcm-64k` | `blood-crypto-pure-aes256gcm` | Blood (pure) | 9 x 978 | 182.6 us | 186.5 us | 0.8% | 14.7 MiB | 64KiB crypto.Unaudited AES-256-GCM seal+open (per-call stateless key schedule) |
| `ed25519-sign-verify` | `blood-crypto-pure-ed25519` | Blood (pure) | 9 x 2987 | 60.0 us | 61.5 us | 1.7% | 14.7 MiB | 1KiB crypto.Unaudited Ed25519 sign+verify (per-call seed expansion) |
| `argon2id-4m` | `blood-crypto-pure-argon2id` | Blood (pure) | 9 x 102 | 1.57 ms | 1.85 ms | 6.9% | 19.0 MiB | Argon2id v0x13 m=4096KiB t=1 p=1 (crypto.Unaudited) |
| `aes256-gcm-64k` | `blood-crypto-awslc-aes256gcm` | Blood (crypto.awslc) | 9 x 1104 | 162.3 us | 163.5 us | 0.3% | 19.0 MiB | 64KiB crypto.awslc.Live AES-256-GCM seal+open (per-call stateless EVP_AEAD_CTX) |
| `ed25519-sign-verify` | `blood-crypto-awslc-ed25519` | Blood (crypto.awslc) | 9 x 2973 | 62.8 us | 68.3 us | 3.1% | 19.0 MiB | 1KiB crypto.awslc.Live Ed25519 sign+verify (per-call seed expansion) |
| `argon2id-4m` | `blood-crypto-awslc-argon2id` | Blood (crypto.awslc) | 9 x 100 | 1.80 ms | 2.01 ms | 5.3% | 20.0 MiB | Argon2id v0x13 m=4096KiB t=1 p=1 (crypto.awslc.Live) |
| `chacha20-poly1305-64k` | `blood-std-chacha20` | Blood (pure) | 9 x 960 | 188.5 us | 189.2 us | 0.6% | 20.0 MiB | 64KiB std.crypto ChaCha20-Poly1305 seal+open with reusable buffers |
| `sha256-64k` | `blood-std-sha256` | Blood (pure) | 9 x 4799 | 37.5 us | 37.7 us | 0.5% | 20.0 MiB | 64KiB std.crypto SHA-256 digest |
| `bsqlite-insert-1000` | `blood-pkg-bsqlite` | Blood (pure) | 9 x 432 | 390.2 us | 409.7 us | 2.4% | 20.0 MiB | fresh :memory: DB, BEGIN + 1000 prepared INSERTs + COMMIT + SUM(k) verify |
| `bsqlite-point-lookup-1000` | `blood-pkg-bsqlite` | Blood (pure) | 9 x 1181 | 151.8 us | 201.5 us | 12.1% | 20.0 MiB | 1000 prepared PK lookups against 4096-row :memory: B-tree |
| `bsqlite-range-agg-10k` | `blood-pkg-bsqlite` | Blood (pure) | 9 x 136 | 1.33 ms | 1.54 ms | 5.6% | 20.0 MiB | 10,000-row :memory: indexed range filter + GROUP BY 16 + SUM |
| `par8-json-typed-128` | `blood-std-json-par8` | Blood (pure) | 9 x 650 | 286.5 us | 313.4 us | 4.8% | 7.4 MiB | 8-core std.tasks.par_map x 16 @derive(std.Json) parses (128 docs/batch) |
| `par8-zstd-64k-64` | `blood-std-zstd-par8` | Blood (pure) | 9 x 38 | 4.19 ms | 4.66 ms | 5.5% | 13.5 MiB | 8-core std.tasks.par_map x 8 64KiB Zstd roundtrips (per-worker scratch) |
| `commonmark-652-corpus` | `go-goldmark-1.7.8` | Go (goldmark) | 9 x 66 | 2.84 ms | 2.97 ms | 2.0% | 10.7 MiB | all 652 official CommonMark 0.31.2 examples, reused buffer |
| `par8-json-typed-128` | `rust-serde_json-par8` | Rust (8-thread pool) | 9 x 91 | 1.56 ms | 2.15 ms | 15.1% | 3.2 MiB | 8-core persistent Barrier pool x 16 serde_json derive parses (128 docs/batch) |
| `par8-json-typed-128` | `rust-sonic-rs-par8` | Rust (sonic-rs 8-thread pool) | 9 x 158 | 1.25 ms | 1.40 ms | 12.4% | 3.6 MiB | 8-core persistent Barrier pool x 16 sonic-rs SIMD parses (128 docs/batch) |
| `par8-zstd-64k-64` | `c-libzstd-1.6.0-L3-par8` | C (libzstd 8-thread pool) | 9 x 46 | 4.02 ms | 4.38 ms | 9.9% | 8.2 MiB | 8-core persistent Barrier pool x 8 64KiB libzstd L3 roundtrips (reusable ctx) |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L1` | C (libzstd) | 9 x 2118 | 170.3 us | 179.6 us | 2.2% | 3.2 MiB | level=1, checksum=on, reusable ctx |
| `zstd-64k-roundtrip` | `c-libzstd-1.6.0-L3` | C (libzstd) | 9 x 1785 | 189.5 us | 192.0 us | 1.1% | 4.0 MiB | level=3, checksum=on, reusable ctx |
| `lz4-frame-64k-roundtrip` | `c-liblz4-1.10.0` | C (liblz4) | 9 x 1223 | 144.6 us | 145.8 us | 1.2% | 4.0 MiB | level=0, 64KB blocks, checksum=on, reusable LZ4F ctx |
| `gzip-64k-roundtrip` | `rust-flate2-zlib-rs-1.2.0` | Rust (flate2/zlib-rs) | 9 x 246 | 708.7 us | 725.2 us | 1.3% | 4.3 MiB | level=6 (SIMD zlib-rs backend, reusable Compress+Decompress state) |
| `xz-64k-roundtrip` | `c-liblzma-xz2` | C (liblzma) | 9 x 81 | 2.17 ms | 2.27 ms | 2.3% | 6.6 MiB | level=1, check=crc64 (fresh stream per iter) |
| `json-8k-parse` | `rust-serde_json-1.0` | Rust (serde_json) | 9 x 2484 | 69.8 us | 76.0 us | 3.3% | 6.6 MiB | DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `rust-serde_json-derive` | Rust (serde_json) | 9 x 6174 | 29.5 us | 31.0 us | 2.4% | 6.6 MiB | #[derive(Deserialize)] typed struct decode + field checksum |
| `aes256-gcm-64k` | `go-crypto-aes256gcm` | Go (crypto/aes+gcm) | 9 x 1002 | 179.8 us | 181.3 us | 0.4% | 6.8 MiB | 64KiB AES-256-GCM seal+open with reusable cipher & buffers |
| `sha256-64k` | `go-crypto-sha256` | Go (crypto/sha256) | 9 x 4744 | 37.6 us | 37.6 us | 0.1% | 6.8 MiB | 64KiB SHA-256 digest |
| `ed25519-sign-verify` | `go-crypto-ed25519` | Go (crypto/ed25519) | 9 x 2164 | 83.5 us | 84.9 us | 1.0% | 6.8 MiB | 1KiB Ed25519 RFC 8032 sign+verify |
| `aes256-gcm-64k` | `rust-awslc-aes256gcm` | Rust (aws-lc-rs 1.20) | 9 x 1089 | 163.9 us | 169.3 us | 1.2% | 3.3 MiB | 64KiB AES-256-GCM seal+open with reusable key & buffer |
| `chacha20-poly1305-64k` | `rust-awslc-chacha20` | Rust (aws-lc-rs 1.20) | 9 x 889 | 202.1 us | 211.6 us | 1.6% | 3.3 MiB | 64KiB ChaCha20-Poly1305 seal+open with reusable key & buffer |
| `sha256-64k` | `rust-awslc-sha256` | Rust (aws-lc-rs 1.20) | 9 x 4786 | 37.3 us | 37.4 us | 0.2% | 3.3 MiB | 64KiB SHA-256 digest |
| `ed25519-sign-verify` | `rust-awslc-ed25519` | Rust (aws-lc-rs 1.20) | 9 x 3414 | 56.5 us | 57.4 us | 3.6% | 3.3 MiB | 1KiB Ed25519 RFC 8032 sign+verify |
| `argon2id-4m` | `rust-argon2-0.5` | Rust (argon2 crate) | 9 x 126 | 1.28 ms | 1.30 ms | 1.1% | 36.3 MiB | Argon2id v0x13 m=4096KiB t=1 p=1 -> 32B |
| `grpc-unary-1000-vs-go` | `blood-pkg-grpc` | Blood (pure) | 9 x 3 | 51.26 ms | 58.60 ms | 8.8% | 7.7 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-tonic` | `blood-pkg-grpc` | Blood (pure) | 9 x 4 | 42.24 ms | 50.33 ms | 7.8% | 7.5 MiB | 1000 seq 256B unary Echo RPCs over warm h2c |
| `grpc-unary-1000-vs-go` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 71.02 ms | 81.87 ms | 10.3% | 18.7 MiB | 1000 seq 256B unary Echo RPCs vs clean typed grpc-go server |
| `grpc-unary-1000-vs-tonic` | `go-grpc-go-v1.86.0` | Go (grpc-go) | 9 x 3 | 52.76 ms | 58.02 ms | 6.3% | 18.9 MiB | 1000 seq 256B unary Echo RPCs vs clean Rust tonic server |
| `grpc-server-mux-16x100` | `blood-grpc-server` | Blood (pure) | 9 x 9 | 21.00 ms | 21.39 ms | 2.6% | n/a | 16 concurrent H2 streams x 100 RPCs served by Blood ServerConnection |
| `grpc-server-unary-1000` | `blood-grpc-server` | Blood (pure) | 9 x 4 | 49.54 ms | 54.03 ms | 5.6% | n/a | 1000 seq 256B Echo RPCs served by Blood ServerConnection |
| `grpc-server-mux-16x100` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 5 | 35.28 ms | 39.55 ms | 6.6% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean typed grpc-go |
| `grpc-server-unary-1000` | `go-grpc-go-server` | Go (grpc-go server) | 9 x 3 | 60.84 ms | 68.79 ms | 6.5% | n/a | 1000 seq 256B Echo RPCs served by clean typed grpc-go |
| `grpc-server-mux-16x100` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 7 | 26.10 ms | 30.10 ms | 5.5% | n/a | 16 concurrent H2 streams x 100 RPCs served by clean Rust tonic |
| `grpc-server-unary-1000` | `rust-tonic-0.14-server` | Rust (tonic server) | 9 x 3 | 55.49 ms | 83.20 ms | 16.8% | n/a | 1000 seq 256B Echo RPCs served by clean Rust tonic |
| `http1-keepalive-4000` | `blood-pkg-http-server` | Blood (pure) | 9 x 2 | 66.00 ms | 77.17 ms | 6.5% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Blood BoundServer |
| `http1-keepalive-4000` | `go-net-http-server` | Go (net/http) | 9 x 2 | 65.70 ms | 83.67 ms | 10.1% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Go net/http |
| `http1-keepalive-4000` | `rust-hyper-1.13-server` | Rust (hyper 1.13) | 9 x 2 | 68.14 ms | 71.84 ms | 3.5% | n/a | 8 keep-alive conns x 500 GET /bench (256B) served by Rust hyper |
| `par8-json-typed-128` | `go-encoding-json-par8` | Go (8-worker pool) | 9 x 53 | 3.82 ms | 4.44 ms | 8.7% | 12.5 MiB | 8-core persistent goroutine pool x 16 typed json.Unmarshal (128 docs/batch) |
| `json-8k-parse` | `go-encoding-json` | Go (stdlib) | 9 x 859 | 222.3 us | 234.5 us | 3.1% | 8.8 MiB | DOM Value Unmarshal + structural checksum (eager float) |
| `json-8k-typed` | `go-encoding-json-struct` | Go (stdlib) | 9 x 2449 | 71.6 us | 80.4 us | 4.6% | 9.0 MiB | typed struct Unmarshal + field checksum |
| `parquet-4096-zstd` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 319 | 570.6 us | 588.8 us | 2.4% | 9.6 MiB | 4096 rows x 3 cols, Zstd+dict, write+3-col direct ColumnReader scan |
| `arrow-ipc-4096-lz4` | `rust-arrow-rs-60.3.0` | Rust (arrow-rs) | 9 x 746 | 222.6 us | 232.1 us | 3.3% | 9.6 MiB | 4096 rows x 2 cols, 64B align, LZ4Frame, write+read |
| `parquet-64k-filter-sum` | `rust-parquet-rs-60.3.0` | Rust (parquet-rs) | 9 x 1538 | 119.8 us | 126.9 us | 2.2% | 9.6 MiB | 65536 rows (8 RGs, 7 pruned via stats) direct ColumnReader WHERE k=542 SUM(v) |
| `json-8k-parse` | `rust-sonic-rs-0.5` | Rust (sonic-rs SIMD) | 9 x 13770 | 14.1 us | 15.4 us | 4.0% | 1.1 MiB | SIMD DOM Value parse + structural checksum (eager float) |
| `json-8k-typed` | `rust-sonic-rs-0.5-derive` | Rust (sonic-rs SIMD) | 9 x 8217 | 22.7 us | 23.9 us | 2.5% | 1.1 MiB | SIMD #[derive(Deserialize)] typed struct decode + field checksum |
| `toml-3k-parse` | `rust-toml-1.2` | Rust (toml crate) | 9 x 1752 | 100.1 us | 108.4 us | 3.2% | 3.7 MiB | full TOML 1.1 DOM decode + structural checksum |
| `yaml-4k-parse` | `rust-yaml-rust2-0.13` | Rust (yaml-rust2) | 9 x 913 | 204.0 us | 211.3 us | 2.4% | 3.7 MiB | fresh YAML 1.2 DOM load + structural node checksum |
| `url-256-corpus` | `rust-url-2.5` | Rust (Servo url) | 9 x 952 | 137.1 us | 139.5 us | 1.7% | 3.7 MiB | 256 realistic URLs via url::Url::parse + 6-component checksum |
| `commonmark-652-corpus` | `rust-comrak-1.5` | Rust (comrak / cmark) | 9 x 145 | 1.25 ms | 1.34 ms | 3.7% | 4.4 MiB | all 652 official CommonMark 0.31.2 examples, reused String buffer |
| `bsqlite-insert-1000` | `c-sqlite-3.51.1` | C (libsqlite3 3.51.1) | 9 x 403 | 449.4 us | 483.1 us | 3.1% | 4.4 MiB | fresh :memory: DB (NO_MUTEX), BEGIN + 1000 prepared INSERTs + COMMIT + SUM(k) verify |
| `bsqlite-point-lookup-1000` | `c-sqlite-3.51.1` | C (libsqlite3 3.51.1) | 9 x 442 | 413.0 us | 516.3 us | 10.1% | 4.4 MiB | 1000 prepared PK lookups against 4096-row :memory: B-tree (NO_MUTEX, zero-copy) |
| `bsqlite-range-agg-10k` | `c-sqlite-3.51.1` | C (libsqlite3 3.51.1) | 9 x 113 | 1.58 ms | 1.71 ms | 2.9% | 4.9 MiB | 10,000-row :memory: indexed range filter + GROUP BY 16 + SUM |
| `tls13-echo-100x16k` | `blood-tls-awslc` | Blood (tls.awslc) | 9 x 19 | 9.94 ms | 11.08 ms | 9.1% | 10.1 MiB | 100 x 16KiB framed echo over warm loopback TLS 1.3 (tls.awslc.Live) |
| `tls13-echo-100x16k` | `blood-tls-pure` | Blood (pure) | 9 x 20 | 9.81 ms | 10.97 ms | 5.9% | 7.8 MiB | 100 x 16KiB framed echo over warm loopback TLS 1.3 (tls.Unaudited) |
| `tls13-echo-100x16k` | `go-crypto-tls` | Go (crypto/tls) | 9 x 24 | 9.11 ms | 11.63 ms | 11.3% | 12.8 MiB | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-echo-100x16k` | `rust-rustls-0.23` | Rust (rustls 0.23) | 9 x 23 | 9.09 ms | 11.43 ms | 14.0% | 5.1 MiB | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-server-echo-100x16k` | `blood-tls-awslc-server` | Blood (tls.awslc) | 9 x 19 | 9.45 ms | 10.92 ms | 8.2% | n/a | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-server-echo-100x16k` | `blood-tls-pure-server` | Blood (pure) | 9 x 19 | 9.12 ms | 11.25 ms | 8.5% | n/a | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-server-echo-100x16k` | `go-crypto-tls-server` | Go (crypto/tls server) | 9 x 25 | 7.94 ms | 8.52 ms | 4.3% | n/a | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `tls13-server-echo-100x16k` | `rust-rustls-0.23-server` | Rust (rustls 0.23 server) | 9 x 21 | 8.91 ms | 9.52 ms | 3.8% | n/a | 100 x 16KiB framed echo over warm loopback TLS 1.3 |
| `toml-3k-parse` | `go-BurntSushi-toml` | Go (BurntSushi) | 9 x 768 | 251.9 us | 260.6 us | 3.3% | 9.1 MiB | full TOML DOM decode + structural checksum |
| `url-256-corpus` | `go-net-url` | Go (net/url) | 9 x 1738 | 112.4 us | 153.6 us | 12.7% | 8.5 MiB | 256 realistic URLs via net/url.Parse + 6-component checksum |
| `yaml-4k-parse` | `go-yaml-v3.0.1` | Go (gopkg.in/yaml.v3) | 9 x 576 | 354.2 us | 370.5 us | 1.6% | 9.4 MiB | yaml.Node full parse + structural node checksum |
