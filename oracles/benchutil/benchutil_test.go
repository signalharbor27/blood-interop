package benchutil

import (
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
