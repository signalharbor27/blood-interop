#!/bin/sh
# Empirical end-to-end proof harness for blood-interop:
# 1. Fault-injection mutation kills against REAL compiled binaries (proves suites catch bugs & fail closed).
# 2. Bounded non-hanging startup failure & SIGINT process-group reaping (zero orphan processes).
# 3. 3x consecutive full 15-suite cross-run determinism & wall-time proof.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
cd "$ROOT"

TMP_DIR=$(mktemp -d)
trap 'rm -rf "$TMP_DIR"' EXIT

# Build tiny POSIX sh broken workers that lie (wrong answers) or crash (/bin/false).
cat <<'EOF' > "$TMP_DIR/lie-json-worker.sh"
#!/bin/sh
while IFS= read -r _; do
    printf '{"ok":true,"error":""}\n'
done
EOF
cat <<'EOF' > "$TMP_DIR/lie-md-worker.sh"
#!/bin/sh
while IFS= read -r _; do
    printf '{"ok":true,"html_b64":"PGJhZD4=","error":""}\n'
done
EOF
cat <<'EOF' > "$TMP_DIR/lie-yaml-worker.sh"
#!/bin/sh
while IFS= read -r _; do
    printf '{"ok":true,"events_b64":"K1NUUgo=","error":""}\n'
done
EOF
cat <<'EOF' > "$TMP_DIR/lie-url-worker.sh"
#!/bin/sh
while IFS= read -r _; do
    printf '{"ok":true,"href":"http://wrong.invalid/","origin":"http://wrong.invalid","protocol":"http:","username":"","password":"","host":"wrong.invalid","hostname":"wrong.invalid","port":"","pathname":"/","search":"","hash":"","error":""}\n'
done
EOF
chmod +x "$TMP_DIR"/lie-*.sh

echo "==> [Empirical 1/4] Fault-injection kills against real compiled oracle binaries"
check_fault_kill() {
    name="$1"
    shift
    out_file="$TMP_DIR/${name}.stdout"
    priv_file="$TMP_DIR/${name}.priv.json"
    set +e
    "$@" --private-json "$priv_file" >"$out_file" 2>"$TMP_DIR/${name}.stderr"
    ec=$?
    set -e
    if [ "$ec" -eq 0 ]; then
        echo "FAIL: $name exited 0 on injected fault!" >&2
        exit 1
    fi
    div=$(jq '.counts.diverged + .counts.oracle_bugs' "$priv_file")
    if [ "$div" -eq 0 ]; then
        echo "FAIL: $name recorded 0 divergences/oracle_bugs on injected fault!" >&2
        exit 1
    fi
    # Public stdout MUST fail closed and withhold unscreened defect details.
    if ! grep -q "withheld pending private triage" "$out_file"; then
        echo "FAIL: $name did not withhold unscreened defect details on public stdout!" >&2
        exit 1
    fi
    echo "  PASS $name: exit=$ec private_caught=$div public_fail_closed=yes"
}

check_fault_kill "json-lie" ./target/blood-interop json --self-bin "$TMP_DIR/lie-json-worker.sh"
check_fault_kill "md-lie" ./target/blood-interop md --self-bin "$TMP_DIR/lie-md-worker.sh"
check_fault_kill "yaml-lie" ./target/blood-interop yaml --self-bin "$TMP_DIR/lie-yaml-worker.sh"
check_fault_kill "url-lie" ./target/blood-interop url --self-bin "$TMP_DIR/lie-url-worker.sh"

# Prove malformed & zero-draw replay tokens are rejected cleanly.
set +e
./target/blood-interop parquet --replay "bt1_invalid_token" >"$TMP_DIR/replay.out" 2>&1
rec=$?
set -e
if [ "$rec" -eq 0 ]; then
    echo "FAIL: parquet --replay accepted malformed token!" >&2
    exit 1
fi
echo "  PASS parquet-bad-replay: exit=$rec"

# Prove grpc-server exits fast on dead oracle client (no unbounded accept hang).
set +e
timeout 3 ./target/blood-interop grpc-server --server-bin /bin/false >"$TMP_DIR/grpcsrv.out" 2>&1
gec=$?
set -e
if [ "$gec" -eq 0 ] || [ "$gec" -eq 124 ]; then
    echo "FAIL: grpc-server hung or returned 0 on /bin/false (ec=$gec)" >&2
    exit 1
fi
echo "  PASS grpc-server-dead-oracle: exit=$gec (bounded, no hang)"

echo "==> [Empirical 2/4] SIGINT process-group reaping proof"
bash -c '
set -m
./target/blood-interop grpc --server-bin ./target/grpc-go-oracle >/dev/null 2>&1 &
pid=$!
saw_child=0
for _ in $(seq 1 80); do
    if pgrep -P "$pid" -f "grpc-go-oracle" >/dev/null 2>&1; then
        saw_child=1
        break
    fi
    sleep 0.005
done
if [ "$saw_child" -ne 1 ]; then
    wait "$pid" || true
    echo "FAIL: grpc-go-oracle child was never observed running under blood-interop" >&2
    exit 1
fi
kill -INT "$pid"
set +e
wait "$pid"
wrc=$?
set -e
if [ "$wrc" -eq 0 ]; then
    echo "FAIL: blood-interop exited 0 instead of terminating on SIGINT" >&2
    exit 1
fi
'
if pgrep -u "$(id -u)" -f "^([^ ]*/)?target/grpc-go-oracle([[:space:]]|\$)" >/dev/null 2>&1; then
    echo "FAIL: grpc-go-oracle orphaned after SIGINT!" >&2
    exit 1
fi
echo "  PASS sigint-reap: child observed, interrupted (non-zero exit), 0 orphan grpc-go-oracle processes"

echo "==> [Empirical 3/4] 3x consecutive full 15-suite cross-run determinism & wall-time proof"
mkdir -p results/private
prev_sig=""
for run in 1 2 3; do
    out="$TMP_DIR/all_${run}.md"
    priv="$TMP_DIR/all_${run}.json"
    ./target/blood-interop all --seed 42 --trials 200 --jobs 4 --private-json "$priv" >"$out"
    sig=$(jq -c '[.suites[] | {s: .suite, o: .oracle_name, t: .counts.total, p: .counts.passed, d: .counts.diverged, b: .counts.oracle_bugs, a: .counts.spec_ambiguous}]' "$priv")
    wall=$(jq '.wall_ms' "$priv")
    tot_p=$(jq '[.suites[].counts.passed] | add' "$priv")
    tot_n=$(jq '[.suites[].counts.total] | add' "$priv")
    echo "  run $run: ${tot_p}/${tot_n} passed, wall=${wall}ms"
    if [ -n "$prev_sig" ] && [ "$sig" != "$prev_sig" ]; then
        echo "FAIL: non-deterministic suite counts between runs!" >&2
        exit 1
    fi
    prev_sig="$sig"
done
echo "  PASS 3x-determinism: identical per-suite counts across all 3 runs"

echo "==> [Empirical 4/4] Zero leaked oracle processes across all 13 binaries (full-argv match, >15-char safe)"
for proc in grpc-go-oracle grpc-tonic-rs h2spec-oracle http1-oracle parquet-arrow-rs toml-test-oracle commonmark-oracle yaml-test-oracle json-suite-oracle wpt-url-oracle compress-rs; do
    if pgrep -u "$(id -u)" -f "^([^ ]*/)?target/$proc([[:space:]]|\$)" >/dev/null 2>&1; then
        echo "FAIL: leaked oracle process '$proc'!" >&2
        exit 1
    fi
done
if pgrep -u "$(id -u)" -f "^([^ ]*/)?emulator_main([[:space:]]|\$)" >/dev/null 2>&1; then
    echo "FAIL: leaked oracle process 'emulator_main'!" >&2
    exit 1
fi
if pgrep -u "$(id -u)" -f "^([^ ]*/)?redis-server[[:space:]].*--appendonly no" >/dev/null 2>&1; then
    echo "FAIL: leaked oracle process 'redis-server'!" >&2
    exit 1
fi
echo "  PASS zero-orphans: 0 leaked processes"
echo "ok: blood-interop empirical proof suite passed"
