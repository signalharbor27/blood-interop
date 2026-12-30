package workerpool

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunBatchedIsolatesMidBatchWorkerCrash(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "worker.sh")
	body := `#!/bin/sh
while IFS= read -r line; do
    if [ "$line" = '"POISON"' ]; then
        exit 1
    fi
    printf '{"echo":%s}\n' "$line"
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	items := []string{"a", "b", "POISON", "c", "d", "e"}
	out, err := RunBatched(
		items,
		2,
		3,
		func() (*Worker, error) { return Spawn(script, nil) },
		func(s string) ([]byte, error) { return []byte(fmt.Sprintf("%q", s)), nil },
		func(s string, line []byte) CaseOut {
			want := fmt.Sprintf(`{"echo":%q}`, s)
			if strings.TrimSpace(string(line)) != want {
				return CaseOut{ID: s, Outcome: "divergence", Detail: "bad echo"}
			}
			return CaseOut{ID: s, Outcome: "pass", Detail: "ok"}
		},
		func(s string, cerr error) CaseOut {
			return CaseOut{ID: s, Outcome: "divergence", Detail: fmt.Sprintf("worker crashed: %v", cerr)}
		},
	)
	if err != nil {
		t.Fatalf("RunBatched: %v", err)
	}
	if len(out) != len(items) {
		t.Fatalf("got %d results, want %d", len(out), len(items))
	}
	for i, s := range items {
		if s == "POISON" {
			if out[i].Outcome != "divergence" {
				t.Fatalf("expected POISON to be isolated as divergence, got %+v", out[i])
			}
		} else if out[i].Outcome != "pass" {
			t.Fatalf("expected healthy sibling %q to pass after respawn, got %+v", s, out[i])
		}
	}
}
