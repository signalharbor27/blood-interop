package main

import (
	"bytes"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/renderer/html"
)

func TestCommonMarkSpecSelfVerificationAgainstGoldmark(t *testing.T) {
	examples, err := loadSpec()
	if err != nil {
		t.Fatalf("loadSpec: %v", err)
	}
	if len(examples) != 652 {
		t.Fatalf("expected 652 CommonMark 0.31.2 examples, got %d", len(examples))
	}

	md := goldmark.New(goldmark.WithRendererOptions(html.WithUnsafe(), html.WithXHTML()))
	cases := runExamples(examples, 4, func(_ int, src string) (string, error) {
		var buf bytes.Buffer
		if err := md.Convert([]byte(src), &buf); err != nil {
			return "", err
		}
		return buf.String(), nil
	})

	passed := 0
	for _, c := range cases {
		if c.Outcome == "pass" {
			passed++
		} else {
			t.Errorf("goldmark self-test failed %s: %s", c.ID, c.Detail)
		}
	}
	if passed != 652 {
		t.Fatalf("expected 652/652 goldmark passes, got %d/%d", passed, len(cases))
	}
}
