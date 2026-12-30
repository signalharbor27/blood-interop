---
name: verify-blood-interop
description: "Run and maintain Blood formal verification across blood-interop (pkg/verify BFS explore, Spec.refine_out concrete snapshot refinement, verify.Temporal liveness, @derive(verify.Statechart), compiler ensures contracts, @budget(0) proofs, and property/Clock.Test checks). Use whenever changing redaction, scoreboard, worker framing, shard merging, waiver classifiers, CLI filtering, codec adapters, or benchmark parity gates."
---

# Formal Verification for `blood-interop`

Use this skill whenever an edit touches any covered package below.

## Run the full formal verification gate

```sh
export PATH="$HOME/.blood/bin:$PATH"
BLOOD_CC="${BLOOD_CC:-clang-18}" blood check
BLOOD_CC="${BLOOD_CC:-clang-18}" BLOOD_NO_VERDICT_CACHE=1 blood test --engine native
BLOOD_CC="${BLOOD_CC:-clang-18}" BLOOD_NO_VERDICT_CACHE=1 BLOOD_RT_SCRUB=1 blood test --engine native
```

Run a single model while iterating:

```sh
BLOOD_CC="${BLOOD_CC:-clang-18}" BLOOD_NO_VERDICT_CACHE=1 blood test -k 'formal/verify' --engine native
```

## Coverage Map

Last confirmed true to the code at sync commit: `03cd490`.

### Stateful / Protocol `pkg/verify` Models (13 models)

| Package | Covered production code | Formal check & engines | Bounds & assumptions |
|---|---|---|---|
| `pkg/interop` | `SuiteReport.redact_for_public`, `exit_code`, `to_markdown`, `to_json`, `push_escaped_md_cell`, `push_json_str`, `MultiSuiteScoreboard.redact_for_public` | `DisclosureGateModel` (`explore` 144 states, `conform`, `Snapshot` + `refine_out`, `ReachTracker`, 3 `breaks`), `ScoreboardGateModel` (`explore` 20 states, `conform`, `breaks`), `ensures` contracts, 2 `@budget(0, 0)`, `verify.compare` | 2 case slots × 6 outcomes × 2-bit clear mask; 2 duplicate-ID oracles |
| `pkg/h2_interop` | `classify_h2spec_case` | `H2ClassifyModel` (`explore` 15 states, `conform`, `ReachTracker`, 2 `breaks`) | 3 case classes × 5 evidence classes |
| `pkg/parquet_interop` | `decode_worker_reply_line`, `interop.merge_min_trial_index`, `OracleWorker` protocol, shrink/cold-confirm | `LiveFrameModel` (`explore`, `Snapshot` + `refine_out`, `@derive(verify.Statechart)`, `breaks`), `ParallelShardConfluenceModel` (`conform` live `merge_min_trial_index`, `breaks`), `OracleWorkerProtocolModel` & `ShrinkColdConfirmModel` (`Temporal` liveness + 7 `breaks`), `verify.property` (`plan_fuzz_shards`), `verify.compare` | Up to 3 workers; 2 valid replies before cap; 3 RPCs / 2 shrink steps |
| `pkg/redis_interop` | `redis.Decoder` (`decode_value`, `Limits`) | `RedisDecModel` (`explore`, `Snapshot` + `refine_out`, `@derive(verify.Statechart)`, `ReachTracker`, `breaks`) + exhaustive 1..=32 B split unit test | Up to 3 frames, 1–4 B chunks, `max_bulk_len=16` |
| `pkg/compress_interop` | `classify_mutant_outcome`, `std.compress.{zstd,gzip}`, `pkg/{lz4,xz}` | `CompressMutantVerdictModel` (`explore` 12 states, `conform`, 3 `breaks`), `CompressScratchReuseMatrixModel` (5×5 `conform`, `breaks`), `verify.property`, 2 `@budget(0)` | 3 C-status × 2 Blood-status × 2 byte-eq; 5×5 reuse pairs |
| `pkg/yaml_interop` | `yaml.ParseScratch` + `yaml.Doc` | `YamlScratchReuseMatrixModel` (6×6 `explore`, `conform`, `breaks`), 2 `verify.property` | 6×6 cross-doc reuse matrix |
| `pkg/md_interop` | `md.Renderer` reuse | `MdRendererReuseMatrixModel` (6×6 `explore`, `conform`, `breaks`), 2 `verify.property` | 6×6 cross-doc reuse matrix |
| `pkg/bench_vs` | `build_comparison_report`, `summarize_samples`, `BenchTimer`, `fnv1a64` | `BenchGateModel` (`explore` 8 states, `conform`, 2 `breaks`), `Clock.Test` + `MemFs` live `BenchTimer` lifecycle test, `ensures` contract, `@budget(0, 0)` | 2-row comparison pair × `(ck_eq, b_noisy, e_noisy)` + 0-pair gate |

### Property, Contract & Independent-Oracle Unit Coverage (remaining packages)

| Package | Covered production code | Verification method |
|---|---|---|
| `pkg/grpc_interop` | `EchoRequest` protobuf3 bytes, `expected_fnv1a_checksum`, `classify_edge_space_result` | Independent hand-computed wire vectors + full 9-case waiver table |
| `pkg/spanner_interop` | `wire.blood` (`pb_u64`, `pb_bytes`, `pb_str`, `encode_*`, `decode_*`) | `verify.property` (200 trials, 0..64 B arbitrary bytes), `@budget(0)` varint proof, roundtrip/truncation vectors |
| `pkg/toml_interop` | `decode_toml_tagged`, `handle_ndjson_line` | `verify.property` (200 trials V1.0/V1.1 non-trap) + 1.0/1.1/bad-b64/bad-JSON worker vectors |
| `pkg/json_interop` | `parse_json_bytes`, `handle_ndjson_line` | `verify.property` (250 trials non-trap) + RFC 8259, depth-513, invalid-UTF8 worker vectors |
| `pkg/url_interop` | `eval_url`, `handle_ndjson_line` | `verify.property` (250 trials non-trap) + WHATWG component & WPT vectors |
| `apps/blood-interop` | `only_matches`, `parse_ready_line`, `parse_cleared_ids`, private-JSON/redaction path | `verify.property` (200 trials, port `0..70000`), exact-token filter tests, `std.sys.MemFs` redaction test |

## What this does NOT prove

- Blood `ensures` clauses are totality-checked at compile time and enforced at runtime (not discharged by an SMT solver over unbounded inputs).
- `pkg/verify` proves bounded finite state spaces exhaustively; network wire behavior against live Go/Rust/C++/Redis processes is verified empirically by `scripts/run-all.sh` and `scripts/prove-empirical.sh`.
- `OracleWorkerProtocolModel` and `ShrinkColdConfirmModel` verify protocol/liveness properties on abstract finite models; concrete framing (`decode_worker_reply_line`) and parity (`BenchGateModel`) are checked by live `Sut` harnesses, and `BenchTimer` is driven live under `std.sys.Clock.Test`.

## Triage: real bug vs modeling drift

1. Re-run the failing test directly with `BLOOD_NO_VERDICT_CACHE=1 blood test '<test name>' --engine native`.
2. If `conform.drift`, `conform.output`, `conform.refused`, or `ensures_violation` fails after a code change:
   - Check whether the promise changed on purpose (documented in commit/docs). If not, it is a **product bug** — fix the code, never weaken the model or invariant.
   - If the promise intentionally changed, update the model and invariants from the code first, verify `verify.breaks` still catches a broken mutant, and move the sync commit forward only after confirming all models match the code.
