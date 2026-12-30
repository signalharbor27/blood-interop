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

echo "==> Blood check & lint (lexicon enabled, zero warnings)"
blood check
blood lint pkg/interop/ pkg/parquet_interop/ apps/blood-interop/ pkg/grpc_interop/scenarios.blood pkg/grpc_interop/server.blood pkg/grpc_interop/grpc_interop_tests.blood

echo "==> Blood unit tests (native + BLOOD_RT_SCRUB=1)"
blood test --engine native
BLOOD_RT_SCRUB=1 blood test --engine native

echo "==> Go grpc-go oracle self-verification & build"
(cd oracles/grpc-go && go test ./... && go build -o ../../target/grpc-go-oracle .)

echo "==> Rust parquet-arrow-rs oracle self-verification & build"
mkdir -p target
(cd oracles/parquet-arrow-rs && cargo test --locked && cargo build --locked --release && cp target/release/parquet-arrow-rs ../../target/parquet-arrow-rs)

echo "==> Build blood-interop CLI binary"
blood build --dev blood_interop.main -o target/blood-interop

echo "ok: blood-interop check gate passed"
