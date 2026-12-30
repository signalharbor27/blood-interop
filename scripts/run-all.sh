#!/bin/sh
# Runs the full local multi-oracle conformance matrix and stores raw private output in results/private/.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
cd "$ROOT"

mkdir -p results/private
TRIALS="${TRIALS:-50}"
SEED="${SEED:-42}"

exec ./target/blood-interop all \
    --seed "$SEED" \
    --trials "$TRIALS" \
    --private-json results/private/all.json \
    "$@"
