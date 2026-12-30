package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"blood-interop/oracles/benchutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func runBenchClientCLI(target, workload, engine, lang, note string, muxStreams int) int {
	if err := runBenchClient(target, workload, engine, lang, note, muxStreams); err != nil {
		fmt.Fprintf(os.Stderr, "grpc bench error: %v\n", err)
		return 2
	}
	return 0
}

func runBenchClient(target, workload, engine, lang, note string, muxStreams int) error {
	const payloadLen = 256
	if muxStreams < 1 {
		muxStreams = 1
	}
	rpcsPerStream := 1000
	if muxStreams > 1 {
		rpcsPerStream = 100
	}
	totalRPCs := muxStreams * rpcsPerStream

	conn, err := grpc.NewClient(
		target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	payloads := make([][]byte, totalRPCs)
	for i := 0; i < totalRPCs; i++ {
		p := make([]byte, payloadLen)
		for j := 0; j < payloadLen; j++ {
			p[j] = byte((i*31 + j) & 0xff)
		}
		payloads[i] = p
	}

	runBatch := func() (uint64, uint64, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if muxStreams == 1 {
			h := benchutil.Fnv1aOffset
			var totalOut uint64
			req := newMsg("EchoRequest")
			resp := newMsg("EchoResponse")
			for i := 0; i < totalRPCs; i++ {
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
				h = benchutil.Fnv1a64Update(h, got)
				totalOut += uint64(len(got))
			}
			return totalOut, h, nil
		}

		streamCks := make([]uint64, muxStreams)
		streamOuts := make([]uint64, muxStreams)
		errs := make([]error, muxStreams)
		var wg sync.WaitGroup
		wg.Add(muxStreams)
		for s := 0; s < muxStreams; s++ {
			go func(sid int) {
				defer wg.Done()
				h := benchutil.Fnv1aOffset
				var outN uint64
				req := newMsg("EchoRequest")
				resp := newMsg("EchoResponse")
				base := sid * rpcsPerStream
				for k := 0; k < rpcsPerStream; k++ {
					idx := base + k
					setField(req, "payload", protoreflect.ValueOfBytes(payloads[idx]))
					setField(req, "seq", protoreflect.ValueOfUint32(uint32(idx)))
					resp.Reset()
					if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", req, resp); err != nil {
						errs[sid] = fmt.Errorf("stream %d rpc %d failed: %w", sid, idx, err)
						return
					}
					got := getField(resp, "payload").Bytes()
					if len(got) != payloadLen || getField(resp, "seq").Uint() != uint64(idx) {
						errs[sid] = fmt.Errorf("stream %d rpc %d mismatch", sid, idx)
						return
					}
					h = benchutil.Fnv1a64Update(h, got)
					outN += uint64(len(got))
				}
				streamCks[sid] = h
				streamOuts[sid] = outN
			}(s)
		}
		wg.Wait()
		var totalOut, combinedCk uint64
		for s := 0; s < muxStreams; s++ {
			if errs[s] != nil {
				return 0, 0, errs[s]
			}
			totalOut += streamOuts[s]
			combinedCk += streamCks[s]
		}
		return totalOut, combinedCk, nil
	}

	if engine == "" {
		engine = "go-grpc-go-" + grpcGoVersion()
	}
	if lang == "" {
		lang = "Go (grpc-go)"
	}
	row, err := benchutil.RunTimed(workload, engine, lang, uint64(totalRPCs*payloadLen), note, 2, runBatch)
	if err != nil {
		return err
	}
	return benchutil.EmitJSON([]benchutil.Row{row})
}
