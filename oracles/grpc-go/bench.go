package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/reflect/protoreflect"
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

func benchReadVmHWMKiB() uint64 {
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

func benchFnv1a64Update(h uint64, b []byte) uint64 {
	for _, c := range b {
		h ^= uint64(c)
		h *= 0x0100000001b3
	}
	return h
}

func runBenchClientCLI(target, workload, note string) int {
	if err := runBenchClient(target, workload, note); err != nil {
		fmt.Fprintf(os.Stderr, "grpc bench error: %v\n", err)
		return 2
	}
	return 0
}

func runBenchClient(target, workload, note string) error {
	const rpcsPerBatch = 1000
	const payloadLen = 256

	conn, err := grpc.NewClient(
		target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	// Prebuild 1000 deterministic 256-byte payloads (same byte formula in Blood client).
	payloads := make([][]byte, rpcsPerBatch)
	for i := 0; i < rpcsPerBatch; i++ {
		p := make([]byte, payloadLen)
		for j := 0; j < payloadLen; j++ {
			p[j] = byte((i*31 + j) & 0xff)
		}
		payloads[i] = p
	}

	runBatch := func() (uint64, uint64, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var h uint64 = 0xcbf29ce484222325
		var totalOut uint64
		req := newMsg("EchoRequest")
		resp := newMsg("EchoResponse")
		for i := 0; i < rpcsPerBatch; i++ {
			setField(req, "payload", protoreflect.ValueOfBytes(payloads[i]))
			setField(req, "seq", protoreflect.ValueOfUint32(uint32(i)))
			resp.Reset()
			if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", req, resp); err != nil {
				return 0, 0, fmt.Errorf("rpc %d failed: %w", i, err)
			}
			got := getField(resp, "payload").Bytes()
			if len(got) != payloadLen || getField(resp, "seq").Uint() != uint64(i) {
				return 0, 0, fmt.Errorf("rpc %d mismatch len=%d seq=%d", i, len(got), getField(resp, "seq").Uint())
			}
			h = benchFnv1a64Update(h, got)
			totalOut += uint64(len(got))
		}
		return totalOut, h, nil
	}

	// Warmup >= 120ms (at least 2 full batches of 1000 RPCs).
	w0 := time.Now()
	var wIters uint64
	var lastOut, lastCk uint64
	for time.Since(w0) < 120*time.Millisecond || wIters < 2 {
		ob, ck, err := runBatch()
		if err != nil {
			return err
		}
		lastOut, lastCk = ob, ck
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
		for b := uint64(0); b < iters; b++ {
			ob, ck, err := runBatch()
			if err != nil {
				return err
			}
			lastOut, lastCk = ob, ck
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
		Workload:       workload,
		Engine:         "go-grpc-go-" + grpcGoVersion(),
		Lang:           "Go (grpc-go)",
		InputBytes:     uint64(rpcsPerBatch * payloadLen),
		OutputBytes:    lastOut,
		Checksum:       lastCk,
		Samples:        samples,
		ItersPerSample: iters,
		MedianNs:       perIter[samples/2],
		P95Ns:          perIter[samples-1],
		CvPctX10:       cvX10,
		RssKiB:         benchReadVmHWMKiB(),
		Note:           note,
	}}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rows)
}
