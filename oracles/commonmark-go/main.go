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

type worker struct {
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
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReaderSize(stdout, 64*1024),
	}, nil
}

func (w *worker) close() {
	_ = w.stdin.Close()
	_ = w.cmd.Wait()
}

func (w *worker) render(markdown string) (string, error) {
	reqBytes, err := json.Marshal(workerReq{
		MdB64: base64.StdEncoding.EncodeToString([]byte(markdown)),
	})
	if err != nil {
		return "", err
	}
	reqBytes = append(reqBytes, '\n')
	if _, err := w.stdin.Write(reqBytes); err != nil {
		return "", err
	}
	line, err := w.reader.ReadBytes('\n')
	if err != nil {
		return "", err
	}
	var resp workerResp
	if err := json.Unmarshal(line, &resp); err != nil {
		return "", err
	}
	if !resp.OK {
		return "", fmt.Errorf("worker error: %s", resp.Error)
	}
	raw, err := base64.StdEncoding.DecodeString(resp.HTMLB64)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func runExamples(examples []specExample, workers int, renderFn func(wIdx int, md string) (string, error)) []caseOut {
	results := make([]caseOut, len(examples))
	if workers < 1 {
		workers = 1
	}
	if workers > len(examples) {
		workers = len(examples)
	}
	jobs := make(chan int, len(examples))
	for i := range examples {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for wi := 0; wi < workers; wi++ {
		wg.Add(1)
		go func(workerIdx int) {
			defer wg.Done()
			for idx := range jobs {
				ex := examples[idx]
				id := fmt.Sprintf("cm-%03d-%s", ex.Example, slug(ex.Section))
				ref := fmt.Sprintf("CommonMark 0.31.2 Example %d (%s)", ex.Example, ex.Section)
				got, err := renderFn(workerIdx, ex.Markdown)
				if err != nil {
					results[idx] = caseOut{
						ID:        id,
						Outcome:   "oracle-bug",
						Detail:    err.Error(),
						OracleRef: ref,
					}
					continue
				}
				if got == ex.HTML {
					results[idx] = caseOut{
						ID:        id,
						Outcome:   "pass",
						Detail:    "exact HTML match",
						OracleRef: ref,
					}
				} else {
					results[idx] = caseOut{
						ID:        id,
						Outcome:   "divergence",
						Detail:    fmt.Sprintf("got %q, want %q", truncate(got, 180), truncate(ex.HTML, 180)),
						OracleRef: ref,
					}
				}
			}
		}(wi)
	}
	wg.Wait()
	return results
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

func main() {
	decoder := flag.String("decoder", "", "path to Blood CLI binary")
	decoderArg := flag.String("decoder-arg", "md-worker", "subcommand passed to Blood CLI")
	workers := flag.Int("workers", 4, "number of persistent worker processes")
	flag.Parse()

	if *decoder == "" {
		fmt.Fprintln(os.Stderr, "error: --decoder is required")
		os.Exit(2)
	}

	examples, err := loadSpec()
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
			fmt.Fprintf(os.Stderr, "error spawning md-worker %d: %v\n", i, err)
			os.Exit(2)
		}
		pool[i] = w
	}
	defer func() {
		for _, w := range pool {
			w.close()
		}
	}()

	cases := runExamples(examples, nWorkers, func(wIdx int, md string) (string, error) {
		return pool[wIdx].render(md)
	})

	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(payloadOut{
		OracleVersion: oracleVersion,
		Cases:         cases,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", err)
		os.Exit(2)
	}
}
