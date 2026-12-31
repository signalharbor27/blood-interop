// Package main implements a pinned cleartext HTTP/2 (h2c) grpc-go reference server
// speaking standard Protobuf3 via grpc-go's stock protobuf codec for `/interop.v1.InteropService/*`.
package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/klauspost/compress/zstd"
	spb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/encoding"
	_ "google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/anypb"
)

func init() {
	encoding.RegisterCompressor(deflateCompressor{})
	encoding.RegisterCompressor(zstdCompressor{})
}

// deflateCompressor implements gRPC "deflate" using RFC 1950 zlib framing.
type deflateCompressor struct{}

func (deflateCompressor) Name() string { return "deflate" }

func (deflateCompressor) Compress(w io.Writer) (io.WriteCloser, error) {
	return zlib.NewWriter(w), nil
}

func (deflateCompressor) Decompress(r io.Reader) (io.Reader, error) {
	return zlib.NewReader(r)
}

// zstdCompressor implements gRPC "zstd" using standard RFC 8878 frames.
type zstdCompressor struct{}

func (zstdCompressor) Name() string { return "zstd" }

func (zstdCompressor) Compress(w io.Writer) (io.WriteCloser, error) {
	return zstd.NewWriter(w)
}

func (zstdCompressor) Decompress(r io.Reader) (io.Reader, error) {
	dec, err := zstd.NewReader(r)
	if err != nil {
		return nil, err
	}
	// Return IOReadCloser so Close() error satisfies io.Closer for grpc-go early-stop cleanup.
	return dec.IOReadCloser(), nil
}

type interopServer interface {
	Unary(context.Context, *dynamicpb.Message) (*dynamicpb.Message, error)
	ServerStream(*dynamicpb.Message, grpc.ServerStream) error
	ClientStream(grpc.ServerStream) error
	BidiPingPong(grpc.ServerStream) error
	ErrorStatus(context.Context, *dynamicpb.Message) (*dynamicpb.Message, error)
	Sleep(context.Context, *dynamicpb.Message) (*dynamicpb.Message, error)
}

const (
	maxStreamCount        uint32 = 128
	maxStreamPayloadBytes uint32 = 1 << 20
)

type serverImpl struct {
	wireCancelResets  *atomic.Uint64
	lastRespWireFlag  *atomic.Uint64
	lastRespWireBytes *atomic.Uint64
}

// h2CancelInspectConn passively parses inbound client HTTP/2 frames for RST_STREAM(CANCEL)
// and outbound server HTTP/2 DATA frames for the 5-byte gRPC envelope compression flag/length.
type h2CancelInspectConn struct {
	net.Conn
	cancelResets      *atomic.Uint64
	onCancel          chan struct{}
	lastRespWireFlag  *atomic.Uint64
	lastRespWireBytes *atomic.Uint64
	buf               []byte
	prefaceDone       bool
	outBuf            []byte
}

var h2ClientPreface = []byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n")

func (c *h2CancelInspectConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.buf = append(c.buf, p[:n]...)
		c.scanFrames()
	}
	return n, err
}

func (c *h2CancelInspectConn) scanFrames() {
	if !c.prefaceDone {
		if len(c.buf) < len(h2ClientPreface) {
			return
		}
		if bytes.Equal(c.buf[:len(h2ClientPreface)], h2ClientPreface) {
			c.buf = c.buf[len(h2ClientPreface):]
		}
		c.prefaceDone = true
	}
	for len(c.buf) >= 9 {
		frameLen := int(c.buf[0])<<16 | int(c.buf[1])<<8 | int(c.buf[2])
		if len(c.buf) < 9+frameLen {
			return
		}
		frameType := c.buf[3]
		if frameType == 0x03 && frameLen == 4 {
			errCode := binary.BigEndian.Uint32(c.buf[9:13])
			if errCode == 0x08 { // RFC 9113 §7 CANCEL
				c.cancelResets.Add(1)
				if c.onCancel != nil {
					select {
					case c.onCancel <- struct{}{}:
					default:
					}
				}
			}
		}
		c.buf = c.buf[9+frameLen:]
	}
}

func (c *h2CancelInspectConn) Write(p []byte) (int, error) {
	// Scan outbound HTTP/2 DATA frames BEFORE writing to the TCP socket so
	// lastRespWireFlag/lastRespWireBytes establish a strict happens-before edge
	// before the peer can receive the response trailers and issue the follow-up probe.
	if len(p) > 0 {
		preview := make([]byte, len(c.outBuf)+len(p))
		copy(preview, c.outBuf)
		copy(preview[len(c.outBuf):], p)
		c.scanOutFramesSlice(preview, true)
	}
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.outBuf = append(c.outBuf, p[:n]...)
		c.outBuf = c.scanOutFramesSlice(c.outBuf, false)
	}
	return n, err
}

func (c *h2CancelInspectConn) scanOutFramesSlice(buf []byte, record bool) []byte {
	for len(buf) >= 9 {
		frameLen := int(buf[0])<<16 | int(buf[1])<<8 | int(buf[2])
		if len(buf) < 9+frameLen {
			return buf
		}
		frameType := buf[3]
		if record && frameType == 0x00 && frameLen >= 5 {
			c.lastRespWireFlag.Store(uint64(buf[9]))
			msgLen := binary.BigEndian.Uint32(buf[10:14])
			c.lastRespWireBytes.Store(uint64(msgLen))
		}
		buf = buf[9+frameLen:]
	}
	return buf
}

type h2CancelInspectListener struct {
	net.Listener
	cancelResets      *atomic.Uint64
	onCancel          chan struct{}
	lastRespWireFlag  *atomic.Uint64
	lastRespWireBytes *atomic.Uint64
}

func (l *h2CancelInspectListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &h2CancelInspectConn{
		Conn:              c,
		cancelResets:      l.cancelResets,
		onCancel:          l.onCancel,
		lastRespWireFlag:  l.lastRespWireFlag,
		lastRespWireBytes: l.lastRespWireBytes,
	}, nil
}

func fnv1aUpdate(h uint64, data []byte) uint64 {
	const prime uint64 = 1099511628211
	for _, b := range data {
		h ^= uint64(b)
		h *= prime
	}
	return h
}

type observedEncKey struct{}

type observedEnc struct {
	name      string
	wireBytes uint32
	rawBytes  uint32
}

type compressionStatsHandler struct{}

func (compressionStatsHandler) TagRPC(ctx context.Context, _ *stats.RPCTagInfo) context.Context {
	return context.WithValue(ctx, observedEncKey{}, &observedEnc{name: "identity"})
}

func (compressionStatsHandler) HandleRPC(ctx context.Context, s stats.RPCStats) {
	obs, ok := ctx.Value(observedEncKey{}).(*observedEnc)
	if !ok {
		return
	}
	switch ev := s.(type) {
	case *stats.InHeader:
		if ev.Compression != "" {
			obs.name = ev.Compression
		}
	case *stats.InPayload:
		if ev.WireLength > 0 {
			obs.wireBytes = uint32(ev.WireLength)
		}
		if ev.Length > 0 {
			obs.rawBytes = uint32(ev.Length)
		}
	}
}

func (compressionStatsHandler) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context {
	return ctx
}

func (compressionStatsHandler) HandleConn(_ context.Context, _ stats.ConnStats) {}

func extractMeta(ctx context.Context) (ascii string, bin []byte, enc string, wireBytes uint32, rawBytes uint32) {
	enc = "identity"
	if obs, ok := ctx.Value(observedEncKey{}).(*observedEnc); ok {
		if obs.name != "" {
			enc = obs.name
		}
		wireBytes = obs.wireBytes
		rawBytes = obs.rawBytes
	}
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ascii, bin, enc, wireBytes, rawBytes
	}
	if vals := md.Get("x-interop-ascii"); len(vals) > 0 {
		ascii = strings.Join(vals, ",")
	}
	if vals := md.Get("x-interop-bin"); len(vals) > 0 {
		var buf bytes.Buffer
		for _, v := range vals {
			buf.WriteString(v)
		}
		bin = buf.Bytes()
	}
	return ascii, bin, enc, wireBytes, rawBytes
}

func (s *serverImpl) Unary(ctx context.Context, req *dynamicpb.Message) (*dynamicpb.Message, error) {
	ascii, bin, enc, wireBytes, rawBytes := extractMeta(ctx)

	if respEnc := getField(req, "response_encoding").String(); respEnc != "" {
		if err := grpc.SetSendCompressor(ctx, respEnc); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "bad response_encoding %q: %v", respEnc, err)
		}
	}

	hdr := metadata.Pairs(
		"x-echo-init", "ok",
		"x-prev-resp-wire-flag", fmt.Sprintf("%d", s.lastRespWireFlag.Load()),
		"x-prev-resp-wire-bytes", fmt.Sprintf("%d", s.lastRespWireBytes.Load()),
	)
	if ascii != "" {
		hdr.Append("x-interop-ascii", ascii)
	}
	if len(bin) > 0 {
		hdr.Append("x-interop-bin", string(bin))
	}
	if err := grpc.SendHeader(ctx, hdr); err != nil {
		return nil, err
	}

	trl := metadata.Pairs("x-echo-trail", "done")
	if ascii != "" {
		trl.Append("x-interop-trail-ascii", ascii)
	}
	if len(bin) > 0 {
		trl.Append("x-interop-trail-bin", string(bin))
	}
	if err := grpc.SetTrailer(ctx, trl); err != nil {
		return nil, err
	}

	resp := newMsg("EchoResponse")
	setField(resp, "payload", protoreflect.ValueOfBytes(getField(req, "payload").Bytes()))
	setField(resp, "seq", protoreflect.ValueOfUint32(uint32(getField(req, "seq").Uint())))
	if dl, ok := ctx.Deadline(); ok {
		setField(resp, "has_deadline", protoreflect.ValueOfBool(true))
		setField(resp, "deadline_remaining_ms", protoreflect.ValueOfInt64(time.Until(dl).Milliseconds()))
	}
	setField(resp, "observed_request_encoding", protoreflect.ValueOfString(enc))
	setField(resp, "observed_ascii_meta", protoreflect.ValueOfString(ascii))
	setField(resp, "observed_bin_meta", protoreflect.ValueOfBytes(bin))
	setField(resp, "observed_request_wire_bytes", protoreflect.ValueOfUint32(wireBytes))
	setField(resp, "observed_request_raw_bytes", protoreflect.ValueOfUint32(rawBytes))
	setField(resp, "observed_peer_cancels", protoreflect.ValueOfUint64(s.wireCancelResets.Load()))
	return resp, nil
}

func (s *serverImpl) ServerStream(req *dynamicpb.Message, stream grpc.ServerStream) error {
	count := uint32(getField(req, "count").Uint())
	payloadSize := uint32(getField(req, "payload_size").Uint())
	failAfter := uint32(getField(req, "fail_after").Uint())
	failCode := uint32(getField(req, "fail_code").Uint())
	failMsg := getField(req, "fail_message").String()

	if count > maxStreamCount || payloadSize > maxStreamPayloadBytes {
		return status.Errorf(
			codes.InvalidArgument,
			"stream request exceeds limits (count=%d max=%d payload_size=%d max=%d)",
			count, maxStreamCount, payloadSize, maxStreamPayloadBytes,
		)
	}
	ascii, bin, _, _, _ := extractMeta(stream.Context())
	if err := stream.SendHeader(metadata.Pairs("x-stream-init", "started")); err != nil {
		return err
	}
	stream.SetTrailer(metadata.Pairs("x-stream-trail", "finished"))

	for i := uint32(1); i <= count; i++ {
		payload := make([]byte, payloadSize)
		for j := range payload {
			payload[j] = byte((uint32(j) + i) & 0xff)
		}
		resp := newMsg("EchoResponse")
		setField(resp, "payload", protoreflect.ValueOfBytes(payload))
		setField(resp, "seq", protoreflect.ValueOfUint32(i))
		setField(resp, "observed_ascii_meta", protoreflect.ValueOfString(ascii))
		setField(resp, "observed_bin_meta", protoreflect.ValueOfBytes(bin))
		if err := stream.SendMsg(resp); err != nil {
			return err
		}
		if failAfter > 0 && i == failAfter {
			return status.Error(codes.Code(failCode), failMsg)
		}
	}
	return nil
}

func (s *serverImpl) ClientStream(stream grpc.ServerStream) error {
	const fnvOffset uint64 = 14695981039346656037
	var count uint32
	var total uint64
	checksum := fnvOffset

	for {
		req := newMsg("EchoRequest")
		err := stream.RecvMsg(req)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		payload := getField(req, "payload").Bytes()
		count++
		total += uint64(len(payload))
		checksum = fnv1aUpdate(checksum, payload)
	}
	summary := newMsg("StreamSummary")
	setField(summary, "message_count", protoreflect.ValueOfUint32(count))
	setField(summary, "total_bytes", protoreflect.ValueOfUint64(total))
	setField(summary, "checksum", protoreflect.ValueOfUint64(checksum))
	return stream.SendMsg(summary)
}

func (s *serverImpl) BidiPingPong(stream grpc.ServerStream) error {
	for {
		req := newMsg("EchoRequest")
		err := stream.RecvMsg(req)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		in := getField(req, "payload").Bytes()
		out := make([]byte, len(in))
		for i, b := range in {
			out[i] = b ^ 0x5A
		}
		resp := newMsg("EchoResponse")
		setField(resp, "payload", protoreflect.ValueOfBytes(out))
		setField(resp, "seq", protoreflect.ValueOfUint32(uint32(getField(req, "seq").Uint())))
		if err := stream.SendMsg(resp); err != nil {
			return err
		}
	}
}

func (s *serverImpl) ErrorStatus(_ context.Context, req *dynamicpb.Message) (*dynamicpb.Message, error) {
	// Trailers-Only: do not call SendHeader before returning status error.
	stProto := &spb.Status{
		Code:    int32(getField(req, "code").Uint()),
		Message: getField(req, "message").String(),
	}
	if typeURL := getField(req, "detail_type_url").String(); typeURL != "" {
		stProto.Details = []*anypb.Any{
			{
				TypeUrl: typeURL,
				Value:   getField(req, "detail_value").Bytes(),
			},
		}
	}
	return nil, status.FromProto(stProto).Err()
}

func (s *serverImpl) Sleep(ctx context.Context, req *dynamicpb.Message) (*dynamicpb.Message, error) {
	sleepMs := getField(req, "sleep_ms").Uint()
	timer := time.NewTimer(time.Duration(sleepMs) * time.Millisecond)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return nil, status.FromContextError(ctx.Err()).Err()
	case <-timer.C:
		resp := newMsg("EchoResponse")
		if dl, ok := ctx.Deadline(); ok {
			setField(resp, "has_deadline", protoreflect.ValueOfBool(true))
			setField(resp, "deadline_remaining_ms", protoreflect.ValueOfInt64(time.Until(dl).Milliseconds()))
		}
		return resp, nil
	}
}

var serviceDesc = grpc.ServiceDesc{
	ServiceName: "interop.v1.InteropService",
	HandlerType: (*interopServer)(nil),
	Methods: []grpc.MethodDesc{
		{
			MethodName: "Unary",
			Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
				in := newMsg("EchoRequest")
				if err := dec(in); err != nil {
					return nil, err
				}
				return srv.(interopServer).Unary(ctx, in)
			},
		},
		{
			MethodName: "ErrorStatus",
			Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
				in := newMsg("ErrorRequest")
				if err := dec(in); err != nil {
					return nil, err
				}
				return srv.(interopServer).ErrorStatus(ctx, in)
			},
		},
		{
			MethodName: "Sleep",
			Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
				in := newMsg("SleepRequest")
				if err := dec(in); err != nil {
					return nil, err
				}
				return srv.(interopServer).Sleep(ctx, in)
			},
		},
	},
	Streams: []grpc.StreamDesc{
		{
			StreamName:    "ServerStream",
			ServerStreams: true,
			Handler: func(srv any, stream grpc.ServerStream) error {
				req := newMsg("StreamRequest")
				if err := stream.RecvMsg(req); err != nil {
					return err
				}
				return srv.(interopServer).ServerStream(req, stream)
			},
		},
		{
			StreamName:    "ClientStream",
			ClientStreams: true,
			Handler: func(srv any, stream grpc.ServerStream) error {
				return srv.(interopServer).ClientStream(stream)
			},
		},
		{
			StreamName:    "BidiPingPong",
			ServerStreams: true,
			ClientStreams: true,
			Handler: func(srv any, stream grpc.ServerStream) error {
				return srv.(interopServer).BidiPingPong(stream)
			},
		},
	},
	Metadata: "interop/v1/interop.proto",
}

func newOracleServer(wireCancelResets, lastRespWireFlag, lastRespWireBytes *atomic.Uint64) *grpc.Server {
	srv := grpc.NewServer(grpc.StatsHandler(compressionStatsHandler{}))
	srv.RegisterService(&serviceDesc, &serverImpl{
		wireCancelResets:  wireCancelResets,
		lastRespWireFlag:  lastRespWireFlag,
		lastRespWireBytes: lastRespWireBytes,
	})
	return srv
}

func grpcGoVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, dep := range info.Deps {
		if dep.Path == "google.golang.org/grpc" {
			return dep.Version
		}
	}
	return "unknown"
}

func serveWithSignals(srv *grpc.Server, lis net.Listener, watchStdin bool) error {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		srv.Stop()
	}()
	if watchStdin {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			srv.Stop()
		}()
	}
	return srv.Serve(lis)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "loopback listen address (server mode)")
	watchStdin := flag.Bool("watch-stdin", false, "exit immediately when stdin closes (parent death / SIGINT reaper)")
	benchServe := flag.Bool("bench-serve", false, "run clean typed grpc-go echo server with no inspection middleware")
	clientMode := flag.Bool("client", false, "run grpc-go client suite against --target instead of serving")
	benchClientMode := flag.Bool("bench-client", false, "run unary/mux benchmark against --target and emit BenchRow JSON")
	benchWorkload := flag.String("bench-workload", "grpc-unary-1000-vs-go", "workload name for --bench-client")
	benchEngine := flag.String("bench-engine", "", "optional engine name override for --bench-client")
	benchLang := flag.String("bench-lang", "", "optional lang label override for --bench-client")
	benchNote := flag.String("bench-note", "1000 seq 256B unary Echo RPCs over warm h2c", "note for --bench-client")
	benchMuxStreams := flag.Int("bench-mux-streams", 1, "concurrent H2 streams over one connection (1=1000 seq RPCs, >1=N*100 mux RPCs)")
	target := flag.String("target", "", "host:port target for --client or --bench-client mode")
	superviseSpannerBin := flag.String("supervise-spanner", "", "supervise Cloud Spanner Emulator binary with port 0 readiness and SIGINT/stdin-EOF reaping")
	flag.Parse()

	if *superviseSpannerBin != "" {
		os.Exit(superviseSpanner(*superviseSpannerBin, *watchStdin))
	}

	if *benchClientMode {
		if *target == "" {
			fmt.Fprintln(os.Stderr, "--target is required with --bench-client")
			os.Exit(2)
		}
		os.Exit(runBenchClientCLI(*target, *benchWorkload, *benchEngine, *benchLang, *benchNote, *benchMuxStreams))
	}

	if *clientMode {
		if *target == "" {
			fmt.Fprintln(os.Stderr, "--target is required with --client")
			os.Exit(2)
		}
		os.Exit(runClientCLI(*target))
	}

	lis, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "listen failed: %v\n", err)
		os.Exit(2)
	}
	tcpAddr := lis.Addr().(*net.TCPAddr)
	if *benchServe {
		fmt.Printf("READY %d %s\n", tcpAddr.Port, grpcGoVersion())
		_ = os.Stdout.Sync()
		if err := serveBench(lis, *watchStdin); err != nil && err != grpc.ErrServerStopped {
			fmt.Fprintf(os.Stderr, "bench serve failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	var wireCancelResets atomic.Uint64
	var lastRespWireFlag atomic.Uint64
	var lastRespWireBytes atomic.Uint64
	inspectLis := &h2CancelInspectListener{
		Listener:          lis,
		cancelResets:      &wireCancelResets,
		lastRespWireFlag:  &lastRespWireFlag,
		lastRespWireBytes: &lastRespWireBytes,
	}
	srv := newOracleServer(&wireCancelResets, &lastRespWireFlag, &lastRespWireBytes)

	fmt.Printf("READY %d %s\n", tcpAddr.Port, grpcGoVersion())
	_ = os.Stdout.Sync()

	if err := serveWithSignals(srv, inspectLis, *watchStdin); err != nil && err != grpc.ErrServerStopped {
		fmt.Fprintf(os.Stderr, "serve failed: %v\n", err)
		os.Exit(1)
	}
}
