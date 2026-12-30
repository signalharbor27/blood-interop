package workerpool

import (
	"bufio"
	"fmt"
	"io"
	"os/exec"
	"sync"
)

// CaseOut is the canonical per-case JSON shape emitted by every Go conformance oracle.
type CaseOut struct {
	ID        string `json:"id"`
	Outcome   string `json:"outcome"`
	Detail    string `json:"detail"`
	OracleRef string `json:"oracle_ref"`
}

// PayloadOut is the canonical top-level JSON payload emitted by every Go conformance oracle.
type PayloadOut struct {
	OracleVersion string    `json:"oracle_version"`
	Cases         []CaseOut `json:"cases"`
}

// Worker owns one persistent NDJSON child process with buffered stdin/stdout pipes.
type Worker struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	writer *bufio.Writer
	reader *bufio.Reader
}

// Spawn starts a persistent worker process.
func Spawn(bin string, args []string) (*Worker, error) {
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
	return &Worker{
		cmd:    cmd,
		stdin:  stdin,
		writer: bufio.NewWriterSize(stdin, 64*1024),
		reader: bufio.NewReaderSize(stdout, 64*1024),
	}, nil
}

// Close closes stdin and reaps the child process.
func (w *Worker) Close() {
	if w == nil || w.cmd == nil {
		return
	}
	_ = w.stdin.Close()
	_ = w.cmd.Wait()
	w.cmd = nil
}

// CallBatch pipelines a batch of NDJSON request lines in one flushed write and reads matching replies.
func (w *Worker) CallBatch(reqs [][]byte) ([][]byte, error) {
	for _, req := range reqs {
		if _, err := w.writer.Write(req); err != nil {
			return nil, err
		}
		if err := w.writer.WriteByte('\n'); err != nil {
			return nil, err
		}
	}
	if err := w.writer.Flush(); err != nil {
		return nil, err
	}
	out := make([][]byte, len(reqs))
	for i := range reqs {
		line, err := w.reader.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		out[i] = line
	}
	return out, nil
}

// CallOne sends one NDJSON request line and reads one reply line.
func (w *Worker) CallOne(req []byte) ([]byte, error) {
	lines, err := w.CallBatch([][]byte{req})
	if err != nil {
		return nil, err
	}
	return lines[0], nil
}

// RunBatched distributes items across persistent worker processes in pipelined chunks.
// If any chunk fails mid-batch (e.g. a worker crashes or hits EOF), the broken worker is
// reaped and replaced and the chunk is re-run one item at a time to isolate the exact
// offending item as crashScore(item, err) without poisoning sibling items.
func RunBatched[T any](
	items []T,
	workers int,
	chunkSize int,
	spawn func() (*Worker, error),
	encode func(T) ([]byte, error),
	score func(T, []byte) CaseOut,
	crashScore func(T, error) CaseOut,
) ([]CaseOut, error) {
	results := make([]CaseOut, len(items))
	if len(items) == 0 {
		return results, nil
	}
	if workers < 1 {
		workers = 1
	}
	if workers > len(items) {
		workers = len(items)
	}
	if chunkSize < 1 {
		chunkSize = 1
	}

	pool := make([]*Worker, 0, workers)
	for i := 0; i < workers; i++ {
		w, err := spawn()
		if err != nil {
			for _, prev := range pool {
				prev.Close()
			}
			return nil, fmt.Errorf("spawn worker %d: %w", i, err)
		}
		pool = append(pool, w)
	}
	defer func() {
		for _, w := range pool {
			w.Close()
		}
	}()

	type chunk struct{ start, end int }
	chunks := make(chan chunk, (len(items)+chunkSize-1)/chunkSize)
	for s := 0; s < len(items); s += chunkSize {
		e := s + chunkSize
		if e > len(items) {
			e = len(items)
		}
		chunks <- chunk{start: s, end: e}
	}
	close(chunks)

	var wg sync.WaitGroup
	wg.Add(workers)
	for wi := 0; wi < workers; wi++ {
		go func(idx int) {
			defer wg.Done()
			w := pool[idx]
			for ch := range chunks {
				n := ch.end - ch.start
				reqs := make([][]byte, n)
				encFailed := false
				for i := 0; i < n; i++ {
					b, err := encode(items[ch.start+i])
					if err != nil {
						results[ch.start+i] = crashScore(items[ch.start+i], fmt.Errorf("encode request: %w", err))
						encFailed = true
					}
					reqs[i] = b
				}
				if !encFailed && w != nil {
					resps, err := w.CallBatch(reqs)
					if err == nil {
						for i := 0; i < n; i++ {
							results[ch.start+i] = score(items[ch.start+i], resps[i])
						}
						continue
					}
					// Batch failed: reap broken worker and isolate item-by-item on fresh workers.
					w.Close()
					w = nil
					pool[idx] = nil
				}
				for i := 0; i < n; i++ {
					if reqs[i] == nil {
						continue
					}
					if w == nil {
						nw, serr := spawn()
						if serr != nil {
							results[ch.start+i] = crashScore(items[ch.start+i], fmt.Errorf("respawn failed: %w", serr))
							continue
						}
						w = nw
						pool[idx] = nw
					}
					line, err := w.CallOne(reqs[i])
					if err != nil {
						w.Close()
						w = nil
						pool[idx] = nil
						results[ch.start+i] = crashScore(items[ch.start+i], err)
						continue
					}
					results[ch.start+i] = score(items[ch.start+i], line)
				}
			}
		}(wi)
	}
	wg.Wait()
	return results, nil
}
