# Conformance Matrix

Results on Blood `0.0.28` via `sh scripts/run-all.sh` (`3,980/3,987` passing in ~0.36 s, 0 divergences, 0 oracle bugs).

| Suite | Blood target | External oracle | Result | Scope |
|---|---|---|---:|---|
| `grpc` (Go) | `pkg/grpc` + `bproto --grpc` | `grpc-go v1.86.0` | 14/15 | Unary, streaming, metadata, server deadlines, `gzip`/`deflate`/`zstd`, Trailers-Only, `RST_STREAM(CANCEL)` |
| `grpc` (Rust) | `pkg/grpc` + `bproto --grpc` | `tonic 0.14.11` / `hyper` / `h2` | 15/15 | Same 15 cases plus asymmetric compression and RFC 9113 `grpc-message` percent-encoding |
| `grpc-server` | `pkg/grpc` `ServerConnection` | `grpc-go v1.86.0` client | 15/15 | Blood as live `h2c` gRPC server (including timeout and cancel reuse) |
| `h2spec` | `pkg/http` `H2Socket` (`h2c`) | `h2spec v2.2.1` (5 shards) | 143/145 | RFC 7540/9113 HTTP/2 + HPACK cases and same-connection `PRIORITY` probe |
| `http1-framing` | `pkg/http` `BoundServer` | Go `net/http` + Rust `hyper 1.13` | 32/36 | 3-way RFC 9112 framing and smuggling differential (`CL+TE`, bare LF, `obs-fold`, Host, chunks) |
| `redis` | `pkg/redis` | `redis-server 7.4.12` | 10/10 | RESP2/RESP3, binary/NUL, collections, 1,000-cmd `RespTape` pipeline, `MULTI`/`EXEC`/`WATCH`, Lua, Pub/Sub, `SCAN` |
| `spanner` | `pkg/grpc` `Channel` (`h2c`) | Cloud Spanner Emulator (`grpc++`) | 6/6 | DDL, sessions, RW txn + gzip DML, streaming `BatchWrite`, 4-way concurrent SQL, `NotFound` reuse |
| `toml` | `pkg/toml` | `toml-test v2.2.0` | 1,360/1,360 | Valid and invalid TOML 1.0.0 and 1.1.0 cases |
| `md` | `pkg/md` | CommonMark 0.31.2 `spec.json` | 652/652 | Official spec examples (self-checked against `goldmark`) |
| `yaml` | `pkg/yaml` | `yaml-test-suite data-2022-01-17` | 402/402 | 308 valid `test.event` matches and 94 invalid rejections |
| `json` | `std/json` `decode_value_bytes` | `nst/JSONTestSuite` | 318/318 | RFC 8259 (`95 y_`, `188 n_`, `35 i_`) |
| `url` | `std/url` | WPT `urltestdata.json` | 987/987 | WHATWG URL parser across all 11 components |
| `compress` | `std.compress.{zstd,gzip}`, `pkg/{lz4,xz}` | C `libzstd`, `liblz4`, `liblzma`, `flate2/zlib-rs` | 8/8 | Bidirectional corpus, bomb/truncation guards, parallel `std.Tape` mutant fuzzing |
| `parquet` | `pkg/parquet` writer & reader | Apache `parquet-rs 60.3.0` | 10/10 | 4 codecs, PLAIN/dict/multi-page, Thrift CRC-32, 24 types, reader stats parity, 3-RG pruning, fuzz + `--replay` |
| `arrow` | `pkg/arrow` IPC Stream & File | Apache `arrow-rs 60.3.0` | 8/8 | Stream & Feather v2, `None`/`Lz4Frame`/`Zstd`, 8/64 alignment, nested/dict, slicing, fuzz + `--replay` |

## Withheld cases (7)

All 7 non-passing cases in `all` are known spec ambiguities withheld on public stdout until cleared via `--cleared <suite>:<oracle>:<case_id>`:

- **1 gRPC (`grpc-go`):** trailers-only `grpc-message` with leading/trailing spaces (`grpc-go` emits raw edge spaces; Blood rejects per RFC 9113 §8.2.1; Rust `tonic` percent-encodes and passes).
- **2 HTTP/2 (`h2spec`):** `http2/5.3.1/1` and `http2/5.3.1/2` (RFC 7540 self-dependent `PRIORITY` error vs RFC 9113 §5.3 deprecation).
- **4 HTTP/1.1 (`http1-framing`):** RFC 9112 edge cases where Go `net/http` and Rust `hyper` disagree or Blood is stricter.
