package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func watchParentDeath(ctx context.Context, cancel context.CancelFunc) {
	origPPID := os.Getppid()
	if origPPID <= 1 {
		return
	}
	go func() {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if os.Getppid() != origPPID {
					cancel()
					return
				}
			}
		}
	}()
}

func main() {
	prepareDir := flag.String("prepare", "", "build the release native embedding kit into this directory and exit")
	rootDir := flag.String("root", ".", "repository root containing apps/native_fixture")
	kitDir := flag.String("kit-dir", "target/native", "prepared native kit directory")
	onlyHost := flag.String("only-host", "", "optional single host filter for local debugging (c, cpython, node, bun, elf, obs, profiler)")
	flag.Parse()

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(sigCtx)
	defer cancel()
	watchParentDeath(ctx, cancel)

	if *prepareDir != "" {
		if err := Prepare(ctx, *rootDir, *prepareDir); err != nil {
			fmt.Fprintf(os.Stderr, "native-oracle prepare failed: %v\n", err)
			os.Exit(2)
		}
		return
	}

	kit, err := LoadAndVerifyKit(ctx, *rootDir, *kitDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "native-oracle kit check failed: %v\n", err)
		os.Exit(2)
	}

	requireProfiler := strings.TrimSpace(os.Getenv("NATIVE_REQUIRE_PROFILER")) == "1"
	probes := Plan()
	seenIDs := make(map[string]bool, len(probes))
	cases := make([]caseOut, 0, len(probes))
	filter := strings.TrimSpace(*onlyHost)

	for _, p := range probes {
		if ctx.Err() != nil {
			os.Exit(130)
		}
		if p.ID == "" || seenIDs[p.ID] {
			fmt.Fprintf(os.Stderr, "native-oracle invalid plan: duplicate or empty id %q\n", p.ID)
			os.Exit(2)
		}
		seenIDs[p.ID] = true
		if filter != "" && p.Host != filter {
			continue
		}
		obs := p.Run(ctx, kit)
		if ctx.Err() != nil {
			os.Exit(130)
		}
		cases = append(cases, Classify(p, obs, requireProfiler))
	}

	if ctx.Err() != nil {
		os.Exit(130)
	}
	if len(cases) == 0 {
		fmt.Fprintf(os.Stderr, "native-oracle selected 0 probes (only-host=%q)\n", filter)
		os.Exit(2)
	}

	payload := payloadOut{
		OracleVersion: "native-go-v1",
		Cases:         cases,
	}
	if err := json.NewEncoder(os.Stdout).Encode(payload); err != nil {
		fmt.Fprintf(os.Stderr, "native-oracle encode failed: %v\n", err)
		os.Exit(2)
	}
}
