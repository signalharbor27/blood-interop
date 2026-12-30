package main

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestJSONTestSuiteIntegrityAndGoStdlibSelfCheck(t *testing.T) {
	cases, err := loadSuite()
	if err != nil {
		t.Fatalf("loadSuite: %v", err)
	}
	if len(cases) != 318 {
		t.Fatalf("expected 318 JSONTestSuite cases, got %d", len(cases))
	}

	// Self-verify parallel runner against Go stdlib encoding/json (validating all 95 y_ cases accept).
	out := runSuite(cases, 4, func(_ int, tc jsonCase) (bool, string, error) {
		raw, err := base64.StdEncoding.DecodeString(tc.RawB64)
		if err != nil {
			return false, "", err
		}
		if !json.Valid(raw) {
			return false, "invalid json", nil
		}
		return true, "", nil
	})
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
		t.Fatalf("expected Go encoding/json to accept all 95 y_ cases, got %d", yPass)
	}

	// Verify scoring rejects false-accept on n_ and false-reject on y_.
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
