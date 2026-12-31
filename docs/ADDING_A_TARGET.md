# Adding a Conformance Suite or Benchmark

`blood-interop` splits format adapters (`pkg/*_interop/`), external oracles (`oracles/*-{go,rs}/`), verification models (`pkg/interop/`), and head-to-head benchmarks (`pkg/bench_vs/`). `scripts/check.sh` discovers every hand-written `.blood` file and every `oracles/*-{go,rs}` directory on its own; `scripts/bench-vs.sh` merges every `*.json` written to `target/bench-raw/`.

## New Conformance Suite

1. Create `pkg/<name>_interop/` with `caps: []` in `package.blood` (put `verify` in `test_deps`). Add the adapter, `handle_ndjson_line(...) -> str`, and `<name>_interop_tests.blood`. Register the package in `workspace.blood` and `apps/blood-interop/package.blood`.
2. Add an oracle under `oracles/<name>-go/` (or `-rs/`) pinned by SHA-256 or lockfile, with self-tests passing under `go test -race` or `cargo test --locked`. Emit `OracleClientPayload` JSON (`{ oracle_version, cases: [{ id, outcome, detail, oracle_ref }] }`) on stdout.
3. Add a worker loop in `apps/blood-interop/workers.blood`, one `CorpusSpec` arm in `corpus_spec_for` (`apps/blood-interop/suites_data.blood`), one dispatch arm in `main.blood`, and one `fork` entry calling `run_corpus_timed` in `runners.blood`.
4. For non-corpus targets that compile Blood release artifacts (`staticlib`/`cdylib`/standalone binaries) instead of reading NDJSON stdin, follow `apps/native_fixture/` + `oracles/native-go/`: register the fixture in `workspace.blood` (not `apps/blood-interop/package.blood`), prepare its release kit in `scripts/check.sh`, add its `main` entry to `blood lint --dead`, and call `exec_external_json_suite` from `suites_data.blood`. Keep tracked upstream gaps inside the oracle with exact defect signatures (`upstream-tracked:` -> `upstream-resolved:`) so `canary.yml` highlights fixes and `ci.yml` blocks stale trackers on version bumps.
5. Run `BLOOD_CC=clang-18 sh scripts/check.sh` and `./target/blood-interop all --only <name>`.

## New Head-to-Head Benchmark

1. Add the shared deterministic fixture generator to `pkg/bench_vs/fixtures.blood` (`write_fixtures`). Both Blood and the external engine must compute the same output checksum (FNV-1a 64 over rendered/decompressed bytes, or a commutative structural DOM/row checksum).
2. Add a workload function in `pkg/bench_vs/workloads_*.blood` using `BenchTimer`:

   ```blood
   pub fn bench_my_target(raw: [u8]) -> BenchRow
       needs { std.sys.Clock, std.sys.Fs }
   {
       let t = BenchTimer.start("my-workload", "blood-pkg-my", raw.len(), "notes", 500_000u64)
       while t.step() {
           // run workload; call t.fail() on error so checksum parity fails closed
           t.record(out_bytes, checksum)
       }
       t.finish()
   }
   ```

   Call it from `run_bench_blood` in `apps/blood-interop/bench_cli.blood` under `if only_matches(only, "<group>")`.
3. Add a `--bench` mode to the external oracle using `oracles/benchutil` (Go) or `run_timed` (Rust). Emit a JSON array of `BenchRow` entries with the same `workload` name and checksum formula, redirect its stdout into `"$RAW_DIR/<name>.json"` in `scripts/bench-vs.sh`, and add single-core workloads to `BLOOD_SINGLE_ONLY` (or a dedicated `par*` invocation for multi-core workloads).
4. Verify with `ONLY=<group> BLOOD_CC=clang-18 sh scripts/bench-vs.sh` (filtered runs write `target/bench-filtered.{md,json}`; full runs write `benchmarks/BENCHMARK_REPORT.md` and `benchmarks/results.json`). `bench-report` pairs Blood against every external engine on the same `workload`, exits 1 on 0 pairs or any checksum mismatch, and flags `CV > 5.0%` as `NOISY`.
