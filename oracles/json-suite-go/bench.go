package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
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

func goJsonChecksum(v any) uint64 {
	switch t := v.(type) {
	case nil:
		return 1
	case bool:
		if t {
			return 3
		}
		return 2
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return uint64(i) + 7
		}
		return 11
	case string:
		return uint64(len(t))*31 + 13
	case []any:
		acc := uint64(len(t)) * 17
		for _, el := range t {
			acc += goJsonChecksum(el)
		}
		return acc
	case map[string]any:
		acc := uint64(len(t)) * 23
		for k, val := range t {
			acc += uint64(len(k)) * 37
			acc += goJsonChecksum(val)
		}
		return acc
	default:
		return 5
	}
}

func runGoJSONBench(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	runOnce := func() (uint64, uint64) {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			panic(err)
		}
		return uint64(len(raw)), goJsonChecksum(v)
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
		Workload:       "json-8k-parse",
		Engine:         "go-encoding-json",
		Lang:           "Go (stdlib)",
		InputBytes:     uint64(len(raw)),
		OutputBytes:    lastOut,
		Checksum:       lastCk,
		Samples:        samples,
		ItersPerSample: iters,
		MedianNs:       perIter[samples/2],
		P95Ns:          perIter[samples-1],
		CvPctX10:       cvX10,
		RssKiB:         readVmHWMKiB(),
		Note:           "DOM Value decode + structural checksum",
	}}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rows)
}
