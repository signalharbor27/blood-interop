package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
)

type cmdResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Signal   syscall.Signal
	TimedOut bool
	Canceled bool
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	rem := l.max - l.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			l.buf.Write(p)
		} else {
			l.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

// runBounded executes a child in its own process group (Setpgid: true) from a locked OS thread
// with Linux Pdeathsig=SIGKILL, killing the entire process group on timeout, cancellation, or exit
// so forked descendants (such as CPython os.fork() children) cannot survive the host call.
func runBounded(parentCtx context.Context, timeout time.Duration, env []string, dir string, argv ...string) (cmdResult, error) {
	if len(argv) == 0 {
		return cmdResult{}, errors.New("empty command argv")
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	type outcome struct {
		res cmdResult
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Dir = dir
		if len(env) > 0 {
			cmd.Env = env
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Setpgid:   true,
			Pdeathsig: syscall.SIGKILL,
		}
		cmd.Cancel = func() error {
			if cmd.Process != nil && cmd.Process.Pid > 0 {
				return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			return nil
		}
		cmd.WaitDelay = 2 * time.Second

		stdout := &limitedBuffer{max: 256 * 1024}
		stderr := &limitedBuffer{max: 256 * 1024}
		cmd.Stdout = stdout
		cmd.Stderr = stderr

		err := cmd.Run()
		if cmd.Process != nil && cmd.Process.Pid > 0 {
			// Reap any lingering descendant still in the child's process group.
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		res := cmdResult{
			Stdout:   stdout.buf.String(),
			Stderr:   stderr.buf.String(),
			TimedOut: ctx.Err() == context.DeadlineExceeded,
			Canceled: parentCtx.Err() != nil,
		}
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
					if ws.Signaled() {
						res.Signal = ws.Signal()
						res.ExitCode = 128 + int(ws.Signal())
					} else {
						res.ExitCode = ws.ExitStatus()
					}
				} else {
					res.ExitCode = exitErr.ExitCode()
				}
				ch <- outcome{res: res, err: nil}
				return
			}
			ch <- outcome{res: res, err: fmt.Errorf("exec %s: %w", argv[0], err)}
			return
		}
		ch <- outcome{res: res, err: nil}
	}()

	out := <-ch
	return out.res, out.err
}

// streamCommandLines streams stdout line-by-line without truncation (needed for multi-MB
// `readelf -r -W` archive dumps and DWARF line tables) with process-group reaping.
func streamCommandLines(parentCtx context.Context, timeout time.Duration, onLine func(string), argv ...string) error {
	if len(argv) == 0 {
		return errors.New("empty command argv")
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	ch := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Setpgid:   true,
			Pdeathsig: syscall.SIGKILL,
		}
		cmd.Cancel = func() error {
			if cmd.Process != nil && cmd.Process.Pid > 0 {
				return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			return nil
		}
		cmd.WaitDelay = 2 * time.Second

		pipe, err := cmd.StdoutPipe()
		if err != nil {
			ch <- err
			return
		}
		stderr := &limitedBuffer{max: 32 * 1024}
		cmd.Stderr = stderr

		if err := cmd.Start(); err != nil {
			ch <- fmt.Errorf("start %s: %w", argv[0], err)
			return
		}
		scanner := bufio.NewScanner(pipe)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			onLine(scanner.Text())
		}
		scanErr := scanner.Err()
		waitErr := cmd.Wait()
		if cmd.Process != nil && cmd.Process.Pid > 0 {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		if scanErr != nil {
			ch <- fmt.Errorf("scan %s: %w", argv[0], scanErr)
			return
		}
		if waitErr != nil {
			ch <- fmt.Errorf("wait %s: %w (%s)", argv[0], waitErr, strings.TrimSpace(stderr.buf.String()))
			return
		}
		ch <- nil
	}()

	return <-ch
}

func lastNonEmptyLine(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" {
			return line
		}
	}
	return ""
}
