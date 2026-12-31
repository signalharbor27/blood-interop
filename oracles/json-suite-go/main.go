package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"blood-interop/oracles/workerpool"
)

const (
	oracleVersion  = "JSONTestSuite-1ef36fa"
	expectedSHA256 = "799e5895d2eb32794c180a82428c086f5d983d39f53df3bf93daa0a5ee404f5b"
)

//go:embed suite.json
var suiteJSON []byte

type jsonCase struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // "y" must-accept, "n" must-reject, "i" impl-defined (must not crash)
	RawB64 string `json:"raw_b64"`
}

type workerReq struct {
	RawB64 string `json:"raw_b64"`
}

type workerResp struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

func loadSuite() ([]jsonCase, error) {
	sum := sha256.Sum256(suiteJSON)
	if got := hex.EncodeToString(sum[:]); got != expectedSHA256 {
		return nil, fmt.Errorf("suite.json sha256 mismatch: got %s, want %s", got, expectedSHA256)
	}
	var cases []jsonCase
	if err := json.Unmarshal(suiteJSON, &cases); err != nil {
		return nil, fmt.Errorf("decode suite.json: %w", err)
	}
	return cases, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func scoreCase(tc jsonCase, accepted bool, errMsg string) workerpool.CaseOut {
	ref := fmt.Sprintf("RFC 8259 / nst/JSONTestSuite (%s)", tc.ID)
	switch tc.Kind {
	case "y":
		if accepted {
			return workerpool.CaseOut{ID: tc.ID, Outcome: "pass", Detail: "accepted valid JSON", OracleRef: ref}
		}
		return workerpool.CaseOut{ID: tc.ID, Outcome: "divergence", Detail: fmt.Sprintf("rejected must-accept y_ case: %s", truncate(errMsg, 160)), OracleRef: ref}
	case "n":
		if !accepted {
			return workerpool.CaseOut{ID: tc.ID, Outcome: "pass", Detail: "rejected invalid JSON", OracleRef: ref}
		}
		return workerpool.CaseOut{ID: tc.ID, Outcome: "divergence", Detail: "accepted must-reject n_ case", OracleRef: ref}
	default:
		if accepted {
			return workerpool.CaseOut{ID: tc.ID, Outcome: "pass", Detail: "impl-defined (i_): accepted cleanly", OracleRef: ref}
		}
		return workerpool.CaseOut{ID: tc.ID, Outcome: "pass", Detail: "impl-defined (i_): rejected cleanly", OracleRef: ref}
	}
}

func scoreLine(tc jsonCase, line []byte) workerpool.CaseOut {
	var resp workerResp
	if err := json.Unmarshal(line, &resp); err != nil {
		return workerpool.CaseOut{
			ID:        tc.ID,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("malformed worker JSON: %v", err),
			OracleRef: fmt.Sprintf("RFC 8259 / nst/JSONTestSuite (%s)", tc.ID),
		}
	}
	return scoreCase(tc, resp.OK, resp.Error)
}

func runBatchedSuite(cases []jsonCase, bin string, args []string, workers int) ([]workerpool.CaseOut, error) {
	return workerpool.RunBatched(
		cases,
		workers,
		32,
		func() (*workerpool.Worker, error) { return workerpool.Spawn(bin, args) },
		func(tc jsonCase) ([]byte, error) { return json.Marshal(workerReq{RawB64: tc.RawB64}) },
		scoreLine,
		func(tc jsonCase, err error) workerpool.CaseOut {
			return workerpool.CaseOut{
				ID:        tc.ID,
				Outcome:   "divergence",
				Detail:    fmt.Sprintf("worker crashed/EOF on input: %v", err),
				OracleRef: fmt.Sprintf("RFC 8259 / nst/JSONTestSuite (%s)", tc.ID),
			}
		},
	)
}

func main() {
	benchPath := flag.String("bench", "", "optional path to JSON fixture for Go encoding/json benchmark")
	benchMode := flag.String("bench-mode", "all", "benchmark mode: single, par8, or all")
	decoder := flag.String("decoder", "", "path to Blood CLI binary")
	decoderArg := flag.String("decoder-arg", "json-worker", "subcommand passed to Blood CLI")
	workers := flag.Int("workers", 4, "number of persistent worker processes")
	flag.Parse()

	switch *benchMode {
	case "single", "par8", "all":
	default:
		fmt.Fprintf(os.Stderr, "error: unsupported --bench-mode %q (expected single, par8, or all)\n", *benchMode)
		os.Exit(2)
	}

	if *benchPath != "" {
		if err := runGoJSONBench(*benchPath, *benchMode); err != nil {
			fmt.Fprintf(os.Stderr, "bench error: %v\n", err)
			os.Exit(2)
		}
		return
	}
	if *decoder == "" {
		fmt.Fprintln(os.Stderr, "error: --decoder is required")
		os.Exit(2)
	}
	cases, err := loadSuite()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(2)
	}
	var args []string
	if *decoderArg != "" {
		args = []string{*decoderArg}
	}
	results, err := runBatchedSuite(cases, *decoder, args, *workers)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error running json-worker pool: %v\n", err)
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(workerpool.PayloadOut{
		OracleVersion: oracleVersion,
		Cases:         results,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", err)
		os.Exit(2)
	}
}
