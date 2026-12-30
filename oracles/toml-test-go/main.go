package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	tomltest "github.com/toml-lang/toml-test/v2"
)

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
	TomlB64 string `json:"toml_b64"`
	Spec    string `json:"spec"`
}

type workerResp struct {
	OK    bool   `json:"ok"`
	JSON  string `json:"json"`
	Error string `json:"error"`
}

type workerProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	broken bool
}

func startWorker(binPath string) (*workerProc, error) {
	cmd := exec.Command(binPath, "toml-worker")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &workerProc{
		cmd:    cmd,
		stdin:  stdin,
		stdout: bufio.NewReaderSize(stdoutPipe, 256*1024),
	}, nil
}

func (w *workerProc) close() {
	if w == nil {
		return
	}
	_ = w.stdin.Close()
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
		_ = w.cmd.Wait()
	}
}

func (w *workerProc) decode(input string, spec string) (string, bool, error) {
	if w.broken {
		return "", true, fmt.Errorf("worker retired")
	}
	line, err := json.Marshal(workerReq{
		TomlB64: base64.StdEncoding.EncodeToString([]byte(input)),
		Spec:    spec,
	})
	if err != nil {
		w.broken = true
		return "", true, err
	}
	line = append(line, '\n')
	if _, err := w.stdin.Write(line); err != nil {
		w.broken = true
		return "", true, fmt.Errorf("worker stdin write: %w", err)
	}
	replyLine, err := w.stdout.ReadBytes('\n')
	if err != nil {
		w.broken = true
		return "", true, fmt.Errorf("worker stdout read: %w", err)
	}
	var resp workerResp
	if err := json.Unmarshal(replyLine, &resp); err != nil {
		w.broken = true
		return "", true, fmt.Errorf("worker bad json: %w", err)
	}
	if !resp.OK {
		return resp.Error, true, nil
	}
	return resp.JSON, false, nil
}

type pooledParser struct {
	binPath string
	spec    string
	pool    chan *workerProc
	mu      sync.Mutex
	all     []*workerProc
}

func newPooledParser(binPath, spec string, width int) (*pooledParser, error) {
	if width < 1 {
		width = 1
	}
	p := &pooledParser{
		binPath: binPath,
		spec:    spec,
		pool:    make(chan *workerProc, width),
	}
	for i := 0; i < width; i++ {
		w, err := startWorker(binPath)
		if err != nil {
			p.closeAll()
			return nil, err
		}
		p.all = append(p.all, w)
		p.pool <- w
	}
	return p, nil
}

func (p *pooledParser) closeAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, w := range p.all {
		w.close()
	}
	p.all = nil
}

func (p *pooledParser) Run(_ context.Context, input string) (int, string, bool, error) {
	w := <-p.pool
	out, isErr, fatal := w.decode(input, p.spec)
	pid := 0
	if w.cmd != nil && w.cmd.Process != nil {
		pid = w.cmd.Process.Pid
	}
	if fatal != nil {
		w.close()
		nw, err := startWorker(p.binPath)
		if err == nil {
			p.mu.Lock()
			p.all = append(p.all, nw)
			p.mu.Unlock()
			p.pool <- nw
		} else {
			p.pool <- w
		}
		return pid, "", true, fatal
	}
	p.pool <- w
	return pid, out, isErr, nil
}

func (p *pooledParser) Cmd() []string {
	return []string{p.binPath, "toml-worker"}
}

func tomlTestVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "v2.2.0"
	}
	for _, dep := range info.Deps {
		if dep.Path == "github.com/toml-lang/toml-test/v2" {
			return dep.Version
		}
	}
	return "v2.2.0"
}

func runSpecVersion(parser tomltest.Parser, version string, parallel int) ([]caseOut, error) {
	runner := tomltest.Runner{
		Files:    tomltest.TestCases(),
		Decoder:  parser,
		Version:  version,
		Parallel: parallel,
		Timeout:  5 * time.Second,
	}
	res, err := runner.Run()
	if err != nil {
		return nil, err
	}
	var cases []caseOut
	ref := fmt.Sprintf("toml-lang/toml-test@%s (TOML %s)", tomlTestVersion(), version)
	for _, tc := range res.Tests {
		if tc.Skipped {
			continue
		}
		id := fmt.Sprintf("toml-%s/%s", version, tc.Path)
		if tc.Failed() {
			detail := strings.ReplaceAll(strings.TrimSpace(tc.Failure), "\n", " | ")
			cases = append(cases, caseOut{
				ID:        id,
				Outcome:   "divergence",
				Detail:    detail,
				OracleRef: ref,
			})
		} else {
			cases = append(cases, caseOut{
				ID:        id,
				Outcome:   "pass",
				Detail:    fmt.Sprintf("TOML %s %s matched official toml-test oracle", version, tc.Path),
				OracleRef: ref,
			})
		}
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].ID < cases[j].ID })
	return cases, nil
}

func main() {
	benchPath := flag.String("bench", "", "optional path to TOML fixture for BurntSushi/toml benchmark")
	workerBin := flag.String("worker-bin", "", "path to blood-interop binary implementing `toml-worker`")
	versionsFlag := flag.String("versions", "1.0.0,1.1.0", "comma-separated TOML spec versions to test")
	parallel := flag.Int("parallel", 4, "number of persistent worker processes")
	flag.Parse()

	if *benchPath != "" {
		if err := runBurntSushiBench(*benchPath); err != nil {
			fmt.Fprintf(os.Stderr, "bench error: %v\n", err)
			os.Exit(2)
		}
		return
	}

	if *workerBin == "" {
		fmt.Fprintln(os.Stderr, "error: --worker-bin is required")
		os.Exit(2)
	}

	var allCases []caseOut
	for _, rawVer := range strings.Split(*versionsFlag, ",") {
		ver := strings.TrimSpace(rawVer)
		if ver == "" {
			continue
		}
		parser, err := newPooledParser(*workerBin, ver, *parallel)
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to start worker pool for %s: %v\n", ver, err)
			os.Exit(2)
		}
		cases, err := runSpecVersion(parser, ver, *parallel)
		parser.closeAll()
		if err != nil {
			fmt.Fprintf(os.Stderr, "toml-test runner failed for %s: %v\n", ver, err)
			os.Exit(2)
		}
		allCases = append(allCases, cases...)
	}

	payload := payloadOut{
		OracleVersion: "toml-test-" + tomlTestVersion(),
		Cases:         allCases,
	}
	if err := json.NewEncoder(os.Stdout).Encode(payload); err != nil {
		fmt.Fprintf(os.Stderr, "encode json: %v\n", err)
		os.Exit(2)
	}
}
