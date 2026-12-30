package main

import (
	"bytes"
	"fmt"
	"os"

	"blood-interop/oracles/benchutil"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/renderer/html"
)

func runGoldmarkBench() error {
	examples, err := loadSpec()
	if err != nil {
		return err
	}
	var totalIn uint64
	rawInputs := make([][]byte, len(examples))
	for i, ex := range examples {
		rawInputs[i] = []byte(ex.Markdown)
		totalIn += uint64(len(rawInputs[i]))
	}
	md := goldmark.New(goldmark.WithRendererOptions(html.WithUnsafe(), html.WithXHTML()))
	var buf bytes.Buffer
	buf.Grow(4096)

	row, err := benchutil.RunTimed(
		"commonmark-652-corpus",
		"go-goldmark-1.7.8",
		"Go (goldmark)",
		totalIn,
		"all 652 official CommonMark 0.31.2 examples, reused buffer",
		3,
		func() (uint64, uint64, error) {
			var outBytes uint64
			h := benchutil.Fnv1aOffset
			for _, src := range rawInputs {
				buf.Reset()
				if err := md.Convert(src, &buf); err != nil {
					return 0, 0, err
				}
				b := buf.Bytes()
				outBytes += uint64(len(b))
				h = benchutil.Fnv1a64Update(h, b)
			}
			return outBytes, h, nil
		},
	)
	if err != nil {
		return err
	}
	return benchutil.EmitJSON([]benchutil.Row{row})
}

func runGoldmarkBenchCLI() {
	if err := runGoldmarkBench(); err != nil {
		fmt.Fprintf(os.Stderr, "bench error: %v\n", err)
		os.Exit(2)
	}
}
