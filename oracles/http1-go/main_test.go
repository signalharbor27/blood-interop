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
	if badObs.Accepted {
		t.Fatalf("expected conflicting Content-Length rejected, got %+v", badObs)
	}
}
