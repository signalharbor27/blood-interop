---
name: verify-blood-interop
description: "Run and maintain Blood formal verification across all 14 packages of blood-interop (pkg/verify BFS explore, Spec.fold symmetry, Spec.refine_out concrete snapshot refinement, Spec.linearizable, verify.Temporal liveness, @derive(verify.Statechart), compiler ensures contracts, and @budget(0) proofs). Use whenever changing redaction, scoreboard, worker framing, shard merging, waiver classifiers, CLI filtering, codec adapters, or benchmark parity gates."
---

# Formal Verification for `blood-interop`

Every package in `blood-interop` (`14/14`) carries Blood-native formal checks in `*_tests.blood` and compiler contracts (`ensures`, `@budget`). Use this skill whenever an edit touches any covered file below.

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

## Coverage Map (14/14 packages)

Last confirmed true to the code at sync commit: `3bb8589`.

| Package | Covered production code | Formal check & engines | Bounds & assumptions |
|---|---|---|---|
| `pkg/interop` | `SuiteReport.redact_for_public`, `exit_code`, `to_markdown`, `to_json`, `push_escaped_md_cell`, `push_json_str`, `MultiSuiteScoreboard.redact_for_public` | `DisclosureGateModel` (`explore` 144 states, `conform`, `Snapshot` + `refine_out`, `ReachTracker`, 3 `breaks`), `ScoreboardGateModel` (`explore`, `conform`, `breaks`), `ensures` contracts, 2 `@budget(0, 0)`, `verify.compare` | 2 case slots × 6 outcomes × 2-bit clear mask; 2 duplicate-ID oracles |
| `pkg/h2_interop` | `classify_h2spec_case` | `H2ClassifyModel` (`explore`, `conform`, `ReachTracker`, 2 `breaks`) | 3 case classes × 5 error classes |
| `pkg/grpc_interop` | `classify_edge_space_result` | `EdgeWaiverModel` (`explore` 12 states, `conform`, `ReachTracker`, 2 `breaks`) | Control bool × 6 status/error classes |
| `pkg/spanner_interop` | `wire.blood` (`pb_u64`, `pb_bytes`, `pb_str`, `encode_*`, `extract_str_field`, `decode_result_strings`) | `SpannerWireModel` (`explore` 5 states, `conform`, `ReachTracker`, `breaks`), `verify.property` (200 trials), `@budget(0)` | 5 wire message classes + 0..64 B arbitrary bytes |
| `pkg/parquet_interop` | `decode_worker_reply_line`, `merge_min_trial_index`, `OracleWorker` protocol, shrink/cold-confirm | `LiveFrameModel` (`explore`, `Snapshot` + `refine_out`, `@derive(verify.Statechart)`, `breaks`), `SymShardModel` (`Spec.fold()` 27→10 states), `MinRegisterModel` (`Spec.linearizable` + `Call.indeterminate` + `breaks`), `ParallelShardConfluenceModel` (`conform`), `OracleWorkerProtocolModel` & `ShrinkColdConfirmModel` (`Temporal` liveness + 7 `breaks`) | Up to 3 workers, 2 valid replies before cap; 4-call linearizability histories |
| `pkg/redis_interop` | `redis.Decoder` (`decode_value`, `Limits`) | `RedisDecModel` (`explore`, `Snapshot` + `refine_out`, `@derive(verify.Statechart)`, `ReachTracker`, `breaks`) + exhaustive 1..=32 B split unit test | Up to 3 frames, 1–4 B chunks, `max_bulk_len=16` |
| `pkg/compress_interop` | `classify_mutant_outcome`, `std.compress.{zstd,gzip}`, `pkg/{lz4,xz}` | `CompressMutantVerdictModel` (`explore`, `conform`, 3 `breaks`), `CompressScratchReuseMatrixModel` (5×5 `conform`, `breaks`), `verify.property`, 2 `@budget(0)` | 3 C-status × 2 Blood-status × 2 byte-eq; 5×5 reuse pairs |
| `pkg/yaml_interop` | `yaml.ParseScratch` + `yaml.Doc` | `YamlScratchReuseMatrixModel` (6×6 `explore`, `conform`, `breaks`), 2 `verify.property` | 6×6 cross-doc reuse matrix |
| `pkg/md_interop` | `md.Renderer` reuse | `MdRendererReuseMatrixModel` (6×6 `explore`, `conform`, `breaks`), 2 `verify.property` | 6×6 cross-doc reuse matrix |
| `pkg/toml_interop` | `toml_interop.handle_ndjson_line` | `TomlWorkerModel` (`explore` 5 states, `conform`, `ReachTracker`, `breaks`), `verify.property` | 5 worker input classes (1.0/1.1/invalid/b64/json) |
| `pkg/json_interop` | `json_interop.handle_ndjson_line` | `JsonWorkerModel` (`explore` 6 states, `conform`, `ReachTracker`, `breaks`), `verify.property` | 6 classes incl. invalid UTF-8 and depth-513 overflow |
| `pkg/url_interop` | `url_interop.eval_url` | `UrlEvalModel` (`explore` 5 states, `conform`, `ReachTracker`, `breaks`), `verify.property` | 5 WHATWG URL classes + 250 random strings |
| `pkg/bench_vs` | `build_comparison_report`, `summarize_samples`, `BenchTimer`, `fnv1a64` | `BenchGateModel` (`explore` 8 states, `conform`, 2 `breaks`), `BenchTimerModel` (`Temporal` liveness + `@derive(verify.Statechart)`), `ensures` contract, `@budget(0, 0)` | 2-row comparison pair × (ck_eq, b_noisy, e_noisy); 3-sample timer |
| `apps/blood-interop` | `only_matches`, `parse_ready_line`, `emit_report` | `CliFilterModel` (`explore` 20 states, `conform`, `ReachTracker`, `breaks`), `verify.property` (port 0..70,000), `MemFs` redaction tests | 4 `--only` filters × 5 suite names |

## What this does NOT prove

- Blood `ensures` clauses are totality-checked at compile time and enforced at runtime (not discharged by an SMT solver over unbounded inputs).
- `pkg/verify` proves bounded finite state spaces exhaustively; network wire behavior against live Go/Rust/C++/Redis processes is verified empirically by `scripts/run-all.sh` and `scripts/prove-empirical.sh`.
- `OracleWorkerProtocolModel`, `ShrinkColdConfirmModel`, and `BenchTimerModel` verify protocol/liveness properties on abstract finite models; their concrete framing (`decode_worker_reply_line`) and parity (`BenchGateModel`) are checked by live `Sut` harnesses.

## Triage: real bug vs modeling drift

1. Re-run the failing test directly with `BLOOD_NO_VERDICT_CACHE=1 blood test '<test name>' --engine native`.
2. If `conform.drift`, `conform.output`, `conform.refused`, or `ensures_violation` fails after a code change:
   - Check whether the promise changed on purpose (documented in commit/docs). If not, it is a **product bug** — fix the code, never weaken the model or invariant.
   - If the promise intentionally changed, update the model and invariants from the code first, verify `verify.breaks` still catches a broken mutant, and move the sync commit forward only after confirming all models match the code.
