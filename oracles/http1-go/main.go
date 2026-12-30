package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"blood-interop/oracles/benchutil"
)

func benchBody256() []byte {
	b := make([]byte, 256)
	for i := 0; i < 256; i++ {
		b[i] = byte((i*37 + 11) & 0xff)
	}
	return b
}

func serveHTTP1(addr string) error {
	body := benchBody256()
	mux := http.NewServeMux()
	mux.HandleFunc("/bench", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		h := benchutil.Fnv1a64Update(benchutil.Fnv1aOffset, data)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, "%s|%s|%d|%016x", r.Method, r.URL.Path, len(data), h)
	})

	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	port := lis.Addr().(*net.TCPAddr).Port
	fmt.Printf("READY %d go-net-http\n", port)
	_ = os.Stdout.Sync()

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	return srv.Serve(lis)
}

func runHTTP1BenchClient(target, engine, lang, note string) error {
	const conns = 8
	const reqsPerConn = 500
	const totalReqs = conns * reqsPerConn
	wantBody := benchBody256()

	tr := &http.Transport{
		MaxIdleConns:        conns * 2,
		MaxIdleConnsPerHost: conns * 2,
		MaxConnsPerHost:     conns * 2,
		DisableCompression:  true,
		ForceAttemptHTTP2:   false,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 10 * time.Second}
	urlStr := "http://" + target + "/bench"

	runBatch := func() (uint64, uint64, error) {
		var outs [conns]uint64
		var cks [conns]uint64
		var errs [conns]error
		var wg sync.WaitGroup
		wg.Add(conns)
		for c := 0; c < conns; c++ {
			go func(cid int) {
				defer wg.Done()
				h := benchutil.Fnv1aOffset
				var outN uint64
				buf := make([]byte, 512)
				for i := 0; i < reqsPerConn; i++ {
					resp, err := client.Get(urlStr)
					if err != nil {
						errs[cid] = fmt.Errorf("conn %d req %d: %w", cid, i, err)
						return
					}
					n, rerr := io.ReadFull(resp.Body, buf[:256])
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
					if resp.StatusCode != 200 || (rerr != nil && rerr != io.EOF) || n != 256 || !bytes.Equal(buf[:n], wantBody) {
						errs[cid] = fmt.Errorf("conn %d req %d bad resp status=%d n=%d err=%v", cid, i, resp.StatusCode, n, rerr)
						return
					}
					h = benchutil.Fnv1a64Update(h, buf[:n])
					outN += uint64(n)
				}
				outs[cid] = outN
				cks[cid] = h
			}(c)
		}
		wg.Wait()
		var totalOut, totalCk uint64
		for c := 0; c < conns; c++ {
			if errs[c] != nil {
				return 0, 0, errs[c]
			}
			totalOut += outs[c]
			totalCk += cks[c]
		}
		return totalOut, totalCk, nil
	}

	row, err := benchutil.RunTimed(
		"http1-keepalive-4000",
		engine,
		lang,
		uint64(totalReqs*256),
		note,
		2,
		runBatch,
	)
	if err != nil {
		return err
	}
	return benchutil.EmitJSON([]benchutil.Row{row})
}

type framingObs struct {
	Accepted     bool
	TransportErr bool
	Status       int
	Body         string
	Err          string
}

func sendRawHTTP1(target string, wire []byte) framingObs {
	conn, err := net.DialTimeout("tcp", target, 2*time.Second)
	if err != nil {
		return framingObs{TransportErr: true, Err: fmt.Sprintf("dial: %v", err)}
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(400 * time.Millisecond))
	if _, err := conn.Write(wire); err != nil {
		return framingObs{TransportErr: true, Err: fmt.Sprintf("write: %v", err)}
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		return framingObs{TransportErr: true, Status: 0, Err: err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	return framingObs{Accepted: ok, Status: resp.StatusCode, Body: strings.TrimSpace(string(body))}
}

type framingCase struct {
	ID                  string
	Wire                string
	StrictRFC9112Reject bool // RFC 9112 §6.3/§2.2 allows strict 400 even when Go/hyper accept
	MustRejectRFC9112   bool // RFC 9112 §3.2 MUST respond 400 regardless of oracle disagreement
}

func framingCorpus() []framingCase {
	return []framingCase{
		{"valid-get", "GET /echo HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n", false, false},
		{"valid-post-cl", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: 5\r\nConnection: close\r\n\r\nhello", false, false},
		{"valid-post-chunked", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n5\r\nhello\r\n0\r\n\r\n", false, false},
		{"valid-chunk-ext", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n5;ext=1\r\nhello\r\n0;last=yes\r\n\r\n", false, false},
		{"valid-chunk-upper-hex", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\nA\r\n0123456789\r\n0\r\n\r\n", false, false},
		{"valid-chunk-zero-pad", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n0005\r\nhello\r\n0000\r\n\r\n", false, false},
		// RFC 9112 §6.3 explicitly permits rejecting CL+TE with 400 to prevent request smuggling.
		{"smuggle-cl-te", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: 5\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n5\r\nhello\r\n0\r\n\r\n", true, false},
		{"smuggle-te-cl", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\nContent-Length: 5\r\nConnection: close\r\n\r\n5\r\nhello\r\n0\r\n\r\n", true, false},
		{"smuggle-dup-cl-diff", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: 5\r\nContent-Length: 6\r\nConnection: close\r\n\r\nhello!", false, false},
		{"smuggle-dup-cl-same", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: 5\r\nContent-Length: 5\r\nConnection: close\r\n\r\nhello", false, false},
		{"smuggle-cl-comma", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: 5, 5\r\nConnection: close\r\n\r\nhello", false, false},
		{"smuggle-cl-plus", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: +5\r\nConnection: close\r\n\r\nhello", false, false},
		{"smuggle-cl-minus", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: -5\r\nConnection: close\r\n\r\nhello", false, false},
		{"smuggle-cl-hex", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: 0x5\r\nConnection: close\r\n\r\nhello", false, false},
		{"smuggle-cl-overflow", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: 999999999999999999999999\r\nConnection: close\r\n\r\n", false, false},
		{"smuggle-cl-leading-space", "POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length : 5\r\nConnection: close\r\n\r\nhello", false, false},
		{"smuggle-space-before-colon", "GET /echo HTTP/1.1\r\nHost: localhost\r\nX-Test : 1\r\nConnection: close\r\n\r\n", false, false},
		{"smuggle-obs-fold-space", "GET /echo HTTP/1.1\r\nHost: localhost\r\nX-Test: a\r\n b\r\nConnection: close\r\n\r\n", false, false},
		{"smuggle-obs-fold-tab", "GET /echo HTTP/1.1\r\nHost: localhost\r\nX-Test: a\r\n\tb\r\nConnection: close\r\n\r\n", false, false},
		// RFC 9112 §2.2 requires CRLF; accepting bare LF is only optional leniency.
		{"smuggle-bare-lf-reqline", "GET /echo HTTP/1.1\nHost: localhost\r\nConnection: close\r\n\r\n", true, false},
		{"smuggle-bare-lf-header", "GET /echo HTTP/1.1\r\nHost: localhost\nConnection: close\r\n\r\n", true, false},
		{"smuggle-bare-cr-header", "GET /echo HTTP/1.1\r\nHost: localhost\rX-Bad: 1\r\nConnection: close\r\n\r\n", false, false},
		{"smuggle-nul-in-header", "GET /echo HTTP/1.1\r\nHost: localhost\r\nX-Nul: a\x00b\r\nConnection: close\r\n\r\n", false, false},
		// RFC 9112 §3.2: HTTP/1.1 server MUST respond 400 to missing or duplicate Host header.
		{"smuggle-missing-host-11", "GET /echo HTTP/1.1\r\nConnection: close\r\n\r\n", false, true},
		{"smuggle-dup-host", "GET /echo HTTP/1.1\r\nHost: a.example\r\nHost: b.example\r\nConnection: close\r\n\r\n", false, true},
		{"smuggle-double-space-reqline", "GET  /echo HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n", false, false},
		{"smuggle-tab-in-reqline", "GET\t/echo HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n", false, false},
		{"smuggle-te-chunked-chunked", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked, chunked\r\nConnection: close\r\n\r\n5\r\nhello\r\n0\r\n\r\n", false, false},
		{"smuggle-te-unknown", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: bogus\r\nConnection: close\r\n\r\n5\r\nhello\r\n0\r\n\r\n", false, false},
		{"smuggle-te-chunked-identity", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked, identity\r\nConnection: close\r\n\r\n5\r\nhello\r\n0\r\n\r\n", false, false},
		{"smuggle-te-obs-space", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding : chunked\r\nConnection: close\r\n\r\n5\r\nhello\r\n0\r\n\r\n", false, false},
		{"smuggle-chunk-bare-lf", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n5\nhello\n0\n\n", false, false},
		{"smuggle-chunk-neg-size", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n-5\r\nhello\r\n0\r\n\r\n", false, false},
		{"smuggle-chunk-plus-size", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n+5\r\nhello\r\n0\r\n\r\n", false, false},
		{"smuggle-chunk-space-before-size", "POST /echo HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n 5\r\nhello\r\n0\r\n\r\n", false, false},
		{"smuggle-bad-version", "GET /echo HTTP/1.9\r\nHost: localhost\r\nConnection: close\r\n\r\n", false, false},
	}
}

type diffCaseOut struct {
	ID        string `json:"id"`
	Outcome   string `json:"outcome"`
	Detail    string `json:"detail"`
	OracleRef string `json:"oracle_ref"`
}

type diffPayloadOut struct {
	OracleVersion string        `json:"oracle_version"`
	Cases         []diffCaseOut `json:"cases"`
}

func classifyFramingCase(tc framingCase, b, g, r framingObs, ref string) diffCaseOut {
	id := "h1-framing-" + tc.ID
	if g.TransportErr || r.TransportErr {
		return diffCaseOut{
			ID:        id,
			Outcome:   "oracle-bug",
			Detail:    fmt.Sprintf("oracle transport error: go=(err=%q) hyper=(err=%q)", g.Err, r.Err),
			OracleRef: ref,
		}
	}
	if b.TransportErr {
		return diffCaseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("Blood transport error (no HTTP status): err=%q vs go=(ok=%v st=%d) hyper=(ok=%v st=%d)", b.Err, g.Accepted, g.Status, r.Accepted, r.Status),
			OracleRef: ref,
		}
	}
	if tc.MustRejectRFC9112 {
		if !b.Accepted && b.Status == 400 {
			return diffCaseOut{
				ID:        id,
				Outcome:   "pass",
				Detail:    fmt.Sprintf("Blood enforced RFC 9112 MUST-reject (400; go=%d hyper=%d)", g.Status, r.Status),
				OracleRef: ref,
			}
		}
		return diffCaseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("Blood violated RFC 9112 MUST-reject: blood=(ok=%v st=%d body=%q) go=(st=%d) hyper=(st=%d)", b.Accepted, b.Status, b.Body, g.Status, r.Status),
			OracleRef: ref,
		}
	}
	oraclesAgree := g.Accepted == r.Accepted && (!g.Accepted || g.Body == r.Body)
	if !oraclesAgree {
		return diffCaseOut{
			ID:        id,
			Outcome:   "spec-ambiguous",
			Detail:    fmt.Sprintf("oracles disagree: blood=(ok=%v st=%d body=%q) go=(ok=%v st=%d body=%q) hyper=(ok=%v st=%d body=%q)", b.Accepted, b.Status, b.Body, g.Accepted, g.Status, g.Body, r.Accepted, r.Status, r.Body),
			OracleRef: ref,
		}
	}
	if b.Accepted == g.Accepted && (!b.Accepted || b.Body == g.Body) {
		detail := fmt.Sprintf("all 3 rejected (blood=%d go=%d hyper=%d)", b.Status, g.Status, r.Status)
		if b.Accepted {
			detail = fmt.Sprintf("all 3 accepted identically (%s)", b.Body)
		}
		return diffCaseOut{ID: id, Outcome: "pass", Detail: detail, OracleRef: ref}
	}
	if tc.StrictRFC9112Reject && !b.Accepted && b.Status == 400 && g.Accepted && r.Accepted {
		return diffCaseOut{
			ID:        id,
			Outcome:   "pass",
			Detail:    fmt.Sprintf("Blood strictly rejected RFC 9112 smuggling vector (400) while Go/hyper accepted (go=%d hyper=%d)", g.Status, r.Status),
			OracleRef: ref,
		}
	}
	return diffCaseOut{
		ID:        id,
		Outcome:   "divergence",
		Detail:    fmt.Sprintf("Blood disagrees with BOTH Go net/http and Rust hyper: blood=(ok=%v st=%d body=%q) vs go=(ok=%v st=%d body=%q) hyper=(ok=%v st=%d body=%q)", b.Accepted, b.Status, b.Body, g.Accepted, g.Status, g.Body, r.Accepted, r.Status, r.Body),
		OracleRef: ref,
	}
}

func evalDiffFraming(bloodTarget, goTarget, rustTarget string) diffPayloadOut {
	cases := framingCorpus()
	out := make([]diffCaseOut, len(cases))
	ref := "RFC 9112 + Go net/http + Rust hyper 1.13"

	jobs := make(chan int, len(cases))
	for i := range cases {
		jobs <- i
	}
	close(jobs)

	workers := 8
	if len(cases) < workers {
		workers = len(cases)
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				tc := cases[idx]
				raw := []byte(tc.Wire)
				var b, g, r framingObs
				var pwg sync.WaitGroup
				pwg.Add(3)
				go func() { defer pwg.Done(); b = sendRawHTTP1(bloodTarget, raw) }()
				go func() { defer pwg.Done(); g = sendRawHTTP1(goTarget, raw) }()
				go func() { defer pwg.Done(); r = sendRawHTTP1(rustTarget, raw) }()
				pwg.Wait()
				out[idx] = classifyFramingCase(tc, b, g, r, ref)
			}
		}()
	}
	wg.Wait()
	return diffPayloadOut{
		OracleVersion: "go-net-http+rust-hyper-1.13",
		Cases:         out,
	}
}

func runDiffFraming(bloodTarget, goTarget, rustTarget string) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(evalDiffFraming(bloodTarget, goTarget, rustTarget))
}

func main() {
	serve := flag.Bool("serve", false, "run Go net/http HTTP/1.1 server")
	addr := flag.String("addr", "127.0.0.1:0", "listen address for --serve")
	benchClient := flag.Bool("bench-client", false, "run 8x500 keep-alive HTTP/1.1 benchmark client")
	target := flag.String("target", "", "host:port for --bench-client")
	engine := flag.String("engine", "go-net-http-server", "engine label")
	lang := flag.String("lang", "Go (net/http)", "lang label")
	note := flag.String("note", "8 keep-alive conns x 500 GET /bench (256B)", "benchmark note")
	diffFraming := flag.Bool("diff-framing", false, "run 36-case 3-way RFC 9112 framing differential")
	bloodTarget := flag.String("blood-target", "", "Blood HTTP/1.1 server host:port")
	goTarget := flag.String("go-target", "", "Go net/http server host:port")
	rustTarget := flag.String("rust-target", "", "Rust hyper server host:port")
	flag.Parse()

	if *serve {
		if err := serveHTTP1(*addr); err != nil {
			fmt.Fprintf(os.Stderr, "http1 serve error: %v\n", err)
			os.Exit(2)
		}
		return
	}
	if *benchClient {
		if *target == "" {
			fmt.Fprintln(os.Stderr, "--target required")
			os.Exit(2)
		}
		if err := runHTTP1BenchClient(*target, *engine, *lang, *note); err != nil {
			fmt.Fprintf(os.Stderr, "http1 bench error: %v\n", err)
			os.Exit(2)
		}
		return
	}
	if *diffFraming {
		if *bloodTarget == "" || *goTarget == "" || *rustTarget == "" {
			fmt.Fprintln(os.Stderr, "--blood-target, --go-target, and --rust-target required")
			os.Exit(2)
		}
		if err := runDiffFraming(*bloodTarget, *goTarget, *rustTarget); err != nil {
			fmt.Fprintf(os.Stderr, "http1 diff error: %v\n", err)
			os.Exit(2)
		}
		return
	}
	fmt.Fprintln(os.Stderr, "specify --serve, --bench-client, or --diff-framing")
	os.Exit(2)
}
