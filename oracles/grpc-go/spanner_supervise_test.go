package main

import (
	"bufio"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSpannerSupervisorReapsChildOnStdinEOF(t *testing.T) {
	// Build a temporary self-contained fake emulator shell script that prints the
	// exact readiness lines and sleeps, then verify closing supervisor stdin reaps it.
	dir := t.TempDir()
	fakeBin := filepath.Join(dir, "fake_emulator")
	pidFile := filepath.Join(dir, "child.pid")
	script := "#!/bin/sh\necho $$ > '" + pidFile + "'\n" +
		"echo 'Cloud Spanner Emulator running.' >&2\n" +
		"echo 'Server address: 127.0.0.1:43210' >&2\n" +
		"exec sleep 60\n"
	if err := exec.Command("sh", "-c", "cat > '"+fakeBin+"' && chmod +x '"+fakeBin+"'").Run(); err != nil {
		// Fallback to os.WriteFile
		t.Fatalf("prep failed: %v", err)
	}
	if err := writeExecScript(fakeBin, script); err != nil {
		t.Fatalf("write fakeBin: %v", err)
	}

	// Build the test binary as the supervisor executable.
	supBin := filepath.Join(dir, "sup")
	build := exec.Command("go", "build", "-o", supBin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}

	cmd := exec.Command(supBin, "--supervise-spanner", fakeBin, "--watch-stdin")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start supervisor: %v", err)
	}

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("read READY: %v", err)
	}
	if !strings.HasPrefix(line, "READY 43210 emulator-sha256-") {
		t.Fatalf("unexpected banner: %q", line)
	}

	// Close stdin (simulating parent SIGINT death) and verify supervisor exits and child is reaped.
	_ = stdin.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("supervisor exited with error: %v", err)
		}
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("supervisor did not exit after stdin EOF")
	}

	rawPid, err := exec.Command("cat", pidFile).Output()
	if err != nil {
		t.Fatalf("read pidFile: %v", err)
	}
	childPid, err := strconv.Atoi(strings.TrimSpace(string(rawPid)))
	if err != nil {
		t.Fatalf("parse child pid: %v", err)
	}
	// Signal 0 checks whether the process still exists; ESRCH proves it was reaped.
	if err := syscall.Kill(childPid, 0); err != syscall.ESRCH {
		_ = syscall.Kill(childPid, syscall.SIGKILL)
		t.Fatalf("child pid %d still alive after supervisor exit (kill err=%v)", childPid, err)
	}
}

func writeExecScript(path, content string) error {
	cmd := exec.Command("sh", "-c", "cat > \"$1\" && chmod +x \"$1\"", "--", path)
	cmd.Stdin = strings.NewReader(content)
	return cmd.Run()
}
