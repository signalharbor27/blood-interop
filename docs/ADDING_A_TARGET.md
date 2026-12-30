# Extending `blood-interop`

`blood-interop` separates **protocol/format adapters** (`pkg/*_interop/`), **external oracles** (`oracles/*-{go,rs}/`), **verification models** (`pkg/interop/` + `pkg/verify`), and **fair benchmarks** (`pkg/bench_vs/`). Every check in `scripts/check.sh` auto-discovers hand-written `.blood` files, and `scripts/bench-vs.sh` auto-merges every `*.json` emitted into `target/bench-raw/`.

## Adding a New Conformance Suite

1. **Create a pure adapter package (`pkg/<name>_interop/`):**
   - Keep `caps: []` in `package.blood` (put `verify` in `test_deps`).
   - Implement your pure adapter + `handle_ndjson_line(...) -> str` + sibling `<name>_interop_tests.blood` (`verify.property` / `pkg/verify` reuse model).
   - Add `"pkg/<name>_interop"` to `workspace.blood` and `apps/blood-interop/package.blood`.
2. **Add an external oracle under `oracles/<name>-go/` (or `-rs/`):**
   - Pin the corpus with SHA-256 or pinned module/crate version (`go test -race` / `cargo test --locked`).
   - Emit `OracleClientPayload` JSON (`{ oracle_version, cases: [{ id, outcome, detail, oracle_ref }] }`) on stdout.
3. **Wire one line into `apps/blood-interop/`:**
   - Add a worker loop call in `workers.blood`, one `CorpusSpec` call to `exec_corpus_oracle(...)` in `main.blood`, and one `fork` entry in `runners.blood` (`only_matches(only, "<name>")`).
   - `scripts/check.sh` automatically checks, lints (`0 findings`), enforces the 800-line cap, and runs uncached native + `BLOOD_RT_SCRUB=1` tests.
   - Test just the new suite immediately via `./target/blood-interop all --only <name>`.

## Adding a New Fair Head-to-Head Benchmark

1. **Define one shared deterministic fixture + checksum formula:**
   - Put fixture generation in `pkg/bench_vs/fixtures.blood` (`write_fixtures`).
   - Both Blood and the external engine MUST compute an identical output checksum (FNV-1a 64 over rendered/decompressed bytes, or a commutative structural DOM/row checksum).
2. **Add a ~15-line Blood workload in `pkg/bench_vs/workloads_*.blood` using `BenchTimer`:**
   ```blood
   pub fn bench_my_target(raw: [u8]) -> BenchRow
       needs { std.sys.Clock, std.sys.Fs }
   {
       let t = BenchTimer.start("my-workload", "blood-pkg-my", raw.len(), "notes", 500_000u64)
       while t.step() {
           // run workload with reusable scratch buffers
           t.record(out_bytes, checksum)
       }
       t.finish()
   }
   ```
   Call it from `run_bench_blood` in `apps/blood-interop/bench_cli.blood` under `if only_matches(only, "<group>")`.
3. **Add the external `--bench` mode using `oracles/benchutil` (Go) or `run_timed` (Rust):**
   - Emit a JSON array of `BenchRow` objects matching the exact `workload` string and checksum formula.
   - Redirect its stdout into `"$RAW_DIR/<name>.json"` inside `scripts/bench-vs.sh`.
4. **Verify & iterate fast:**
   ```sh
   ONLY=<group> BLOOD_CC=clang-18 sh scripts/bench-vs.sh
   ```
   `bench-report` automatically pairs Blood vs every external engine on the same `workload`, fails with exit code `1` on any checksum mismatch, flags `CV > 5.0%` as `NOISY`, and updates `benchmarks/BENCHMARK_REPORT.md` + `benchmarks/results.json`.
