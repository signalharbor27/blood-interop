package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/renderer/html"
)

func TestHelperGoldmarkWorker(t *testing.T) {
	if os.Getenv("GO_WANT_GOLDMARK_WORKER") != "1" {
		return
	}
	md := goldmark.New(goldmark.WithRendererOptions(html.WithUnsafe(), html.WithXHTML()))
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(os.Stdout)
	for sc.Scan() {
		var req workerReq
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(workerResp{OK: false, Error: err.Error()})
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(req.MdB64)
		if err != nil {
			_ = enc.Encode(workerResp{OK: false, Error: err.Error()})
			continue
		}
		var buf bytes.Buffer
		if err := md.Convert(raw, &buf); err != nil {
			_ = enc.Encode(workerResp{OK: false, Error: err.Error()})
			continue
		}
		_ = enc.Encode(workerResp{
			OK:      true,
			HTMLB64: base64.StdEncoding.EncodeToString(buf.Bytes()),
		})
	}
	os.Exit(0)
}

func TestCommonMarkProductionBatchPipelineAgainstGoldmark(t *testing.T) {
	examples, err := loadSpec()
	if err != nil {
		t.Fatalf("loadSpec: %v", err)
	}
	if len(examples) != 652 {
		t.Fatalf("expected 652 CommonMark 0.31.2 examples, got %d", len(examples))
	}

	t.Setenv("GO_WANT_GOLDMARK_WORKER", "1")
	cases, err := runBatchedSpec(examples, os.Args[0], []string{"-test.run=^TestHelperGoldmarkWorker$"}, 4)
	if err != nil {
		t.Fatalf("runBatchedSpec: %v", err)
	}
	passed := 0
	for _, c := range cases {
		if c.Outcome == "pass" {
			passed++
		} else {
			t.Errorf("goldmark batch self-test failed %s: %s", c.ID, c.Detail)
		}
	}
	if passed != 652 {
		t.Fatalf("expected 652/652 goldmark passes, got %d/%d", passed, len(cases))
	}

	// Verify scorer flags HTML mismatches as divergences.
	badLine, _ := json.Marshal(workerResp{OK: true, HTMLB64: base64.StdEncoding.EncodeToString([]byte("<p>wrong</p>\n"))})
	if res := scoreExample(examples[0], badLine); res.Outcome != "divergence" {
		t.Fatalf("expected mismatched HTML to diverge, got %+v", res)
	}
}
