// Package benchutil provides the shared fair timing, RSS, FNV-1a, and BenchRow JSON
// engine for all Go reference oracles in blood-interop.
package benchutil

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	Fnv1aOffset = uint64(0xcbf29ce484222325)
	Fnv1aPrime  = uint64(0x0100000001b3)
	WarmupDur   = 120 * time.Millisecond
	SampleNs    = uint64(180_000_000)
	Samples     = 9
)

type Row struct {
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

func Fnv1a64Update(h uint64, b []byte) uint64 {
	for _, c := range b {
		h ^= uint64(c)
		h *= Fnv1aPrime
	}
	return h
}

func ReadVmHWMKiB() uint64 {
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

// RunTimed warms up >=120 ms, calibrates >=180 ms per sample, runs 9 samples,
// and emits a BenchRow with median, p95, CV%x10, and peak RSS.
func RunTimed(
	workload, engine, lang string,
	inputBytes uint64,
	note string,
	minWarmup uint64,
	fn func() (uint64, uint64, error),
) (Row, error) {
	return runTimed(workload, engine, lang, inputBytes, note, minWarmup, WarmupDur, SampleNs, Samples, fn)
}

func runTimed(
	workload, engine, lang string,
	inputBytes uint64,
	note string,
	minWarmup uint64,
	warmupDur time.Duration,
	sampleNs uint64,
	samples int,
	fn func() (uint64, uint64, error),
) (Row, error) {
	if minWarmup == 0 {
		minWarmup = 3
	}
	if samples < 1 {
		samples = Samples
	}
	w0 := time.Now()
	var wIters, lastOut, firstChecksum uint64
	var hasChecksum bool
	for time.Since(w0) < warmupDur || wIters < minWarmup {
		ob, ck, err := fn()
		if err != nil {
			return Row{}, err
		}
		if !hasChecksum {
			firstChecksum = ck
			hasChecksum = true
		} else if ck != firstChecksum {
			return Row{}, fmt.Errorf("benchmark %s (%s) checksum drift during warmup iter %d: got 0x%x, want 0x%x", workload, engine, wIters, ck, firstChecksum)
		}
		lastOut = ob
		wIters++
	}
	avgNs := uint64(time.Since(w0).Nanoseconds()) / wIters
	if avgNs == 0 {
		avgNs = 1
	}
	iters := sampleNs / avgNs
	if iters < 1 {
		iters = 1
	}

	perIter := make([]uint64, samples)
	for s := 0; s < samples; s++ {
		t0 := time.Now()
		for i := uint64(0); i < iters; i++ {
			ob, ck, err := fn()
			if err != nil {
				return Row{}, err
			}
			if !hasChecksum {
				firstChecksum = ck
				hasChecksum = true
			} else if ck != firstChecksum {
				return Row{}, fmt.Errorf("benchmark %s (%s) checksum drift at sample %d iter %d: got 0x%x, want 0x%x", workload, engine, s, i, ck, firstChecksum)
			}
			lastOut = ob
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
	cvX10 := uint64(0)
	if mean > 0 {
		cvX10 = uint64(math.Round((math.Sqrt(vsum/float64(samples)) / mean) * 1000.0))
	}
	return Row{
		Workload:       workload,
		Engine:         engine,
		Lang:           lang,
		InputBytes:     inputBytes,
		OutputBytes:    lastOut,
		Checksum:       firstChecksum,
		Samples:        uint64(samples),
		ItersPerSample: iters,
		MedianNs:       perIter[samples/2],
		P95Ns:          perIter[samples-1],
		CvPctX10:       cvX10,
		RssKiB:         ReadVmHWMKiB(),
		Note:           note,
	}, nil
}

func EmitJSON(rows []Row) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rows)
}
