package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func startTestServer(t *testing.T) (string, <-chan struct{}, func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	var wireCancelResets atomic.Uint64
	cancelCh := make(chan struct{}, 1)
	var lastRespWireFlag atomic.Uint64
	var lastRespWireBytes atomic.Uint64
	inspectLis := &h2CancelInspectListener{
		Listener:          lis,
		cancelResets:      &wireCancelResets,
		onCancel:          cancelCh,
		lastRespWireFlag:  &lastRespWireFlag,
		lastRespWireBytes: &lastRespWireBytes,
	}
	srv := newOracleServer(&wireCancelResets, &lastRespWireFlag, &lastRespWireBytes)
	go func() { _ = srv.Serve(inspectLis) }()
	return lis.Addr().String(), cancelCh, func() {
		srv.Stop()
		_ = lis.Close()
	}
}

func dialStockProtoClient(t *testing.T, addr string) *grpc.ClientConn {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestOracleSelfVerification(t *testing.T) {
	addr, cancelCh, stop := startTestServer(t)
	defer stop()
	conn := dialStockProtoClient(t, addr)

	t.Run("unary_metadata_and_server_deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs(
			"x-interop-ascii", "hello-world",
			"x-interop-bin", string([]byte{0x00, 0x7f, 0x80, 0xff}),
		))
		req := newMsg("EchoRequest")
		setField(req, "payload", protoreflect.ValueOfBytes([]byte("blood-interop")))
		setField(req, "seq", protoreflect.ValueOfUint32(7))

		resp := newMsg("EchoResponse")
		var hdr, trl metadata.MD
		err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", req, resp, grpc.Header(&hdr), grpc.Trailer(&trl))
		if err != nil {
			t.Fatalf("Unary failed: %v", err)
		}
		if !bytes.Equal(getField(resp, "payload").Bytes(), []byte("blood-interop")) || getField(resp, "seq").Uint() != 7 {
			t.Fatalf("unexpected echo: %v", resp)
		}
		if !getField(resp, "has_deadline").Bool() || getField(resp, "deadline_remaining_ms").Int() <= 500 {
			t.Fatalf("server deadline mismatch: has=%v rem=%d", getField(resp, "has_deadline").Bool(), getField(resp, "deadline_remaining_ms").Int())
		}
		if getField(resp, "observed_ascii_meta").String() != "hello-world" {
			t.Fatalf("ascii meta mismatch: %q", getField(resp, "observed_ascii_meta").String())
		}
		if !bytes.Equal(getField(resp, "observed_bin_meta").Bytes(), []byte{0x00, 0x7f, 0x80, 0xff}) {
			t.Fatalf("bin meta mismatch: %x", getField(resp, "observed_bin_meta").Bytes())
		}
		if vals := hdr.Get("x-echo-init"); len(vals) != 1 || vals[0] != "ok" {
			t.Fatalf("missing init header: %+v", hdr)
		}
		if vals := trl.Get("x-echo-trail"); len(vals) != 1 || vals[0] != "done" {
			t.Fatalf("missing trailer: %+v", trl)
		}
	})

	t.Run("compression_gzip_deflate_zstd_wire_verified", func(t *testing.T) {
		payload := bytes.Repeat([]byte("compress-me-repeatedly-"), 64)
		for _, enc := range []string{"gzip", "deflate", "zstd"} {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			req := newMsg("EchoRequest")
			setField(req, "payload", protoreflect.ValueOfBytes(payload))
			setField(req, "response_encoding", protoreflect.ValueOfString(enc))
			setField(req, "seq", protoreflect.ValueOfUint32(9))

			resp := newMsg("EchoResponse")
			err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", req, resp, grpc.UseCompressor(enc))
			cancel()
			if err != nil {
				t.Fatalf("compression %s failed: %v", enc, err)
			}
			if !bytes.Equal(getField(resp, "payload").Bytes(), payload) {
				t.Fatalf("compression %s payload mismatch", enc)
			}
			if getField(resp, "observed_request_encoding").String() != enc {
				t.Fatalf("compression %s observed %q", enc, getField(resp, "observed_request_encoding").String())
			}
			wireB := getField(resp, "observed_request_wire_bytes").Uint()
			rawB := getField(resp, "observed_request_raw_bytes").Uint()
			if wireB == 0 || wireB >= rawB {
				t.Fatalf("compression %s did not shrink on wire: wire=%d raw=%d", enc, wireB, rawB)
			}
		}
	})

	t.Run("server_stream_bounds_and_late_error", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		badStream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/interop.v1.InteropService/ServerStream")
		if err != nil {
			t.Fatalf("NewStream: %v", err)
		}
		badReq := newMsg("StreamRequest")
		setField(badReq, "count", protoreflect.ValueOfUint32(maxStreamCount+1))
		setField(badReq, "payload_size", protoreflect.ValueOfUint32(16))
		_ = badStream.SendMsg(badReq)
		_ = badStream.CloseSend()
		err = badStream.RecvMsg(newMsg("EchoResponse"))
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("expected InvalidArgument on oversized count, got %v", err)
		}

		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/interop.v1.InteropService/ServerStream")
		if err != nil {
			t.Fatalf("NewStream: %v", err)
		}
		req := newMsg("StreamRequest")
		setField(req, "count", protoreflect.ValueOfUint32(5))
		setField(req, "payload_size", protoreflect.ValueOfUint32(32))
		setField(req, "fail_after", protoreflect.ValueOfUint32(2))
		setField(req, "fail_code", protoreflect.ValueOfUint32(uint32(codes.ResourceExhausted)))
		setField(req, "fail_message", protoreflect.ValueOfString("late boom"))
		if err := stream.SendMsg(req); err != nil {
			t.Fatalf("SendMsg: %v", err)
		}
		_ = stream.CloseSend()
		var seen int
		for {
			resp := newMsg("EchoResponse")
			err := stream.RecvMsg(resp)
			if err != nil {
				st := status.Convert(err)
				if st.Code() != codes.ResourceExhausted || st.Message() != "late boom" {
					t.Fatalf("unexpected late status: %v", st)
				}
				break
			}
			seen++
		}
		if seen != 2 {
			t.Fatalf("expected 2 prefix messages before late error, got %d", seen)
		}
	})

	t.Run("client_stream_bidi_and_peer_observed_cancel", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		cs, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, "/interop.v1.InteropService/ClientStream")
		if err != nil {
			t.Fatalf("ClientStream: %v", err)
		}
		for i := uint32(1); i <= 3; i++ {
			m := newMsg("EchoRequest")
			setField(m, "payload", protoreflect.ValueOfBytes([]byte{byte(i), byte(i + 10)}))
			setField(m, "seq", protoreflect.ValueOfUint32(i))
			if err := cs.SendMsg(m); err != nil {
				t.Fatalf("send: %v", err)
			}
		}
		_ = cs.CloseSend()
		summary := newMsg("StreamSummary")
		if err := cs.RecvMsg(summary); err != nil {
			t.Fatalf("recv summary: %v", err)
		}
		if getField(summary, "message_count").Uint() != 3 || getField(summary, "total_bytes").Uint() != 6 {
			t.Fatalf("unexpected summary: %v", summary)
		}

		cCtx, cCancel := context.WithCancel(ctx)
		bs, err := conn.NewStream(cCtx, &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/interop.v1.InteropService/BidiPingPong")
		if err != nil {
			t.Fatalf("BidiPingPong: %v", err)
		}
		m := newMsg("EchoRequest")
		setField(m, "payload", protoreflect.ValueOfBytes([]byte{0x01, 0x02}))
		setField(m, "seq", protoreflect.ValueOfUint32(1))
		if err := bs.SendMsg(m); err != nil {
			t.Fatalf("bidi send: %v", err)
		}
		reply := newMsg("EchoResponse")
		if err := bs.RecvMsg(reply); err != nil {
			t.Fatalf("bidi recv: %v", err)
		}
		if !bytes.Equal(getField(reply, "payload").Bytes(), []byte{0x01 ^ 0x5A, 0x02 ^ 0x5A}) {
			t.Fatalf("bidi mismatch: %v", reply)
		}
		cCancel()
		_ = bs.RecvMsg(newMsg("EchoResponse"))

		select {
		case <-cancelCh:
		case <-ctx.Done():
			t.Fatalf("server never observed peer cancellation: %v", ctx.Err())
		}
		probe := newMsg("EchoResponse")
		if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", newMsg("EchoRequest"), probe); err != nil {
			t.Fatalf("post-cancel probe failed: %v", err)
		}
		if getField(probe, "observed_peer_cancels").Uint() == 0 {
			t.Fatalf("expected observed_peer_cancels > 0 after cancel signal")
		}
	})

	t.Run("trailers_only_status_and_details", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		req := newMsg("ErrorRequest")
		setField(req, "code", protoreflect.ValueOfUint32(uint32(codes.PermissionDenied)))
		setField(req, "message", protoreflect.ValueOfString("denied 100% — café"))
		setField(req, "detail_type_url", protoreflect.ValueOfString("type.googleapis.com/interop.v1.Detail"))
		setField(req, "detail_value", protoreflect.ValueOfBytes([]byte{0x08, 0x2a}))

		err := conn.Invoke(ctx, "/interop.v1.InteropService/ErrorStatus", req, newMsg("EchoResponse"))
		st := status.Convert(err)
		if st.Code() != codes.PermissionDenied || st.Message() != "denied 100% — café" {
			t.Fatalf("status mismatch: code=%v msg=%q", st.Code(), st.Message())
		}
		protoSt := st.Proto()
		if len(protoSt.Details) != 1 || protoSt.Details[0].TypeUrl != "type.googleapis.com/interop.v1.Detail" || !bytes.Equal(protoSt.Details[0].Value, []byte{0x08, 0x2a}) {
			t.Fatalf("details mismatch: %+v", protoSt.Details)
		}
	})

	t.Run("zstd_decompress_satisfies_io_closer", func(t *testing.T) {
		var buf bytes.Buffer
		w, err := zstdCompressor{}.Compress(&buf)
		if err != nil {
			t.Fatalf("Compress: %v", err)
		}
		_, _ = w.Write([]byte("hello zstd closer"))
		_ = w.Close()
		r, err := zstdCompressor{}.Decompress(&buf)
		if err != nil {
			t.Fatalf("Decompress: %v", err)
		}
		closer, ok := r.(io.Closer)
		if !ok {
			t.Fatalf("zstd Decompress reader does not implement io.Closer")
		}
		if err := closer.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
	})

	t.Run("client_suite_passes_against_own_server", func(t *testing.T) {
		out, err := runClientSuiteAgainst(addr)
		if err != nil {
			t.Fatalf("runClientSuiteAgainst: %v", err)
		}
		if len(out.Cases) != 15 {
			t.Fatalf("expected 15 cases, got %d", len(out.Cases))
		}
		for _, c := range out.Cases {
			if c.Outcome != "pass" {
				t.Fatalf("self-client case %s failed: %s (%s)", c.ID, c.Outcome, c.Detail)
			}
		}
	})

	t.Run("bench_server_typed_codec_roundtrip", func(t *testing.T) {
		blis, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		bsrv := newBenchServer()
		go func() { _ = bsrv.Serve(blis) }()
		defer func() {
			bsrv.Stop()
			_ = blis.Close()
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		// Standard dynamicpb client -> custom-codec newBenchServer().
		stdClientToBench := dialStockProtoClient(t, blis.Addr().String())
		dynReq := newMsg("EchoRequest")
		setField(dynReq, "payload", protoreflect.ValueOfBytes([]byte("bench-typed-payload")))
		setField(dynReq, "seq", protoreflect.ValueOfUint32(42))
		dynResp := newMsg("EchoResponse")
		if err := stdClientToBench.Invoke(ctx, "/interop.v1.InteropService/Unary", dynReq, dynResp); err != nil {
			t.Fatalf("dynamicpb client -> newBenchServer failed: %v", err)
		}
		if !bytes.Equal(getField(dynResp, "payload").Bytes(), []byte("bench-typed-payload")) || getField(dynResp, "seq").Uint() != 42 {
			t.Fatalf("dynamicpb client -> newBenchServer mismatch: payload=%q seq=%d", getField(dynResp, "payload").Bytes(), getField(dynResp, "seq").Uint())
		}

		// Custom benchProtoCodec client -> standard dynamicpb newOracleServer at addr.
		benchClientToOracle, err := grpc.NewClient(
			addr,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithDefaultCallOptions(grpc.ForceCodec(benchProtoCodec{})),
		)
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		defer func() { _ = benchClientToOracle.Close() }()

		req := benchEchoReq{Payload: []byte("bench-client-to-oracle"), Seq: 99}
		var resp benchEchoResp
		if err := benchClientToOracle.Invoke(ctx, "/interop.v1.InteropService/Unary", &req, &resp); err != nil {
			t.Fatalf("benchProtoCodec client -> newOracleServer failed: %v", err)
		}
		if !bytes.Equal(resp.Payload, req.Payload) || resp.Seq != 99 {
			t.Fatalf("benchProtoCodec client -> newOracleServer mismatch: payload=%q seq=%d", resp.Payload, resp.Seq)
		}
	})
}
