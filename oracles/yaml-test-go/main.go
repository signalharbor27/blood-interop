package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"blood-interop/oracles/workerpool"
)

const (
	oracleVersion  = "yaml-test-suite-2022-01-17"
	expectedSHA256 = "53b5b07c32bbf4ff9db3b5a18600ffc34784ba45f77a8d2d8d46266e50f349ae"
)

//go:embed suite.json
var suiteJSON []byte

type yamlCase struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	YamlB64    string `json:"yaml_b64"`
	TestEvent  string `json:"test_event"`
	ExpectFail bool   `json:"expect_fail"`
}

type workerReq struct {
	YamlB64 string `json:"yaml_b64"`
}

type workerResp struct {
	OK        bool   `json:"ok"`
	EventsB64 string `json:"events_b64"`
	Error     string `json:"error"`
}

func loadSuite() ([]yamlCase, error) {
	sum := sha256.Sum256(suiteJSON)
	if got := hex.EncodeToString(sum[:]); got != expectedSHA256 {
		return nil, fmt.Errorf("suite.json sha256 mismatch: got %s, want %s", got, expectedSHA256)
	}
	var cases []yamlCase
	if err := json.Unmarshal(suiteJSON, &cases); err != nil {
		return nil, fmt.Errorf("decode suite.json: %w", err)
	}
	return cases, nil
}

func normalizeEvents(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func scoreCase(tc yamlCase, ok bool, gotEvents string, errMsg string) workerpool.CaseOut {
	kind := "valid"
	if tc.ExpectFail {
		kind = "invalid"
	}
	id := fmt.Sprintf("yaml-%s-%s", kind, strings.ReplaceAll(tc.ID, "/", "-"))
	ref := fmt.Sprintf("yaml-test-suite %s (%s)", tc.ID, tc.Name)
	if tc.ExpectFail {
		if !ok {
			return workerpool.CaseOut{ID: id, Outcome: "pass", Detail: "rejected invalid YAML", OracleRef: ref}
		}
		return workerpool.CaseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("accepted invalid YAML; events=%q", truncate(gotEvents, 160)),
			OracleRef: ref,
		}
	}
	if !ok {
		return workerpool.CaseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("rejected valid YAML: %s", truncate(errMsg, 160)),
			OracleRef: ref,
		}
	}
	want := normalizeEvents(tc.TestEvent)
	got := normalizeEvents(gotEvents)
	if got == want {
		return workerpool.CaseOut{ID: id, Outcome: "pass", Detail: "exact test.event match", OracleRef: ref}
	}
	return workerpool.CaseOut{
		ID:        id,
		Outcome:   "divergence",
		Detail:    fmt.Sprintf("test.event mismatch: got %q, want %q", truncate(got, 140), truncate(want, 140)),
		OracleRef: ref,
	}
}

func scoreLine(tc yamlCase, line []byte) workerpool.CaseOut {
	var resp workerResp
	if err := json.Unmarshal(line, &resp); err != nil {
		return workerpool.CaseOut{
			ID:        fmt.Sprintf("yaml-%s", strings.ReplaceAll(tc.ID, "/", "-")),
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("malformed worker JSON: %v", err),
			OracleRef: fmt.Sprintf("yaml-test-suite %s", tc.ID),
		}
	}
	if !resp.OK {
		return scoreCase(tc, false, "", resp.Error)
	}
	raw, err := base64.StdEncoding.DecodeString(resp.EventsB64)
	if err != nil {
		return workerpool.CaseOut{
			ID:        fmt.Sprintf("yaml-%s", strings.ReplaceAll(tc.ID, "/", "-")),
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("invalid events_b64: %v", err),
			OracleRef: fmt.Sprintf("yaml-test-suite %s", tc.ID),
		}
	}
	return scoreCase(tc, true, string(raw), "")
}

func runBatchedSuite(cases []yamlCase, bin string, args []string, workers int) ([]workerpool.CaseOut, error) {
	return workerpool.RunBatched(
		cases,
		workers,
		32,
		func() (*workerpool.Worker, error) { return workerpool.Spawn(bin, args) },
		func(tc yamlCase) ([]byte, error) { return json.Marshal(workerReq{YamlB64: tc.YamlB64}) },
		scoreLine,
		func(tc yamlCase, err error) workerpool.CaseOut {
			return workerpool.CaseOut{
				ID:        fmt.Sprintf("yaml-%s", strings.ReplaceAll(tc.ID, "/", "-")),
				Outcome:   "divergence",
				Detail:    fmt.Sprintf("worker crashed/EOF: %v", err),
				OracleRef: fmt.Sprintf("yaml-test-suite %s", tc.ID),
			}
		},
	)
}

func main() {
	benchPath := flag.String("bench", "", "path to YAML fixture file to benchmark with gopkg.in/yaml.v3")
	decoder := flag.String("decoder", "", "path to Blood CLI binary")
	decoderArg := flag.String("decoder-arg", "yaml-worker", "subcommand passed to Blood CLI")
	workers := flag.Int("workers", 4, "number of persistent worker processes")
	flag.Parse()

	if *benchPath != "" {
		runGoYamlBenchCLI(*benchPath)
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
		fmt.Fprintf(os.Stderr, "error running yaml-worker pool: %v\n", err)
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
