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
	oracleVersion  = "wpt-url-3a3b289"
	expectedSHA256 = "3a3b289969b327a7801c62cc05001a441bb4b8acd64ef33c4b8b761f04640af3"
)

//go:embed urltestdata.json
var wptJSON []byte

type wptEntry struct {
	Index    int
	Input    string  `json:"input"`
	Base     *string `json:"base"`
	Failure  bool    `json:"failure"`
	Href     string  `json:"href"`
	Origin   *string `json:"origin"`
	Protocol string  `json:"protocol"`
	Username string  `json:"username"`
	Password string  `json:"password"`
	Host     string  `json:"host"`
	Hostname string  `json:"hostname"`
	Port     string  `json:"port"`
	Pathname string  `json:"pathname"`
	Search   string  `json:"search"`
	Hash     string  `json:"hash"`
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
	InputB64 string `json:"input_b64"`
	HasBase  bool   `json:"has_base"`
	BaseB64  string `json:"base_b64"`
}

type workerResp struct {
	OK       bool   `json:"ok"`
	Href     string `json:"href"`
	Origin   string `json:"origin"`
	Protocol string `json:"protocol"`
	Username string `json:"username"`
	Password string `json:"password"`
	Host     string `json:"host"`
	Hostname string `json:"hostname"`
	Port     string `json:"port"`
	Pathname string `json:"pathname"`
	Search   string `json:"search"`
	Hash     string `json:"hash"`
	Error    string `json:"error"`
}

func loadWPT() ([]wptEntry, error) {
	sum := sha256.Sum256(wptJSON)
	if got := hex.EncodeToString(sum[:]); got != expectedSHA256 {
		return nil, fmt.Errorf("urltestdata.json sha256 mismatch: got %s, want %s", got, expectedSHA256)
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(wptJSON, &raw); err != nil {
		return nil, fmt.Errorf("decode urltestdata.json: %w", err)
	}
	entries := make([]wptEntry, 0, len(raw))
	idx := 0
	for _, elem := range raw {
		trimmed := strings.TrimSpace(string(elem))
		if len(trimmed) == 0 || trimmed[0] != '{' {
			continue
		}
		var e wptEntry
		if err := json.Unmarshal(elem, &e); err != nil {
			return nil, fmt.Errorf("decode wpt entry %d: %w", idx, err)
		}
		e.Index = idx
		idx++
		entries = append(entries, e)
	}
	return entries, nil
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
	if w == nil || w.cmd == nil {
		return
	}
	_ = w.stdin.Close()
	_ = w.cmd.Wait()
	w.cmd = nil
}

func (w *worker) eval(e wptEntry) (workerResp, error) {
	req := workerReq{
		InputB64: base64.StdEncoding.EncodeToString([]byte(e.Input)),
		HasBase:  e.Base != nil,
	}
	if e.Base != nil {
		req.BaseB64 = base64.StdEncoding.EncodeToString([]byte(*e.Base))
	}
	reqBytes, err := json.Marshal(req)
	if err != nil {
		return workerResp{}, err
	}
	if _, err := w.writer.Write(reqBytes); err != nil {
		return workerResp{}, err
	}
	if err := w.writer.WriteByte('\n'); err != nil {
		return workerResp{}, err
	}
	if err := w.writer.Flush(); err != nil {
		return workerResp{}, err
	}
	line, err := w.reader.ReadBytes('\n')
	if err != nil {
		return workerResp{}, err
	}
	var resp workerResp
	if err := json.Unmarshal(line, &resp); err != nil {
		return workerResp{}, err
	}
	return resp, nil
}

func (w *worker) evalBatch(batch []wptEntry) ([]workerResp, error) {
	for _, e := range batch {
		req := workerReq{
			InputB64: base64.StdEncoding.EncodeToString([]byte(e.Input)),
			HasBase:  e.Base != nil,
		}
		if e.Base != nil {
			req.BaseB64 = base64.StdEncoding.EncodeToString([]byte(*e.Base))
		}
		reqBytes, err := json.Marshal(req)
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
	out := make([]workerResp, len(batch))
	for i := range batch {
		line, err := w.reader.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(line, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scoreEntry(e wptEntry, r workerResp) caseOut {
	id := fmt.Sprintf("wpt-url-%04d", e.Index)
	ref := fmt.Sprintf("WHATWG URL / WPT urltestdata.json #%d", e.Index)
	if e.Failure {
		if !r.OK {
			return caseOut{ID: id, Outcome: "pass", Detail: "rejected invalid URL", OracleRef: ref}
		}
		return caseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("accepted failure URL %q -> href=%q", truncate(e.Input, 80), truncate(r.Href, 80)),
			OracleRef: ref,
		}
	}
	if !r.OK {
		return caseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("rejected valid URL %q: %s", truncate(e.Input, 80), truncate(r.Error, 100)),
			OracleRef: ref,
		}
	}
	var diffs []string
	check := func(field, got, want string) {
		if got != want {
			diffs = append(diffs, fmt.Sprintf("%s: got %q want %q", field, truncate(got, 60), truncate(want, 60)))
		}
	}
	check("href", r.Href, e.Href)
	if e.Origin != nil {
		check("origin", r.Origin, *e.Origin)
	}
	check("protocol", r.Protocol, e.Protocol)
	check("username", r.Username, e.Username)
	check("password", r.Password, e.Password)
	check("host", r.Host, e.Host)
	check("hostname", r.Hostname, e.Hostname)
	check("port", r.Port, e.Port)
	check("pathname", r.Pathname, e.Pathname)
	check("search", r.Search, e.Search)
	check("hash", r.Hash, e.Hash)
	if len(diffs) == 0 {
		return caseOut{ID: id, Outcome: "pass", Detail: "all WHATWG components matched", OracleRef: ref}
	}
	return caseOut{
		ID:        id,
		Outcome:   "divergence",
		Detail:    fmt.Sprintf("input=%q: %s", truncate(e.Input, 60), strings.Join(diffs, "; ")),
		OracleRef: ref,
	}
}

func runSuite(entries []wptEntry, workers int, evalFn func(wIdx int, e wptEntry) (workerResp, error)) []caseOut {
	results := make([]caseOut, len(entries))
	if workers < 1 {
		workers = 1
	}
	if workers > len(entries) {
		workers = len(entries)
	}
	jobs := make(chan int, len(entries))
	for i := range entries {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for wi := 0; wi < workers; wi++ {
		wg.Add(1)
		go func(workerIdx int) {
			defer wg.Done()
			for idx := range jobs {
				e := entries[idx]
				resp, ioErr := evalFn(workerIdx, e)
				if ioErr != nil {
					results[idx] = caseOut{
						ID:        fmt.Sprintf("wpt-url-%04d", e.Index),
						Outcome:   "divergence",
						Detail:    fmt.Sprintf("worker crashed/EOF: %v", ioErr),
						OracleRef: fmt.Sprintf("WHATWG URL / WPT urltestdata.json #%d", e.Index),
					}
					continue
				}
				results[idx] = scoreEntry(e, resp)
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
	benchPath := flag.String("bench", "", "path to newline-delimited URL corpus to benchmark with net/url.Parse")
	decoder := flag.String("decoder", "", "path to Blood CLI binary")
	decoderArg := flag.String("decoder-arg", "url-worker", "subcommand passed to Blood CLI")
	workers := flag.Int("workers", 4, "number of persistent worker processes")
	flag.Parse()

	if *benchPath != "" {
		runGoURLBenchCLI(*benchPath)
		return
	}

	if *decoder == "" {
		fmt.Fprintln(os.Stderr, "error: --decoder is required")
		os.Exit(2)
	}

	entries, err := loadWPT()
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
			fmt.Fprintf(os.Stderr, "error spawning url-worker %d: %v\n", i, err)
			os.Exit(2)
		}
		pool[i] = w
	}
	defer func() {
		for _, w := range pool {
			w.close()
		}
	}()

	results := make([]caseOut, len(entries))
	var wg sync.WaitGroup
	chunkSize := (len(entries) + nWorkers - 1) / nWorkers
	for wi := 0; wi < nWorkers; wi++ {
		start := wi * chunkSize
		if start >= len(entries) {
			break
		}
		end := start + chunkSize
		if end > len(entries) {
			end = len(entries)
		}
		wg.Add(1)
		go func(workerIdx, lo, hi int) {
			defer wg.Done()
			const batchSz = 32
			for cur := lo; cur < hi; cur += batchSz {
				stop := cur + batchSz
				if stop > hi {
					stop = hi
				}
				outs, berr := pool[workerIdx].evalBatch(entries[cur:stop])
				if berr == nil {
					for i := cur; i < stop; i++ {
						results[i] = scoreEntry(entries[i], outs[i-cur])
					}
					continue
				}
				// Isolate any mid-batch worker crash one entry at a time on a fresh worker.
				for i := cur; i < stop; i++ {
					pool[workerIdx].close()
					nw, rerr := spawnWorker(*decoder, args)
					if rerr != nil {
						results[i] = caseOut{
							ID:        fmt.Sprintf("wpt-url-%04d", entries[i].Index),
							Outcome:   "divergence",
							Detail:    fmt.Sprintf("worker respawn failed: %v", rerr),
							OracleRef: fmt.Sprintf("WHATWG URL / WPT urltestdata.json #%d", entries[i].Index),
						}
						continue
					}
					pool[workerIdx] = nw
					resp, err := pool[workerIdx].eval(entries[i])
					if err != nil {
						results[i] = caseOut{
							ID:        fmt.Sprintf("wpt-url-%04d", entries[i].Index),
							Outcome:   "divergence",
							Detail:    fmt.Sprintf("worker crashed/EOF: %v", err),
							OracleRef: fmt.Sprintf("WHATWG URL / WPT urltestdata.json #%d", entries[i].Index),
						}
						continue
					}
					results[i] = scoreEntry(entries[i], resp)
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
