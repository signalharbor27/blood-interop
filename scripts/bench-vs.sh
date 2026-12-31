#!/bin/sh
# Fair, apples-to-apples Blood vs External (Go / Rust / C) head-to-head benchmark runner.
# Supports `ONLY=json,yaml,parquet,grpc,...` filtering, auto-merges all emitted JSON rows,
# measures native binary footprint & cold-start, and enforces 100% checksum parity.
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

if ! command -v taskset >/dev/null 2>&1; then
    echo "error: taskset is required for CPU-pinned benchmarks (install util-linux)" >&2
    exit 2
fi
SINGLE_CPU="${BENCH_CPU:-2}"
SRV_CPU="${BENCH_SRV_CPU:-3}"
PAR8_CPUS="${BENCH_PAR8_CPUS:-0-7}"
PIN_CPU="taskset -c $SINGLE_CPU"
PIN_SRV="taskset -c $SRV_CPU"
PIN_PAR8="taskset -c $PAR8_CPUS"

ONLY="${ONLY:-}"
want() {
    [ -z "$ONLY" ] && return 0
    case ",$ONLY," in
        *,"$1",*) return 0 ;;
        *) return 1 ;;
    esac
}

FIX_DIR="$ROOT/target/bench-fixtures"
RAW_DIR="$ROOT/target/bench-raw"
rm -rf "$RAW_DIR"
mkdir -p "$FIX_DIR" "$RAW_DIR" "$ROOT/benchmarks" "$ROOT/target"

SRV_PID=""
cleanup() {
    if [ -n "$SRV_PID" ]; then kill "$SRV_PID" 2>/dev/null || true; wait "$SRV_PID" 2>/dev/null || true; fi
}
trap cleanup EXIT INT TERM

BENCH_BUILD_STAMP="$ROOT/target/.bench-native-built"
BENCH_STAMP_HEADER='# BLOOD_CPU=native GOAMD64=v3 RUSTFLAGS=-C target-cpu=native CFLAGS=-O3 -march=native'
GO_BENCH_BINS="grpc-go-oracle commonmark-oracle toml-test-oracle json-suite-oracle yaml-test-oracle wpt-url-oracle http1-oracle tls-oracle"
ALL_BENCH_BINS="target/blood-interop target/grpc-go-oracle target/commonmark-oracle target/toml-test-oracle target/json-suite-oracle target/yaml-test-oracle target/wpt-url-oracle target/http1-oracle target/tls-oracle target/compress-rs target/parquet-arrow-rs target/grpc-tonic-rs target/tls-rustls-rs target/sqlite-rs"

if [ "${SKIP_BUILD:-0}" != "1" ]; then
    BLOOD_CPU_EFF="${BLOOD_CPU:-native}"
    echo "==> Building all engines with native CPU tuning (BLOOD_CPU=$BLOOD_CPU_EFF)"
    rm -f "$BENCH_BUILD_STAMP"
    BLOOD_CPU="$BLOOD_CPU_EFF" blood build --release --opt 3 blood_interop.main -o target/blood-interop
    (cd oracles/grpc-go && GOAMD64=v3 go build -o ../../target/grpc-go-oracle .)
    (cd oracles/commonmark-go && GOAMD64=v3 go build -o ../../target/commonmark-oracle .)
    (cd oracles/toml-test-go && GOAMD64=v3 go build -o ../../target/toml-test-oracle .)
    (cd oracles/json-suite-go && GOAMD64=v3 go build -o ../../target/json-suite-oracle .)
    (cd oracles/yaml-test-go && GOAMD64=v3 go build -o ../../target/yaml-test-oracle .)
    (cd oracles/wpt-url-go && GOAMD64=v3 go build -o ../../target/wpt-url-oracle .)
    (cd oracles/http1-go && GOAMD64=v3 go build -o ../../target/http1-oracle .)
    (cd oracles/tls-go && GOAMD64=v3 go build -o ../../target/tls-oracle .)
    (cd oracles/compress-rs && RUSTFLAGS="-C target-cpu=native" cargo build --locked --release && cp target/release/compress-rs ../../target/compress-rs)
    (cd oracles/parquet-arrow-rs && RUSTFLAGS="-C target-cpu=native" cargo build --locked --release && cp target/release/parquet-arrow-rs ../../target/parquet-arrow-rs)
    (cd oracles/grpc-tonic-rs && RUSTFLAGS="-C target-cpu=native" cargo build --locked --release && cp target/release/grpc-tonic-rs ../../target/grpc-tonic-rs)
    (cd oracles/tls-rustls-rs && RUSTFLAGS="-C target-cpu=native" cargo build --locked --release && cp target/release/tls-rustls-rs ../../target/tls-rustls-rs)
    (cd oracles/sqlite-rs && CFLAGS="-O3 -march=native" RUSTFLAGS="-C target-cpu=native" cargo build --locked --release && cp target/release/sqlite-rs ../../target/sqlite-rs)
    if [ "$BLOOD_CPU_EFF" = "native" ]; then
        {
            printf '%s\n' "$BENCH_STAMP_HEADER"
            sha256sum $ALL_BENCH_BINS
        } > "$BENCH_BUILD_STAMP"
    fi
else
    if [ ! -f "$BENCH_BUILD_STAMP" ]; then
        echo "error: SKIP_BUILD=1 requires native-tuned binaries built by bench-vs.sh (missing $BENCH_BUILD_STAMP; rerun without SKIP_BUILD=1)" >&2
        exit 2
    fi
    if [ "${BLOOD_CPU:-native}" != "native" ]; then
        echo "error: SKIP_BUILD=1 requires BLOOD_CPU=native (got '${BLOOD_CPU}')" >&2
        exit 2
    fi
    STAMP_HDR=$(head -n 1 "$BENCH_BUILD_STAMP")
    if [ "$STAMP_HDR" != "$BENCH_STAMP_HEADER" ]; then
        echo "error: SKIP_BUILD=1 build stamp header mismatch (got '$STAMP_HDR', want '$BENCH_STAMP_HEADER'; rerun without SKIP_BUILD=1)" >&2
        exit 2
    fi
    WANT_BINS=$(printf '%s\n' $ALL_BENCH_BINS | LC_ALL=C sort)
    HAVE_BINS=$(grep -v '^#' "$BENCH_BUILD_STAMP" | awk '{print $2}' | LC_ALL=C sort)
    if [ "$HAVE_BINS" != "$WANT_BINS" ]; then
        echo "error: SKIP_BUILD=1 build stamp binary list does not match current benchmark targets (rerun without SKIP_BUILD=1)" >&2
        exit 2
    fi
    if ! grep -v '^#' "$BENCH_BUILD_STAMP" | sha256sum -c --status -; then
        echo "error: SKIP_BUILD=1 binary checksum mismatch against $BENCH_BUILD_STAMP (rerun without SKIP_BUILD=1)" >&2
        exit 2
    fi
    for b in $GO_BENCH_BINS; do
        if ! go version -m "$ROOT/target/$b" | grep -q 'GOAMD64=v3'; then
            echo "error: SKIP_BUILD=1 target/$b was not built with GOAMD64=v3 (rerun without SKIP_BUILD=1)" >&2
            exit 2
        fi
    done
fi

echo "==> Generating deterministic shared fixtures in $FIX_DIR"
./target/blood-interop bench-fixtures --bench-dir "$FIX_DIR"

echo "==> Running Blood pure-native + awslc benchmarks (single-core)"
BLOOD_SINGLE_ONLY=""
for w in compress zstd lz4 gzip xz json toml yaml url md parquet arrow crypto bsqlite; do
    if want "$w"; then
        if [ -z "$BLOOD_SINGLE_ONLY" ]; then BLOOD_SINGLE_ONLY="$w"; else BLOOD_SINGLE_ONLY="$BLOOD_SINGLE_ONLY,$w"; fi
    fi
done
if [ -n "$BLOOD_SINGLE_ONLY" ]; then
    $PIN_CPU ./target/blood-interop bench-blood \
        --bench-dir "$FIX_DIR" \
        --cm-spec-json "$ROOT/oracles/commonmark-go/spec.json" \
        --only "$BLOOD_SINGLE_ONLY" \
        > "$RAW_DIR/blood-local.json"
fi

if want par8; then
    echo "==> Running Blood 8-core std.tasks.par_map benchmarks"
    $PIN_PAR8 ./target/blood-interop bench-blood \
        --bench-dir "$FIX_DIR" \
        --cm-spec-json "$ROOT/oracles/commonmark-go/spec.json" \
        --only par8 \
        > "$RAW_DIR/blood-par8.json"
fi

if want compress || want zstd || want lz4 || want gzip || want xz || want json; then
    echo "==> Running C/Rust compression (libzstd/liblz4/zlib-rs/liblzma) + serde_json (single-core, pinned)"
    $PIN_CPU ./target/compress-rs --bench-single "$FIX_DIR/payload-64k.bin" "$FIX_DIR/payload-8k.json" \
        > "$RAW_DIR/compress-rs-single.json"
fi

RS_PARSERS_ONLY=""
for w in json toml yaml url md; do
    if want "$w"; then
        if [ -z "$RS_PARSERS_ONLY" ]; then RS_PARSERS_ONLY="$w"; else RS_PARSERS_ONLY="$RS_PARSERS_ONLY,$w"; fi
    fi
done
if [ -n "$RS_PARSERS_ONLY" ]; then
    echo "==> Running SOTA Rust parsers (sonic-rs, toml, yaml-rust2, Servo url, comrak, pinned)"
    $PIN_CPU ./target/compress-rs --bench-parsers "$FIX_DIR" "$ROOT/oracles/commonmark-go/spec.json" "$RS_PARSERS_ONLY" \
        > "$RAW_DIR/rust-parsers-single.json"
fi

if want par8; then
    echo "==> Running C/Rust 8-core parallel benchmarks (pinned $PAR8_CPUS)"
    $PIN_PAR8 ./target/compress-rs --bench-par8 "$FIX_DIR/payload-64k.bin" "$FIX_DIR/payload-8k.json" \
        > "$RAW_DIR/compress-rs-par8.json"
fi

if want parquet || want arrow; then
    echo "==> Running Rust Apache parquet-rs (write+scan & 64k pruning) + arrow-rs benchmarks"
    $PIN_CPU ./target/parquet-arrow-rs --bench "$FIX_DIR/analytics-64k.parquet" \
        > "$RAW_DIR/parquet-arrow-rs.json"
fi

if want md; then
    echo "==> Running Go goldmark CommonMark 0.31.2 (652 examples) benchmark"
    $PIN_CPU ./target/commonmark-oracle --bench > "$RAW_DIR/commonmark-go.json"
fi

if want toml; then
    echo "==> Running Go BurntSushi/toml benchmark"
    $PIN_CPU ./target/toml-test-oracle --bench "$FIX_DIR/payload-3k.toml" > "$RAW_DIR/toml-go.json"
fi

if want yaml; then
    echo "==> Running Go gopkg.in/yaml.v3 benchmark"
    $PIN_CPU ./target/yaml-test-oracle --bench "$FIX_DIR/payload-4k.yaml" > "$RAW_DIR/yaml-go.json"
fi

if want json; then
    echo "==> Running Go encoding/json (DOM & typed, single-core pinned)"
    $PIN_CPU ./target/json-suite-oracle --bench "$FIX_DIR/payload-8k.json" --bench-mode single > "$RAW_DIR/json-go-single.json"
fi

if want par8; then
    echo "==> Running Go encoding/json 8-worker persistent pool benchmark (pinned $PAR8_CPUS)"
    $PIN_PAR8 ./target/json-suite-oracle --bench "$FIX_DIR/payload-8k.json" --bench-mode par8 > "$RAW_DIR/json-go-par8.json"
fi

if want url; then
    echo "==> Running Go net/url 256-URL corpus benchmark"
    $PIN_CPU ./target/wpt-url-oracle --bench "$FIX_DIR/urls-256.txt" > "$RAW_DIR/url-go.json"
fi

if want crypto; then
    echo "==> Running Go stdlib & Rust aws-lc-rs/argon2 crypto benchmarks (single-core pinned)"
    $PIN_CPU ./target/tls-oracle --bench-crypto --bench-dir "$FIX_DIR" > "$RAW_DIR/crypto-go.json"
    $PIN_CPU ./target/tls-rustls-rs --bench-crypto --bench-dir "$FIX_DIR" > "$RAW_DIR/crypto-rust.json"
fi

if want bsqlite; then
    echo "==> Running C libsqlite3 benchmarks (single-core pinned)"
    $PIN_CPU ./target/sqlite-rs --bench > "$RAW_DIR/sqlite-c.json"
fi

SRV_PORT=""
start_server() {
    ready_file="$1"
    shift
    rm -f "$ready_file"
    $PIN_SRV "$@" > "$ready_file" 2>/dev/null &
    SRV_PID=$!
    SRV_PORT=""
    i=0
    while [ "$i" -lt 100 ]; do
        if [ -s "$ready_file" ]; then
            SRV_PORT=$(awk 'NR==1 && $1=="READY" { print $2 }' "$ready_file")
            if [ -n "$SRV_PORT" ]; then break; fi
        fi
        sleep 0.02
        i=$((i + 1))
    done
    if [ -z "$SRV_PORT" ]; then
        echo "error: server did not emit READY ($*)" >&2
        stop_server
        exit 2
    fi
}

stop_server() {
    if [ -n "$SRV_PID" ]; then
        kill "$SRV_PID" 2>/dev/null || true
        wait "$SRV_PID" 2>/dev/null || true
        SRV_PID=""
    fi
}

if want grpc; then
    echo "==> Running gRPC h2c shootout (clean typed servers, zero inspection middleware)"
    start_server "$RAW_DIR/grpc-go.ready" ./target/grpc-go-oracle --bench-serve --addr 127.0.0.1:0
    GO_PORT="$SRV_PORT"
    $PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$GO_PORT" \
        --bench-workload grpc-unary-1000-vs-go \
        --bench-note "1000 seq 256B unary Echo RPCs vs clean typed grpc-go server" \
        > "$RAW_DIR/grpc-go-client-vs-go.json"
    $PIN_CPU ./target/blood-interop bench-grpc-blood --grpc-target "127.0.0.1:$GO_PORT" \
        --bench-workload grpc-unary-1000-vs-go \
        > "$RAW_DIR/grpc-blood-client-vs-go.json"
    # 3-way server shootout: Go server leg (sequential + 16-stream H2 mux)
    $PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$GO_PORT" \
        --bench-workload grpc-server-unary-1000 \
        --bench-engine go-grpc-go-server --bench-lang "Go (grpc-go server)" \
        --bench-note "1000 seq 256B Echo RPCs served by clean typed grpc-go" \
        > "$RAW_DIR/grpc-srv-go-seq.json"
    $PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$GO_PORT" \
        --bench-workload grpc-server-mux-16x100 --bench-mux-streams 16 \
        --bench-engine go-grpc-go-server --bench-lang "Go (grpc-go server)" \
        --bench-note "16 concurrent H2 streams x 100 RPCs served by clean typed grpc-go" \
        > "$RAW_DIR/grpc-srv-go-mux.json"
    stop_server

    start_server "$RAW_DIR/grpc-tonic.ready" ./target/grpc-tonic-rs --bench-serve --addr 127.0.0.1:0
    TONIC_PORT="$SRV_PORT"
    $PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$TONIC_PORT" \
        --bench-workload grpc-unary-1000-vs-tonic \
        --bench-note "1000 seq 256B unary Echo RPCs vs clean Rust tonic server" \
        > "$RAW_DIR/grpc-go-client-vs-tonic.json"
    $PIN_CPU ./target/blood-interop bench-grpc-blood --grpc-target "127.0.0.1:$TONIC_PORT" \
        --bench-workload grpc-unary-1000-vs-tonic \
        > "$RAW_DIR/grpc-blood-client-vs-tonic.json"
    # 3-way server shootout: Rust tonic server leg (sequential + 16-stream H2 mux)
    $PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$TONIC_PORT" \
        --bench-workload grpc-server-unary-1000 \
        --bench-engine rust-tonic-0.14-server --bench-lang "Rust (tonic server)" \
        --bench-note "1000 seq 256B Echo RPCs served by clean Rust tonic" \
        > "$RAW_DIR/grpc-srv-tonic-seq.json"
    $PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$TONIC_PORT" \
        --bench-workload grpc-server-mux-16x100 --bench-mux-streams 16 \
        --bench-engine rust-tonic-0.14-server --bench-lang "Rust (tonic server)" \
        --bench-note "16 concurrent H2 streams x 100 RPCs served by clean Rust tonic" \
        > "$RAW_DIR/grpc-srv-tonic-mux.json"
    stop_server

    echo "==> Running 3-way gRPC server shootout: Blood ServerConnection (sequential + 16-stream H2 mux)"
    start_server "$RAW_DIR/grpc-blood.ready" ./target/blood-interop grpc-serve-bench --trials 2
    BLOOD_PORT="$SRV_PORT"
    $PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$BLOOD_PORT" \
        --bench-workload grpc-server-unary-1000 \
        --bench-engine blood-grpc-server --bench-lang "Blood (pure)" \
        --bench-note "1000 seq 256B Echo RPCs served by Blood ServerConnection" \
        > "$RAW_DIR/grpc-srv-blood-seq.json"
    $PIN_CPU ./target/grpc-go-oracle --bench-client --target "127.0.0.1:$BLOOD_PORT" \
        --bench-workload grpc-server-mux-16x100 --bench-mux-streams 16 \
        --bench-engine blood-grpc-server --bench-lang "Blood (pure)" \
        --bench-note "16 concurrent H2 streams x 100 RPCs served by Blood ServerConnection" \
        > "$RAW_DIR/grpc-srv-blood-mux.json"
    stop_server
fi

if want http1; then
    echo "==> Running 3-way HTTP/1.1 keep-alive server shootout (8 conns x 500 GET /bench = 4,000 reqs)"
    start_server "$RAW_DIR/http1-blood.ready" ./target/blood-interop http1-serve-bench
    H1_BLOOD_PORT="$SRV_PORT"
    $PIN_CPU ./target/http1-oracle --bench-client --target "127.0.0.1:$H1_BLOOD_PORT" \
        --engine blood-pkg-http-server --lang "Blood (pure)" \
        --note "8 keep-alive conns x 500 GET /bench (256B) served by Blood BoundServer" \
        > "$RAW_DIR/http1-srv-blood.json"
    stop_server

    start_server "$RAW_DIR/http1-go.ready" ./target/http1-oracle --serve --addr 127.0.0.1:0
    H1_GO_PORT="$SRV_PORT"
    $PIN_CPU ./target/http1-oracle --bench-client --target "127.0.0.1:$H1_GO_PORT" \
        --engine go-net-http-server --lang "Go (net/http)" \
        --note "8 keep-alive conns x 500 GET /bench (256B) served by Go net/http" \
        > "$RAW_DIR/http1-srv-go.json"
    stop_server

    start_server "$RAW_DIR/http1-rust.ready" ./target/grpc-tonic-rs --http1-serve --addr 127.0.0.1:0
    H1_RUST_PORT="$SRV_PORT"
    $PIN_CPU ./target/http1-oracle --bench-client --target "127.0.0.1:$H1_RUST_PORT" \
        --engine rust-hyper-1.13-server --lang "Rust (hyper 1.13)" \
        --note "8 keep-alive conns x 500 GET /bench (256B) served by Rust hyper" \
        > "$RAW_DIR/http1-srv-rust.json"
    stop_server
fi

if want tls; then
    echo "==> Running live TLS 1.3 client & server shootouts (100 x 16KiB warm loopback echo)"
    TLS_PKI="$FIX_DIR/tls-pki"
    rm -rf "$TLS_PKI"
    ./target/tls-oracle --dump-fixtures "$TLS_PKI"

    # Client shootout: Blood (pure), Blood (tls.awslc), Go (crypto/tls), Rust (rustls 0.23) vs Go server
    start_server "$RAW_DIR/tls-go.ready" ./target/tls-oracle --server --addr 127.0.0.1:0 --fixtures "$TLS_PKI"
    TLS_GO_PORT="$SRV_PORT"
    $PIN_CPU ./target/blood-interop bench-tls-blood --tls-target "127.0.0.1:$TLS_GO_PORT" \
        --tls-fixtures "$TLS_PKI" --bench-workload tls13-echo-100x16k \
        > "$RAW_DIR/tls-client-blood-pure.json"
    $PIN_CPU ./target/blood-interop bench-tls-blood --tls-awslc --tls-target "127.0.0.1:$TLS_GO_PORT" \
        --tls-fixtures "$TLS_PKI" --bench-workload tls13-echo-100x16k \
        > "$RAW_DIR/tls-client-blood-awslc.json"
    $PIN_CPU ./target/tls-oracle --bench-tls --target "127.0.0.1:$TLS_GO_PORT" \
        --ca "$TLS_PKI/ca.pem" --workload tls13-echo-100x16k \
        > "$RAW_DIR/tls-client-go.json"
    $PIN_CPU ./target/tls-rustls-rs --bench-tls --target "127.0.0.1:$TLS_GO_PORT" \
        --ca "$TLS_PKI/ca.pem" --workload tls13-echo-100x16k \
        > "$RAW_DIR/tls-client-rust.json"
    # Server shootout: Go server leg
    $PIN_CPU ./target/tls-oracle --bench-tls --target "127.0.0.1:$TLS_GO_PORT" \
        --ca "$TLS_PKI/ca.pem" --workload tls13-server-echo-100x16k \
        --engine go-crypto-tls-server --lang "Go (crypto/tls server)" \
        > "$RAW_DIR/tls-srv-go.json"
    stop_server

    # Server shootout: Rust rustls server leg
    start_server "$RAW_DIR/tls-rust.ready" ./target/tls-rustls-rs --server --addr 127.0.0.1:0 --fixtures "$TLS_PKI"
    TLS_RS_PORT="$SRV_PORT"
    $PIN_CPU ./target/tls-oracle --bench-tls --target "127.0.0.1:$TLS_RS_PORT" \
        --ca "$TLS_PKI/ca.pem" --workload tls13-server-echo-100x16k \
        --engine rust-rustls-0.23-server --lang "Rust (rustls 0.23 server)" \
        > "$RAW_DIR/tls-srv-rust.json"
    stop_server

    # Server shootout: Blood pure (tls.Unaudited) server leg
    start_server "$RAW_DIR/tls-blood-pure.ready" ./target/blood-interop tls-serve-bench --tls-fixtures "$TLS_PKI" --trials 2
    TLS_BP_PORT="$SRV_PORT"
    $PIN_CPU ./target/tls-oracle --bench-tls --target "127.0.0.1:$TLS_BP_PORT" \
        --ca "$TLS_PKI/ca.pem" --workload tls13-server-echo-100x16k \
        --engine blood-tls-pure-server --lang "Blood (pure)" \
        > "$RAW_DIR/tls-srv-blood-pure.json"
    stop_server

    # Server shootout: Blood AWS-LC (tls.awslc.Live) server leg
    start_server "$RAW_DIR/tls-blood-awslc.ready" ./target/blood-interop tls-serve-bench --tls-awslc --tls-fixtures "$TLS_PKI" --trials 2
    TLS_BA_PORT="$SRV_PORT"
    $PIN_CPU ./target/tls-oracle --bench-tls --target "127.0.0.1:$TLS_BA_PORT" \
        --ca "$TLS_PKI/ca.pem" --workload tls13-server-echo-100x16k \
        --engine blood-tls-awslc-server --lang "Blood (tls.awslc)" \
        > "$RAW_DIR/tls-srv-blood-awslc.json"
    stop_server
fi

echo "==> Measuring native binary sizes & cold-start latency"
$PIN_CPU ./target/blood-interop bench-footprint > "$RAW_DIR/footprints.meta"

# Auto-discover every *.json emitted into $RAW_DIR (no hardcoded input list to maintain).
INPUTS=""
for f in $(find "$RAW_DIR" -maxdepth 1 -name '*.json' | sort); do
    if [ -z "$INPUTS" ]; then
        INPUTS="$f"
    else
        INPUTS="$INPUTS,$f"
    fi
done

CPU_MODEL=$(awk -F': ' '/model name/ { print $2; exit }' /proc/cpuinfo 2>/dev/null || uname -m)
CORES=$(nproc 2>/dev/null || echo 1)
HOST_INFO="$CPU_MODEL ($CORES vCPU, $(uname -s) $(uname -r); pin: single=c${SINGLE_CPU}, srv=c${SRV_CPU}, par8=c${PAR8_CPUS})"

OUT_MD="$ROOT/benchmarks/BENCHMARK_REPORT.md"
OUT_JSON="$ROOT/benchmarks/results.json"
if [ -n "$ONLY" ]; then
    OUT_MD="$ROOT/target/bench-filtered.md"
    OUT_JSON="$ROOT/target/bench-filtered.json"
fi

echo "==> Verifying 100% checksum parity & rendering $OUT_MD + $OUT_JSON"
./target/blood-interop bench-report \
    --bench-inputs "$INPUTS" \
    --bench-footprint "$RAW_DIR/footprints.meta" \
    --bench-md "$OUT_MD" \
    --bench-json "$OUT_JSON" \
    --host-info "$HOST_INFO"
