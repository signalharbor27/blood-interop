package main

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestPlanCoversRequiredHostsAndUniqueIDs(t *testing.T) {
	probes := Plan()
	if len(probes) < 35 {
		t.Fatalf("expected >= 35 probes, got %d", len(probes))
	}
	seenIDs := make(map[string]bool, len(probes))
	seenHosts := make(map[string]bool)
	for _, p := range probes {
		if p.ID == "" {
			t.Fatal("probe has empty ID")
		}
		if seenIDs[p.ID] {
			t.Fatalf("duplicate probe ID %q", p.ID)
		}
		seenIDs[p.ID] = true
		seenHosts[p.Host] = true
		for _, bad := range []string{"/tmp/", "/home/", "/srv/", "/usr/", "/var/", "0x"} {
			if strings.Contains(p.PassDetail, bad) {
				t.Fatalf("probe %q PassDetail leaks %q: %q", p.ID, bad, p.PassDetail)
			}
		}
		if p.Tracked != nil {
			if p.Tracked.Issue <= 0 || p.Tracked.Signature == "" || p.Tracked.GapDetail == "" {
				t.Fatalf("probe %q has incomplete TrackedGap: %+v", p.ID, p.Tracked)
			}
			if strings.Contains(p.Tracked.GapDetail, "0x") {
				t.Fatalf("probe %q GapDetail leaks hex address: %q", p.ID, p.Tracked.GapDetail)
			}
		}
	}
	for _, hd := range requiredHostDecls {
		if !seenHosts[hd.Name] {
			t.Fatalf("required host %q missing from Plan()", hd.Name)
		}
	}
	for _, id := range []string{"c/dlclose-joined-cdylib", "bun/worker-threads-lifecycle"} {
		if !seenIDs[id] {
			t.Fatalf("expected required probe %q in Plan()", id)
		}
	}
	for _, extra := range []string{"elf", "obs", "profiler"} {
		if !seenHosts[extra] {
			t.Fatalf("required category %q missing from Plan()", extra)
		}
	}
}

func TestClassifyAllOutcomesAndFailClosedZeroValue(t *testing.T) {
	mandatory := Probe{
		ID:         "c/zero-copy-slice",
		Ref:        "blood-c-abi",
		PassDetail: "verified",
	}
	tracked := Probe{
		ID:         "c/alloc-cleanup-static",
		Ref:        "anomalyco/blood#950",
		PassDetail: "cleanup verified",
		Tracked: &TrackedGap{
			Issue:     950,
			Signature: "trap_alloc_retained",
			GapDetail: "known leak",
		},
	}
	prof := Probe{
		ID:         "profiler/gperftools-cpu",
		Ref:        "gperftools-libprofiler",
		PassDetail: "profile ok",
	}

	// Zero-value Observation{} must fail closed as oracle-bug, NEVER pass.
	if got := Classify(mandatory, Observation{}, false); got.Outcome != "oracle-bug" {
		t.Fatalf("zero Observation must fail closed as oracle-bug, got %+v", got)
	}
	if got := Classify(mandatory, Observation{Kind: ObsSatisfied}, false); got.Outcome != "pass" || got.OracleRef != "blood-c-abi" {
		t.Fatalf("mandatory pass mismatch: %+v", got)
	}
	if got := Classify(mandatory, Observation{Kind: ObsMismatch, PrivateDetail: "bad sum"}, false); got.Outcome != "divergence" {
		t.Fatalf("mandatory mismatch should diverge: %+v", got)
	}
	if got := Classify(mandatory, Observation{Kind: ObsInvalid, PrivateDetail: "missing bin"}, false); got.Outcome != "oracle-bug" {
		t.Fatalf("invalid experiment should be oracle-bug: %+v", got)
	}
	if got := Classify(mandatory, Observation{Kind: ObsTrackedGap, Signature: "trap_alloc_retained"}, false); got.Outcome != "divergence" {
		t.Fatalf("mandatory probe must never waive tracked gap: %+v", got)
	}

	if got := Classify(tracked, Observation{Kind: ObsTrackedGap, Signature: "trap_alloc_retained"}, false); got.Outcome != "documented-non-goal" || got.OracleRef != "upstream-tracked: anomalyco/blood#950" {
		t.Fatalf("tracked gap exact signature mismatch: %+v", got)
	}
	if got := Classify(tracked, Observation{Kind: ObsTrackedGap, Signature: "wrong_sig", PrivateDetail: "partial"}, false); got.Outcome != "divergence" {
		t.Fatalf("wrong signature must diverge: %+v", got)
	}
	if got := Classify(tracked, Observation{Kind: ObsSatisfied}, false); got.Outcome != "pass" || got.OracleRef != "upstream-resolved: anomalyco/blood#950" {
		t.Fatalf("resolved tracked gap should surface upstream-resolved: %+v", got)
	}

	if got := Classify(prof, Observation{Kind: ObsProfilerAbsent}, false); got.Outcome != "documented-non-goal" || got.OracleRef != "optional-host-dep: libprofiler" {
		t.Fatalf("optional profiler skip mismatch: %+v", got)
	}
	if got := Classify(prof, Observation{Kind: ObsProfilerAbsent}, true); got.Outcome != "oracle-bug" {
		t.Fatalf("required profiler absent must be oracle-bug: %+v", got)
	}
}

func TestFNV1aAndIndependentOracleVectors(t *testing.T) {
	if got := goFNV1aHex(nil); got != "cbf29ce484222325" {
		t.Fatalf("empty fnv1a got %s", got)
	}
	if got := goFNV1aHex([]byte("abc")); got != "e71fa2190541574b" {
		t.Fatalf("abc fnv1a got %s", got)
	}
	if got := goFNV1aHex([]byte("foobar")); got != "85944171f73967e8" {
		t.Fatalf("foobar fnv1a got %s", got)
	}
	if got := expectedParChecksum([]byte{1, 2, 3, 4, 5, 6, 7, 8}); got != 0xce9766570c0beb95 {
		t.Fatalf("par checksum mismatch: %x", got)
	}
	if got := expectedThreadsXorHex(); got != "1fc0d997c1ef21d0" {
		t.Fatalf("threads xor mismatch: %s", got)
	}
}

func TestELFSymbolAndUnboundedTLSScanner(t *testing.T) {
	nmOut := "PyInit__nf_py T 0000000000001230 0000000000000020\n__bss_start B 0000000000004000\n"
	syms, err := parseNmDefinedGlobals(nmOut)
	if err != nil {
		t.Fatal(err)
	}
	extra, missing := checkExactSymbolSet(syms, []string{"PyInit__nf_py"})
	if len(extra) != 1 || extra[0] != "__bss_start" || len(missing) != 0 {
		t.Fatalf("expected extra __bss_start, got extra=%v missing=%v", extra, missing)
	}

	// Build a >300 KiB relocation stream with dynamic DTPOFF lines first and a forbidden GOTTPOFF past 300 KiB.
	var relocStream bytes.Buffer
	for i := 0; i < 4500; i++ {
		relocStream.WriteString("000000000010  000500000015 R_X86_64_DTPOFF32  0000000000000000 foo + 0\n")
	}
	if relocStream.Len() <= 300*1024 {
		t.Fatalf("expected stream > 300 KiB, got %d", relocStream.Len())
	}
	cleanHits, err := scanInitialExecTLSRelocsReader(bytes.NewReader(relocStream.Bytes()))
	if err != nil || len(cleanHits) != 0 {
		t.Fatalf("false positive on DTPOFF stream: hits=%v err=%v", cleanHits, err)
	}
	relocStream.WriteString("000000000020  000500000016 R_X86_64_GOTTPOFF  0000000000000000 bar - 4\n")
	badHits, err := scanInitialExecTLSRelocsReader(bytes.NewReader(relocStream.Bytes()))
	if err != nil || len(badHits) != 1 || badHits[0] != "R_X86_64_GOTTPOFF" {
		t.Fatalf("missed GOTTPOFF past 300 KiB: hits=%v err=%v", badHits, err)
	}
}

func TestCrashOfflineMetadataAndStructuredRecord(t *testing.T) {
	ranges := []symRange{
		{Name: "native_fixture_native_fixture.main", Start: 0x14200, End: 0x14600},
	}

	// Unrelated absolute PCs whose pairwise difference happens to land in 0x14300 MUST NOT resolve!
	unrelated := "blood trap: division_by_zero\nbacktrace:\n  #0 0x550000024300\n  #1 0x550000010000\n"
	if resolvesOfflineViaExplicitMetadata(unrelated, ranges, "native_fixture") {
		t.Fatal("pairwise difference between unrelated frame PCs must NOT count as offline symbolization")
	}

	// Explicit load base + frame PC MUST resolve.
	withBase := "blood trap: division_by_zero\nload base: 0x550000000000\nbacktrace:\n  #0 0x550000014300\n"
	if !resolvesOfflineViaExplicitMetadata(withBase, ranges, "native_fixture") {
		t.Fatal("expected explicit load base + frame PC to resolve")
	}

	// Explicit module-relative offset MUST resolve.
	withOffset := "blood trap: division_by_zero\nbacktrace:\n  #0 nf_obs_stripped+0x14300\n"
	if !resolvesOfflineViaExplicitMetadata(withOffset, ranges, "native_fixture") {
		t.Fatal("expected explicit module+0x offset to resolve")
	}

	// Unstructured Build-ID prose MUST NOT count as structured crash record (#12264).
	bid := "a4b004693bc17c20d178bae23fdffedfd93358a5"
	if hasStructuredCrashRecord("blood trap: division_by_zero build "+bid+"\n", bid) {
		t.Fatal("unstructured prose mentioning build id must NOT count as structured crash record")
	}
	// Structured JSON record with matching build_id + frames MUST pass.
	jsonRec := `{"trap":"division_by_zero","build_id":"` + bid + `","frames":["0x14300"]}` + "\n"
	if !hasStructuredCrashRecord(jsonRec, bid) {
		t.Fatal("expected structured JSON crash record to pass")
	}
}

func TestGperftoolsProfilePerSampleCountingAndPTLoad(t *testing.T) {
	var buf bytes.Buffer
	writeU64 := func(v uint64) {
		_ = binary.Write(&buf, binary.LittleEndian, v)
	}
	// Header: 0, 3, 0, period=10000, 0
	writeU64(0)
	writeU64(3)
	writeU64(0)
	writeU64(10000)
	writeU64(0)
	// Sample 1: count=30, depth=2, BOTH frames inside Blood (nf_spin + spin_work) -> MUST count as 30, NOT 60!
	// File offset for PT_LOAD is 0x1000 while Vaddr is 0x2000 (+0x1000 delta).
	// Runtime mapping: 0x555500001000-0x555500005000 file_off=0x1000
	// pc=0x555500001040 -> file_off=0x1040 -> PT_LOAD vaddr=0x2040 (spin_work)
	// pc=0x555500001240 -> file_off=0x1240 -> PT_LOAD vaddr=0x2240 (nf_spin)
	writeU64(30)
	writeU64(2)
	writeU64(0x555500001040)
	writeU64(0x555500001240)
	// Sample 2: count=70, depth=1, inside unrelated C main (vaddr=0x3020 -> file_off=0x2020 -> pc=0x555500002020)
	writeU64(70)
	writeU64(1)
	writeU64(0x555500002020)
	// Trailer: 0, 1, 0
	writeU64(0)
	writeU64(1)
	writeU64(0)
	buf.WriteString("555500001000-555500005000 r-xp 00001000 fd:01 12345 /tmp/c_host\n")

	parsed, err := parseGperftoolsCPUProfile(buf.Bytes())
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if parsed.TotalSamples != 100 {
		t.Fatalf("expected 100 total samples, got %d", parsed.TotalSamples)
	}
	idx := elfSymIndex{
		Loads: []loadSeg{
			{Off: 0x1000, Filesz: 0x4000, Vaddr: 0x2000},
		},
		Ranges: []symRange{
			{Name: "spin_work", Start: 0x2000, End: 0x2100},
			{Name: "nf_spin", Start: 0x2200, End: 0x2300},
			{Name: "main", Start: 0x3000, End: 0x3100},
		},
	}
	hits := attributeSamplesToPrefix(parsed, "/tmp/c_host", idx, "nf_spin", "spin_work")
	if hits != 30 {
		t.Fatalf("nested Blood frames must count once per sample (expected 30, got %d)", hits)
	}

	if _, err := parseGperftoolsCPUProfile([]byte("not a prof")); err == nil {
		t.Fatal("expected error on corrupt profile")
	}
}
