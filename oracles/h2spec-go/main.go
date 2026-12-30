package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/summerwind/h2spec/config"
	"github.com/summerwind/h2spec/generic"
	"github.com/summerwind/h2spec/hpack"
	"github.com/summerwind/h2spec/http2"
	"github.com/summerwind/h2spec/spec"
	xhttp2 "golang.org/x/net/http2"
	xhpack "golang.org/x/net/http2/hpack"
)

const oracleVersion = "h2spec-v2.2.1"

type caseOut struct {
	ID        string `json:"id"`
	Outcome   string `json:"outcome"`
	Detail    string `json:"detail"`
	OracleRef string `json:"oracle_ref"`
}

type payloadOut struct {
	OracleVersion string    `json:"oracle_version"`
	Cases         []caseOut `json:"cases"`
}

func collectTests(prefix string, tests []*spec.TestCase, strict bool, out *[]caseOut) {
	for i, tc := range tests {
		if tc.Result == nil || tc.Result.Skipped {
			continue
		}
		id := fmt.Sprintf("%s/%d", prefix, i+1)
		if strict {
			id = fmt.Sprintf("%s/strict/%d", prefix, i+1)
		}
		outcome := "pass"
		detail := tc.Desc
		if tc.Result.Failed {
			outcome = "divergence"
			if tc.Result.Error != nil {
				detail = fmt.Sprintf("%s -> %s", tc.Desc, strings.ReplaceAll(strings.TrimSpace(tc.Result.Error.Error()), "\n", " | "))
			}
		}
		*out = append(*out, caseOut{
			ID:        id,
			Outcome:   outcome,
			Detail:    detail,
			OracleRef: fmt.Sprintf("RFC 7540 / h2spec v2.2.1 (%s)", prefix),
		})
	}
}

func collectGroup(g *spec.TestGroup, out *[]caseOut) {
	prefix := g.ID()
	collectTests(prefix, g.Tests, false, out)
	collectTests(prefix, g.StrictTests, true, out)
	for _, child := range g.Groups {
		collectGroup(child, out)
	}
}

// probeRFC9113PriorityIgnored opens a fresh cleartext HTTP/2 connection, sends a
// self-dependent PRIORITY frame on stream 1 (RFC 7540 §5.3.1), and immediately sends
// a PING and a GET / on stream 1 on the same connection. Returns true only if the peer
// ignores PRIORITY cleanly per RFC 9113 §5.3 (exact PING ACK + HTTP 200 on stream 1,
// with zero RST_STREAM or GOAWAY frames).
func probeRFC9113PriorityIgnored(host string, port int, timeout time.Duration) bool {
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	if _, err := conn.Write([]byte(xhttp2.ClientPreface)); err != nil {
		return false
	}
	fr := xhttp2.NewFramer(conn, conn)
	if err := fr.WriteSettings(); err != nil {
		return false
	}

	// Complete initial SETTINGS exchange.
	gotServerSettings := false
	gotSettingsAck := false
	for !gotServerSettings || !gotSettingsAck {
		f, err := fr.ReadFrame()
		if err != nil {
			return false
		}
		switch sf := f.(type) {
		case *xhttp2.SettingsFrame:
			if sf.IsAck() {
				gotSettingsAck = true
			} else {
				gotServerSettings = true
				if err := fr.WriteSettingsAck(); err != nil {
					return false
				}
			}
		case *xhttp2.WindowUpdateFrame, *xhttp2.PingFrame:
		default:
			return false
		}
	}

	// Send self-dependent PRIORITY frame on stream 1.
	if err := fr.WritePriority(1, xhttp2.PriorityParam{StreamDep: 1, Exclusive: false, Weight: 0}); err != nil {
		return false
	}

	// Follow up immediately on the SAME connection with PING + GET / on stream 1.
	pingData := [8]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}
	if err := fr.WritePing(false, pingData); err != nil {
		return false
	}

	var hbuf bytes.Buffer
	henc := xhpack.NewEncoder(&hbuf)
	for _, hf := range []xhpack.HeaderField{
		{Name: ":method", Value: "GET"},
		{Name: ":scheme", Value: "http"},
		{Name: ":path", Value: "/"},
		{Name: ":authority", Value: addr},
	} {
		if err := henc.WriteField(hf); err != nil {
			return false
		}
	}
	if err := fr.WriteHeaders(xhttp2.HeadersFrameParam{
		StreamID:      1,
		BlockFragment: hbuf.Bytes(),
		EndStream:     true,
		EndHeaders:    true,
	}); err != nil {
		return false
	}

	gotPingAck := false
	got200 := false
	hdec := xhpack.NewDecoder(4096, nil)
	for !gotPingAck || !got200 {
		f, err := fr.ReadFrame()
		if err != nil {
			return false
		}
		switch rf := f.(type) {
		case *xhttp2.PingFrame:
			if rf.IsAck() && rf.Data == pingData {
				gotPingAck = true
			}
		case *xhttp2.HeadersFrame:
			if rf.StreamID == 1 {
				fields, err := hdec.DecodeFull(rf.HeaderBlockFragment())
				if err != nil {
					return false
				}
				for _, hf := range fields {
					if hf.Name == ":status" && hf.Value == "200" {
						got200 = true
					}
				}
			}
		case *xhttp2.DataFrame, *xhttp2.WindowUpdateFrame, *xhttp2.SettingsFrame:
		case *xhttp2.RSTStreamFrame, *xhttp2.GoAwayFrame:
			return false
		}
	}
	return true
}

func runH2Spec(host string, port int, timeout time.Duration, strict bool, sections []string) (payloadOut, error) {
	cfg := &config.Config{
		Host:         host,
		Port:         port,
		Path:         "/",
		Timeout:      timeout,
		MaxHeaderLen: 4000,
		Strict:       strict,
		TLS:          false,
		Sections:     sections,
	}

	specs := []*spec.TestGroup{
		generic.Spec(),
		http2.Spec(),
		hpack.Spec(),
	}

	// Silence h2spec's built-in stdout printer so stdout stays pure JSON.
	origStdout := os.Stdout
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err == nil {
		os.Stdout = devNull
	}
	for _, s := range specs {
		s.Test(cfg)
	}
	if err == nil {
		os.Stdout = origStdout
		_ = devNull.Close()
	}

	var cases []caseOut
	for _, s := range specs {
		collectGroup(s, &cases)
	}
	for i := range cases {
		if cases[i].ID == "http2/5.3.1/2" && cases[i].Outcome == "divergence" {
			if probeRFC9113PriorityIgnored(host, port, timeout) {
				cases[i].Detail += " [rfc9113-probe: priority-ignored-ping-ack-and-200-ok]"
			}
		}
	}
	return payloadOut{
		OracleVersion: oracleVersion,
		Cases:         cases,
	}, nil
}

func main() {
	host := flag.String("host", "127.0.0.1", "target host")
	port := flag.Int("port", 0, "target port")
	timeout := flag.Duration("timeout", 2*time.Second, "per-case timeout")
	strict := flag.Bool("strict", false, "enable strict h2spec tests")
	sectionsFlag := flag.String("sections", "", "optional comma-separated h2spec sections")
	flag.Parse()

	if *port <= 0 || *port > 65535 {
		fmt.Fprintln(os.Stderr, "error: --port must be in 1..65535")
		os.Exit(2)
	}

	var sections []string
	if strings.TrimSpace(*sectionsFlag) != "" {
		for _, p := range strings.Split(*sectionsFlag, ",") {
			if s := strings.TrimSpace(p); s != "" {
				sections = append(sections, s)
			}
		}
	}

	payload, err := runH2Spec(*host, *port, *timeout, *strict, sections)
	if err != nil {
		fmt.Fprintf(os.Stderr, "h2spec run error: %v\n", err)
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(payload); err != nil {
		fmt.Fprintf(os.Stderr, "json encode error: %v\n", err)
		os.Exit(2)
	}
}
