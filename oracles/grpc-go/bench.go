package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"blood-interop/oracles/benchutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/encoding"
	"google.golang.org/protobuf/encoding/protowire"
)

// benchEchoReq and benchEchoResp are compile-time typed protobuf structs derived from
// interopSchema's field numbers (EchoRequest: payload=1, seq=3; EchoResponse: payload=1, seq=2).
// Using typed structs instead of dynamicpb reflection makes grpc-go apples-to-apples
// with Blood's compile-time generated structs and Rust's prost structs.
type benchEchoReq struct {
	Payload []byte
	Seq     uint32
}

type benchEchoResp struct {
	Payload []byte
	Seq     uint32
}

var (
	reqPayloadFieldNum  protowire.Number
	reqSeqFieldNum      protowire.Number
	respPayloadFieldNum protowire.Number
	respSeqFieldNum     protowire.Number
)

func init() {
	reqDesc := interopSchema.Messages().ByName("EchoRequest")
	respDesc := interopSchema.Messages().ByName("EchoResponse")
	reqPayloadFieldNum = protowire.Number(reqDesc.Fields().ByName("payload").Number())
	reqSeqFieldNum = protowire.Number(reqDesc.Fields().ByName("seq").Number())
	respPayloadFieldNum = protowire.Number(respDesc.Fields().ByName("payload").Number())
	respSeqFieldNum = protowire.Number(respDesc.Fields().ByName("seq").Number())
}

type benchProtoCodec struct{}

func (benchProtoCodec) Name() string { return "proto" }

func marshalEchoFields(payload []byte, seq uint32, pNum, sNum protowire.Number) []byte {
	b := make([]byte, 0, len(payload)+16)
	if len(payload) > 0 {
		b = protowire.AppendTag(b, pNum, protowire.BytesType)
		b = protowire.AppendBytes(b, payload)
	}
	if seq != 0 {
		b = protowire.AppendTag(b, sNum, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(seq))
	}
	return b
}

func unmarshalEchoFields(data []byte, pNum, sNum protowire.Number, payload *[]byte, seq *uint32) error {
	*payload = nil
	*seq = 0
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return protowire.ParseError(n)
		}
		data = data[n:]
		switch {
		case num == pNum && typ == protowire.BytesType:
			val, mlen := protowire.ConsumeBytes(data)
			if mlen < 0 {
				return protowire.ParseError(mlen)
			}
			*payload = append((*payload)[:0], val...)
			data = data[mlen:]
		case num == sNum && typ == protowire.VarintType:
			val, mlen := protowire.ConsumeVarint(data)
			if mlen < 0 {
				return protowire.ParseError(mlen)
			}
			*seq = uint32(val)
			data = data[mlen:]
		default:
			mlen := protowire.ConsumeFieldValue(num, typ, data)
			if mlen < 0 {
				return protowire.ParseError(mlen)
			}
			data = data[mlen:]
		}
	}
	return nil
}

func (benchProtoCodec) Marshal(v any) ([]byte, error) {
	switch m := v.(type) {
	case *benchEchoReq:
		return marshalEchoFields(m.Payload, m.Seq, reqPayloadFieldNum, reqSeqFieldNum), nil
	case *benchEchoResp:
		return marshalEchoFields(m.Payload, m.Seq, respPayloadFieldNum, respSeqFieldNum), nil
	default:
		return nil, fmt.Errorf("benchProtoCodec: unexpected marshal type %T", v)
	}
}

func (benchProtoCodec) Unmarshal(data []byte, v any) error {
	switch m := v.(type) {
	case *benchEchoReq:
		return unmarshalEchoFields(data, reqPayloadFieldNum, reqSeqFieldNum, &m.Payload, &m.Seq)
	case *benchEchoResp:
		return unmarshalEchoFields(data, respPayloadFieldNum, respSeqFieldNum, &m.Payload, &m.Seq)
	default:
		return fmt.Errorf("benchProtoCodec: unexpected unmarshal type %T", v)
	}
}

type benchInteropServer interface {
	Unary(context.Context, *benchEchoReq) (*benchEchoResp, error)
}

type benchServerImpl struct{}

func (*benchServerImpl) Unary(_ context.Context, req *benchEchoReq) (*benchEchoResp, error) {
	return &benchEchoResp{
		Payload: req.Payload,
		Seq:     req.Seq,
	}, nil
}

var benchServiceDesc = grpc.ServiceDesc{
	ServiceName: "interop.v1.InteropService",
	HandlerType: (*benchInteropServer)(nil),
	Methods: []grpc.MethodDesc{
		{
			MethodName: "Unary",
			Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
				in := new(benchEchoReq)
				if err := dec(in); err != nil {
					return nil, err
				}
				return srv.(benchInteropServer).Unary(ctx, in)
			},
		},
	},
	Metadata: "interop/v1/interop.proto",
}

// newBenchServer creates a clean grpc-go server with compile-time typed protobuf structs,
// zero wire-inspection middleware, zero stats handlers, and zero extra metadata headers.
func newBenchServer() *grpc.Server {
	srv := grpc.NewServer(grpc.ForceServerCodec(benchProtoCodec{}))
	srv.RegisterService(&benchServiceDesc, &benchServerImpl{})
	return srv
}

var _ encoding.Codec = benchProtoCodec{}

func serveBench(lis net.Listener, watchStdin bool) error {
	srv := newBenchServer()
	return serveWithSignals(srv, lis, watchStdin)
}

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
		grpc.WithDefaultCallOptions(grpc.ForceCodec(benchProtoCodec{})),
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
			var req benchEchoReq
			var resp benchEchoResp
			for i := 0; i < totalRPCs; i++ {
				req.Payload = payloads[i]
				req.Seq = uint32(i)
				resp.Payload = nil
				resp.Seq = 0
				if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", &req, &resp); err != nil {
					return 0, 0, fmt.Errorf("rpc %d failed: %w", i, err)
				}
				if len(resp.Payload) != payloadLen || resp.Seq != uint32(i) {
					return 0, 0, fmt.Errorf("rpc %d mismatch len=%d seq=%d", i, len(resp.Payload), resp.Seq)
				}
				h = benchutil.Fnv1a64Update(h, resp.Payload)
				totalOut += uint64(len(resp.Payload))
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
				var req benchEchoReq
				var resp benchEchoResp
				base := sid * rpcsPerStream
				for k := 0; k < rpcsPerStream; k++ {
					idx := base + k
					req.Payload = payloads[idx]
					req.Seq = uint32(idx)
					resp.Payload = nil
					resp.Seq = 0
					if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", &req, &resp); err != nil {
						errs[sid] = fmt.Errorf("stream %d rpc %d failed: %w", sid, idx, err)
						return
					}
					if len(resp.Payload) != payloadLen || resp.Seq != uint32(idx) {
						errs[sid] = fmt.Errorf("stream %d rpc %d mismatch", sid, idx)
						return
					}
					h = benchutil.Fnv1a64Update(h, resp.Payload)
					outN += uint64(len(resp.Payload))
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
	// Server-shootout rows are timed from this client process, so this process's VmHWM
	// does not measure the server under test; zero it rather than misattributing client RSS.
	if len(engine) >= 7 && engine[len(engine)-7:] == "-server" {
		row.RssKiB = 0
	}
	return benchutil.EmitJSON([]benchutil.Row{row})
}
