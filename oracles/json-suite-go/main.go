package main

import (
	"bufio"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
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

type caseOut struct {
	ID        string `json:"id"`
	Outcome   string `json:"outcome"`
	Detail    string `json:"detail"`
	OracleRef string `json:"oracle_ref"`
}

type payloadOut struct {
	OracleVersion string    `json:"oracle_version"`
	Cases         []caseOut `json:"cases"`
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

type worker struct {
	bin    string
	args   []string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
}

func spawnWorker(bin string, args []string) (*worker, error) {
	cmd := exec.Command(bin, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}
	return &worker{
		bin:    bin,
		args:   args,
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReaderSize(stdout, 64*1024),
	}, nil
}

func (w *worker) close() {
	if w == nil || w.cmd == nil {
		return
	}
	_ = w.stdin.Close()
	_ = w.cmd.Wait()
	w.cmd = nil
}

func (w *worker) eval(rawB64 string) (bool, string, error) {
	reqBytes, err := json.Marshal(workerReq{RawB64: rawB64})
	if err != nil {
		return false, "", err
	}
	reqBytes = append(reqBytes, '\n')
	if _, err := w.stdin.Write(reqBytes); err != nil {
		return false, "", err
	}
	line, err := w.reader.ReadBytes('\n')
	if err != nil {
		return false, "", err
	}
	var resp workerResp
	if err := json.Unmarshal(line, &resp); err != nil {
		return false, "", err
	}
	return resp.OK, resp.Error, nil
}

func scoreCase(tc jsonCase, accepted bool, errMsg string) caseOut {
	ref := fmt.Sprintf("RFC 8259 / nst/JSONTestSuite (%s)", tc.ID)
	switch tc.Kind {
	case "y":
		if accepted {
			return caseOut{ID: tc.ID, Outcome: "pass", Detail: "accepted valid JSON", OracleRef: ref}
		}
		return caseOut{ID: tc.ID, Outcome: "divergence", Detail: fmt.Sprintf("rejected must-accept y_ case: %s", truncate(errMsg, 160)), OracleRef: ref}
	case "n":
		if !accepted {
			return caseOut{ID: tc.ID, Outcome: "pass", Detail: "rejected invalid JSON", OracleRef: ref}
		}
		return caseOut{ID: tc.ID, Outcome: "divergence", Detail: "accepted must-reject n_ case", OracleRef: ref}
	default:
		// RFC 8259 implementation-defined (i_*): either accept or reject cleanly without crashing.
		if accepted {
			return caseOut{ID: tc.ID, Outcome: "pass", Detail: "impl-defined (i_): accepted cleanly", OracleRef: ref}
		}
		return caseOut{ID: tc.ID, Outcome: "pass", Detail: "impl-defined (i_): rejected cleanly", OracleRef: ref}
	}
}

func runSuite(cases []jsonCase, workers int, evalFn func(wIdx int, tc jsonCase) (bool, string, error)) []caseOut {
	results := make([]caseOut, len(cases))
	if workers < 1 {
		workers = 1
	}
	if workers > len(cases) {
		workers = len(cases)
	}
	jobs := make(chan int, len(cases))
	for i := range cases {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for wi := 0; wi < workers; wi++ {
		wg.Add(1)
		go func(workerIdx int) {
			defer wg.Done()
			for idx := range jobs {
				tc := cases[idx]
				ok, errMsg, ioErr := evalFn(workerIdx, tc)
				if ioErr != nil {
					results[idx] = caseOut{
						ID:        tc.ID,
						Outcome:   "divergence",
						Detail:    fmt.Sprintf("worker crashed/EOF on input: %v", ioErr),
						OracleRef: fmt.Sprintf("RFC 8259 / nst/JSONTestSuite (%s)", tc.ID),
					}
					continue
				}
				results[idx] = scoreCase(tc, ok, errMsg)
			}
		}(wi)
	}
	wg.Wait()
	return results
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func main() {
	benchPath := flag.String("bench", "", "optional path to JSON fixture for Go encoding/json benchmark")
	decoder := flag.String("decoder", "", "path to Blood CLI binary")
	decoderArg := flag.String("decoder-arg", "json-worker", "subcommand passed to Blood CLI")
	workers := flag.Int("workers", 4, "number of persistent worker processes")
	flag.Parse()

	if *benchPath != "" {
		if err := runGoJSONBench(*benchPath); err != nil {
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

	nWorkers := *workers
	if nWorkers < 1 {
		nWorkers = 1
	}
	var args []string
	if *decoderArg != "" {
		args = []string{*decoderArg}
	}

	pool := make([]*worker, nWorkers)
	for i := 0; i < nWorkers; i++ {
		w, err := spawnWorker(*decoder, args)
		if err != nil {
			for j := 0; j < i; j++ {
				pool[j].close()
			}
			fmt.Fprintf(os.Stderr, "error spawning json-worker %d: %v\n", i, err)
			os.Exit(2)
		}
		pool[i] = w
	}
	defer func() {
		for _, w := range pool {
			w.close()
		}
	}()

	results := runSuite(cases, nWorkers, func(wIdx int, tc jsonCase) (bool, string, error) {
		ok, errMsg, err := pool[wIdx].eval(tc.RawB64)
		if err != nil {
			// Respawn crashed worker so remaining cases still execute cleanly.
			pool[wIdx].close()
			if nw, rerr := spawnWorker(*decoder, args); rerr == nil {
				pool[wIdx] = nw
			}
			return false, "", err
		}
		return ok, errMsg, nil
	})

	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(payloadOut{
		OracleVersion: oracleVersion,
		Cases:         results,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", err)
		os.Exit(2)
	}
}
