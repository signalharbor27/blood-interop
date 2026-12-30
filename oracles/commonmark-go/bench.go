package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/renderer/html"
)

type benchRow struct {
	Workload       string `json:"workload"`
	Engine         string `json:"engine"`
	Lang           string `json:"lang"`
	InputBytes     uint64 `json:"input_bytes"`
	OutputBytes    uint64 `json:"output_bytes"`
	Checksum       uint64 `json:"checksum"`
	Samples        uint64 `json:"samples"`
	ItersPerSample uint64 `json:"iters_per_sample"`
	MedianNs       uint64 `json:"median_ns"`
	P95Ns          uint64 `json:"p95_ns"`
	CvPctX10       uint64 `json:"cv_pct_x10"`
	RssKiB         uint64 `json:"rss_kib"`
	Note           string `json:"note"`
}

func fnv1a64Update(h uint64, b []byte) uint64 {
	for _, c := range b {
		h ^= uint64(c)
		h *= 0x0100000001b3
	}
	return h
}

func readVmHWMKiB() uint64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmHWM:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				v, _ := strconv.ParseUint(fields[1], 10, 64)
				return v
			}
		}
	}
	return 0
}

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

	runOnce := func() (uint64, uint64) {
		var outBytes uint64
		var h uint64 = 0xcbf29ce484222325
		for _, src := range rawInputs {
			buf.Reset()
			if err := md.Convert(src, &buf); err != nil {
				panic(err)
			}
			b := buf.Bytes()
			outBytes += uint64(len(b))
			h = fnv1a64Update(h, b)
		}
		return outBytes, h
	}

	w0 := time.Now()
	var wIters uint64
	var lastOut, lastCk uint64
	for time.Since(w0) < 120*time.Millisecond || wIters < 3 {
		lastOut, lastCk = runOnce()
		wIters++
	}
	avgNs := uint64(time.Since(w0).Nanoseconds()) / wIters
	if avgNs == 0 {
		avgNs = 1
	}
	iters := uint64(180_000_000) / avgNs
	if iters < 1 {
		iters = 1
	}

	const samples = 9
	perIter := make([]uint64, samples)
	for s := 0; s < samples; s++ {
		t0 := time.Now()
		for i := uint64(0); i < iters; i++ {
			lastOut, lastCk = runOnce()
		}
		perIter[s] = uint64(time.Since(t0).Nanoseconds()) / iters
	}
	sort.Slice(perIter, func(i, j int) bool { return perIter[i] < perIter[j] })
	var sum float64
	for _, x := range perIter {
		sum += float64(x)
	}
	mean := sum / float64(samples)
	var vsum float64
	for _, x := range perIter {
		d := float64(x) - mean
		vsum += d * d
	}
	cvX10 := uint64(math.Round((math.Sqrt(vsum/float64(samples)) / mean) * 1000.0))

	rows := []benchRow{{
		Workload:       "commonmark-652-corpus",
		Engine:         "go-goldmark-1.7.8",
		Lang:           "Go (goldmark)",
		InputBytes:     totalIn,
		OutputBytes:    lastOut,
		Checksum:       lastCk,
		Samples:        samples,
		ItersPerSample: iters,
		MedianNs:       perIter[samples/2],
		P95Ns:          perIter[samples-1],
		CvPctX10:       cvX10,
		RssKiB:         readVmHWMKiB(),
		Note:           "all 652 official CommonMark 0.31.2 examples, reused buffer",
	}}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rows)
}

func runGoldmarkBenchCLI() {
	if err := runGoldmarkBench(); err != nil {
		fmt.Fprintf(os.Stderr, "bench error: %v\n", err)
		os.Exit(2)
	}
}
