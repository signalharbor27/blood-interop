package main

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/summerwind/h2spec/spec"
	xhttp2 "golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
)

func TestH2SpecAgainstGoH2C(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("hello h2spec self-test"))
	})

	h2s := &xhttp2.Server{}
	srv := &http.Server{Handler: h2c.NewHandler(mux, h2s)}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer srv.Close()
	go func() {
		_ = srv.Serve(ln)
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	// Cover generic + http2 + strict-mode test collection against Go x/net/http2/h2c.
	payload, err := runH2Spec("127.0.0.1", port, 2*time.Second, true, []string{"generic/1", "http2/6.7", "http2/6.9.2"})
	if err != nil {
		t.Fatalf("runH2Spec: %v", err)
	}
	if len(payload.Cases) < 4 {
		t.Fatalf("expected >=4 h2spec cases across generic/http2, got %d", len(payload.Cases))
	}
	sawHttp2 := false
	for _, c := range payload.Cases {
		if strings.HasPrefix(c.ID, "http2/") {
			sawHttp2 = true
		}
		if c.Outcome != "pass" {
			t.Fatalf("expected Go x/net/http2 h2c to pass %s, got %s (%s)", c.ID, c.Outcome, c.Detail)
		}
	}
	if !sawHttp2 {
		t.Fatalf("expected at least one http2/* case in self-test")
	}

	// Verify strict-only tests run when strict=true (http2/5.4.1 has 1 non-strict + 1 strict case).
	nonStrict, err := runH2Spec("127.0.0.1", port, 2*time.Second, false, []string{"http2/5.4.1"})
	if err != nil {
		t.Fatalf("runH2Spec non-strict: %v", err)
	}
	withStrict, err := runH2Spec("127.0.0.1", port, 2*time.Second, true, []string{"http2/5.4.1"})
	if err != nil {
		t.Fatalf("runH2Spec strict: %v", err)
	}
	if len(withStrict.Cases) <= len(nonStrict.Cases) {
		t.Fatalf("expected strict=true to add cases under http2/5.4.1 (nonStrict=%d strict=%d)", len(nonStrict.Cases), len(withStrict.Cases))
	}

	// Verify collectGroup reports StrictTests failures from strict TestGroups as well.
	strictGrp := &spec.TestGroup{Key: "strictgrp", Strict: true}
	strictGrp.AddTestCase(&spec.TestCase{
		Desc: "strict group failure",
		Result: &spec.TestResult{
			Failed: true,
			Error:  fmt.Errorf("strict mismatch"),
		},
	})
	var collected []caseOut
	collectGroup(strictGrp, &collected)
	if len(collected) != 1 || collected[0].Outcome != "divergence" || !strings.Contains(collected[0].ID, "/strict/") {
		t.Fatalf("expected strict group failure to be collected, got %+v", collected)
	}
}
