---
name: verify-blood-interop
description: "Use when editing blood-interop redaction, scoreboards, worker framing, shard merging, waiver classifiers, CLI filters, codec adapters, or benchmark parity gates, or when triaging a pkg/verify or ensures_violation failure. Excludes empirical oracle runs and head-to-head benchmarks."
---

# Formal verification for `blood-interop`

## Overview

Run Blood's uncached `pkg/verify` state-space models, `ensures` postconditions, `@budget(0)` proofs, and deterministic virtual-clock tests, and keep models faithful to production code.

## When to Use

- After editing any covered package (`pkg/interop`, `pkg/h2_interop`, `pkg/tls_interop`, `pkg/bsqlite_interop`, `pkg/parquet_interop`, `pkg/redis_interop`, `pkg/compress_interop`, `pkg/yaml_interop`, `pkg/md_interop`, `pkg/bench_vs`, `pkg/grpc_interop`, `pkg/spanner_interop`, `pkg/{toml,json,url}_interop`, or `apps/blood-interop`)
- When triaging a failing `pkg/verify` model, `conform.*` mismatch, or `ensures_violation`

## When Not to Use

- Running external conformance suites against live Go, Rust, C++, or Redis binaries: use `sh scripts/run-all.sh` or `sh scripts/prove-empirical.sh`.
- Running head-to-head performance benchmarks: use `sh scripts/bench-vs.sh`.

## Minimal Workflow

1. Run the uncached verification gate in both native and memory-scrubbed modes:
   ```sh
   export PATH="$HOME/.blood/bin:$PATH"
   BLOOD_CC="${BLOOD_CC:-clang-18}" blood check
   BLOOD_CC="${BLOOD_CC:-clang-18}" BLOOD_NO_VERDICT_CACHE=1 blood test --engine native
   BLOOD_CC="${BLOOD_CC:-clang-18}" BLOOD_NO_VERDICT_CACHE=1 BLOOD_RT_SCRUB=1 blood test --engine native
   ```
   Done when `blood check` passes and both uncached native test runs pass with zero failures or refusals.
2. While iterating on one model, run it directly with `BLOOD_CC="${BLOOD_CC:-clang-18}" BLOOD_NO_VERDICT_CACHE=1 blood test -k '<pattern>' --engine native`. Done when the targeted model passes uncached.
3. On any `conform.drift`, `conform.output`, `conform.refused`, or `ensures_violation` failure, determine whether the production contract changed intentionally:
   - Unintended change: treat it as a product bug and fix the production code without weakening the model or invariant.
   - Intentional contract change (documented in commit or docs): update the model and invariants from the code first, verify `verify.breaks` still catches a broken mutant, and advance the sync commit in [COVERAGE.md](COVERAGE.md) only after confirming all models match production code via step 1.
   Done when the failing check passes uncached, `verify.breaks` still rejects mutants, and step 1 passes before any sync-commit bump.

## Reference Routing

- Read [COVERAGE.md](COVERAGE.md) when you need the per-package model map, finite state bounds, sync commit, or explicit scope limits (what `pkg/verify` and `ensures` do not prove).

## Failure modes

- Weakening a model or invariant to silence a `conform.*` or `ensures_violation` failure caused by a real product bug
- Running cached `blood test` without `BLOOD_NO_VERDICT_CACHE=1` or skipping `BLOOD_RT_SCRUB=1`
- Updating a model without confirming `verify.breaks` still kills broken mutants
- Claiming SMT-style unbounded proof for runtime-checked `ensures` or bounded `pkg/verify` state spaces
