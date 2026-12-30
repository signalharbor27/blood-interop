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
	oracleVersion  = "commonmark-0.31.2"
	expectedSHA256 = "d431b29d97b6f73e69d547109cf5081578fac931e72afe95639ebe766c1b2a20"
)

//go:embed spec.json
var specJSON []byte

type specExample struct {
	Example  int    `json:"example"`
	Section  string `json:"section"`
	Markdown string `json:"markdown"`
	HTML     string `json:"html"`
}

type workerReq struct {
	MdB64 string `json:"md_b64"`
}

type workerResp struct {
	OK      bool   `json:"ok"`
	HTMLB64 string `json:"html_b64"`
	Error   string `json:"error"`
}

func loadSpec() ([]specExample, error) {
	sum := sha256.Sum256(specJSON)
	if got := hex.EncodeToString(sum[:]); got != expectedSHA256 {
		return nil, fmt.Errorf("spec.json sha256 mismatch: got %s, want %s", got, expectedSHA256)
	}
	var examples []specExample
	if err := json.Unmarshal(specJSON, &examples); err != nil {
		return nil, fmt.Errorf("decode spec.json: %w", err)
	}
	return examples, nil
}

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func scoreExample(ex specExample, line []byte) workerpool.CaseOut {
	id := fmt.Sprintf("cm-%03d-%s", ex.Example, slug(ex.Section))
	ref := fmt.Sprintf("CommonMark 0.31.2 Example %d (%s)", ex.Example, ex.Section)
	var resp workerResp
	if err := json.Unmarshal(line, &resp); err != nil {
		return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("malformed worker JSON: %v", err), OracleRef: ref}
	}
	if !resp.OK {
		return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("worker error: %s", truncate(resp.Error, 160)), OracleRef: ref}
	}
	raw, err := base64.StdEncoding.DecodeString(resp.HTMLB64)
	if err != nil {
		return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("invalid html_b64: %v", err), OracleRef: ref}
	}
	got := string(raw)
	if got == ex.HTML {
		return workerpool.CaseOut{ID: id, Outcome: "pass", Detail: "exact HTML match", OracleRef: ref}
	}
	return workerpool.CaseOut{
		ID:        id,
		Outcome:   "divergence",
		Detail:    fmt.Sprintf("got %q, want %q", truncate(got, 180), truncate(ex.HTML, 180)),
		OracleRef: ref,
	}
}

func runBatchedSpec(examples []specExample, bin string, args []string, workers int) ([]workerpool.CaseOut, error) {
	return workerpool.RunBatched(
		examples,
		workers,
		32,
		func() (*workerpool.Worker, error) { return workerpool.Spawn(bin, args) },
		func(ex specExample) ([]byte, error) {
			return json.Marshal(workerReq{MdB64: base64.StdEncoding.EncodeToString([]byte(ex.Markdown))})
		},
		scoreExample,
		func(ex specExample, err error) workerpool.CaseOut {
			return workerpool.CaseOut{
				ID:        fmt.Sprintf("cm-%03d-%s", ex.Example, slug(ex.Section)),
				Outcome:   "divergence",
				Detail:    fmt.Sprintf("worker crashed/EOF: %v", err),
				OracleRef: fmt.Sprintf("CommonMark 0.31.2 Example %d (%s)", ex.Example, ex.Section),
			}
		},
	)
}

func main() {
	benchMode := flag.Bool("bench", false, "run head-to-head goldmark CommonMark 0.31.2 benchmark")
	decoder := flag.String("decoder", "", "path to Blood CLI binary")
	decoderArg := flag.String("decoder-arg", "md-worker", "subcommand passed to Blood CLI")
	workers := flag.Int("workers", 4, "number of persistent worker processes")
	flag.Parse()

	if *benchMode {
		runGoldmarkBenchCLI()
		return
	}
	if *decoder == "" {
		fmt.Fprintln(os.Stderr, "error: --decoder is required")
		os.Exit(2)
	}
	examples, err := loadSpec()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(2)
	}
	var args []string
	if *decoderArg != "" {
		args = []string{*decoderArg}
	}
	cases, err := runBatchedSpec(examples, *decoder, args, *workers)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error running md-worker pool: %v\n", err)
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(workerpool.PayloadOut{
		OracleVersion: oracleVersion,
		Cases:         cases,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", err)
		os.Exit(2)
	}
}
