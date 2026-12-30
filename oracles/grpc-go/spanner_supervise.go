package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func sha256Prefix12(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

func killProcessGroup(pid int) {
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}

func superviseSpanner(binPath string, watchStdin bool) int {
	absBin, err := filepath.Abs(binPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid spanner binary path %q: %v\n", binPath, err)
		return 2
	}
	hash12, err := sha256Prefix12(absBin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to hash spanner binary %q: %v\n", absBin, err)
		return 2
	}
	emuDir := filepath.Dir(absBin)

	cmd := exec.Command(absBin, "--host_port=127.0.0.1:0")
	cmd.Env = []string{
		"LD_LIBRARY_PATH=" + emuDir,
		"PATH=/usr/bin:/bin",
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:   true,
		Pdeathsig: syscall.SIGKILL,
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "stderr pipe failed: %v\n", err)
		return 2
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to start spanner emulator: %v\n", err)
		return 2
	}
	pid := cmd.Process.Pid

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	stopCh := make(chan struct{}, 2)
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		killProcessGroup(pid)
		stopCh <- struct{}{}
	}()
	if watchStdin {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			killProcessGroup(pid)
			stopCh <- struct{}{}
		}()
	}

	readyCh := make(chan int, 1)
	go func() {
		scanner := bufio.NewScanner(stderrPipe)
		sawBanner := false
		for scanner.Scan() {
			line := scanner.Text()
			if strings.Contains(line, "Cloud Spanner Emulator running.") {
				sawBanner = true
			}
			if idx := strings.Index(line, "Server address: 127.0.0.1:"); idx >= 0 {
				portStr := strings.TrimSpace(line[idx+len("Server address: 127.0.0.1:"):])
				if p, convErr := strconv.Atoi(portStr); convErr == nil && p > 0 && p <= 65535 && sawBanner {
					select {
					case readyCh <- p:
					default:
					}
				}
			}
		}
	}()

	select {
	case port := <-readyCh:
		fmt.Printf("READY %d emulator-sha256-%s\n", port, hash12)
		_ = os.Stdout.Sync()
	case <-stopCh:
		<-waitDone
		return 0
	case err := <-waitDone:
		fmt.Fprintf(os.Stderr, "spanner emulator exited before ready: %v\n", err)
		return 2
	case <-time.After(15 * time.Second):
		killProcessGroup(pid)
		<-waitDone
		fmt.Fprintln(os.Stderr, "timed out waiting for spanner emulator readiness")
		return 2
	}

	select {
	case <-stopCh:
		<-waitDone
		return 0
	case <-waitDone:
		return 0
	}
}
