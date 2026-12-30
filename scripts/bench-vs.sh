#!/bin/sh
# Fair, apples-to-apples Blood vs External (Go / Rust / C) head-to-head benchmark runner.
# Zero Python; native CPU tuning on every language; verified 100% output checksum parity.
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

FIX_DIR="$ROOT/target/bench-fixtures"
RAW_DIR="$ROOT/target/bench-raw"
mkdir -p "$FIX_DIR" "$RAW_DIR" "$ROOT/benchmarks" "$ROOT/target"

GO_PID=""
TONIC_PID=""
cleanup() {
    if [ -n "$GO_PID" ]; then kill "$GO_PID" 2>/dev/null || true; wait "$GO_PID" 2>/dev/null || true; fi
    if [ -n "$TONIC_PID" ]; then kill "$TONIC_PID" 2>/dev/null || true; wait "$TONIC_PID" 2>/dev/null || true; fi
}
trap cleanup EXIT INT TERM

if [ "${SKIP_BUILD:-0}" != "1" ]; then
    echo "==> Building all engines with native CPU tuning"
    BLOOD_CPU="${BLOOD_CPU:-native}" blood build --release --opt 3 blood_interop.main -o target/blood-interop
    (cd oracles/grpc-go && GOAMD64=v3 go build -o ../../target/grpc-go-oracle .)
    (cd oracles/commonmark-go && GOAMD64=v3 go build -o ../../target/commonmark-oracle .)
    (cd oracles/toml-test-go && GOAMD64=v3 go build -o ../../target/toml-test-oracle .)
    (cd oracles/json-suite-go && GOAMD64=v3 go build -o ../../target/json-suite-oracle .)
    (cd oracles/compress-rs && RUSTFLAGS="-C target-cpu=native" cargo build --locked --release && cp target/release/compress-rs ../../target/compress-rs)
    (cd oracles/parquet-arrow-rs && RUSTFLAGS="-C target-cpu=native" cargo build --locked --release && cp target/release/parquet-arrow-rs ../../target/parquet-arrow-rs)
    (cd oracles/grpc-tonic-rs && RUSTFLAGS="-C target-cpu=native" cargo build --locked --release && cp target/release/grpc-tonic-rs ../../target/grpc-tonic-rs)
fi

PIN_CPU=""
PIN_SRV=""
if command -v taskset >/dev/null 2>&1; then
    PIN_CPU="taskset -c 2"
    PIN_SRV="taskset -c 3"
fi

echo "==> Generating deterministic shared fixtures in $FIX_DIR"
./target/blood-interop bench-fixtures --bench-dir "$FIX_DIR"

echo "==> Running Blood pure-native benchmarks (9 local workloads)"
$PIN_CPU ./target/blood-interop bench-blood \
    --bench-dir "$FIX_DIR" \
    --cm-spec-json "$ROOT/oracles/commonmark-go/spec.json" \
    > "$RAW_DIR/blood-local.json"

echo "==> Running C/Rust compression + serde_json benchmarks"
$PIN_CPU ./target/compress-rs --bench "$FIX_DIR/payload-64k.bin" "$FIX_DIR/payload-8k.json" \
    > "$RAW_DIR/compress-rs.json"

echo "==> Running Rust Apache parquet-rs + arrow-rs benchmarks"
$PIN_CPU ./target/parquet-arrow-rs --bench > "$RAW_DIR/parquet-arrow-rs.json"

echo "==> Running Go goldmark CommonMark 0.31.2 (652 examples) benchmark"
$PIN_CPU ./target/commonmark-oracle --bench > "$RAW_DIR/commonmark-go.json"

echo "==> Running Go BurntSushi/toml benchmark"
$PIN_CPU ./target/toml-test-oracle --bench "$FIX_DIR/payload-3k.toml" > "$RAW_DIR/toml-go.json"

echo "==> Running Go encoding/json benchmark"
$PIN_CPU ./target/json-suite-oracle --bench "$FIX_DIR/payload-8k.json" > "$RAW_DIR/json-go.json"

echo "==> Running gRPC h2c 1,000-RPC unary client benchmarks against pinned grpc-go server"
GO_READY="$RAW_DIR/grpc-go.ready"
rm -f "$GO_READY"
$PIN_SRV ./target/grpc-go-oracle --addr 127.0.0.1:0 > "$GO_READY" 2>/dev/null &
GO_PID=$!
GO_PORT=""
i=0
while [ "$i" -lt 100 ]; do
    if [ -s "$GO_READY" ]; then
        GO_PORT=$(awk 'NR==1 && $1=="READY" { print $2 }' "$GO_READY")
        if [ -n "$GO_PORT" ]; then break; fi
    fi
    sleep 0.02
    i=$((i + 1))
done
if [ -z "$GO_PORT" ]; then
    echo "error: grpc-go-oracle did not become READY" >&2
    exit 2
fi
$PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$GO_PORT" \
    --bench-workload grpc-unary-1000-vs-go \
    --bench-note "1000 seq 256B unary Echo RPCs vs grpc-go server" \
    > "$RAW_DIR/grpc-go-client-vs-go.json"
$PIN_CPU ./target/blood-interop bench-grpc-blood --grpc-target "127.0.0.1:$GO_PORT" \
    --bench-workload grpc-unary-1000-vs-go \
    > "$RAW_DIR/grpc-blood-client-vs-go.json"
kill "$GO_PID" 2>/dev/null || true
wait "$GO_PID" 2>/dev/null || true
GO_PID=""

echo "==> Running gRPC h2c 1,000-RPC unary client benchmarks against pinned Rust tonic server"
TONIC_READY="$RAW_DIR/grpc-tonic.ready"
rm -f "$TONIC_READY"
$PIN_SRV ./target/grpc-tonic-rs --addr 127.0.0.1:0 > "$TONIC_READY" 2>/dev/null &
TONIC_PID=$!
TONIC_PORT=""
i=0
while [ "$i" -lt 100 ]; do
    if [ -s "$TONIC_READY" ]; then
        TONIC_PORT=$(awk 'NR==1 && $1=="READY" { print $2 }' "$TONIC_READY")
        if [ -n "$TONIC_PORT" ]; then break; fi
    fi
    sleep 0.02
    i=$((i + 1))
done
if [ -z "$TONIC_PORT" ]; then
    echo "error: grpc-tonic-rs did not become READY" >&2
    exit 2
fi
$PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$TONIC_PORT" \
    --bench-workload grpc-unary-1000-vs-tonic \
    --bench-note "1000 seq 256B unary Echo RPCs vs Rust tonic server" \
    > "$RAW_DIR/grpc-go-client-vs-tonic.json"
$PIN_CPU ./target/blood-interop bench-grpc-blood --grpc-target "127.0.0.1:$TONIC_PORT" \
    --bench-workload grpc-unary-1000-vs-tonic \
    > "$RAW_DIR/grpc-blood-client-vs-tonic.json"
kill "$TONIC_PID" 2>/dev/null || true
wait "$TONIC_PID" 2>/dev/null || true
TONIC_PID=""

CPU_MODEL=$(awk -F': ' '/model name/ { print $2; exit }' /proc/cpuinfo 2>/dev/null || uname -m)
CORES=$(nproc 2>/dev/null || echo 1)
HOST_INFO="$CPU_MODEL ($CORES vCPU, $(uname -s) $(uname -r))"

INPUTS="$RAW_DIR/blood-local.json,$RAW_DIR/compress-rs.json,$RAW_DIR/parquet-arrow-rs.json,$RAW_DIR/commonmark-go.json,$RAW_DIR/toml-go.json,$RAW_DIR/json-go.json,$RAW_DIR/grpc-go-client-vs-go.json,$RAW_DIR/grpc-blood-client-vs-go.json,$RAW_DIR/grpc-go-client-vs-tonic.json,$RAW_DIR/grpc-blood-client-vs-tonic.json"

echo "==> Verifying 100% checksum parity & rendering benchmarks/BENCHMARK_REPORT.md + benchmarks/results.json"
./target/blood-interop bench-report \
    --bench-inputs "$INPUTS" \
    --bench-md "$ROOT/benchmarks/BENCHMARK_REPORT.md" \
    --bench-json "$ROOT/benchmarks/results.json" \
    --host-info "$HOST_INFO"
