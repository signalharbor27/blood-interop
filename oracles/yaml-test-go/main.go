package main

import (
	"bufio"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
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

type worker struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	writer *bufio.Writer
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
		cmd:    cmd,
		stdin:  stdin,
		writer: bufio.NewWriterSize(stdin, 64*1024),
		reader: bufio.NewReaderSize(stdout, 64*1024),
	}, nil
}

func (w *worker) close() {
	_ = w.stdin.Close()
	_ = w.cmd.Wait()
}

type evalResult struct {
	ok     bool
	events string
	errMsg string
}

func (w *worker) evalBatch(b64s []string) ([]evalResult, error) {
	for _, b64 := range b64s {
		reqBytes, err := json.Marshal(workerReq{YamlB64: b64})
		if err != nil {
			return nil, err
		}
		if _, err := w.writer.Write(reqBytes); err != nil {
			return nil, err
		}
		if err := w.writer.WriteByte('\n'); err != nil {
			return nil, err
		}
	}
	if err := w.writer.Flush(); err != nil {
		return nil, err
	}
	out := make([]evalResult, len(b64s))
	for i := range b64s {
		line, err := w.reader.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		var resp workerResp
		if err := json.Unmarshal(line, &resp); err != nil {
			return nil, err
		}
		if !resp.OK {
			out[i] = evalResult{ok: false, errMsg: resp.Error}
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(resp.EventsB64)
		if err != nil {
			return nil, err
		}
		out[i] = evalResult{ok: true, events: string(raw)}
	}
	return out, nil
}

func normalizeEvents(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

func scoreCase(tc yamlCase, ok bool, gotEvents string, errMsg string) caseOut {
	kind := "valid"
	if tc.ExpectFail {
		kind = "invalid"
	}
	id := fmt.Sprintf("yaml-%s-%s", kind, strings.ReplaceAll(tc.ID, "/", "-"))
	ref := fmt.Sprintf("yaml-test-suite %s (%s)", tc.ID, tc.Name)
	if tc.ExpectFail {
		if !ok {
			return caseOut{ID: id, Outcome: "pass", Detail: "rejected invalid YAML", OracleRef: ref}
		}
		return caseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("accepted invalid YAML; events=%q", truncate(gotEvents, 160)),
			OracleRef: ref,
		}
	}
	if !ok {
		return caseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("rejected valid YAML: %s", truncate(errMsg, 160)),
			OracleRef: ref,
		}
	}
	want := normalizeEvents(tc.TestEvent)
	got := normalizeEvents(gotEvents)
	if got == want {
		return caseOut{ID: id, Outcome: "pass", Detail: "exact test.event match", OracleRef: ref}
	}
	return caseOut{
		ID:        id,
		Outcome:   "divergence",
		Detail:    fmt.Sprintf("test.event mismatch: got %q, want %q", truncate(got, 140), truncate(want, 140)),
		OracleRef: ref,
	}
}

func runSuite(cases []yamlCase, workers int, evalFn func(wIdx int, tc yamlCase) (bool, string, string, error)) []caseOut {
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
				ok, ev, errMsg, ioErr := evalFn(workerIdx, tc)
				if ioErr != nil {
					results[idx] = caseOut{
						ID:        fmt.Sprintf("yaml-%s", strings.ReplaceAll(tc.ID, "/", "-")),
						Outcome:   "oracle-bug",
						Detail:    ioErr.Error(),
						OracleRef: fmt.Sprintf("yaml-test-suite %s", tc.ID),
					}
					continue
				}
				results[idx] = scoreCase(tc, ok, ev, errMsg)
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
			fmt.Fprintf(os.Stderr, "error spawning yaml-worker %d: %v\n", i, err)
			os.Exit(2)
		}
		pool[i] = w
	}
	defer func() {
		for _, w := range pool {
			w.close()
		}
	}()

	results := make([]caseOut, len(cases))
	var wg sync.WaitGroup
	chunkSize := (len(cases) + nWorkers - 1) / nWorkers
	for wi := 0; wi < nWorkers; wi++ {
		start := wi * chunkSize
		if start >= len(cases) {
			break
		}
		end := start + chunkSize
		if end > len(cases) {
			end = len(cases)
		}
		wg.Add(1)
		go func(workerIdx, lo, hi int) {
			defer wg.Done()
			const batch = 32
			for cur := lo; cur < hi; cur += batch {
				stop := cur + batch
				if stop > hi {
					stop = hi
				}
				b64s := make([]string, stop-cur)
				for i := cur; i < stop; i++ {
					b64s[i-cur] = cases[i].YamlB64
				}
				outs, berr := pool[workerIdx].evalBatch(b64s)
				for i := cur; i < stop; i++ {
					tc := cases[i]
					if berr != nil {
						results[i] = caseOut{
							ID:        fmt.Sprintf("yaml-%s", strings.ReplaceAll(tc.ID, "/", "-")),
							Outcome:   "oracle-bug",
							Detail:    berr.Error(),
							OracleRef: fmt.Sprintf("yaml-test-suite %s", tc.ID),
						}
						continue
					}
					r := outs[i-cur]
					results[i] = scoreCase(tc, r.ok, r.events, r.errMsg)
				}
			}
		}(wi, start, end)
	}
	wg.Wait()

	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(payloadOut{
		OracleVersion: oracleVersion,
		Cases:         results,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", err)
		os.Exit(2)
	}
}
