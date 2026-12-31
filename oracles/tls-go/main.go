package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"blood-interop/oracles/benchutil"
	"blood-interop/oracles/workerpool"
)

const maxFrameLen = 4 * 1024 * 1024

func fnv1a64(b []byte) uint64 {
	return benchutil.Fnv1a64Update(benchutil.Fnv1aOffset, b)
}

func writeFrame(w io.Writer, payload []byte) error {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) == 0 {
		return nil
	}
	_, err := w.Write(payload)
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > maxFrameLen {
		return nil, fmt.Errorf("frame too large: %d", n)
	}
	buf := make([]byte, n)
	if n > 0 {
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
	}
	return buf, nil
}

func loadCert(dir, stem string) (tls.Certificate, error) {
	certPEM, err := os.ReadFile(filepath.Join(dir, stem+"-cert.pem"))
	if err != nil {
		return tls.Certificate{}, err
	}
	keyPEM, err := os.ReadFile(filepath.Join(dir, stem+"-key.pem"))
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(certPEM, keyPEM)
}

func makeServerTLSConfig(dir string) (*tls.Config, error) {
	edCert, err := loadCert(dir, "ed25519")
	if err != nil {
		return nil, err
	}
	p256Cert, err := loadCert(dir, "p256")
	if err != nil {
		return nil, err
	}
	p384Cert, err := loadCert(dir, "p384")
	if err != nil {
		return nil, err
	}
	rsaCert, err := loadCert(dir, "rsa")
	if err != nil {
		return nil, err
	}
	expCert, err := loadCert(dir, "expired")
	if err != nil {
		return nil, err
	}
	wsCert, err := loadCert(dir, "wrongsan")
	if err != nil {
		return nil, err
	}
	caLeafCert, err := loadCert(dir, "caleaf")
	if err != nil {
		return nil, err
	}
	utCert, err := loadCert(dir, "untrusted")
	if err != nil {
		return nil, err
	}

	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		NextProtos: []string{"h2", "http/1.1"},
		GetCertificate: func(chi *tls.ClientHelloInfo) (*tls.Certificate, error) {
			switch strings.ToLower(chi.ServerName) {
			case "ed25519.test":
				return &edCert, nil
			case "p384.test":
				return &p384Cert, nil
			case "rsa.test":
				return &rsaCert, nil
			case "expired.test":
				return &expCert, nil
			case "wrongsan.test":
				return &wsCert, nil
			case "caleaf.test":
				return &caLeafCert, nil
			case "untrusted.test":
				return &utCert, nil
			case "example.test", "p256.test", "":
				return &p256Cert, nil
			default:
				if strings.HasSuffix(strings.ToLower(chi.ServerName), ".wild.test") {
					return &p256Cert, nil
				}
				return &p256Cert, nil
			}
		},
	}, nil
}

func handleEchoConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	tc, ok := conn.(*tls.Conn)
	if ok {
		if err := tc.Handshake(); err != nil {
			return
		}
	}
	for {
		msg, err := readFrame(conn)
		if err != nil {
			return
		}
		if err := writeFrame(conn, msg); err != nil {
			return
		}
	}
}

func runServer(addr, fixturesDir string, watchStdin bool) error {
	if fixturesDir == "" {
		tmp, err := os.MkdirTemp("", "tls-go-pki-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		pki, err := generatePKI()
		if err != nil {
			return err
		}
		if err := writePKIFixtures(tmp, pki); err != nil {
			return err
		}
		fixturesDir = tmp
	}
	cfg, err := makeServerTLSConfig(fixturesDir)
	if err != nil {
		return err
	}
	ln, err := tls.Listen("tcp", addr, cfg)
	if err != nil {
		return err
	}
	defer ln.Close()
	tcpAddr := ln.Addr().(*net.TCPAddr)
	if watchStdin {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			_ = ln.Close()
		}()
	}
	fmt.Printf("READY %d go-tls-%s\n", tcpAddr.Port, runtime.Version())
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return nil
		}
		go handleEchoConn(c)
	}
}

func deterministicPayload(n int, seed byte) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = byte((i*131 + int(seed)*17 + 29) & 0xff)
	}
	return out
}

func runClientSuite(target, caPath string) (workerpool.PayloadOut, error) {
	caPEM, err := os.ReadFile(caPath)
	if err != nil {
		return workerpool.PayloadOut{}, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return workerpool.PayloadOut{}, fmt.Errorf("failed to parse CA PEM %s", caPath)
	}

	ref := "Go crypto/tls " + runtime.Version() + " (RFC 8446)"
	payload := workerpool.PayloadOut{OracleVersion: "go-tls-" + runtime.Version()}

	dial := func(cfg *tls.Config) (*tls.Conn, error) {
		d := &net.Dialer{Timeout: 5 * time.Second}
		c, err := tls.DialWithDialer(d, "tcp", target, cfg)
		if err != nil {
			return nil, err
		}
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		return c, nil
	}

	baseCfg := func(sni string, alpn []string, curves []tls.CurveID) *tls.Config {
		return &tls.Config{
			MinVersion:       tls.VersionTLS13,
			MaxVersion:       tls.VersionTLS13,
			ServerName:       sni,
			RootCAs:          roots,
			NextProtos:       alpn,
			CurvePreferences: curves,
			Time:             func() time.Time { return pkiNow },
		}
	}

	echoCheck := func(id string, cfg *tls.Config, wantALPN string, frames [][]byte) workerpool.CaseOut {
		c, err := dial(cfg)
		if err != nil {
			return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("handshake failed: %v", err), OracleRef: ref}
		}
		st := c.ConnectionState()
		if st.Version != tls.VersionTLS13 {
			_ = c.Close()
			return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("got TLS version 0x%x, want 0x0304", st.Version), OracleRef: ref}
		}
		if wantALPN != "" && st.NegotiatedProtocol != wantALPN {
			_ = c.Close()
			return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("ALPN=%q, want %q", st.NegotiatedProtocol, wantALPN), OracleRef: ref}
		}
		totalBytes := 0
		for idx, f := range frames {
			if err := writeFrame(c, f); err != nil {
				_ = c.Close()
				return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("write frame %d: %v", idx, err), OracleRef: ref}
			}
			got, err := readFrame(c)
			if err != nil {
				_ = c.Close()
				return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("read frame %d: %v", idx, err), OracleRef: ref}
			}
			if !bytes.Equal(got, f) {
				_ = c.Close()
				return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("frame %d payload mismatch (%d vs %d bytes)", idx, len(got), len(f)), OracleRef: ref}
			}
			totalBytes += len(f)
		}
		if err := c.CloseWrite(); err != nil {
			_ = c.Close()
			return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("close_notify send failed: %v", err), OracleRef: ref}
		}
		var eofBuf [1]byte
		n, eofErr := c.Read(eofBuf[:])
		_ = c.Close()
		if n != 0 || !errors.Is(eofErr, io.EOF) {
			return workerpool.CaseOut{ID: id, Outcome: "divergence", Detail: fmt.Sprintf("expected EOF after close_notify, got n=%d err=%v", n, eofErr), OracleRef: ref}
		}
		return workerpool.CaseOut{
			ID:        id,
			Outcome:   "pass",
			Detail:    fmt.Sprintf("TLS 1.3 cipher=0x%04x alpn=%q echoed %d bytes + close_notify sent / EOF read", st.CipherSuite, st.NegotiatedProtocol, totalBytes),
			OracleRef: ref,
		}
	}

	payload.Cases = append(payload.Cases,
		echoCheck("sni-exact-alpn-h2", baseCfg("example.test", []string{"h2", "http/1.1"}, nil), "h2", [][]byte{deterministicPayload(256, 1)}),
		echoCheck("sni-wildcard-alpn-http1", baseCfg("a.wild.test", []string{"http/1.1"}, nil), "http/1.1", [][]byte{deterministicPayload(512, 2)}),
		echoCheck("sni-ed25519-cert", baseCfg("ed25519.test", []string{"h2"}, nil), "h2", [][]byte{deterministicPayload(128, 3)}),
		echoCheck("sni-p384-cert", baseCfg("p384.test", []string{"h2"}, nil), "h2", [][]byte{deterministicPayload(128, 4)}),
		echoCheck("sni-rsa-pss-cert", baseCfg("rsa.test", []string{"h2"}, nil), "h2", [][]byte{deterministicPayload(128, 5)}),
		echoCheck("curve-x25519", baseCfg("example.test", []string{"h2"}, []tls.CurveID{tls.X25519}), "h2", [][]byte{deterministicPayload(256, 6)}),
		echoCheck("curve-p256", baseCfg("example.test", []string{"h2"}, []tls.CurveID{tls.CurveP256}), "h2", [][]byte{deterministicPayload(256, 7)}),
		echoCheck("curve-p384", baseCfg("example.test", []string{"h2"}, []tls.CurveID{tls.CurveP384}), "h2", [][]byte{deterministicPayload(256, 8)}),
		echoCheck("curve-hrr-p521-to-p256", baseCfg("example.test", []string{"h2"}, []tls.CurveID{tls.CurveP521, tls.CurveP256}), "h2", [][]byte{deterministicPayload(256, 9)}),
		echoCheck("multi-record-64k-echo", baseCfg("example.test", []string{"h2"}, nil), "h2", [][]byte{deterministicPayload(65536, 10)}),
	)

	// 16 sequential 4 KiB frames on a single connection
	seqFrames := make([][]byte, 16)
	for i := range seqFrames {
		seqFrames[i] = deterministicPayload(4096, byte(20+i))
	}
	payload.Cases = append(payload.Cases,
		echoCheck("multi-frame-16x4k", baseCfg("example.test", []string{"http/1.1"}, nil), "http/1.1", seqFrames),
	)

	// Negative case: ALPN mismatch must be rejected by server with RFC 7301 no_application_protocol alert (120).
	negALPN := baseCfg("example.test", []string{"no-such-alpn"}, nil)
	rawTCP, dialErr := net.DialTimeout("tcp", target, 5*time.Second)
	if dialErr != nil {
		payload.Cases = append(payload.Cases, workerpool.CaseOut{
			ID:        "neg-alpn-mismatch",
			Outcome:   "oracle-bug",
			Detail:    fmt.Sprintf("tcp connect %s failed before ALPN test: %v", target, dialErr),
			OracleRef: ref,
		})
	} else {
		_ = rawTCP.SetDeadline(time.Now().Add(5 * time.Second))
		negConn := tls.Client(rawTCP, negALPN)
		hsErr := negConn.Handshake()
		_ = negConn.Close()
		if hsErr == nil {
			payload.Cases = append(payload.Cases, workerpool.CaseOut{
				ID:        "neg-alpn-mismatch",
				Outcome:   "divergence",
				Detail:    "server accepted disjoint ALPN list ['no-such-alpn'] instead of rejecting",
				OracleRef: ref,
			})
		} else {
			var alertErr tls.AlertError
			isALPNAlert := (errors.As(hsErr, &alertErr) && alertErr == 120) ||
				strings.Contains(hsErr.Error(), "tls: no application protocol")
			if isALPNAlert {
				payload.Cases = append(payload.Cases, workerpool.CaseOut{
					ID:        "neg-alpn-mismatch",
					Outcome:   "pass",
					Detail:    fmt.Sprintf("server rejected disjoint ALPN with no_application_protocol alert: %v", hsErr),
					OracleRef: ref,
				})
			} else {
				payload.Cases = append(payload.Cases, workerpool.CaseOut{
					ID:        "neg-alpn-mismatch",
					Outcome:   "divergence",
					Detail:    fmt.Sprintf("expected no_application_protocol alert (120), got: %v", hsErr),
					OracleRef: ref,
				})
			}
		}
	}

	return payload, nil
}

type x509WorkerReq struct {
	RootB64    string   `json:"root_b64"`
	ChainB64   []string `json:"chain_b64"`
	ServerName string   `json:"server_name"`
	IsIP       bool     `json:"is_ip"`
	NowRFC3339 string   `json:"now_rfc3339"`
}

type x509WorkerResp struct {
	Ok    *bool  `json:"ok"`
	Error string `json:"error"`
}

func verifyInGoX509(tc x509Case) (bool, string) {
	rootCert, err := x509.ParseCertificate(tc.rootDER)
	if err != nil {
		return false, "bad root: " + err.Error()
	}
	roots := x509.NewCertPool()
	roots.AddCert(rootCert)
	interms := x509.NewCertPool()
	var leaf *x509.Certificate
	for i, der := range tc.chainDER {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return false, fmt.Sprintf("bad cert[%d]: %v", i, err)
		}
		if i == 0 {
			leaf = c
		} else {
			interms.AddCert(c)
		}
	}
	opts := x509.VerifyOptions{
		DNSName:       tc.serverName,
		Roots:         roots,
		Intermediates: interms,
		CurrentTime:   pkiNow,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	_, err = leaf.Verify(opts)
	if err != nil {
		return false, err.Error()
	}
	return true, "ok"
}

func runX509Diff(selfBin, workerCmd string) (workerpool.PayloadOut, error) {
	pki, err := generatePKI()
	if err != nil {
		return workerpool.PayloadOut{}, err
	}
	cases, err := buildX509Cases(pki)
	if err != nil {
		return workerpool.PayloadOut{}, err
	}
	ref := "Go crypto/x509 " + runtime.Version() + " (RFC 5280)"
	payload := workerpool.PayloadOut{OracleVersion: "go-x509-" + runtime.Version()}

	w, err := workerpool.Spawn(selfBin, []string{workerCmd})
	if err != nil {
		return workerpool.PayloadOut{}, err
	}
	defer func() {
		if w != nil {
			w.Close()
		}
	}()

	for _, tc := range cases {
		goOK, goReason := verifyInGoX509(tc)
		if goOK != tc.wantAccept {
			payload.Cases = append(payload.Cases, workerpool.CaseOut{
				ID:        tc.id,
				Outcome:   "oracle-bug",
				Detail:    fmt.Sprintf("Go crypto/x509 returned ok=%v (%s), expected %v", goOK, goReason, tc.wantAccept),
				OracleRef: ref,
			})
			continue
		}
		chainB64 := make([]string, len(tc.chainDER))
		for i, der := range tc.chainDER {
			chainB64[i] = base64.StdEncoding.EncodeToString(der)
		}
		req := x509WorkerReq{
			RootB64:    base64.StdEncoding.EncodeToString(tc.rootDER),
			ChainB64:   chainB64,
			ServerName: tc.serverName,
			IsIP:       tc.isIP,
			NowRFC3339: pkiNow.Format(time.RFC3339),
		}
		reqLine, err := json.Marshal(req)
		if err != nil {
			return workerpool.PayloadOut{}, err
		}
		respLine, err := w.CallOne(reqLine)
		if err != nil {
			w.Close()
			w = nil
			payload.Cases = append(payload.Cases, workerpool.CaseOut{
				ID:        tc.id,
				Outcome:   "oracle-bug",
				Detail:    fmt.Sprintf("x509-worker RPC failed: %v", err),
				OracleRef: ref,
			})
			var serr error
			w, serr = workerpool.Spawn(selfBin, []string{workerCmd})
			if serr != nil {
				return workerpool.PayloadOut{}, serr
			}
			continue
		}
		var resp x509WorkerResp
		if err := json.Unmarshal(respLine, &resp); err != nil || resp.Ok == nil {
			payload.Cases = append(payload.Cases, workerpool.CaseOut{
				ID:        tc.id,
				Outcome:   "oracle-bug",
				Detail:    fmt.Sprintf("x509-worker malformed JSON or missing 'ok' field: %v (raw=%q)", err, string(respLine)),
				OracleRef: ref,
			})
			continue
		}
		gotOK := *resp.Ok
		if gotOK != goOK {
			payload.Cases = append(payload.Cases, workerpool.CaseOut{
				ID:        tc.id,
				Outcome:   "divergence",
				Detail:    fmt.Sprintf("%s: Go ok=%v (%s), Blood ok=%v (%s)", tc.note, goOK, goReason, gotOK, resp.Error),
				OracleRef: ref,
			})
		} else {
			payload.Cases = append(payload.Cases, workerpool.CaseOut{
				ID:        tc.id,
				Outcome:   "pass",
				Detail:    fmt.Sprintf("%s: Go and Blood agreed ok=%v (Blood=%q)", tc.note, goOK, resp.Error),
				OracleRef: ref,
			})
		}
	}
	return payload, nil
}

func runBenchCrypto(benchDir string) ([]benchutil.Row, error) {
	raw, err := os.ReadFile(filepath.Join(benchDir, "payload-64k.bin"))
	if err != nil {
		return nil, err
	}
	if len(raw) > 65536 {
		raw = raw[:65536]
	}

	var key32 [32]byte
	var nonce12 [12]byte
	for i := range key32 {
		key32[i] = byte(i*7 + 3)
	}
	for i := range nonce12 {
		nonce12[i] = byte(i*11 + 5)
	}
	aad := []byte("blood-interop-aes256-gcm-aad")

	block, err := aes.NewCipher(key32[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ctBuf := make([]byte, 0, len(raw)+16)
	ptBuf := make([]byte, 0, len(raw))

	aesRow, err := benchutil.RunTimed(
		"aes256-gcm-64k",
		"go-crypto-aes256gcm",
		"Go (crypto/aes+gcm)",
		uint64(len(raw)),
		"64KiB AES-256-GCM seal+open with reusable cipher & buffers",
		3,
		func() (uint64, uint64, error) {
			ct := gcm.Seal(ctBuf[:0], nonce12[:], raw, aad)
			pt, err := gcm.Open(ptBuf[:0], nonce12[:], ct, aad)
			if err != nil {
				return 0, 0, err
			}
			ck := fnv1a64(ct) ^ fnv1a64(pt)
			return uint64(len(ct)), ck, nil
		},
	)
	if err != nil {
		return nil, err
	}

	shaRow, err := benchutil.RunTimed(
		"sha256-64k",
		"go-crypto-sha256",
		"Go (crypto/sha256)",
		uint64(len(raw)),
		"64KiB SHA-256 digest",
		3,
		func() (uint64, uint64, error) {
			sum := sha256.Sum256(raw)
			return 32, fnv1a64(sum[:]), nil
		},
	)
	if err != nil {
		return nil, err
	}

	edPriv := ed25519.NewKeyFromSeed(key32[:])
	edPub := edPriv.Public().(ed25519.PublicKey)
	msg := raw[:1024]
	edRow, err := benchutil.RunTimed(
		"ed25519-sign-verify",
		"go-crypto-ed25519",
		"Go (crypto/ed25519)",
		uint64(len(msg)),
		"1KiB Ed25519 RFC 8032 sign+verify",
		3,
		func() (uint64, uint64, error) {
			sig := ed25519.Sign(edPriv, msg)
			if !ed25519.Verify(edPub, msg, sig) {
				return 0, 0, errors.New("ed25519 verify failed")
			}
			return uint64(len(sig)), fnv1a64(sig), nil
		},
	)
	if err != nil {
		return nil, err
	}

	return []benchutil.Row{aesRow, shaRow, edRow}, nil
}

func runBenchTLS(target, caPath, workload, engine, lang string) ([]benchutil.Row, error) {
	caPEM, err := os.ReadFile(caPath)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("failed to parse CA PEM %s", caPath)
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		ServerName: "example.test",
		RootCAs:    roots,
		NextProtos: []string{"h2"},
		Time:       func() time.Time { return pkiNow },
	}
	d := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := tls.DialWithDialer(d, "tcp", target, cfg)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	const frames = 100
	const frameBytes = 16384
	msg := deterministicPayload(frameBytes, 42)
	row, err := benchutil.RunTimed(
		workload,
		engine,
		lang,
		uint64(frames*frameBytes),
		"100 x 16KiB framed echo over warm loopback TLS 1.3",
		2,
		func() (uint64, uint64, error) {
			if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
				return 0, 0, err
			}
			h := benchutil.Fnv1aOffset
			for i := 0; i < frames; i++ {
				if err := writeFrame(conn, msg); err != nil {
					return 0, 0, err
				}
				got, err := readFrame(conn)
				if err != nil {
					return 0, 0, err
				}
				if len(got) != frameBytes {
					return 0, 0, fmt.Errorf("short echo %d", len(got))
				}
				h ^= fnv1a64(got)
				h *= benchutil.Fnv1aPrime
			}
			return uint64(frames * frameBytes), h, nil
		},
	)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(engine, "-server") {
		row.RssKiB = 0
	}
	_ = conn.CloseWrite()
	return []benchutil.Row{row}, nil
}

func main() {
	dumpFixtures := flag.String("dump-fixtures", "", "Write deterministic PKI PEM fixtures to dir and exit")
	serverMode := flag.Bool("server", false, "Run TLS 1.3 echo server")
	clientMode := flag.Bool("client", false, "Run TLS 1.3 client conformance suite against target")
	x509Mode := flag.Bool("x509-diff", false, "Run X.509 RFC 5280 differential suite against Blood x509-worker")
	benchCrypto := flag.Bool("bench-crypto", false, "Run Go stdlib crypto benchmarks")
	benchTLS := flag.Bool("bench-tls", false, "Run Go TLS 1.3 echo benchmark against target")
	addr := flag.String("addr", "127.0.0.1:0", "Listen address for --server")
	fixturesDir := flag.String("fixtures", "", "Directory containing PKI PEM fixtures")
	watchStdin := flag.Bool("watch-stdin", false, "Exit server when stdin closes")
	target := flag.String("target", "", "host:port target for --client / --bench-tls")
	caPath := flag.String("ca", "", "Path to Root CA PEM")
	selfBin := flag.String("self-bin", "./target/blood-interop", "Path to blood-interop binary for --x509-diff")
	workerCmd := flag.String("worker-cmd", "x509-worker", "Worker subcommand for --x509-diff")
	benchDir := flag.String("bench-dir", "target/bench-fixtures", "Shared benchmark fixture directory")
	workload := flag.String("workload", "tls13-echo-100x16k", "Benchmark workload label")
	engine := flag.String("engine", "go-crypto-tls", "Benchmark engine label")
	lang := flag.String("lang", "Go (crypto/tls)", "Benchmark language label")
	flag.Parse()

	if *dumpFixtures != "" {
		pki, err := generatePKI()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: generate PKI: %v\n", err)
			os.Exit(2)
		}
		if err := writePKIFixtures(*dumpFixtures, pki); err != nil {
			fmt.Fprintf(os.Stderr, "error: write PKI: %v\n", err)
			os.Exit(2)
		}
		return
	}
	if *serverMode {
		if err := runServer(*addr, *fixturesDir, *watchStdin); err != nil {
			fmt.Fprintf(os.Stderr, "error: server: %v\n", err)
			os.Exit(2)
		}
		return
	}
	if *clientMode {
		if *target == "" || *caPath == "" {
			fmt.Fprintln(os.Stderr, "error: --client requires --target and --ca")
			os.Exit(2)
		}
		out, err := runClientSuite(*target, *caPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: client suite: %v\n", err)
			os.Exit(2)
		}
		_ = json.NewEncoder(os.Stdout).Encode(out)
		return
	}
	if *x509Mode {
		out, err := runX509Diff(*selfBin, *workerCmd)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: x509 diff: %v\n", err)
			os.Exit(2)
		}
		_ = json.NewEncoder(os.Stdout).Encode(out)
		return
	}
	if *benchCrypto {
		rows, err := runBenchCrypto(*benchDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: bench-crypto: %v\n", err)
			os.Exit(2)
		}
		_ = json.NewEncoder(os.Stdout).Encode(rows)
		return
	}
	if *benchTLS {
		if *target == "" || *caPath == "" {
			fmt.Fprintln(os.Stderr, "error: --bench-tls requires --target and --ca")
			os.Exit(2)
		}
		rows, err := runBenchTLS(*target, *caPath, *workload, *engine, *lang)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: bench-tls: %v\n", err)
			os.Exit(2)
		}
		_ = json.NewEncoder(os.Stdout).Encode(rows)
		return
	}
	fmt.Fprintln(os.Stderr, "error: specify one of --dump-fixtures, --server, --client, --x509-diff, --bench-crypto, --bench-tls")
	os.Exit(2)
}
