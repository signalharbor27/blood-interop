package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"blood-interop/oracles/workerpool"
)

const (
	oracleVersion  = "wpt-url-3a3b289"
	expectedSHA256 = "3a3b289969b327a7801c62cc05001a441bb4b8acd64ef33c4b8b761f04640af3"
)

//go:embed urltestdata.json
var wptJSON []byte

type wptEntry struct {
	Index    int
	Input    string  `json:"input"`
	Base     *string `json:"base"`
	Failure  bool    `json:"failure"`
	Href     string  `json:"href"`
	Origin   *string `json:"origin"`
	Protocol string  `json:"protocol"`
	Username string  `json:"username"`
	Password string  `json:"password"`
	Host     string  `json:"host"`
	Hostname string  `json:"hostname"`
	Port     string  `json:"port"`
	Pathname string  `json:"pathname"`
	Search   string  `json:"search"`
	Hash     string  `json:"hash"`
}

type workerReq struct {
	InputB64 string `json:"input_b64"`
	HasBase  bool   `json:"has_base"`
	BaseB64  string `json:"base_b64"`
}

type workerResp struct {
	OK       bool   `json:"ok"`
	Href     string `json:"href"`
	Origin   string `json:"origin"`
	Protocol string `json:"protocol"`
	Username string `json:"username"`
	Password string `json:"password"`
	Host     string `json:"host"`
	Hostname string `json:"hostname"`
	Port     string `json:"port"`
	Pathname string `json:"pathname"`
	Search   string `json:"search"`
	Hash     string `json:"hash"`
	Error    string `json:"error"`
}

func loadWPT() ([]wptEntry, error) {
	sum := sha256.Sum256(wptJSON)
	if got := hex.EncodeToString(sum[:]); got != expectedSHA256 {
		return nil, fmt.Errorf("urltestdata.json sha256 mismatch: got %s, want %s", got, expectedSHA256)
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(wptJSON, &raw); err != nil {
		return nil, fmt.Errorf("decode urltestdata.json: %w", err)
	}
	entries := make([]wptEntry, 0, len(raw))
	idx := 0
	for _, elem := range raw {
		trimmed := strings.TrimSpace(string(elem))
		if len(trimmed) == 0 || trimmed[0] != '{' {
			continue
		}
		var e wptEntry
		if err := json.Unmarshal(elem, &e); err != nil {
			return nil, fmt.Errorf("decode wpt entry %d: %w", idx, err)
		}
		e.Index = idx
		idx++
		entries = append(entries, e)
	}
	return entries, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func scoreEntry(e wptEntry, r workerResp) workerpool.CaseOut {
	id := fmt.Sprintf("wpt-url-%04d", e.Index)
	ref := fmt.Sprintf("WHATWG URL / WPT urltestdata.json #%d", e.Index)
	if e.Failure {
		if !r.OK {
			return workerpool.CaseOut{ID: id, Outcome: "pass", Detail: "rejected invalid URL", OracleRef: ref}
		}
		return workerpool.CaseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("accepted failure URL %q -> href=%q", truncate(e.Input, 80), truncate(r.Href, 80)),
			OracleRef: ref,
		}
	}
	if !r.OK {
		return workerpool.CaseOut{
			ID:        id,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("rejected valid URL %q: %s", truncate(e.Input, 80), truncate(r.Error, 100)),
			OracleRef: ref,
		}
	}
	var diffs []string
	check := func(field, got, want string) {
		if got != want {
			diffs = append(diffs, fmt.Sprintf("%s: got %q want %q", field, truncate(got, 60), truncate(want, 60)))
		}
	}
	check("href", r.Href, e.Href)
	if e.Origin != nil {
		check("origin", r.Origin, *e.Origin)
	}
	check("protocol", r.Protocol, e.Protocol)
	check("username", r.Username, e.Username)
	check("password", r.Password, e.Password)
	check("host", r.Host, e.Host)
	check("hostname", r.Hostname, e.Hostname)
	check("port", r.Port, e.Port)
	check("pathname", r.Pathname, e.Pathname)
	check("search", r.Search, e.Search)
	check("hash", r.Hash, e.Hash)
	if len(diffs) == 0 {
		return workerpool.CaseOut{ID: id, Outcome: "pass", Detail: "all WHATWG components matched", OracleRef: ref}
	}
	return workerpool.CaseOut{
		ID:        id,
		Outcome:   "divergence",
		Detail:    fmt.Sprintf("input=%q: %s", truncate(e.Input, 60), strings.Join(diffs, "; ")),
		OracleRef: ref,
	}
}

func scoreLine(e wptEntry, line []byte) workerpool.CaseOut {
	var resp workerResp
	if err := json.Unmarshal(line, &resp); err != nil {
		return workerpool.CaseOut{
			ID:        fmt.Sprintf("wpt-url-%04d", e.Index),
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("malformed worker JSON: %v", err),
			OracleRef: fmt.Sprintf("WHATWG URL / WPT urltestdata.json #%d", e.Index),
		}
	}
	return scoreEntry(e, resp)
}

func runBatchedWPT(entries []wptEntry, bin string, args []string, workers int) ([]workerpool.CaseOut, error) {
	return workerpool.RunBatched(
		entries,
		workers,
		32,
		func() (*workerpool.Worker, error) { return workerpool.Spawn(bin, args) },
		func(e wptEntry) ([]byte, error) {
			req := workerReq{
				InputB64: base64.StdEncoding.EncodeToString([]byte(e.Input)),
				HasBase:  e.Base != nil,
			}
			if e.Base != nil {
				req.BaseB64 = base64.StdEncoding.EncodeToString([]byte(*e.Base))
			}
			return json.Marshal(req)
		},
		scoreLine,
		func(e wptEntry, err error) workerpool.CaseOut {
			return workerpool.CaseOut{
				ID:        fmt.Sprintf("wpt-url-%04d", e.Index),
				Outcome:   "divergence",
				Detail:    fmt.Sprintf("worker crashed/EOF: %v", err),
				OracleRef: fmt.Sprintf("WHATWG URL / WPT urltestdata.json #%d", e.Index),
			}
		},
	)
}

func main() {
	benchPath := flag.String("bench", "", "path to newline-delimited URL corpus to benchmark with net/url.Parse")
	decoder := flag.String("decoder", "", "path to Blood CLI binary")
	decoderArg := flag.String("decoder-arg", "url-worker", "subcommand passed to Blood CLI")
	workers := flag.Int("workers", 4, "number of persistent worker processes")
	flag.Parse()

	if *benchPath != "" {
		runGoURLBenchCLI(*benchPath)
		return
	}
	if *decoder == "" {
		fmt.Fprintln(os.Stderr, "error: --decoder is required")
		os.Exit(2)
	}
	entries, err := loadWPT()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(2)
	}
	var args []string
	if *decoderArg != "" {
		args = []string{*decoderArg}
	}
	results, err := runBatchedWPT(entries, *decoder, args, *workers)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error running url-worker pool: %v\n", err)
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(workerpool.PayloadOut{
		OracleVersion: oracleVersion,
		Cases:         results,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "error encoding JSON: %v\n", err)
		os.Exit(2)
	}
}
