# Conformance Matrix

Results on Blood `0.0.29` via `sh scripts/run-all.sh` (`4,123/4,139` passing across 26 suites in ~2.3 s, 0 divergences, 0 oracle bugs; 27/35 pass on `native-embed-obs` in CI with `libprofiler` installed).

| Suite | Blood target | External oracle | Result | Scope |
|---|---|---|---:|---|
| `grpc` (Go) | `pkg/grpc` + `bproto --grpc` | `grpc-go v1.86.0` | 14/15 | Unary, streaming, metadata, server deadlines, `gzip`/`deflate`/`zstd`, Trailers-Only, `RST_STREAM(CANCEL)` |
| `grpc` (Rust) | `pkg/grpc` + `bproto --grpc` | `tonic 0.14.11` / `hyper` / `h2` | 15/15 | Same 15 cases plus asymmetric compression and RFC 9113 `grpc-message` percent-encoding |
| `grpc-server` | `pkg/grpc` `ServerConnection` | `grpc-go v1.86.0` client | 15/15 | Blood as live `h2c` gRPC server (including timeout and cancel reuse) |
| `h2spec` | `pkg/http` `H2Socket` (`h2c`) | `h2spec v2.2.1` (5 shards) | 143/145 | RFC 7540/9113 HTTP/2 + HPACK cases and same-connection `PRIORITY` probe |
| `http1-framing` | `pkg/http` `BoundServer` | Go `net/http` + Rust `hyper 1.13` | 32/36 | 3-way RFC 9112 framing and smuggling differential (`CL+TE`, bare LF, `obs-fold`, Host, chunks) |
| `tls13-client-pure` (Go) | `pkg/tls` (`tls.Unaudited`) | Go `crypto/tls` (`go1.27.3`) | 12/12 | SNI exact/wildcard, Ed25519/P-384/RSA-PSS certs, IP SAN, 64 KiB echo, `KeyUpdate`, 4 negative chain rejects |
| `tls13-client-pure` (Rust) | `pkg/tls` (`tls.Unaudited`) | Rust `rustls 0.23.49` | 12/12 | Same 12 live client cases against `rustls` + `aws-lc-rs 1.20` |
| `tls13-client-awslc` (Go) | `pkg/tls.awslc` (`tls.awslc.Live`) | Go `crypto/tls` (`go1.27.3`) | 12/12 | Same 12 live client cases over Blood `0.0.29` AWS-LC backend |
| `tls13-client-awslc` (Rust) | `pkg/tls.awslc` (`tls.awslc.Live`) | Rust `rustls 0.23.49` | 12/12 | Same 12 live client cases over Blood `0.0.29` AWS-LC backend |
| `tls13-server-pure` (Go) | `pkg/tls` (`tls.Unaudited`) | Go `crypto/tls` (`go1.27.3`) | 12/12 | SNI, Ed25519/P-384/RSA-PSS, X25519/P-256/P-384 + HRR (`P-521->P-256`), 64 KiB + 16×4 KiB, ALPN mismatch reject |
| `tls13-server-pure` (Rust) | `pkg/tls` (`tls.Unaudited`) | Rust `rustls 0.23.49` | 8/8 | SNI exact/wildcard, Ed25519/P-384/RSA-PSS, 64 KiB + 16×4 KiB echo, ALPN mismatch reject |
| `tls13-server-awslc` (Go) | `pkg/tls.awslc` (`tls.awslc.Live`) | Go `crypto/tls` (`go1.27.3`) | 12/12 | Same 12 live server cases over Blood `0.0.29` AWS-LC backend |
| `tls13-server-awslc` (Rust) | `pkg/tls.awslc` (`tls.awslc.Live`) | Rust `rustls 0.23.49` | 8/8 | Same 8 live server cases over Blood `0.0.29` AWS-LC backend |
| `x509-rfc5280` | `pkg/tls` `verify_server_chain` | Go `crypto/x509` (`go1.27.3`) | 18/18 | RFC 5280 SANs, wildcard/DNS/IP NameConstraints (incl. `GHSA-xgp8-3hg3-c2mh`), `pathLenConstraint`, EKU (`clientAuth`-only reject), validity |
| `redis` | `pkg/redis` | `redis-server 7.4.12` | 10/10 | RESP2/RESP3, binary/NUL, collections, 1,000-cmd `RespTape` pipeline, `MULTI`/`EXEC`/`WATCH`, Lua, Pub/Sub, `SCAN` |
| `spanner` | `pkg/grpc` `Channel` (`h2c`) | Cloud Spanner Emulator (`grpc++`) | 6/6 | DDL, sessions, RW txn + gzip DML, streaming `BatchWrite`, 4-way concurrent SQL, `NotFound` reuse |
| `bsqlite` | `pkg/bsqlite` | Bundled C `libsqlite3 3.51.1` (`sqlite-rs`) | 11/11 | Bidirectional B-tree/types/overflow/FK/UPSERT/RETURNING/SAVEPOINT/VACUUM, WAL (incl. uncheckpointed `NO_CKPT_ON_CLOSE`), `export_bytes`, FTS5, freelist, 3-txn alternating handoff, corrupt fail-closed, `std.Tape` SQL fuzz + `--replay` |
| `toml` | `pkg/toml` | `toml-test v2.2.0` | 1,360/1,360 | Valid and invalid TOML 1.0.0 and 1.1.0 cases |
| `md` | `pkg/md` | CommonMark 0.31.2 `spec.json` | 652/652 | Official spec examples (self-checked against `goldmark`) |
| `yaml` | `pkg/yaml` | `yaml-test-suite data-2022-01-17` | 402/402 | 308 valid `test.event` matches and 94 invalid rejections |
| `json` | `std/json` `decode_value_bytes` | `nst/JSONTestSuite` | 318/318 | RFC 8259 (`95 y_`, `188 n_`, `35 i_`) |
| `url` | `std/url` | WPT `urltestdata.json` | 987/987 | WHATWG URL parser across all 11 components |
| `compress` | `std.compress.{zstd,gzip}`, `pkg/{lz4,xz}` | C `libzstd`, `liblz4`, `liblzma`, `flate2/zlib-rs` | 8/8 | Bidirectional corpus, bomb/truncation guards, parallel `std.Tape` mutant fuzzing |
| `parquet` | `pkg/parquet` writer & reader | Apache `parquet-rs 60.3.0` | 10/10 | 4 codecs, PLAIN/dict/multi-page, Thrift CRC-32, 24 types, reader stats parity, 3-RG pruning, fuzz + `--replay` |
| `arrow` | `pkg/arrow` IPC Stream & File | Apache `arrow-rs 60.3.0` | 8/8 | Stream & Feather v2, `None`/`Lz4Frame`/`Zstd`, 8/64 alignment, nested/dict, slicing, fuzz + `--replay` |
| `native` | `apps/native_fixture` (`staticlib`, `cdylib`, `--rt-prefix`, `--symbols`) | C, CPython, Node.js, Bun, ELF/`gperftools` (`native-go`) | 26/35 (27/35 CI) | Zero-copy slices, `Py_buffer` + GIL release, shared N-API `.node` sync/async/`worker_threads`, `fork()`, `dlclose`, symbol/TLS hygiene, Build-ID/DWARF crash traces, CPU profile attribution, and 8 tracked upstream gap signatures |

## Tracked upstream gaps (`native-embed-obs`, 8 cases)

`oracles/native-go` distinguishes mandatory passes, exact upstream-tracked defect signatures (`DocumentedNonGoal` with `upstream-tracked: anomalyco/blood#<N>`), and regressions (`Divergence`, withheld). On Blood `0.0.29`:

- **`anomalyco/blood#7593` (`c/trap-zero-sentinel`):** trapped C-ABI status calls return `0`, requiring callers to check `blood_last_trap_code()`.
- **`anomalyco/blood#950` (`c/alloc-cleanup-static`, `c/alloc-cleanup-cdylib`):** trapped calls retain live heap allocations (~100% of allocated bytes per trap, measured via glibc `mallinfo`/`mallinfo2` with positive retained and normal controls).
- **`anomalyco/blood#13310` (`c/dlclose-live-thread-plugin`, `c/dlclose-live-thread-cdylib`):** unloading an unretained shared object before an allocating worker thread exits triggers `SIGSEGV` during TLS teardown (`-Wl,-z,nodelete` and joined-worker controls pass).
- **`anomalyco/blood#2852` (`obs/stripped-offline-symbolization`):** stripped Linux PIE crash output prints ASLR absolute PCs without a load base or module-relative offsets.
- **`anomalyco/blood#12264` (`obs/structured-crash-record`):** release crash output omits the binary GNU Build-ID and structured crash metadata.
- **`anomalyco/blood#9085` (`obs/standalone-task-trap`):** standalone Blood executables exit `101` when a forked `PoolTasks` task traps (embedded C-ABI calls already contain it and pass).

When a newer Blood release fixes a tracked gap, `native-go` emits `pass` with `oracle_ref: "upstream-resolved: anomalyco/blood#<N>"`. `canary.yml` reports those fixes in the workflow summary, and `ci.yml` fails if a pinned release keeps a resolved tracker in `oracles/native-go/probes.go`. `profiler/gperftools-cpu` skips cleanly as `optional-host-dep: libprofiler` on local machines without `gperftools` and is required in CI via `NATIVE_REQUIRE_PROFILER=1`.

## Withheld cases (7)

All 7 non-passing cases in `all` are known spec ambiguities withheld on public stdout until cleared via `--cleared <suite>:<oracle>:<case_id>`:

- **1 gRPC (`grpc-go`):** trailers-only `grpc-message` with leading/trailing spaces (`grpc-go` emits raw edge spaces; Blood rejects per RFC 9113 §8.2.1; Rust `tonic` percent-encodes and passes).
- **2 HTTP/2 (`h2spec`):** `http2/5.3.1/1` and `http2/5.3.1/2` (RFC 7540 self-dependent `PRIORITY` error vs RFC 9113 §5.3 deprecation).
- **4 HTTP/1.1 (`http1-framing`):** RFC 9112 edge cases where Go `net/http` and Rust `hyper` disagree or Blood is stricter.
