# Formal Verification Coverage Map

Last confirmed true to the code against Blood `0.0.28` (`pkg/verify`, uncached native + `BLOOD_RT_SCRUB=1`).

## Blood-package production models (9 models)

These models drive `anomalyco/blood`'s own standard/package implementations via live `verify.Sut` bindings.

| Package | Covered Blood production code | Formal check and engines | Bounds and assumptions |
|---|---|---|---|
| `pkg/grpc_interop` | Blood `grpc.Deframer` + `grpc.frame_message` (`pkg/grpc`) | `GrpcDeframerModel` (`explore`, `Snapshot` + `refine_out`, `@derive(verify.Statechart)`, `ReachTracker`, 2 `breaks`) | Up to 2 messages (1B raw / 3B gzip chunk splits), 16 B recv cap, partial header, bad flag `0x02`, sticky poison |
| `pkg/h2_interop` | Blood Sans-I/O `http.H2Conn` (`pkg/http`) | `H2SansIoModel` (`explore`, live client↔server `conform`, `ReachTracker`, `breaks`) | Up to 2 concurrent streams, request/respond, `RST_STREAM` cancel, `GOAWAY` drain |
| `pkg/h2_interop` | Blood `http.ws_decode_frame` + `http.ws_encode_frame` (`pkg/http`) | `WsFrameDecoderModel` (`explore`, live `conform`, `ReachTracker`, 4 `breaks`) | 9 RFC 6455 cases: valid masked TEXT, truncated prefix, oversize (>8 B), RSV1, reserved opcode, fragmented PING, non-minimal 16-bit length, Close `1005`, invalid UTF-8 |
| `pkg/tls_interop` | Blood `tls.Tls` (`tls.Unaudited` record layer, `KeyUpdate`, `close_notify`, tamper fail-closed) | `TlsRecModel` (`explore`, `Snapshot` + `refine_out`, `@derive(verify.Statechart)`, `ReachTracker`, `breaks`) | In-memory P-256 TLS 1.3 handshake; up to 2 app records, 1 `KeyUpdate(.Requested)`, post-update send (`sent_after_ku`), `BadRecordMac` tamper + valid-sealed follow-up sticky `Protocol` rejection, `close_notify` alert emission |
| `pkg/bsqlite_interop` | Blood `bsqlite.Database` (`pkg/bsqlite` transactions, savepoints, `ROLLBACK TO`, `RELEASE`, `COMMIT`, `ROLLBACK`) | `BsqliteTxModel` (`explore`, `Snapshot` + `refine_out`, `@derive(verify.Statechart)`, `ReachTracker`, `breaks`) | In-memory `std.sys.MemFs` DB; up to 2 committed/uncommitted rows across `Idle`/`InTx`/`InSavepoint`; live `SELECT COUNT(*)` + `is_in_transaction()` checked after every step |
| `pkg/redis_interop` | Blood `redis.Decoder` (`pkg/redis`) | `RedisDecModel` (`explore`, `Snapshot` + `refine_out`, `@derive(verify.Statechart)`, `ReachTracker`, `breaks`) + exhaustive 1..=32 B split unit test | Up to 3 frames, 1–4 B chunks, `max_bulk_len=16` |
| `pkg/compress_interop` | Blood `std.compress.{zstd,gzip}`, `pkg/{lz4,xz}` | `CompressScratchReuseMatrixModel` (5×5 `conform`, `breaks`), `verify.property`, 2 `@budget(0)` | 5×5 cross-payload scratch reuse pairs |
| `pkg/yaml_interop` | Blood `yaml.ParseScratch` + `yaml.Doc` (`pkg/yaml`) | `YamlScratchReuseMatrixModel` (6×6 `explore`, `conform`, `breaks`), 2 `verify.property` | 6×6 cross-doc reuse matrix |
| `pkg/md_interop` | Blood `md.Renderer` (`pkg/md`) | `MdRendererReuseMatrixModel` (6×6 `explore`, `conform`, `breaks`), 2 `verify.property` | 6×6 cross-doc reuse matrix |

## Harness-gate models (9 models)

These models verify `blood-interop`'s own reporting, redaction, worker framing, and scoring gates.

| Package | Covered harness code | Formal check and engines | Bounds and assumptions |
|---|---|---|---|
| `pkg/interop` | `SuiteReport.redact_for_public`, `exit_code`, `to_markdown`, `to_json`, `push_escaped_md_cell`, `push_json_str`, `MultiSuiteScoreboard.redact_for_public` | `DisclosureGateModel` (`explore` 144 states, `conform`, `Snapshot` + `refine_out`, `ReachTracker`, 3 `breaks`), `ScoreboardGateModel` (`explore` 20 states, `conform`, `breaks`), `ensures` contracts, 2 `@budget(0, 0)`, `verify.compare` | 2 case slots × 6 outcomes × 2-bit clear mask; 2 duplicate-ID oracles |
| `pkg/h2_interop` | `classify_h2spec_case` | `H2ClassifyModel` (`explore` 15 states, `conform`, `ReachTracker`, 2 `breaks`) | 3 case classes × 5 evidence classes |
| `pkg/parquet_interop` | `decode_worker_reply_line`, `interop.merge_min_trial_index`, `OracleWorker` protocol, shrink/cold-confirm | `LiveFrameModel` (`explore`, `Snapshot` + `refine_out`, `@derive(verify.Statechart)`, `breaks`), `ParallelShardConfluenceModel` (`conform` live `merge_min_trial_index`, `breaks`), `OracleWorkerProtocolModel` & `ShrinkColdConfirmModel` (`Temporal` liveness + 7 `breaks`), `verify.property` (`plan_fuzz_shards`), `verify.compare` | Up to 3 workers; 2 valid replies before cap; 3 RPCs / 2 shrink steps |
| `pkg/compress_interop` | `classify_mutant_outcome` | `CompressMutantVerdictModel` (`explore` 12 states, `conform`, 3 `breaks`) | 3 C-status × 2 Blood-status × 2 byte-eq |
| `pkg/bench_vs` | `build_comparison_report`, `build_bench_diff`, `summarize_samples`, `BenchTimer`, `fnv1a64` | `BenchGateModel` (`explore` 8 states, `conform`, 2 `breaks`), `Clock.Test` + `MemFs` live `BenchTimer` lifecycle test, `bench-diff` unit tests (regression/noise/drift/empty gates), `ensures` contract, `@budget(0, 0)` | 2-row comparison pair × `(ck_eq, b_noisy, e_noisy)` + 0-pair gate; unpaired `ok=false` and release diff gates checked by unit tests |

## Property, contract, and unit coverage (remaining packages)

| Package | Covered code | Verification method |
|---|---|---|
| `pkg/grpc_interop` | `EchoRequest` protobuf3 bytes, `expected_fnv1a_checksum`, `classify_edge_space_result` | Independent hand-computed wire vectors + full 9-case waiver table |
| `pkg/spanner_interop` | `wire.blood` (`pb_u64`, `pb_bytes`, `pb_str`, `encode_*`, `decode_*`) | `verify.property` (200 trials, 0..64 B arbitrary bytes), `@budget(0)` varint proof, roundtrip/truncation vectors |
| `pkg/toml_interop` | `decode_toml_tagged`, `handle_ndjson_line` | `verify.property` (200 trials V1.0/V1.1 non-trap) + 1.0/1.1/bad-b64/bad-JSON worker vectors |
| `pkg/json_interop` | `parse_json_bytes`, `handle_ndjson_line` | `verify.property` (250 trials non-trap) + RFC 8259, depth-513, invalid-UTF8 worker vectors |
| `pkg/url_interop` | `eval_url`, `handle_ndjson_line` | `verify.property` (250 trials non-trap) + WHATWG component & WPT vectors |
| `apps/blood-interop` | `only_matches`, `parse_ready_line`, `parse_cleared_ids`, private-JSON/redaction path, `crypto.awslc.Live` / `tls.awslc.Live` wiring | `verify.property` (200 trials, port `0..70000`), exact-token filter tests, `std.sys.MemFs` redaction test, independent RFC 4231 / RFC 8032 / NIST SP 800-38D / RFC 9106 vectors and `crypto.Unaudited` vs `crypto.awslc.Live` parity |

## Scope limits

- Blood `ensures` clauses are totality-checked at compile time and enforced at runtime, not discharged by an SMT solver over unbounded inputs.
- `pkg/verify` exhaustively checks bounded finite state spaces. Wire behavior against live Go, Rust, C++, and Redis processes is tested by `scripts/run-all.sh` and `scripts/prove-empirical.sh`.
- `OracleWorkerProtocolModel` and `ShrinkColdConfirmModel` check protocol and liveness properties on abstract finite models; concrete framing (`decode_worker_reply_line`) and parity (`BenchGateModel`) run against live `Sut` harnesses, and `BenchTimer` runs live under `std.sys.Clock.Test`.
