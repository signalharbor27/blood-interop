package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

func TestHelperJSONWorker(t *testing.T) {
	if os.Getenv("GO_WANT_JSON_WORKER") != "1" {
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
		raw, err := base64.StdEncoding.DecodeString(req.RawB64)
		if err != nil {
			_ = enc.Encode(workerResp{OK: false, Error: err.Error()})
			continue
		}
		if !json.Valid(raw) {
			_ = enc.Encode(workerResp{OK: false, Error: "invalid json"})
			continue
		}
		_ = enc.Encode(workerResp{OK: true})
	}
	os.Exit(0)
}

func TestJSONTestSuiteProductionBatchAgainstGoStdlib(t *testing.T) {
	cases, err := loadSuite()
	if err != nil {
		t.Fatalf("loadSuite: %v", err)
	}
	if len(cases) != 318 {
		t.Fatalf("expected 318 JSONTestSuite cases, got %d", len(cases))
	}

	t.Setenv("GO_WANT_JSON_WORKER", "1")
	out, err := runBatchedSuite(cases, os.Args[0], []string{"-test.run=^TestHelperJSONWorker$"}, 4)
	if err != nil {
		t.Fatalf("runBatchedSuite: %v", err)
	}
	if len(out) != 318 {
		t.Fatalf("expected 318 results, got %d", len(out))
	}
	yPass := 0
	for i, r := range out {
		if cases[i].Kind == "y" && r.Outcome == "pass" {
			yPass++
		}
	}
	if yPass != 95 {
		t.Fatalf("expected Go encoding/json batch worker to accept all 95 y_ cases, got %d", yPass)
	}

	if s := scoreCase(jsonCase{ID: "n_bad", Kind: "n"}, true, ""); s.Outcome != "divergence" {
		t.Fatalf("expected n_ accept to diverge, got %+v", s)
	}
	if s := scoreCase(jsonCase{ID: "y_bad", Kind: "y"}, false, "err"); s.Outcome != "divergence" {
		t.Fatalf("expected y_ reject to diverge, got %+v", s)
	}
	if s := scoreCase(jsonCase{ID: "i_ok", Kind: "i"}, false, "err"); s.Outcome != "pass" {
		t.Fatalf("expected i_ clean reject to pass, got %+v", s)
	}
}

func TestGoJsonChecksumIndependentVectors(t *testing.T) {
	cases := []struct {
		raw  string
		want uint64
	}{
		{"1", 8},
		{"1.0", 8},
		{"-5", 2},
		{"-5.0", 2},
		{"-0.5", 9},
		{"1.5", 17},
		{`{"a":[1,1.0,-5,-5.0,-0.5,1.5]}`, 208},
	}
	for _, tc := range cases {
		var v any
		if err := json.Unmarshal([]byte(tc.raw), &v); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.raw, err)
		}
		if got := goJsonChecksum(v); got != tc.want {
			t.Fatalf("goJsonChecksum(%s) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}
