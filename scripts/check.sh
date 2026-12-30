#!/bin/sh
# Single local verification gate for blood-interop (mirrors Anomaly Blood repo standards).
set -eu

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
cd "$ROOT"

export PATH="$HOME/.blood/bin:$PATH"
if [ -z "${BLOOD_CC:-}" ]; then
    if command -v clang >/dev/null 2>&1; then
        BLOOD_CC=clang
    elif command -v clang-18 >/dev/null 2>&1; then
        BLOOD_CC=clang-18
    else
        echo "error: set BLOOD_CC to Clang 16+" >&2
        exit 2
    fi
    export BLOOD_CC
fi

echo "==> Hygiene: shell syntax, zero Python, 800-line cap on hand-written .blood"
sh -n scripts/check.sh
sh -n scripts/run-all.sh
sh -n scripts/prove-empirical.sh
sh -n scripts/bench-vs.sh

py_files=$(find . -path './.git' -prune -o -path './target' -prune -o \( -name '*.py' -o -name '*.pyw' -o -name '*.pyi' \) -print)
if [ -n "$py_files" ]; then
    echo "error: Python files are forbidden in blood-interop:" >&2
    printf '%s\n' "$py_files" >&2
    exit 1
fi

over=0
for f in $(find pkg apps -name '*.blood' ! -path '*/gen/*' | sort); do
    lines=$(wc -l < "$f")
    if [ "$lines" -gt 800 ]; then
        echo "error: $f has $lines lines (limit 800)" >&2
        over=1
    fi
done
[ "$over" -eq 0 ]

echo "==> Blood check & lint (lexicon enabled, zero warnings, zero advice)"
blood check
lint_out=$(blood lint \
    pkg/interop/ \
    pkg/h2_interop/ \
    pkg/spanner_interop/ \
    pkg/toml_interop/ \
    pkg/md_interop/ \
    pkg/yaml_interop/ \
    pkg/json_interop/ \
    pkg/url_interop/ \
    pkg/compress_interop/ \
    pkg/parquet_interop/ \
    pkg/bench_vs/ \
    apps/blood-interop/ \
    pkg/grpc_interop/scenarios.blood \
    pkg/grpc_interop/server.blood \
    pkg/grpc_interop/bench.blood \
    pkg/grpc_interop/grpc_interop_tests.blood)
printf '%s\n' "$lint_out"
if [ "$lint_out" != "ok: 0 lint findings" ]; then
    echo "error: expected strictly 0 lint findings (no warnings, no advice)" >&2
    exit 1
fi

echo "==> Blood unit, @budget(0), & formal pkg/verify tests (uncached native + BLOOD_RT_SCRUB=1)"
BLOOD_NO_VERDICT_CACHE=1 blood test --engine native
BLOOD_NO_VERDICT_CACHE=1 BLOOD_RT_SCRUB=1 blood test --engine native

mkdir -p target

echo "==> Go grpc-go oracle self-verification (-race) & build"
(cd oracles/grpc-go && go test -count=1 -race ./... && go build -o ../../target/grpc-go-oracle .)

echo "==> Go h2spec oracle self-verification (-race) & build"
(cd oracles/h2spec-go && go test -count=1 -race ./... && go build -o ../../target/h2spec-oracle .)

echo "==> Go toml-test oracle self-verification (-race) & build"
(cd oracles/toml-test-go && go test -count=1 -race ./... && go build -o ../../target/toml-test-oracle .)

echo "==> Go CommonMark 0.31.2 oracle self-verification (-race, goldmark 652/652) & build"
(cd oracles/commonmark-go && go test -count=1 -race ./... && go build -o ../../target/commonmark-oracle .)

echo "==> Go yaml-test-suite (2022-01-17) oracle self-verification (-race) & build"
(cd oracles/yaml-test-go && go test -count=1 -race ./... && go build -o ../../target/yaml-test-oracle .)

echo "==> Go JSONTestSuite (RFC 8259) oracle self-verification (-race) & build"
(cd oracles/json-suite-go && go test -count=1 -race ./... && go build -o ../../target/json-suite-oracle .)

echo "==> Go WPT URL oracle self-verification (-race) & build"
(cd oracles/wpt-url-go && go test -count=1 -race ./... && go build -o ../../target/wpt-url-oracle .)

echo "==> Rust compress-rs (libzstd+liblz4+liblzma+flate2) oracle self-verification & build"
(cd oracles/compress-rs && cargo test --locked && cargo build --locked --release && cp target/release/compress-rs ../../target/compress-rs)

echo "==> Rust grpc-tonic-rs oracle self-verification & build"
(cd oracles/grpc-tonic-rs && cargo test --locked && cargo build --locked --release && cp target/release/grpc-tonic-rs ../../target/grpc-tonic-rs)

echo "==> Rust parquet-arrow-rs oracle self-verification & build"
(cd oracles/parquet-arrow-rs && cargo test --locked && cargo build --locked --release && cp target/release/parquet-arrow-rs ../../target/parquet-arrow-rs)

echo "==> Build blood-interop CLI binary (BLOOD_CPU=native --release --opt 3)"
BLOOD_CPU="${BLOOD_CPU:-native}" blood build --release --opt 3 blood_interop.main -o target/blood-interop

echo "ok: blood-interop check gate passed"
