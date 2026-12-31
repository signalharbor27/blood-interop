#!/bin/sh
# Single local verification gate for blood-interop.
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
for s in scripts/*.sh; do
    sh -n "$s"
done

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

echo "==> Blood check & lint (auto-discovered packages, lexicon enabled, zero findings)"
blood check
lint_targets=$(find pkg apps -name '*.blood' ! -path '*/gen/*' | sort)
# shellcheck disable=SC2086
lint_out=$(blood lint $lint_targets)
printf '%s\n' "$lint_out"
if [ "$lint_out" != "ok: 0 lint findings" ]; then
    echo "error: expected strictly 0 lint findings (no warnings, no advice)" >&2
    exit 1
fi
dead_targets=$(find apps pkg -name '*.blood' ! -name '*_tests.blood' ! -name 'benches.blood' ! -path '*/gen/*' | sort)
# shellcheck disable=SC2086
blood lint --dead --entry blood_interop.main --entry native_fixture.main $dead_targets

echo "==> Blood unit, @budget(0), & formal pkg/verify tests (uncached native + BLOOD_RT_SCRUB=1)"
BLOOD_NO_VERDICT_CACHE=1 blood test --engine native
BLOOD_NO_VERDICT_CACHE=1 BLOOD_RT_SCRUB=1 blood test --engine native

mkdir -p target
rm -f target/.bench-native-built

echo "==> Go shared benchutil & workerpool tests (-race)"
(cd oracles/benchutil && go test -count=1 -race ./...)
(cd oracles/workerpool && go test -count=1 -race ./...)

echo "==> Go oracle self-verification (-race) & builds (auto-discovered oracles/*-go)"
for d in oracles/*-go; do
    name=$(basename "$d")
    case "$name" in
        grpc-go) bin="grpc-go-oracle" ;;
        *) bin="${name%-go}-oracle" ;;
    esac
    echo "  -> $name -> target/$bin"
    (cd "$d" && go test -count=1 -race ./... && go build -o "../../target/$bin" .)
done

echo "==> Rust oracle self-verification (--locked) & builds (auto-discovered oracles/*-rs)"
for d in oracles/*-rs; do
    name=$(basename "$d")
    echo "  -> $name -> target/$name"
    (cd "$d" && cargo test --locked && cargo build --locked --release && cp "target/release/$name" "../../target/$name")
done

echo "==> Build blood-interop CLI binary (BLOOD_CPU=native --release --opt 3)"
BLOOD_CPU="${BLOOD_CPU:-native}" blood build --release --opt 3 blood_interop.main -o target/blood-interop

echo "==> Prepare release native-host kit & smoke native suite via CLI"
./target/native-oracle --prepare target/native --root .
./target/blood-interop native --json >/dev/null

echo "ok: blood-interop check gate passed"
