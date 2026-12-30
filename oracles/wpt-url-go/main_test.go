package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"testing"
)

func TestHelperURLWorker(t *testing.T) {
	if os.Getenv("GO_WANT_URL_WORKER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(os.Stdout)
	for sc.Scan() {
		var req workerReq
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(workerResp{OK: false, Error: err.Error()})
			continue
		}
		rawIn, _ := base64.StdEncoding.DecodeString(req.InputB64)
		u, err := url.Parse(string(rawIn))
		if err != nil || u.Scheme == "" {
			_ = enc.Encode(workerResp{OK: false, Error: "invalid"})
			continue
		}
		_ = enc.Encode(workerResp{
			OK:       true,
			Href:     u.String(),
			Protocol: u.Scheme + ":",
			Host:     u.Host,
			Hostname: u.Hostname(),
			Port:     u.Port(),
			Pathname: u.Path,
		})
	}
	os.Exit(0)
}

func TestWPTURLProductionBatchAndScorer(t *testing.T) {
	entries, err := loadWPT()
	if err != nil {
		t.Fatalf("loadWPT: %v", err)
	}
	if len(entries) != 987 {
		t.Fatalf("expected 987 WPT URL entries, got %d", len(entries))
	}

	// Exercise the real production batch worker pool against a real Go net/url subprocess.
	t.Setenv("GO_WANT_URL_WORKER", "1")
	subset := entries[:32]
	out, err := runBatchedWPT(subset, os.Args[0], []string{"-test.run=^TestHelperURLWorker$"}, 2)
	if err != nil {
		t.Fatalf("runBatchedWPT: %v", err)
	}
	if len(out) != len(subset) {
		t.Fatalf("got %d results, want %d", len(out), len(subset))
	}
	for _, r := range out {
		if r.Outcome == "oracle-bug" {
			t.Fatalf("unexpected oracle-bug in production batch path: %+v", r)
		}
	}

	if s := scoreEntry(wptEntry{Index: 1, Input: "http://f:b", Failure: true}, workerResp{OK: true, Href: "http://f/"}); s.Outcome != "divergence" {
		t.Fatalf("expected false-accept to diverge, got %+v", s)
	}
	wantOrig := "https://example.org"
	if s := scoreEntry(wptEntry{Index: 2, Href: "https://example.org/", Origin: &wantOrig}, workerResp{OK: true, Href: "https://example.org/", Origin: "null"}); s.Outcome != "divergence" {
		t.Fatalf("expected origin mismatch to diverge, got %+v", s)
	}
}
