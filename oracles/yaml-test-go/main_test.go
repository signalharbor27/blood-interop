package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestHelperYamlWorker(t *testing.T) {
	if os.Getenv("GO_WANT_YAML_WORKER") != "1" {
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
		raw, err := base64.StdEncoding.DecodeString(req.YamlB64)
		if err != nil {
			_ = enc.Encode(workerResp{OK: false, Error: err.Error()})
			continue
		}
		var node yaml.Node
		if err := yaml.Unmarshal(raw, &node); err != nil {
			_ = enc.Encode(workerResp{OK: false, Error: err.Error()})
			continue
		}
		_ = enc.Encode(workerResp{
			OK:        true,
			EventsB64: base64.StdEncoding.EncodeToString([]byte("+STR\n-STR\n")),
		})
	}
	os.Exit(0)
}

func TestYamlProductionBatchPipelineAndScorer(t *testing.T) {
	cases, err := loadSuite()
	if err != nil {
		t.Fatalf("loadSuite: %v", err)
	}
	if len(cases) != 402 {
		t.Fatalf("expected 402 yaml-test-suite cases, got %d", len(cases))
	}

	// Run real production batch worker pool against a real gopkg.in/yaml.v3 subprocess.
	t.Setenv("GO_WANT_YAML_WORKER", "1")
	subset := cases[:32]
	out, err := runBatchedSuite(subset, os.Args[0], []string{"-test.run=^TestHelperYamlWorker$"}, 2)
	if err != nil {
		t.Fatalf("runBatchedSuite: %v", err)
	}
	if len(out) != len(subset) {
		t.Fatalf("got %d results, want %d", len(out), len(subset))
	}
	for _, r := range out {
		if r.Outcome == "oracle-bug" {
			t.Fatalf("unexpected oracle-bug in production batch path: %+v", r)
		}
	}

	// Verify faulty responses are flagged as divergences (both false-accept and wrong events).
	badInvalid := scoreCase(yamlCase{ID: "ERR1", Name: "bad", ExpectFail: true}, true, "+STR\n-STR\n", "")
	if badInvalid.Outcome != "divergence" {
		t.Fatalf("expected false-accept on invalid YAML to diverge, got %+v", badInvalid)
	}
	badValid := scoreCase(yamlCase{ID: "OK1", Name: "ok", TestEvent: "+STR\n=VAL :a\n-STR\n"}, true, "+STR\n=VAL :b\n-STR\n", "")
	if badValid.Outcome != "divergence" {
		t.Fatalf("expected event mismatch on valid YAML to diverge, got %+v", badValid)
	}
	goodValid := scoreCase(yamlCase{ID: "OK2", Name: "ok", TestEvent: "+STR\n=VAL :a\n-STR\n"}, true, "+STR\r\n=VAL :a\r\n-STR\r\n", "")
	if goodValid.Outcome != "pass" {
		t.Fatalf("expected matching events to pass, got %+v", goodValid)
	}
}
