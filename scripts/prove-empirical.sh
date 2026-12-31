#!/bin/sh
# Empirical end-to-end proof harness for blood-interop:
# 1. Fault-injection mutation kills against REAL compiled binaries (proves suites catch bugs & fail closed).
# 2. Bounded non-hanging startup failure & SIGINT process-group reaping (zero orphan processes).
# 3. 3x consecutive full 26-suite cross-run determinism & wall-time proof.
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
cat <<'EOF' > "$TMP_DIR/lie-x509-worker.sh"
#!/bin/sh
while IFS= read -r _; do
    printf '{"ok":true,"error":""}\n'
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
check_fault_kill "x509-lie" ./target/blood-interop x509 --self-bin "$TMP_DIR/lie-x509-worker.sh"

# Real relinked native-kit fault-injection kills (symbol leak + wrong checksum + missing kit).
CC_BIN="${BLOOD_CC:-}"
if [ -z "$CC_BIN" ]; then
    if command -v clang-18 >/dev/null 2>&1; then CC_BIN=clang-18; else CC_BIN=clang; fi
fi
cp -R target/native "$TMP_DIR/bad-native-sym"
"$CC_BIN" -O2 -fPIC -shared -I"$TMP_DIR/bad-native-sym" \
    "$TMP_DIR/bad-native-sym/c_plugin.c" "$TMP_DIR/bad-native-sym/libnf_prefixed.a" \
    -Wl,-z,nodelete -pthread -ldl -lm -o "$TMP_DIR/bad-native-sym/c_plugin.so"
check_fault_kill "native-symbol-leak" ./target/blood-interop native --native-dir "$TMP_DIR/bad-native-sym"
if ! jq -e '.cases[] | select(.id == "elf/symbol-visibility" and .outcome == "divergence")' "$TMP_DIR/native-symbol-leak.priv.json" >/dev/null; then
    echo "FAIL: native-symbol-leak did not flag elf/symbol-visibility as divergence!" >&2
    exit 1
fi
if grep -q "elf/symbol-visibility" "$TMP_DIR/native-symbol-leak.stdout"; then
    echo "FAIL: native-symbol-leak leaked failed case id on public stdout!" >&2
    exit 1
fi

cp -R target/native "$TMP_DIR/bad-native-sum"
cat <<'EOF' > "$TMP_DIR/bad_nf_checksum.c"
#include <stddef.h>
#include <stdint.h>
uint64_t nf_checksum(const uint8_t *p, size_t n) { (void)p; (void)n; return 0xdeadbeefULL; }
EOF
"$CC_BIN" -O2 -I"$TMP_DIR/bad-native-sum" \
    "$TMP_DIR/bad-native-sum/c_host.c" "$TMP_DIR/bad_nf_checksum.c" "$TMP_DIR/bad-native-sum/libnf.a" \
    -Wl,--allow-multiple-definition -pthread -ldl -lm -o "$TMP_DIR/bad-native-sum/c_host"
check_fault_kill "native-wrong-checksum" ./target/blood-interop native --native-dir "$TMP_DIR/bad-native-sum"
if ! jq -e '.cases[] | select(.id == "c/zero-copy-slice" and .outcome == "divergence")' "$TMP_DIR/native-wrong-checksum.priv.json" >/dev/null; then
    echo "FAIL: native-wrong-checksum did not flag c/zero-copy-slice as divergence!" >&2
    exit 1
fi

set +e
./target/blood-interop native --native-dir "$TMP_DIR/no-such-kit" >"$TMP_DIR/native-missing.out" 2>&1
nm_rc=$?
set -e
if [ "$nm_rc" -ne 2 ]; then
    echo "FAIL: native missing kit exited $nm_rc (expected 2)!" >&2
    exit 1
fi
echo "  PASS native-missing-kit: exit=2"

# Prove malformed & zero-draw replay tokens are rejected cleanly.
check_bad_replay() {
    name="$1"
    shift
    out_file="$TMP_DIR/${name}.out"
    priv_file="$TMP_DIR/${name}.json"
    set +e
    "$@" --private-json "$priv_file" >"$out_file" 2>&1
    rc=$?
    set -e
    if [ "$rc" -ne 2 ]; then
        echo "FAIL: $name exited $rc (expected 2) on malformed replay token!" >&2
        exit 1
    fi
    if ! jq -e '.counts.total == 1 and .counts.passed == 0 and .counts.oracle_bugs == 1 and ((.cases[0].detail // "") | contains("invalid replay token"))' "$priv_file" >/dev/null; then
        echo "FAIL: $name did not record clean invalid-replay-token rejection in $priv_file!" >&2
        exit 1
    fi
    echo "  PASS $name: exit=$rc oracle_bugs=1 reason=invalid_replay_token"
}

check_bad_replay "parquet-bad-replay" ./target/blood-interop parquet --replay "bt1_invalid_token"
check_bad_replay "bsqlite-bad-replay" ./target/blood-interop bsqlite --replay "bt1_invalid_token"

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

# Prove SIGINT on `blood-interop native` kills native-oracle and any active host child cleanly.
bash -c '
set -m
./target/blood-interop native >/dev/null 2>&1 &
pid=$!
saw_child=0
for _ in $(seq 1 120); do
    if pgrep -P "$pid" -f "native-oracle" >/dev/null 2>&1; then
        saw_child=1
        break
    fi
    sleep 0.01
done
if [ "$saw_child" -ne 1 ]; then
    wait "$pid" || true
    echo "FAIL: native-oracle child was never observed running under blood-interop native" >&2
    exit 1
fi
kill -INT "$pid"
set +e
wait "$pid"
wrc=$?
set -e
if [ "$wrc" -eq 0 ]; then
    echo "FAIL: blood-interop native exited 0 instead of terminating on SIGINT" >&2
    exit 1
fi
'
for _ in $(seq 1 50); do
    if ! pgrep -u "$(id -u)" -f "^([^ ]*/)?target/native-oracle([[:space:]]|\$)" >/dev/null 2>&1 && \
       ! pgrep -u "$(id -u)" -f "target/native/" >/dev/null 2>&1; then
        break
    fi
    sleep 0.02
done
if pgrep -u "$(id -u)" -f "^([^ ]*/)?target/native-oracle([[:space:]]|\$)" >/dev/null 2>&1 || \
   pgrep -u "$(id -u)" -f "target/native/" >/dev/null 2>&1; then
    echo "FAIL: native-oracle or native host process orphaned after SIGINT on blood-interop native!" >&2
    exit 1
fi
echo "  PASS sigint-reap-native-cli: blood-interop native interrupted cleanly, 0 orphan native-oracle or host processes"

# Prove SIGINT on a live native host with an active fork() grandchild kills both cleanly.
bash -c '
set -m
ready_file="'"$TMP_DIR"'/native_fork_ready.txt"
./target/native/c_host fork 5000 >"$ready_file" 2>/dev/null &
pid=$!
child_pid=""
for _ in $(seq 1 100); do
    if [ -s "$ready_file" ]; then
        child_pid=$(awk "/^CHILD_READY /{print \$2; exit}" "$ready_file")
        if [ -n "$child_pid" ]; then
            break
        fi
    fi
    sleep 0.01
done
if [ -z "$child_pid" ]; then
    kill -KILL "$pid" 2>/dev/null || true
    wait "$pid" || true
    echo "FAIL: native c_host fork grandchild never reached CHILD_READY" >&2
    exit 1
fi
kill -INT "$pid"
set +e
wait "$pid"
wrc=$?
set -e
if [ "$wrc" -eq 0 ]; then
    echo "FAIL: native c_host exited 0 on SIGINT" >&2
    exit 1
fi
for _ in $(seq 1 50); do
    if ! kill -0 "$child_pid" 2>/dev/null; then
        break
    fi
    sleep 0.01
done
if kill -0 "$child_pid" 2>/dev/null; then
    kill -KILL "$child_pid" 2>/dev/null || true
    echo "FAIL: native fork grandchild $child_pid survived SIGINT!" >&2
    exit 1
fi
'
echo "  PASS sigint-reap-native-fork: live c_host and fork grandchild both reaped cleanly"

snapshot_pids() {
    out_file="$1"
    shift
    set +e
    raw=$(pgrep "$@" 2>/dev/null)
    rc=$?
    set -e
    if [ "$rc" -eq 0 ]; then
        printf '%s\n' "$raw" | LC_ALL=C sort -u >"$out_file"
    elif [ "$rc" -eq 1 ]; then
        : >"$out_file"
    else
        echo "FAIL: pgrep failed with exit $rc (args: $*)" >&2
        exit 1
    fi
}

echo "==> [Empirical 3/4] 3x consecutive full 26-suite cross-run determinism & wall-time proof"
mkdir -p results/private
PRE_EMUL_FILE="$TMP_DIR/pre_emul.pids"
PRE_REDIS_FILE="$TMP_DIR/pre_redis.pids"
snapshot_pids "$PRE_EMUL_FILE" -u "$(id -u)" -f "^([^ ]*/)?emulator_main([[:space:]]|\$)"
snapshot_pids "$PRE_REDIS_FILE" -u "$(id -u)" -x redis-server
prev_sig=""
prev_native_sig=""
for run in 1 2 3; do
    out="$TMP_DIR/all_${run}.md"
    priv="$TMP_DIR/all_${run}.json"
    ./target/blood-interop all --seed 42 --trials 200 --jobs 4 --private-json "$priv" >"$out"
    sig=$(jq -c '[.suites[] | {s: .suite, o: .oracle_name, t: .counts.total, p: .counts.passed, d: .counts.diverged, ng: .counts.documented_non_goals, b: .counts.oracle_bugs, a: .counts.spec_ambiguous}]' "$priv")
    native_sig=$(jq -c '[.suites[] | select(.suite == "native-embed-obs") | .cases[] | {id, outcome, oracle_ref}]' "$priv")
    wall=$(jq '.wall_ms' "$priv")
    tot_p=$(jq '[.suites[].counts.passed] | add' "$priv")
    tot_n=$(jq '[.suites[].counts.total] | add' "$priv")
    echo "  run $run: ${tot_p}/${tot_n} passed, wall=${wall}ms"
    if [ -n "$prev_sig" ] && [ "$sig" != "$prev_sig" ]; then
        echo "FAIL: non-deterministic suite counts between runs!" >&2
        exit 1
    fi
    if [ -n "$prev_native_sig" ] && [ "$native_sig" != "$prev_native_sig" ]; then
        echo "FAIL: non-deterministic native-embed-obs case outcomes between runs!" >&2
        exit 1
    fi
    prev_sig="$sig"
    prev_native_sig="$native_sig"
done
echo "  PASS 3x-determinism: identical per-suite counts & ordered native case outcomes across all 3 runs"

echo "==> [Empirical 4/4] Zero leaked oracle processes across all 17 binaries (full-argv match, >15-char safe)"
for proc in grpc-go-oracle grpc-tonic-rs h2spec-oracle http1-oracle tls-oracle tls-rustls-rs sqlite-rs parquet-arrow-rs toml-test-oracle commonmark-oracle yaml-test-oracle json-suite-oracle wpt-url-oracle compress-rs native-oracle; do
    if pgrep -u "$(id -u)" -f "^([^ ]*/)?target/$proc([[:space:]]|\$)" >/dev/null 2>&1; then
        echo "FAIL: leaked oracle process '$proc'!" >&2
        exit 1
    fi
done
if pgrep -u "$(id -u)" -f "target/native/" >/dev/null 2>&1; then
    echo "FAIL: leaked native kit host process under target/native/!" >&2
    exit 1
fi
POST_EMUL_FILE="$TMP_DIR/post_emul.pids"
snapshot_pids "$POST_EMUL_FILE" -u "$(id -u)" -f "^([^ ]*/)?emulator_main([[:space:]]|\$)"
NEW_EMUL_PIDS=$(LC_ALL=C comm -13 "$PRE_EMUL_FILE" "$POST_EMUL_FILE")
if [ -n "$NEW_EMUL_PIDS" ]; then
    echo "FAIL: leaked oracle process 'emulator_main' (pids: $NEW_EMUL_PIDS)!" >&2
    exit 1
fi
POST_REDIS_FILE="$TMP_DIR/post_redis.pids"
snapshot_pids "$POST_REDIS_FILE" -u "$(id -u)" -x redis-server
NEW_REDIS_PIDS=$(LC_ALL=C comm -13 "$PRE_REDIS_FILE" "$POST_REDIS_FILE")
if [ -n "$NEW_REDIS_PIDS" ]; then
    echo "FAIL: leaked oracle process 'redis-server' (pids: $NEW_REDIS_PIDS)!" >&2
    exit 1
fi
echo "  PASS zero-orphans: 0 leaked processes"
echo "ok: blood-interop empirical proof suite passed"
