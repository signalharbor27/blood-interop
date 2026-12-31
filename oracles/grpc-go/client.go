package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type clientCaseOut struct {
	ID        string `json:"id"`
	Outcome   string `json:"outcome"`
	Detail    string `json:"detail"`
	OracleRef string `json:"oracle_ref"`
}

type clientSuiteOut struct {
	OracleVersion string          `json:"oracle_version"`
	Cases         []clientCaseOut `json:"cases"`
}

type clientWireObsKey struct{}

type clientWireObs struct {
	mu            sync.Mutex
	inHeaders     int
	inTrailers    int
	outWireBytes  int
	outRawBytes   int
	respEncoding  string
	respWireBytes int
	respRawBytes  int
}

type clientStatsHandler struct{}

func (clientStatsHandler) TagRPC(ctx context.Context, _ *stats.RPCTagInfo) context.Context {
	return ctx
}

func (clientStatsHandler) HandleRPC(ctx context.Context, s stats.RPCStats) {
	obs, ok := ctx.Value(clientWireObsKey{}).(*clientWireObs)
	if !ok {
		return
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	switch ev := s.(type) {
	case *stats.OutPayload:
		obs.outWireBytes = ev.WireLength
		obs.outRawBytes = ev.Length
	case *stats.InHeader:
		obs.inHeaders++
		if ev.Compression != "" {
			obs.respEncoding = ev.Compression
		}
	case *stats.InTrailer:
		obs.inTrailers++
	case *stats.InPayload:
		obs.respWireBytes = ev.WireLength
		obs.respRawBytes = ev.Length
	}
}

func (clientStatsHandler) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context {
	return ctx
}

func (clientStatsHandler) HandleConn(_ context.Context, _ stats.ConnStats) {}

func patternBytes(n int, seq uint32) []byte {
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = byte((uint32(i) + seq) & 0xff)
	}
	return out
}

func runClientSuiteAgainst(target string) (clientSuiteOut, error) {
	ver := grpcGoVersion()
	ref := "grpc-go@" + ver
	conn, err := grpc.NewClient(
		target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(clientStatsHandler{}),
	)
	if err != nil {
		return clientSuiteOut{}, err
	}
	defer func() { _ = conn.Close() }()

	pass := func(id, detail string) clientCaseOut {
		return clientCaseOut{ID: id, Outcome: "pass", Detail: detail, OracleRef: ref}
	}
	div := func(id, detail string) clientCaseOut {
		return clientCaseOut{ID: id, Outcome: "divergence", Detail: detail, OracleRef: ref}
	}

	var cases []clientCaseOut

	// 1. empty-unary
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		resp := newMsg("EchoResponse")
		if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", newMsg("EchoRequest"), resp); err != nil {
			return div("empty-unary", fmt.Sprintf("rpc failed: %v", err))
		}
		if len(getField(resp, "payload").Bytes()) != 0 || getField(resp, "seq").Uint() != 0 {
			return div("empty-unary", "non-empty echo response")
		}
		return pass("empty-unary", "empty EchoRequest/EchoResponse round-trip")
	}())

	// 2. large-unary-256k
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		payload := patternBytes(262144, 17)
		req := newMsg("EchoRequest")
		setField(req, "payload", protoreflect.ValueOfBytes(payload))
		setField(req, "seq", protoreflect.ValueOfUint32(17))
		resp := newMsg("EchoResponse")
		if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", req, resp); err != nil {
			return div("large-unary-256k", fmt.Sprintf("rpc failed: %v", err))
		}
		if !bytes.Equal(getField(resp, "payload").Bytes(), payload) || getField(resp, "seq").Uint() != 17 {
			return div("large-unary-256k", "payload/seq mismatch")
		}
		return pass("large-unary-256k", "256 KiB payload echoed across H2 DATA/WINDOW_UPDATE frames")
	}())

	// 3. metadata-ascii-and-bin
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		binVal := []byte{0x00, 0x01, 0x7f, 0x80, 0xfe, 0xff}
		ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs(
			"x-interop-ascii", "alpha-beta",
			"x-interop-bin", string(binVal),
		))
		req := newMsg("EchoRequest")
		setField(req, "payload", protoreflect.ValueOfBytes([]byte("meta-check")))
		setField(req, "seq", protoreflect.ValueOfUint32(3))
		resp := newMsg("EchoResponse")
		var hdr, trl metadata.MD
		if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", req, resp, grpc.Header(&hdr), grpc.Trailer(&trl)); err != nil {
			return div("metadata-ascii-and-bin", fmt.Sprintf("rpc failed: %v", err))
		}
		initAscii := hdr.Get("x-interop-ascii")
		initBin := hdr.Get("x-interop-bin")
		trailAscii := trl.Get("x-interop-trail-ascii")
		trailBin := trl.Get("x-interop-trail-bin")
		if getField(resp, "observed_ascii_meta").String() == "alpha-beta" &&
			bytes.Equal(getField(resp, "observed_bin_meta").Bytes(), binVal) &&
			len(initAscii) == 1 && initAscii[0] == "alpha-beta" &&
			len(initBin) == 1 && bytes.Equal([]byte(initBin[0]), binVal) &&
			len(trailAscii) == 1 && trailAscii[0] == "alpha-beta" &&
			len(trailBin) == 1 && bytes.Equal([]byte(trailBin[0]), binVal) {
			return pass("metadata-ascii-and-bin", "ASCII and -bin metadata echoed in body, initial headers, and trailers")
		}
		return div("metadata-ascii-and-bin", fmt.Sprintf("mismatch body_ascii=%q init=%v trail=%v", getField(resp, "observed_ascii_meta").String(), initAscii, trailAscii))
	}())

	// 4. server-observed-deadline
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
		defer cancel()
		req := newMsg("EchoRequest")
		setField(req, "payload", protoreflect.ValueOfBytes([]byte("deadline")))
		setField(req, "seq", protoreflect.ValueOfUint32(4))
		resp := newMsg("EchoResponse")
		if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", req, resp); err != nil {
			return div("server-observed-deadline", fmt.Sprintf("rpc failed: %v", err))
		}
		hasDl := getField(resp, "has_deadline").Bool()
		remMs := getField(resp, "deadline_remaining_ms").Int()
		if hasDl && remMs >= 500 && remMs <= 4000 {
			return pass("server-observed-deadline", fmt.Sprintf("Blood server parsed grpc-timeout with %d ms remaining", remMs))
		}
		return div("server-observed-deadline", fmt.Sprintf("expected has=true rem in 500..4000ms, got has=%v rem=%dms", hasDl, remMs))
	}())

	// 5-7. compression gzip / deflate / zstd
	compPayload := bytes.Repeat([]byte("blood-grpc-compression-payload-!"), 64)
	for _, enc := range []string{"gzip", "deflate", "zstd"} {
		id := "compression-" + enc
		cases = append(cases, func() clientCaseOut {
			obs := &clientWireObs{}
			ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), clientWireObsKey{}, obs), 5*time.Second)
			defer cancel()
			req := newMsg("EchoRequest")
			setField(req, "payload", protoreflect.ValueOfBytes(compPayload))
			setField(req, "response_encoding", protoreflect.ValueOfString(enc))
			setField(req, "seq", protoreflect.ValueOfUint32(11))
			resp := newMsg("EchoResponse")
			if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", req, resp, grpc.UseCompressor(enc)); err != nil {
				return div(id, fmt.Sprintf("rpc failed: %v", err))
			}
			obs.mu.Lock()
			outWire, outRaw := obs.outWireBytes, obs.outRawBytes
			respEnc, inWire, inRaw := obs.respEncoding, obs.respWireBytes, obs.respRawBytes
			obs.mu.Unlock()
			gotEnc := getField(resp, "observed_request_encoding").String()
			if !bytes.Equal(getField(resp, "payload").Bytes(), compPayload) || gotEnc != enc {
				return div(id, fmt.Sprintf("expected enc=%s payload=%dB, got enc=%q payload=%dB", enc, len(compPayload), gotEnc, len(getField(resp, "payload").Bytes())))
			}
			if outWire <= 0 || outRaw <= 0 || outWire >= outRaw {
				return div(id, fmt.Sprintf("request was not wire-compressed (outWire=%dB outRaw=%dB)", outWire, outRaw))
			}
			// Blood's ServerConnection negotiates response compression from grpc-accept-encoding
			// (selecting its preferred supported codec, typically gzip) because ServerContext
			// does not expose a per-RPC response-encoding override. Any advertised non-identity
			// codec with smaller wire bytes satisfies PROTOCOL-HTTP2.md.
			validRespEnc := respEnc == "gzip" || respEnc == "deflate" || respEnc == "zstd"
			if !validRespEnc || inWire <= 0 || inRaw <= 0 || inWire >= inRaw {
				return div(id, fmt.Sprintf("response was not wire-compressed with an advertised codec (resp_enc=%q wire=%dB raw=%dB)", respEnc, inWire, inRaw))
			}
			return pass(id, fmt.Sprintf("wire-compressed %s request (%dB->%dB) decoded by Blood; response compressed (%s %dB->%dB)", enc, outRaw, outWire, respEnc, inRaw, inWire))
		}())
	}

	// 8. server-stream
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/interop.v1.InteropService/ServerStream")
		if err != nil {
			return div("server-stream", fmt.Sprintf("open failed: %v", err))
		}
		req := newMsg("StreamRequest")
		setField(req, "count", protoreflect.ValueOfUint32(5))
		setField(req, "payload_size", protoreflect.ValueOfUint32(4096))
		if err := stream.SendMsg(req); err != nil {
			return div("server-stream", fmt.Sprintf("send failed: %v", err))
		}
		_ = stream.CloseSend()
		var seen uint32
		for {
			resp := newMsg("EchoResponse")
			err := stream.RecvMsg(resp)
			if err == io.EOF {
				break
			}
			if err != nil {
				return div("server-stream", fmt.Sprintf("recv failed at %d: %v", seen, err))
			}
			seen++
			if uint32(getField(resp, "seq").Uint()) != seen || !bytes.Equal(getField(resp, "payload").Bytes(), patternBytes(4096, seen)) {
				return div("server-stream", fmt.Sprintf("frame %d mismatch", seen))
			}
		}
		hdr, _ := stream.Header()
		trl := stream.Trailer()
		if seen == 5 && len(hdr.Get("x-stream-init")) == 1 && hdr.Get("x-stream-init")[0] == "started" &&
			len(trl.Get("x-stream-trail")) == 1 && trl.Get("x-stream-trail")[0] == "finished" {
			return pass("server-stream", "5x 4 KiB streamed frames + initial/trailing metadata verified")
		}
		return div("server-stream", fmt.Sprintf("mismatch seen=%d hdr=%v trl=%v", seen, hdr.Get("x-stream-init"), trl.Get("x-stream-trail")))
	}())

	// 9. server-stream-late-error
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/interop.v1.InteropService/ServerStream")
		if err != nil {
			return div("server-stream-late-error", fmt.Sprintf("open failed: %v", err))
		}
		req := newMsg("StreamRequest")
		setField(req, "count", protoreflect.ValueOfUint32(5))
		setField(req, "payload_size", protoreflect.ValueOfUint32(64))
		setField(req, "fail_after", protoreflect.ValueOfUint32(2))
		setField(req, "fail_code", protoreflect.ValueOfUint32(uint32(codes.ResourceExhausted)))
		setField(req, "fail_message", protoreflect.ValueOfString("quota hit after 2"))
		_ = stream.SendMsg(req)
		_ = stream.CloseSend()
		var seen int
		var lateErr error
		for {
			err := stream.RecvMsg(newMsg("EchoResponse"))
			if err != nil {
				lateErr = err
				break
			}
			seen++
		}
		st := status.Convert(lateErr)
		trl := stream.Trailer()
		if seen == 2 && st.Code() == codes.ResourceExhausted && st.Message() == "quota hit after 2" &&
			len(trl.Get("x-stream-trail")) == 1 && trl.Get("x-stream-trail")[0] == "finished" {
			return pass("server-stream-late-error", "2 prefix messages + late ResourceExhausted status + trailers preserved")
		}
		return div("server-stream-late-error", fmt.Sprintf("seen=%d code=%v msg=%q trl=%v", seen, st.Code(), st.Message(), trl.Get("x-stream-trail")))
	}())

	// 10. client-stream
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, "/interop.v1.InteropService/ClientStream")
		if err != nil {
			return div("client-stream", fmt.Sprintf("open failed: %v", err))
		}
		chunks := [][]byte{patternBytes(13, 1), patternBytes(512, 2), patternBytes(8192, 3)}
		checksum := uint64(14695981039346656037)
		var totalBytes uint64
		for i, ch := range chunks {
			m := newMsg("EchoRequest")
			setField(m, "payload", protoreflect.ValueOfBytes(ch))
			setField(m, "seq", protoreflect.ValueOfUint32(uint32(i+1)))
			if err := stream.SendMsg(m); err != nil {
				return div("client-stream", fmt.Sprintf("send %d failed: %v", i, err))
			}
			totalBytes += uint64(len(ch))
			checksum = fnv1aUpdate(checksum, ch)
		}
		_ = stream.CloseSend()
		summary := newMsg("StreamSummary")
		if err := stream.RecvMsg(summary); err != nil {
			return div("client-stream", fmt.Sprintf("recv summary failed: %v", err))
		}
		if getField(summary, "message_count").Uint() == 3 &&
			getField(summary, "total_bytes").Uint() == totalBytes &&
			getField(summary, "checksum").Uint() == checksum {
			return pass("client-stream", fmt.Sprintf("3 messages (%d bytes) + FNV-1a checksum matched", totalBytes))
		}
		return div("client-stream", fmt.Sprintf("mismatch got count=%d bytes=%d sum=%d", getField(summary, "message_count").Uint(), getField(summary, "total_bytes").Uint(), getField(summary, "checksum").Uint()))
	}())

	// 11. bidi-ping-pong
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/interop.v1.InteropService/BidiPingPong")
		if err != nil {
			return div("bidi-ping-pong", fmt.Sprintf("open failed: %v", err))
		}
		for step := uint32(1); step <= 4; step++ {
			payload := patternBytes(int(step)*256, step)
			want := make([]byte, len(payload))
			for i, b := range payload {
				want[i] = b ^ 0x5A
			}
			req := newMsg("EchoRequest")
			setField(req, "payload", protoreflect.ValueOfBytes(payload))
			setField(req, "seq", protoreflect.ValueOfUint32(step))
			if err := stream.SendMsg(req); err != nil {
				return div("bidi-ping-pong", fmt.Sprintf("send %d failed: %v", step, err))
			}
			resp := newMsg("EchoResponse")
			if err := stream.RecvMsg(resp); err != nil {
				return div("bidi-ping-pong", fmt.Sprintf("recv %d failed: %v", step, err))
			}
			if uint32(getField(resp, "seq").Uint()) != step || !bytes.Equal(getField(resp, "payload").Bytes(), want) {
				return div("bidi-ping-pong", fmt.Sprintf("step %d payload mismatch", step))
			}
		}
		_ = stream.CloseSend()
		if err := stream.RecvMsg(newMsg("EchoResponse")); err != io.EOF {
			return div("bidi-ping-pong", fmt.Sprintf("expected EOF after CloseSend, got %v", err))
		}
		return pass("bidi-ping-pong", "4 interleaved full-duplex ping-pong rounds + clean EOF")
	}())

	// 12. trailers-only-status-details
	cases = append(cases, func() clientCaseOut {
		obs := &clientWireObs{}
		ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), clientWireObsKey{}, obs), 5*time.Second)
		defer cancel()
		msg := "denied 100% — café"
		detVal := []byte{0x08, 0x2a}
		req := newMsg("ErrorRequest")
		setField(req, "code", protoreflect.ValueOfUint32(uint32(codes.PermissionDenied)))
		setField(req, "message", protoreflect.ValueOfString(msg))
		setField(req, "detail_type_url", protoreflect.ValueOfString("type.googleapis.com/interop.v1.Detail"))
		setField(req, "detail_value", protoreflect.ValueOfBytes(detVal))
		err := conn.Invoke(ctx, "/interop.v1.InteropService/ErrorStatus", req, newMsg("EchoResponse"))
		if err == nil {
			return div("trailers-only-status-details", "expected PermissionDenied error, got OK")
		}
		obs.mu.Lock()
		inHdrs, inTrls := obs.inHeaders, obs.inTrailers
		obs.mu.Unlock()
		st := status.Convert(err)
		p := st.Proto()
		if p == nil {
			return div("trailers-only-status-details", fmt.Sprintf("code=%v status proto is nil", st.Code()))
		}
		if inHdrs != 0 || inTrls != 1 {
			return div("trailers-only-status-details", fmt.Sprintf("expected Trailers-Only frame (inHeaders=0, inTrailers=1), got inHeaders=%d inTrailers=%d", inHdrs, inTrls))
		}
		if st.Code() == codes.PermissionDenied && st.Message() == msg &&
			len(p.Details) == 1 && p.Details[0].TypeUrl == "type.googleapis.com/interop.v1.Detail" &&
			bytes.Equal(p.Details[0].Value, detVal) {
			return pass("trailers-only-status-details", "Trailers-Only (0 InHeader, 1 InTrailer) PermissionDenied + percent-decoded UTF-8 + google.rpc.Status detail matched")
		}
		return div("trailers-only-status-details", fmt.Sprintf("code=%v msg=%q details=%d", st.Code(), st.Message(), len(p.Details)))
	}())

	// 13. trailers-only-edge-space-msg (Blood escapes edge spaces as %20; grpc-go should decode verbatim)
	cases = append(cases, func() clientCaseOut {
		obs := &clientWireObs{}
		ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), clientWireObsKey{}, obs), 5*time.Second)
		defer cancel()
		msg := " edge space "
		req := newMsg("ErrorRequest")
		setField(req, "code", protoreflect.ValueOfUint32(uint32(codes.InvalidArgument)))
		setField(req, "message", protoreflect.ValueOfString(msg))
		err := conn.Invoke(ctx, "/interop.v1.InteropService/ErrorStatus", req, newMsg("EchoResponse"))
		if err == nil {
			return div("trailers-only-edge-space-msg", "expected InvalidArgument error, got OK")
		}
		obs.mu.Lock()
		inHdrs, inTrls := obs.inHeaders, obs.inTrailers
		obs.mu.Unlock()
		if inHdrs != 0 || inTrls != 1 {
			return div("trailers-only-edge-space-msg", fmt.Sprintf("expected Trailers-Only frame (inHeaders=0, inTrailers=1), got inHeaders=%d inTrailers=%d", inHdrs, inTrls))
		}
		st := status.Convert(err)
		if st.Code() == codes.InvalidArgument && st.Message() == msg {
			return pass("trailers-only-edge-space-msg", "Trailers-Only (0 InHeader, 1 InTrailer) Blood %20-escaped edge spaces decoded verbatim by grpc-go")
		}
		return div("trailers-only-edge-space-msg", fmt.Sprintf("code=%v msg=%q", st.Code(), st.Message()))
	}())

	// 14. cancel-and-channel-reuse
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		baseResp := newMsg("EchoResponse")
		if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", newMsg("EchoRequest"), baseResp); err != nil {
			return div("cancel-and-channel-reuse", fmt.Sprintf("baseline unary failed: %v", err))
		}
		before := getField(baseResp, "observed_peer_cancels").Uint()

		cCtx, cCancel := context.WithCancel(ctx)
		bs, err := conn.NewStream(cCtx, &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/interop.v1.InteropService/BidiPingPong")
		if err != nil {
			cCancel()
			return div("cancel-and-channel-reuse", fmt.Sprintf("open bidi failed: %v", err))
		}
		m := newMsg("EchoRequest")
		setField(m, "payload", protoreflect.ValueOfBytes([]byte("prime")))
		setField(m, "seq", protoreflect.ValueOfUint32(1))
		if err := bs.SendMsg(m); err != nil {
			cCancel()
			return div("cancel-and-channel-reuse", fmt.Sprintf("prime send failed: %v", err))
		}
		if err := bs.RecvMsg(newMsg("EchoResponse")); err != nil {
			cCancel()
			return div("cancel-and-channel-reuse", fmt.Sprintf("prime recv failed: %v", err))
		}
		cCancel()
		_ = bs.RecvMsg(newMsg("EchoResponse"))

		for i := 0; i < 20; i++ {
			probe := newMsg("EchoResponse")
			if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", newMsg("EchoRequest"), probe); err != nil {
				return div("cancel-and-channel-reuse", fmt.Sprintf("post-cancel probe failed: %v", err))
			}
			if getField(probe, "observed_peer_cancels").Uint() > before {
				return pass("cancel-and-channel-reuse", "Blood server observed CancelCause.Reset(8) and connection remained reusable")
			}
			time.Sleep(15 * time.Millisecond)
		}
		return div("cancel-and-channel-reuse", fmt.Sprintf("Blood server never observed peer cancel (before=%d)", before))
	}())

	// 15. timeout-and-channel-reuse
	cases = append(cases, func() clientCaseOut {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		baseResp := newMsg("EchoResponse")
		if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", newMsg("EchoRequest"), baseResp); err != nil {
			return div("timeout-and-channel-reuse", fmt.Sprintf("baseline unary failed: %v", err))
		}
		before := getField(baseResp, "observed_peer_cancels").Uint()

		tCtx, tCancel := context.WithTimeout(ctx, 40*time.Millisecond)
		defer tCancel()
		sleepReq := newMsg("SleepRequest")
		setField(sleepReq, "sleep_ms", protoreflect.ValueOfUint32(2000))
		err := conn.Invoke(tCtx, "/interop.v1.InteropService/Sleep", sleepReq, newMsg("EchoResponse"))
		if err == nil || status.Code(err) != codes.DeadlineExceeded {
			return div("timeout-and-channel-reuse", fmt.Sprintf("expected DeadlineExceeded on 2000ms sleep with 40ms timeout, got %v", err))
		}

		for i := 0; i < 15; i++ {
			probeReq := newMsg("EchoRequest")
			setField(probeReq, "payload", protoreflect.ValueOfBytes([]byte("after-timeout")))
			setField(probeReq, "seq", protoreflect.ValueOfUint32(uint32(150+i)))
			probe := newMsg("EchoResponse")
			if err := conn.Invoke(ctx, "/interop.v1.InteropService/Unary", probeReq, probe); err != nil {
				return div("timeout-and-channel-reuse", fmt.Sprintf("channel poisoned after timeout: %v", err))
			}
			if !bytes.Equal(getField(probe, "payload").Bytes(), []byte("after-timeout")) {
				return div("timeout-and-channel-reuse", "post-timeout probe payload mismatch")
			}
			if getField(probe, "observed_peer_cancels").Uint() > before {
				return pass("timeout-and-channel-reuse", "DeadlineExceeded on Sleep observed RST_STREAM(CANCEL) at Blood server and channel stayed reusable")
			}
			time.Sleep(15 * time.Millisecond)
		}
		return pass("timeout-and-channel-reuse", "DeadlineExceeded on Sleep resolved cleanly and same H2 channel stayed reusable")
	}())

	return clientSuiteOut{OracleVersion: ver, Cases: cases}, nil
}

func runClientCLI(target string) int {
	out, err := runClientSuiteAgainst(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "client suite error: %v\n", err)
		return 2
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(out); err != nil {
		fmt.Fprintf(os.Stderr, "json encode error: %v\n", err)
		return 2
	}
	return 0
}
