package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestHTTP1OracleServeAndFramingSelfCheck(t *testing.T) {
	body := benchBody256()
	mux := http.NewServeMux()
	mux.HandleFunc("/bench", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, "%s|%s|%d", r.Method, r.URL.Path, len(data))
	})
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	go func() { _ = srv.Serve(lis) }()
	defer func() { _ = srv.Close() }()

	addr := lis.Addr().String()
	okObs := sendRawHTTP1(addr, []byte("POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: 5\r\nConnection: close\r\n\r\nhello"))
	if !okObs.Accepted || okObs.Body != "POST|/echo|5" {
		t.Fatalf("expected valid POST accepted, got %+v", okObs)
	}
	badObs := sendRawHTTP1(addr, []byte("POST /echo HTTP/1.1\r\nHost: localhost\r\nContent-Length: 5\r\nContent-Length: 6\r\nConnection: close\r\n\r\nhello!"))
	if badObs.Accepted || badObs.TransportErr {
		t.Fatalf("expected conflicting Content-Length cleanly rejected with HTTP status, got %+v", badObs)
	}

	// Dead port must fail closed: oracle failure -> oracle-bug, Blood failure -> divergence.
	deadLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := deadLis.Addr().String()
	_ = deadLis.Close()

	allDead := evalDiffFraming(deadAddr, deadAddr, deadAddr)
	for _, c := range allDead.Cases {
		if c.Outcome != "oracle-bug" {
			t.Fatalf("expected all-dead servers to produce oracle-bug, got %+v", c)
		}
	}
	bloodDead := evalDiffFraming(deadAddr, addr, addr)
	for _, c := range bloodDead.Cases {
		if c.Outcome != "divergence" {
			t.Fatalf("expected unreachable Blood server to produce divergence, got %+v", c)
		}
	}

	// RFC 9112 §3.2 MUST-reject (missing Host) must fail Blood if it returns 200 even when Go & hyper disagree.
	mustCase := framingCase{ID: "smuggle-missing-host-11", MustRejectRFC9112: true}
	if got := classifyFramingCase(mustCase, framingObs{Accepted: true, Status: 200}, framingObs{Accepted: false, Status: 400}, framingObs{Accepted: true, Status: 200}, "ref"); got.Outcome != "divergence" {
		t.Fatalf("expected Blood accepting missing-host-11 to diverge even when oracles disagree, got %+v", got)
	}
	if got := classifyFramingCase(mustCase, framingObs{Accepted: false, Status: 400}, framingObs{Accepted: false, Status: 400}, framingObs{Accepted: true, Status: 200}, "ref"); got.Outcome != "pass" {
		t.Fatalf("expected Blood rejecting missing-host-11 with 400 to pass, got %+v", got)
	}
}
