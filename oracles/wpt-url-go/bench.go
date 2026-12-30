package main

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"blood-interop/oracles/benchutil"
)

func goURLChecksum(u *url.URL) uint64 {
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	return uint64(len(u.Scheme))*3 +
		uint64(len(host))*5 +
		uint64(len(port))*7 +
		uint64(len(u.Path))*11 +
		uint64(len(u.RawQuery))*13 +
		uint64(len(u.Fragment))*17
}

func runGoURLBenchCLI(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "url bench read error: %v\n", err)
		os.Exit(2)
	}
	var urls []string
	var totalIn uint64
	for _, line := range strings.Split(string(raw), "\n") {
		s := strings.TrimSpace(line)
		if len(s) > 0 {
			urls = append(urls, s)
			totalIn += uint64(len(s))
		}
	}
	row, err := benchutil.RunTimed(
		"url-256-corpus",
		"go-net-url",
		"Go (net/url)",
		totalIn,
		"256 realistic URLs via net/url.Parse + 6-component checksum",
		3,
		func() (uint64, uint64, error) {
			var acc uint64
			for _, rawURL := range urls {
				u, err := url.Parse(rawURL)
				if err != nil {
					return 0, 0, err
				}
				acc += goURLChecksum(u)
			}
			return uint64(len(urls)), acc, nil
		},
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "url bench error: %v\n", err)
		os.Exit(2)
	}
	if err := benchutil.EmitJSON([]benchutil.Row{row}); err != nil {
		fmt.Fprintf(os.Stderr, "url bench encode error: %v\n", err)
		os.Exit(2)
	}
}
