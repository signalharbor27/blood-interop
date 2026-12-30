# blood-interop

External-oracle conformance and differential harnesses for [`anomalyco/blood`](https://github.com/anomalyco/blood) non-audit packages (pinned to Blood `0.0.27`).

## What This Tests

- **Slice 1 — `pkg/grpc` over cleartext `pkg/http` `h2c`** (addresses [`anomalyco/blood#9147`](https://github.com/anomalyco/blood/issues/9147)):
  - Runs a `bproto --grpc`-generated Blood client against a pinned `grpc-go` cleartext HTTP/2 (`h2c`) reference server over loopback.
  - Verifies unary, empty unary, large unary, server streaming, client streaming, bidirectional ping-pong streaming, ASCII + binary (`-bin`) metadata, **server-observed `grpc-timeout` deadline propagation**, Trailers-Only and late error status + `google.rpc.Status` details, stream cancellation + connection reuse, and `gzip` / `deflate` / `zstd` compression.

## Quickstart

Prerequisites: Blood `0.0.27`, Clang 16+ (`BLOOD_CC`), and Go 1.26+.

```sh
# Run the full local gate (lint, unit tests, BLOOD_RT_SCRUB=1, and Go oracle self-tests)
BLOOD_CC=clang-18 sh scripts/check.sh

# Build the Go oracle and Blood CLI, then run the live gRPC interop matrix
(cd oracles/grpc-go && go build -o ../../target/grpc-go-oracle .)
BLOOD_CC=clang-18 blood build blood_interop.main -o target/blood-interop
# Stdout fails closed by default (uncleared non-passing findings are withheld);
# inspect raw details privately in results/private/ and pass --cleared <id> only after triage.
mkdir -p results/private
./target/blood-interop grpc --server-bin ./target/grpc-go-oracle --private-json results/private/grpc-go.json
```

## Responsible Disclosure & Upstream Policy

- **Private first:** Raw test runs write to `results/private/` (gitignored). Any crash, trap, hang, resource exhaustion, or untrusted-input parsing defect is withheld and reported privately via `anomalyco/blood`'s [Security Advisories](https://github.com/anomalyco/blood/security/advisories/new) per `.github/SECURITY.md`.
- **Clean upstream issues:** Cleared semantic/interop mismatches are filed individually with minimal single-file reproductions and no patches/fix prescriptions per `anomalyco/blood`'s `CONTRIBUTING.md`.
