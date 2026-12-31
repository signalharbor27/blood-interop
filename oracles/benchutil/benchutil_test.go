package benchutil

import (
	"strings"
	"testing"
)

func TestFnv1a64PublishedVectors(t *testing.T) {
	if got := Fnv1a64Update(Fnv1aOffset, nil); got != 0xcbf29ce484222325 {
		t.Fatalf("empty FNV-1a mismatch: got 0x%x", got)
	}
	if got := Fnv1a64Update(Fnv1aOffset, []byte("a")); got != 0xaf63dc4c8601ec8c {
		t.Fatalf("'a' FNV-1a mismatch: got 0x%x", got)
	}
	if got := Fnv1a64Update(Fnv1aOffset, []byte("foobar")); got != 0x85944171f73967e8 {
		t.Fatalf("'foobar' FNV-1a mismatch: got 0x%x", got)
	}
}

func TestReadVmHWMKiBPositiveOnLinux(t *testing.T) {
	if got := ReadVmHWMKiB(); got == 0 {
		t.Fatalf("expected non-zero VmHWM KiB on Linux")
	}
}

func TestRunTimedRejectsWarmupChecksumDrift(t *testing.T) {
	var calls int
	_, err := RunTimed("drift-warmup", "test-engine", "Go", 32, "drift test", 3, func() (uint64, uint64, error) {
		calls++
		if calls == 1 {
			return 32, 0x1111, nil
		}
		return 32, 0x2222, nil
	})
	if err == nil {
		t.Fatalf("expected checksum drift error during warmup, got nil")
	}
	if !strings.Contains(err.Error(), "checksum drift") {
		t.Fatalf("expected checksum drift error, got: %v", err)
	}
}

func TestRunTimedRejectsSampleChecksumDrift(t *testing.T) {
	var calls int
	_, err := runTimed("drift-sample", "test-engine", "Go", 32, "drift test", 2, 0, 0, 3, func() (uint64, uint64, error) {
		calls++
		if calls <= 3 {
			return 32, 0x1111, nil
		}
		return 32, 0x3333, nil
	})
	if err == nil {
		t.Fatalf("expected checksum drift error during timed sample, got nil")
	}
	if !strings.Contains(err.Error(), "checksum drift") {
		t.Fatalf("expected checksum drift error, got: %v", err)
	}
}

func TestRunTimedStableChecksumSucceeds(t *testing.T) {
	row, err := runTimed("stable", "test-engine", "Go", 64, "stable test", 2, 0, 0, 3, func() (uint64, uint64, error) {
		return 48, 0xabcdef, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if row.Checksum != 0xabcdef || row.OutputBytes != 48 || row.Samples != 3 {
		t.Fatalf("unexpected row: %+v", row)
	}
}
