package main

import (
	"crypto/tls"
	"net"
	"path/filepath"
	"testing"
)

func TestTLSGoServerClientSelfRoundtrip(t *testing.T) {
	dir := t.TempDir()
	pki, err := generatePKI()
	if err != nil {
		t.Fatalf("generatePKI: %v", err)
	}
	if err := writePKIFixtures(dir, pki); err != nil {
		t.Fatalf("writePKIFixtures: %v", err)
	}
	cfg, err := makeServerTLSConfig(dir)
	if err != nil {
		t.Fatalf("makeServerTLSConfig: %v", err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handleEchoConn(c)
		}
	}()

	addr := ln.Addr().(*net.TCPAddr).String()
	payload, err := runClientSuite(addr, filepath.Join(dir, "ca.pem"))
	if err != nil {
		t.Fatalf("runClientSuite: %v", err)
	}
	if len(payload.Cases) != 12 {
		t.Fatalf("got %d cases, want 12", len(payload.Cases))
	}
	for _, c := range payload.Cases {
		if c.Outcome != "pass" {
			t.Errorf("case %s: outcome=%s detail=%s", c.ID, c.Outcome, c.Detail)
		}
	}
}

func TestX509OracleVectors(t *testing.T) {
	pki, err := generatePKI()
	if err != nil {
		t.Fatalf("generatePKI: %v", err)
	}
	cases, err := buildX509Cases(pki)
	if err != nil {
		t.Fatalf("buildX509Cases: %v", err)
	}
	if len(cases) != 18 {
		t.Fatalf("got %d x509 cases, want 18", len(cases))
	}
	var sawClientOnlyEKU bool
	for _, tc := range cases {
		if tc.id == "neg-eku-client-only" {
			sawClientOnlyEKU = true
		}
		got, reason := verifyInGoX509(tc)
		if got != tc.wantAccept {
			t.Errorf("x509 case %s (%s): got ok=%v (%s), want %v", tc.id, tc.note, got, reason, tc.wantAccept)
		}
	}
	if !sawClientOnlyEKU {
		t.Errorf("expected neg-eku-client-only case in x509 matrix")
	}
}
