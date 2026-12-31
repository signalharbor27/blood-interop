package main

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type ObsKind int

const (
	// Zero value fails closed as an invalid experiment (never silent pass).
	ObsInvalid ObsKind = iota
	ObsSatisfied
	ObsTrackedGap
	ObsMismatch
	ObsProfilerAbsent
)

type Observation struct {
	Kind          ObsKind
	Signature     string
	PrivateDetail string
}

type TrackedGap struct {
	Issue     int
	Signature string
	GapDetail string
}

type Probe struct {
	ID         string
	Host       string
	Ref        string
	PassDetail string
	Tracked    *TrackedGap
	Run        func(ctx context.Context, kit KitPaths) Observation
}

type caseOut struct {
	ID        string `json:"id"`
	Outcome   string `json:"outcome"`
	Detail    string `json:"detail"`
	OracleRef string `json:"oracle_ref"`
}

type payloadOut struct {
	OracleVersion string    `json:"oracle_version"`
	Cases         []caseOut `json:"cases"`
}

func Classify(p Probe, obs Observation, requireProfiler bool) caseOut {
	switch obs.Kind {
	case ObsSatisfied:
		ref := p.Ref
		if p.Tracked != nil {
			ref = fmt.Sprintf("upstream-resolved: anomalyco/blood#%d", p.Tracked.Issue)
		}
		return caseOut{
			ID:        p.ID,
			Outcome:   "pass",
			Detail:    p.PassDetail,
			OracleRef: ref,
		}
	case ObsTrackedGap:
		if p.Tracked != nil && obs.Signature == p.Tracked.Signature {
			return caseOut{
				ID:        p.ID,
				Outcome:   "documented-non-goal",
				Detail:    p.Tracked.GapDetail,
				OracleRef: fmt.Sprintf("upstream-tracked: anomalyco/blood#%d", p.Tracked.Issue),
			}
		}
		return caseOut{
			ID:        p.ID,
			Outcome:   "divergence",
			Detail:    fmt.Sprintf("unmatched tracked gap (%s): %s", obs.Signature, obs.PrivateDetail),
			OracleRef: p.Ref,
		}
	case ObsProfilerAbsent:
		if requireProfiler {
			return caseOut{
				ID:        p.ID,
				Outcome:   "oracle-bug",
				Detail:    "required gperftools libprofiler is not installed (NATIVE_REQUIRE_PROFILER=1)",
				OracleRef: p.Ref,
			}
		}
		return caseOut{
			ID:        p.ID,
			Outcome:   "documented-non-goal",
			Detail:    "optional local gperftools libprofiler not installed",
			OracleRef: "optional-host-dep: libprofiler",
		}
	case ObsInvalid:
		detail := obs.PrivateDetail
		if detail == "" {
			detail = "uninitialized or invalid probe observation"
		}
		return caseOut{
			ID:        p.ID,
			Outcome:   "oracle-bug",
			Detail:    detail,
			OracleRef: p.Ref,
		}
	default:
		return caseOut{
			ID:        p.ID,
			Outcome:   "divergence",
			Detail:    obs.PrivateDetail,
			OracleRef: p.Ref,
		}
	}
}

func goFNV1a64(b []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}

func goFNV1aHex(b []byte) string {
	return strconv.FormatUint(goFNV1a64(b), 16)
}

func expectedParChecksum(data []byte) uint64 {
	mix := func(idx uint64) uint64 {
		h := uint64(0xcbf29ce484222325) ^ (idx * 0x9e3779b97f4a7c15)
		for i := idx; i < uint64(len(data)); i += 2 {
			h = (h ^ uint64(data[i])) * 0x100000001b3
		}
		return h
	}
	return mix(0) ^ (mix(1) * 0x9e3779b97f4a7c15)
}

func expectedThreadsXorHex() string {
	var total uint64
	for tid := 0; tid < 8; tid++ {
		buf := make([]byte, 8)
		for i := 0; i < 8; i++ {
			buf[i] = byte(tid*17 + i)
		}
		total ^= goFNV1a64(buf)
	}
	return strconv.FormatUint(total, 16)
}

func expectedSpinChecksum(rounds uint64) uint64 {
	buf := make([]byte, 2048)
	for i := range buf {
		buf[i] = byte((i*13 + 5) & 0xff)
	}
	var acc uint64 = 0xcbf29ce484222325
	for r := uint64(0); r < rounds; r++ {
		for _, b := range buf {
			acc = (acc ^ uint64(b) ^ r) * 0x100000001b3
			acc ^= acc >> 33
		}
	}
	return acc
}

func xorCopy(in []byte, key byte) []byte {
	out := make([]byte, len(in))
	for i, b := range in {
		out[i] = b ^ key
	}
	return out
}

func parseJSONLine(stdout string, dst any) error {
	line := lastNonEmptyLine(stdout)
	if line == "" {
		return fmt.Errorf("empty stdout")
	}
	return json.Unmarshal([]byte(line), dst)
}

func runCHostJSON(ctx context.Context, kit KitPaths, dst any, args ...string) (cmdResult, error) {
	argv := append([]string{kit.CHost}, args...)
	res, err := runBounded(ctx, 15*time.Second, nil, kit.Dir, argv...)
	if err != nil {
		return res, err
	}
	if res.TimedOut {
		return res, fmt.Errorf("c_host timed out")
	}
	if res.ExitCode != 0 {
		return res, fmt.Errorf("c_host exited %d (sig=%v): %s", res.ExitCode, res.Signal, strings.TrimSpace(res.Stderr))
	}
	if err := parseJSONLine(res.Stdout, dst); err != nil {
		return res, fmt.Errorf("c_host invalid JSON: %w", err)
	}
	return res, nil
}

// Plan returns the complete, ordered probe matrix covering C, CPython, Node, Bun, ELF hygiene,
// Day-2 observability, and gperftools CPU profiling.
func Plan() []Probe {
	var probes []Probe

	// --- C host probes ---
	probes = append(probes,
		Probe{
			ID:         "c/zero-copy-slice",
			Host:       "c",
			Ref:        "blood-c-abi",
			PassDetail: "C zero-copy slice read, offset subview, in-place XOR, and guard bytes verified",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				var out struct {
					EmptyNull string `json:"empty_null"`
					EmptyPtr  string `json:"empty_ptr"`
					NulSum    string `json:"nul_sum"`
					OffsetSum string `json:"offset_sum"`
					XorRet    string `json:"xor_ret"`
					AfterSum  string `json:"after_sum"`
					GuardsOK  int    `json:"guards_ok"`
					InplaceOK int    `json:"inplace_ok"`
					InvOK     int    `json:"inv_ok"`
					CodesOK   int    `json:"codes_ok"`
				}
				if _, err := runCHostJSON(ctx, kit, &out, "zero-copy"); err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
				}
				wantEmpty := goFNV1aHex(nil)
				wantNul := goFNV1aHex([]byte{'a', 0x00, 'b', 0x00, 'c', 0xff})
				payload := []byte{0x10, 0x21, 0x32, 0x43, 0x54, 0x65, 0x76, 0x87}
				wantOffset := goFNV1aHex(payload)
				wantXor := goFNV1aHex(xorCopy(payload, 0x5a))
				if out.EmptyNull != wantEmpty || out.EmptyPtr != wantEmpty ||
					out.NulSum != wantNul || out.OffsetSum != wantOffset ||
					out.XorRet != wantXor || out.AfterSum != wantXor ||
					out.GuardsOK != 1 || out.InplaceOK != 1 || out.InvOK != 1 || out.CodesOK != 1 {
					return Observation{
						Kind:          ObsMismatch,
						PrivateDetail: fmt.Sprintf("c zero-copy mismatch: got=%+v want_offset=%s want_xor=%s", out, wantOffset, wantXor),
					}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
		Probe{
			ID:         "c/trap-recovery",
			Host:       "c",
			Ref:        "blood-c-abi",
			PassDetail: "C trap detection, alias/NULL/bounds refusal, embedded PoolTasks containment, and thread trap reset verified",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				var out struct {
					OkRC           int    `json:"ok_rc"`
					OkCode         int    `json:"ok_code"`
					ShortCode      int    `json:"short_code"`
					ShortUntouched int    `json:"short_untouched"`
					AliasCode      int    `json:"alias_code"`
					AliasUntouched int    `json:"alias_untouched"`
					NullCode       int    `json:"null_code"`
					DivCode        int    `json:"div_code"`
					DivMsg         int    `json:"div_msg"`
					RecRC          int64  `json:"rec_rc"`
					RecCode        int    `json:"rec_code"`
					ParOkHex       string `json:"par_ok_hex"`
					ParOkCode      int    `json:"par_ok_code"`
					ParTrapCode    int    `json:"par_trap_code"`
					PostParRC      int64  `json:"post_par_rc"`
					PostParCode    int    `json:"post_par_code"`
				}
				if _, err := runCHostJSON(ctx, kit, &out, "traps"); err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
				}
				wantParHex := strconv.FormatUint(expectedParChecksum([]byte{1, 2, 3, 4, 5, 6, 7, 8}), 16)
				if out.OkRC != 0 || out.OkCode != 0 ||
					out.ShortCode == 0 || out.ShortUntouched != 1 ||
					out.AliasCode == 0 || out.AliasUntouched != 1 ||
					out.NullCode == 0 || out.DivCode != 2 || out.DivMsg != 1 ||
					out.RecRC != 12 || out.RecCode != 0 ||
					out.ParOkHex != wantParHex || out.ParOkCode != 0 ||
					out.ParTrapCode == 0 || out.PostParRC != 7 || out.PostParCode != 0 {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("trap recovery mismatch: got=%+v want_par=%s", out, wantParHex)}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
		Probe{
			ID:         "c/trap-zero-sentinel",
			Host:       "c",
			Ref:        "anomalyco/blood#7593",
			PassDetail: "Trapped C-ABI status export returns distinct nonzero sentinel without colliding with valid 0",
			Tracked: &TrackedGap{
				Issue:     7593,
				Signature: "zero_sentinel_collision",
				GapDetail: "Trapped C-ABI status export still returns 0 sentinel; callers must check blood_last_trap_code()",
			},
			Run: func(ctx context.Context, kit KitPaths) Observation {
				var out struct {
					OkRC           int `json:"ok_rc"`
					OkCode         int `json:"ok_code"`
					ShortRC        int `json:"short_rc"`
					ShortCode      int `json:"short_code"`
					ShortUntouched int `json:"short_untouched"`
				}
				if _, err := runCHostJSON(ctx, kit, &out, "traps"); err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
				}
				if out.OkRC != 0 || out.OkCode != 0 || out.ShortCode == 0 || out.ShortUntouched != 1 {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("trap status control failed: %+v", out)}
				}
				if out.ShortRC != 0 {
					return Observation{Kind: ObsSatisfied}
				}
				return Observation{Kind: ObsTrackedGap, Signature: "zero_sentinel_collision"}
			},
		},
		Probe{
			ID:         "c/multithread-contention",
			Host:       "c",
			Ref:        "blood-c-abi",
			PassDetail: "8 pthreads barrier-interleaving clean and trapping calls preserve thread-local trap state and exact digests",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				var out struct {
					Threads int    `json:"threads"`
					Errors  int    `json:"errors"`
					XorSum  string `json:"xor_sum"`
				}
				if _, err := runCHostJSON(ctx, kit, &out, "threads"); err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
				}
				wantXor := expectedThreadsXorHex()
				if out.Threads != 8 || out.Errors != 0 || out.XorSum != wantXor {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("multithread mismatch: got=%+v want_xor=%s", out, wantXor)}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
		Probe{
			ID:         "c/fork-after-init",
			Host:       "c",
			Ref:        "posix-fork",
			PassDetail: "fork() after Blood runtime and PoolTasks init executes cleanly in child and parent",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				var out struct {
					Pre       string `json:"pre"`
					ChildSum  string `json:"child_sum"`
					ChildXor  string `json:"child_xor"`
					ChildCode uint64 `json:"child_code"`
					ChildRead int    `json:"child_read"`
					ChildOK   int    `json:"child_ok"`
					Post      string `json:"post"`
					PostCode  int    `json:"post_code"`
				}
				if _, err := runCHostJSON(ctx, kit, &out, "fork"); err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
				}
				msg := []byte("forktest")
				wantSum := goFNV1aHex(msg)
				wantXor := goFNV1aHex(xorCopy(msg, 0x3c))
				if out.Pre != wantSum || out.ChildSum != wantSum || out.ChildXor != wantXor ||
					out.ChildCode != 0 || out.ChildRead != 24 || out.ChildOK != 1 ||
					out.Post != wantSum || out.PostCode != 0 {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("c fork mismatch: %+v", out)}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
		allocLeakProbe("c/alloc-cleanup-static", "static"),
		allocLeakProbe("c/alloc-cleanup-cdylib", "cdylib"),
		dlcloseJoinedProbe("c/dlclose-joined-plugin", "plugin"),
		dlcloseJoinedProbe("c/dlclose-joined-cdylib", "cdylib"),
		Probe{
			ID:         "c/dlclose-retained-plugin",
			Host:       "c",
			Ref:        "blood-c-abi",
			PassDetail: "Nodelete-retained staticlib plugin safely survives dlclose before allocating worker exits",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				var out struct {
					DlcloseOK    int `json:"dlclose_ok"`
					WorkerExited int `json:"worker_exited"`
				}
				if _, err := runCHostJSON(ctx, kit, &out, "dlclose-live-thread", kit.CPlugin, "plugin"); err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
				}
				if out.DlcloseOK != 1 || out.WorkerExited != 1 {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("retained dlclose mismatch: %+v", out)}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
		dlcloseLiveThreadProbe("c/dlclose-live-thread-plugin", "plugin"),
		dlcloseLiveThreadProbe("c/dlclose-live-thread-cdylib", "cdylib"),
		Probe{
			ID:         "c/openssl-sqlite-coexist",
			Host:       "c",
			Ref:        "elf-symbol-hygiene",
			PassDetail: "RTLD_GLOBAL libssl and libsqlite3 remain intact before and after loading version-scripted Blood plugin",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				var out struct {
					LibsFound int    `json:"libs_found"`
					VerMatch  int    `json:"ver_match"`
					Checksum  string `json:"checksum"`
					TrapCode  int    `json:"trap_code"`
					OkCode    int    `json:"ok_code"`
					OkVal     int64  `json:"ok_val"`
				}
				if _, err := runCHostJSON(ctx, kit, &out, "coexist", kit.CPlugin); err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
				}
				if out.LibsFound != 1 {
					return Observation{Kind: ObsInvalid, PrivateDetail: "system libssl or libsqlite3 runtime missing"}
				}
				want := goFNV1aHex([]byte("foobar"))
				if out.VerMatch != 1 || out.Checksum != want || out.TrapCode != 2 || out.OkCode != 0 || out.OkVal != 6 {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("coexist mismatch: %+v", out)}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
	)

	// --- CPython host probes (inline python3 -I -B -c; zero .py files in repo) ---
	probes = append(probes,
		Probe{
			ID:         "cpython/pybuffer-zero-copy",
			Host:       "cpython",
			Ref:        "cpython-buffer-protocol",
			PassDetail: "CPython bytes, bytearray, offset memoryview zero-copy read/in-place XOR, read-only bytearray guard, BufferError on stride, and PyBuffer_Release verified",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				script := `import json, sys; sys.path.insert(0, sys.argv[1]); import _nf_py
empty = format(_nf_py.checksum(b""), "x")
b = bytes([0x10, 0x21, 0x32, 0x43, 0x54, 0x65, 0x76, 0x87])
ba = bytearray([0xaa, 0xbb]) + bytearray(b) + bytearray([0xcc, 0xdd])
mv = memoryview(ba)[2:10]
pre = format(_nf_py.checksum(mv), "x")
ro_ba = memoryview(bytearray(b)).toreadonly()
ro_sum = format(_nf_py.checksum(ro_ba), "x")
ro_gil_rejected = 0
try:
    _nf_py.gil_rendezvous(ro_ba)
except BufferError:
    ro_gil_rejected = 1
ro_ba.release()
xret = format(_nf_py.xor_inplace(mv, 0x5a), "x")
post = format(_nf_py.checksum(mv), "x")
mv.release()
ba.append(0xee)
strided_err = 0
try:
    _nf_py.checksum(memoryview(b)[::2])
except (BufferError, ValueError, TypeError):
    strided_err = 1
guards = 1 if (ba[0] == 0xaa and ba[1] == 0xbb and ba[10] == 0xcc and ba[11] == 0xdd and ba[12] == 0xee) else 0
print(json.dumps({"empty": empty, "pre": pre, "ro_sum": ro_sum, "ro_gil_rejected": ro_gil_rejected, "xor_ret": xret, "post": post, "guards": guards, "strided_err": strided_err}))`
				return runPythonProbe(ctx, kit, script, func(raw string) Observation {
					var out struct {
						Empty         string `json:"empty"`
						Pre           string `json:"pre"`
						RoSum         string `json:"ro_sum"`
						RoGilRejected int    `json:"ro_gil_rejected"`
						XorRet        string `json:"xor_ret"`
						Post          string `json:"post"`
						Guards        int    `json:"guards"`
						StridedErr    int    `json:"strided_err"`
					}
					if err := parseJSONLine(raw, &out); err != nil {
						return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
					}
					payload := []byte{0x10, 0x21, 0x32, 0x43, 0x54, 0x65, 0x76, 0x87}
					wantPre := goFNV1aHex(payload)
					wantXor := goFNV1aHex(xorCopy(payload, 0x5a))
					if out.Empty != goFNV1aHex(nil) || out.Pre != wantPre || out.RoSum != wantPre ||
						out.RoGilRejected != 1 || out.XorRet != wantXor ||
						out.Post != wantXor || out.Guards != 1 || out.StridedErr != 1 {
						return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("cpython pybuffer mismatch: %+v", out)}
					}
					return Observation{Kind: ObsSatisfied}
				})
			},
		},
		Probe{
			ID:         "cpython/gil-release-threads",
			Host:       "cpython",
			Ref:        "cpython-gil-release",
			PassDetail: "CPython two-thread native GIL rendezvous and 6-thread concurrent Blood calls verified",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				script := `import json, sys, threading; sys.path.insert(0, sys.argv[1]); import _nf_py
data = b"gil-release-test-payload"
rdv_res = [None, None]
errs = []
def rdv(idx):
    try:
        rdv_res[idx] = format(_nf_py.gil_rendezvous(data), "x")
    except Exception as e:
        errs.append(str(e))
t1 = threading.Thread(target=rdv, args=(0,))
t2 = threading.Thread(target=rdv, args=(1,))
t1.start(); t2.start(); t1.join(); t2.join()
worker_hashes = [None] * 6
def work(idx):
    try:
        h = 0
        for _ in range(50):
            h = _nf_py.checksum(data)
        worker_hashes[idx] = format(h, "x")
    except Exception as e:
        errs.append(str(e))
ts = [threading.Thread(target=work, args=(i,)) for i in range(6)]
for t in ts: t.start()
for t in ts: t.join()
print(json.dumps({"errs": len(errs), "rdv0": rdv_res[0], "rdv1": rdv_res[1], "workers_ok": 1 if all(x == rdv_res[0] for x in worker_hashes) else 0}))`
				return runPythonProbe(ctx, kit, script, func(raw string) Observation {
					var out struct {
						Errs      int    `json:"errs"`
						Rdv0      string `json:"rdv0"`
						Rdv1      string `json:"rdv1"`
						WorkersOK int    `json:"workers_ok"`
					}
					if err := parseJSONLine(raw, &out); err != nil {
						return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
					}
					want := goFNV1aHex([]byte("gil-release-test-payload"))
					if out.Errs != 0 || out.Rdv0 != want || out.Rdv1 != want || out.WorkersOK != 1 {
						return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("cpython gil threads mismatch: %+v", out)}
					}
					return Observation{Kind: ObsSatisfied}
				})
			},
		},
		Probe{
			ID:         "cpython/os-fork-after-init",
			Host:       "cpython",
			Ref:        "cpython-os-fork",
			PassDetail: "CPython os.fork() after module init runs Blood extension cleanly in child and parent",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				script := `import json, os, signal, sys; sys.path.insert(0, sys.argv[1]); import _nf_py
msg = b"pyforktest"
pre = format(_nf_py.checksum(msg), "x")
rfd, wfd = os.pipe()
pid = os.fork()
if pid == 0:
    signal.alarm(5)
    os.close(rfd)
    c = format(_nf_py.checksum(msg), "x")
    os.write(wfd, c.encode("ascii"))
    os.close(wfd)
    os._exit(0)
os.close(wfd)
child_hex = os.read(rfd, 64).decode("ascii")
os.close(rfd)
_, st = os.waitpid(pid, 0)
post = format(_nf_py.checksum(msg), "x")
print(json.dumps({"pre": pre, "child": child_hex, "post": post, "child_ok": 1 if (os.WIFEXITED(st) and os.WEXITSTATUS(st) == 0) else 0}))`
				return runPythonProbe(ctx, kit, script, func(raw string) Observation {
					var out struct {
						Pre     string `json:"pre"`
						Child   string `json:"child"`
						Post    string `json:"post"`
						ChildOK int    `json:"child_ok"`
					}
					if err := parseJSONLine(raw, &out); err != nil {
						return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
					}
					want := goFNV1aHex([]byte("pyforktest"))
					if out.Pre != want || out.Child != want || out.Post != want || out.ChildOK != 1 {
						return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("cpython fork mismatch: %+v", out)}
					}
					return Observation{Kind: ObsSatisfied}
				})
			},
		},
		Probe{
			ID:         "cpython/trap-recovery",
			Host:       "cpython",
			Ref:        "cpython-c-api",
			PassDetail: "CPython extension maps Blood trap to RuntimeError and recovers cleanly on subsequent call",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				script := `import json, sys; sys.path.insert(0, sys.argv[1]); import _nf_py
raised = 0
try:
    _nf_py.div(100, 0)
except RuntimeError:
    raised = 1
rec = _nf_py.div(84, 7)
print(json.dumps({"raised": raised, "rec": rec}))`
				return runPythonProbe(ctx, kit, script, func(raw string) Observation {
					var out struct {
						Raised int   `json:"raised"`
						Rec    int64 `json:"rec"`
					}
					if err := parseJSONLine(raw, &out); err != nil {
						return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
					}
					if out.Raised != 1 || out.Rec != 12 {
						return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("cpython trap recovery mismatch: %+v", out)}
					}
					return Observation{Kind: ObsSatisfied}
				})
			},
		},
		Probe{
			ID:         "cpython/openssl-sqlite-coexist",
			Host:       "cpython",
			Ref:        "elf-symbol-hygiene",
			PassDetail: "CPython hashlib (OpenSSL) and sqlite3 work identically before and after RTLD_GLOBAL extension import",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				script := `import hashlib, json, os, sqlite3, sys
h1 = hashlib.sha256(b"blood-interop").hexdigest()
c1 = sqlite3.connect(":memory:").execute("select 40 + 2").fetchone()[0]
old_flags = sys.getdlopenflags()
sys.setdlopenflags(old_flags | os.RTLD_GLOBAL)
sys.path.insert(0, sys.argv[1])
import _nf_py
sys.setdlopenflags(old_flags)
nf = format(_nf_py.checksum(b"foobar"), "x")
h2 = hashlib.sha256(b"blood-interop").hexdigest()
c2 = sqlite3.connect(":memory:").execute("select 40 + 2").fetchone()[0]
print(json.dumps({"sha_eq": 1 if (h1 == h2 and len(h1) == 64) else 0, "sql_ok": 1 if (c1 == 42 and c2 == 42) else 0, "nf": nf}))`
				return runPythonProbe(ctx, kit, script, func(raw string) Observation {
					var out struct {
						ShaEq int    `json:"sha_eq"`
						SqlOK int    `json:"sql_ok"`
						NF    string `json:"nf"`
					}
					if err := parseJSONLine(raw, &out); err != nil {
						return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
					}
					if out.ShaEq != 1 || out.SqlOK != 1 || out.NF != goFNV1aHex([]byte("foobar")) {
						return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("cpython coexist mismatch: %+v", out)}
					}
					return Observation{Kind: ObsSatisfied}
				})
			},
		},
	)

	// --- Node.js & Bun N-API probes (derived from the shared N-API addon) ---
	for _, rt := range []struct {
		host string
		ref  string
	}{
		{host: "node", ref: "node-api-v8"},
		{host: "bun", ref: "bun-node-api-v8"},
	} {
		rt := rt
		probes = append(probes,
			Probe{
				ID:         rt.host + "/napi-sync-view",
				Host:       rt.host,
				Ref:        rt.ref,
				PassDetail: fmt.Sprintf("%s N-API Buffer/Uint8Array offset view, in-place XOR, guard bytes, and type check verified", rt.host),
				Run: func(ctx context.Context, kit KitPaths) Observation {
					return runJSProbe(ctx, kit, rt.host, "sync-view", func(raw string) Observation {
						var out struct {
							Empty        string `json:"empty"`
							Pre          string `json:"pre"`
							XorRet       string `json:"xor_ret"`
							Post         string `json:"post"`
							GuardsOK     int    `json:"guards_ok"`
							TypeRejected int    `json:"type_rejected"`
						}
						if err := parseJSONLine(raw, &out); err != nil {
							return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
						}
						payload := []byte{0x10, 0x21, 0x32, 0x43, 0x54, 0x65, 0x76, 0x87}
						wantPre := goFNV1aHex(payload)
						wantXor := goFNV1aHex(xorCopy(payload, 0x5a))
						if out.Empty != goFNV1aHex(nil) || out.Pre != wantPre || out.XorRet != wantXor ||
							out.Post != wantXor || out.GuardsOK != 1 || out.TypeRejected != 1 {
							return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("%s sync-view mismatch: %+v", rt.host, out)}
						}
						return Observation{Kind: ObsSatisfied}
					})
				},
			},
			Probe{
				ID:         rt.host + "/napi-async-copy",
				Host:       rt.host,
				Ref:        rt.ref,
				PassDetail: fmt.Sprintf("%s N-API async work snapshots bytes before JS mutation across 16 concurrent calls", rt.host),
				Run: func(ctx context.Context, kit KitPaths) Observation {
					return runJSProbe(ctx, kit, rt.host, "async-copy", func(raw string) Observation {
						var out struct {
							Count   int    `json:"count"`
							AllSame int    `json:"all_same"`
							First   string `json:"first"`
						}
						if err := parseJSONLine(raw, &out); err != nil {
							return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
						}
						want := goFNV1aHex([]byte("0123456789abcdef0123456789abcdef"))
						if out.Count != 16 || out.AllSame != 1 || out.First != want {
							return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("%s async-copy mismatch: %+v want=%s", rt.host, out, want)}
						}
						return Observation{Kind: ObsSatisfied}
					})
				},
			},
			Probe{
				ID:         rt.host + "/napi-trap-recovery",
				Host:       rt.host,
				Ref:        rt.ref,
				PassDetail: fmt.Sprintf("%s N-API maps Blood trap to JS Error and recovers on next call", rt.host),
				Run: func(ctx context.Context, kit KitPaths) Observation {
					return runJSProbe(ctx, kit, rt.host, "traps", func(raw string) Observation {
						var out struct {
							Threw int   `json:"threw"`
							Rec   int64 `json:"rec"`
						}
						if err := parseJSONLine(raw, &out); err != nil {
							return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
						}
						if out.Threw != 1 || out.Rec != 12 {
							return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("%s traps mismatch: %+v", rt.host, out)}
						}
						return Observation{Kind: ObsSatisfied}
					})
				},
			},
			Probe{
				ID:         rt.host + "/worker-threads-lifecycle",
				Host:       rt.host,
				Ref:        rt.ref,
				PassDetail: fmt.Sprintf("%s repeated worker_threads load, call, trap, recover, and exit lifecycle verified", rt.host),
				Run: func(ctx context.Context, kit KitPaths) Observation {
					return runJSProbe(ctx, kit, rt.host, "workers", func(raw string) Observation {
						var out struct {
							Rounds  int    `json:"rounds"`
							OkCount int    `json:"ok_count"`
							Hash    string `json:"hash"`
						}
						if err := parseJSONLine(raw, &out); err != nil {
							return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
						}
						if out.Rounds != 6 || out.OkCount != 6 || out.Hash != goFNV1aHex([]byte("foobar")) {
							return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("%s workers mismatch: %+v", rt.host, out)}
						}
						return Observation{Kind: ObsSatisfied}
					})
				},
			},
		)
	}

	// --- ELF & ABI hygiene probes (derived from requiredHostDecls) ---
	probes = append(probes,
		Probe{
			ID:         "elf/symbol-visibility",
			Host:       "elf",
			Ref:        "elf-symbol-hygiene",
			PassDetail: "Version-scripted C plugin, CPython extension, N-API addon, and --rt-prefix archive export only allowlisted symbols",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				checked := make(map[string]bool)
				for _, hd := range requiredHostDecls {
					if checked[hd.ArtifactRel] {
						continue
					}
					checked[hd.ArtifactRel] = true
					p := filepath.Join(kit.Dir, hd.ArtifactRel)
					extra, missing, err := inspectDynamicExports(ctx, p, hd.Exports)
					if err != nil {
						return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
					}
					if len(extra) > 0 || len(missing) > 0 {
						return Observation{
							Kind:          ObsMismatch,
							PrivateDetail: fmt.Sprintf("%s symbol set drift: extra=%v missing=%v", hd.ArtifactRel, extra, missing),
						}
					}
				}
				// Verify --rt-prefix hostrt archive defines hostrt_last_trap_code and does NOT define unprefixed blood_last_trap_code.
				hasHostrt := false
				leaked := ""
				err := streamCommandLines(ctx, 10*time.Second, func(line string) {
					fields := strings.Fields(line)
					if len(fields) < 3 {
						return
					}
					sym := fields[2]
					if sym == "hostrt_last_trap_code" {
						hasHostrt = true
					}
					if sym == "blood_last_trap_code" || sym == "blood_thread_enter" {
						leaked = sym
					}
				}, "nm", "--defined-only", "-g", kit.PrefixedStaticLib)
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: fmt.Sprintf("nm on prefixed staticlib failed: %v", err)}
				}
				if leaked != "" {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("unprefixed runtime symbol %s leaked in prefixed staticlib", leaked)}
				}
				if !hasHostrt {
					return Observation{Kind: ObsMismatch, PrivateDetail: "hostrt_last_trap_code missing from prefixed staticlib"}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
		Probe{
			ID:         "elf/tls-model",
			Host:       "elf",
			Ref:        "elf-tls-dlopen",
			PassDetail: "All shipped shared libraries and staticlibs use dynamic TLS with zero STATIC_TLS flag or initial-exec relocations",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				soTargets := []string{kit.CPlugin, kit.CPluginUnretained, kit.PyExt, kit.NapiAddon, kit.Cdylib}
				for _, p := range soTargets {
					staticTLS, _, err := inspectELFDynamicFlags(p)
					if err != nil {
						return Observation{Kind: ObsInvalid, PrivateDetail: fmt.Sprintf("inspect ELF flags on %s: %v", filepath.Base(p), err)}
					}
					if staticTLS {
						return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("%s sets STATIC_TLS flag", filepath.Base(p))}
					}
					bad, err := streamCheckInitialExecTLSRelocs(ctx, p)
					if err != nil {
						return Observation{Kind: ObsInvalid, PrivateDetail: fmt.Sprintf("readelf -r failed on %s: %v", filepath.Base(p), err)}
					}
					if len(bad) > 0 {
						return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("%s has initial-exec TLS relocs %v", filepath.Base(p), bad)}
					}
				}
				for _, a := range []string{kit.StaticLib, kit.PrefixedStaticLib} {
					bad, err := streamCheckInitialExecTLSRelocs(ctx, a)
					if err != nil {
						return Observation{Kind: ObsInvalid, PrivateDetail: fmt.Sprintf("readelf -r failed on %s: %v", filepath.Base(a), err)}
					}
					if len(bad) > 0 {
						return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("%s has initial-exec TLS relocs %v", filepath.Base(a), bad)}
					}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
	)

	// --- Day-2 observability probes ---
	probes = append(probes,
		Probe{
			ID:         "obs/build-id-and-dwarf",
			Host:       "obs",
			Ref:        "blood-symbols-dwarf",
			PassDetail: "Matching GNU Build-ID preserved across strip, DWARF debug sections present on --symbols binary and removed on stripped copy",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				bidSym, symInfo, symLine, err := readELFBuildIDAndDebugSections(kit.ObsSym)
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				bidStrip, stripInfo, stripLine, err := readELFBuildIDAndDebugSections(kit.ObsStripped)
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				if bidSym == "" || bidSym != bidStrip {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("build-id mismatch: sym=%q strip=%q", bidSym, bidStrip)}
				}
				if !symInfo || !symLine {
					return Observation{Kind: ObsMismatch, PrivateDetail: "DWARF .debug_info/.debug_line missing from --symbols executable"}
				}
				if stripInfo || stripLine {
					return Observation{Kind: ObsMismatch, PrivateDetail: "stripped copy still contains DWARF sections"}
				}
				hasMainBlood := false
				err = streamCommandLines(ctx, 15*time.Second, func(line string) {
					if strings.Contains(line, "main.blood") {
						hasMainBlood = true
					}
				}, "readelf", "--debug-dump=decodedline", kit.ObsSym)
				if err != nil || !hasMainBlood {
					return Observation{Kind: ObsMismatch, PrivateDetail: "decoded DWARF line table missing main.blood"}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
		Probe{
			ID:         "obs/symbolized-backtrace",
			Host:       "obs",
			Ref:        "blood-symbols-dwarf",
			PassDetail: "Symbolized release crash exits 101 with trap site and named Blood frame in backtrace",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				res, err := runBounded(ctx, 10*time.Second, nil, kit.Dir, kit.ObsSym, "crash")
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				if res.ExitCode != 101 {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("expected exit 101, got %d", res.ExitCode)}
				}
				if !strings.Contains(res.Stderr, "blood trap: division_by_zero") ||
					!strings.Contains(res.Stderr, "crash_leaf") ||
					!strings.Contains(res.Stderr, "native_fixture_native_fixture.main") {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("symbolized crash trace missing expected frames: %s", strings.TrimSpace(res.Stderr))}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
		Probe{
			ID:         "obs/stripped-offline-symbolization",
			Host:       "obs",
			Ref:        "anomalyco/blood#2852",
			PassDetail: "Stripped Linux PIE crash output includes explicit load base or module-relative offsets resolving offline against debug image",
			Tracked: &TrackedGap{
				Issue:     2852,
				Signature: "stripped_abs_pc_only",
				GapDetail: "Stripped Linux PIE crash trace prints ASLR absolute addresses without load base or module-relative offsets",
			},
			Run: func(ctx context.Context, kit KitPaths) Observation {
				res1, err := runBounded(ctx, 10*time.Second, nil, kit.Dir, kit.ObsStripped, "crash")
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				res2, err := runBounded(ctx, 10*time.Second, nil, kit.Dir, kit.ObsStripped, "crash")
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				if res1.ExitCode != 101 || res2.ExitCode != 101 ||
					!strings.Contains(res1.Stderr, "blood trap: division_by_zero") ||
					!strings.Contains(res2.Stderr, "blood trap: division_by_zero") {
					return Observation{Kind: ObsMismatch, PrivateDetail: "stripped crash did not exit 101 with division_by_zero"}
				}
				if len(extractBacktraceFramePCs(res1.Stderr)) == 0 || len(extractBacktraceFramePCs(res2.Stderr)) == 0 {
					return Observation{Kind: ObsMismatch, PrivateDetail: "stripped crash emitted no backtrace addresses"}
				}
				idx, err := loadELFSymIndex(kit.ObsSym)
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				if resolvesOfflineViaExplicitMetadata(res1.Stderr, idx.Ranges, "native_fixture") &&
					resolvesOfflineViaExplicitMetadata(res2.Stderr, idx.Ranges, "native_fixture") {
					return Observation{Kind: ObsSatisfied}
				}
				return Observation{Kind: ObsTrackedGap, Signature: "stripped_abs_pc_only"}
			},
		},
		Probe{
			ID:         "obs/structured-crash-record",
			Host:       "obs",
			Ref:        "anomalyco/blood#12264",
			PassDetail: "Crash output emits structured JSON record with matching binary GNU Build-ID and crash metadata",
			Tracked: &TrackedGap{
				Issue:     12264,
				Signature: "no_build_id_crash_record",
				GapDetail: "Release crash output prints human text only without binary GNU Build-ID or structured crash record",
			},
			Run: func(ctx context.Context, kit KitPaths) Observation {
				bid, _, _, err := readELFBuildIDAndDebugSections(kit.ObsSym)
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				if bid == "" {
					return Observation{Kind: ObsMismatch, PrivateDetail: "obs_sym missing GNU build-id"}
				}
				res, err := runBounded(ctx, 10*time.Second, nil, kit.Dir, kit.ObsSym, "crash")
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				if res.ExitCode != 101 || !strings.Contains(res.Stderr, "blood trap: division_by_zero") {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("unexpected crash exit %d", res.ExitCode)}
				}
				if hasStructuredCrashRecord(res.Stdout+"\n"+res.Stderr, bid) {
					return Observation{Kind: ObsSatisfied}
				}
				return Observation{Kind: ObsTrackedGap, Signature: "no_build_id_crash_record"}
			},
		},
		Probe{
			ID:         "obs/standalone-task-control",
			Host:       "obs",
			Ref:        "blood-pool-tasks",
			PassDetail: "Standalone Blood executable PoolTasks parallel work matches independent checksum",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				res, err := runBounded(ctx, 10*time.Second, nil, kit.Dir, kit.ObsSym, "task-ok")
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				wantLine := fmt.Sprintf("task-ok %d", expectedParChecksum([]byte{1, 2, 3, 4, 5, 6, 7, 8}))
				if res.ExitCode != 0 || strings.TrimSpace(res.Stdout) != wantLine {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("standalone task-ok mismatch: rc=%d out=%q want=%q", res.ExitCode, strings.TrimSpace(res.Stdout), wantLine)}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
		Probe{
			ID:         "obs/standalone-task-trap",
			Host:       "obs",
			Ref:        "anomalyco/blood#9085",
			PassDetail: "Standalone Blood executable contains forked-task trap without aborting parent or returning clean checksum",
			Tracked: &TrackedGap{
				Issue:     9085,
				Signature: "standalone_task_trap_exit101",
				GapDetail: "Standalone Blood executable aborts process (exit 101) when a forked PoolTasks task traps",
			},
			Run: func(ctx context.Context, kit KitPaths) Observation {
				res, err := runBounded(ctx, 10*time.Second, nil, kit.Dir, kit.ObsSym, "task-trap")
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				cleanSum := fmt.Sprintf("survived %d", expectedParChecksum([]byte{1, 2, 3, 4, 5, 6, 7, 8}))
				trimmed := strings.TrimSpace(res.Stdout)
				if res.ExitCode == 0 && strings.HasPrefix(trimmed, "survived ") {
					// Reject a broken fixture that silently stopped injecting the poison trap.
					if trimmed == cleanSum {
						return Observation{Kind: ObsMismatch, PrivateDetail: "task-trap returned clean unpoisoned checksum"}
					}
					return Observation{Kind: ObsSatisfied}
				}
				if res.ExitCode == 101 && strings.Contains(res.Stderr, "blood trap: division_by_zero") {
					return Observation{Kind: ObsTrackedGap, Signature: "standalone_task_trap_exit101"}
				}
				return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("unexpected task-trap outcome: rc=%d err=%s", res.ExitCode, strings.TrimSpace(res.Stderr))}
			},
		},
		Probe{
			ID:         "profiler/gperftools-cpu",
			Host:       "profiler",
			Ref:        "gperftools-libprofiler",
			PassDetail: "gperftools CPU profile captured live samples attributed to Blood nf_spin workload",
			Run: func(ctx context.Context, kit KitPaths) Observation {
				if kit.ProfilerLib == "" {
					return Observation{Kind: ObsProfilerAbsent}
				}
				tmpDir, err := os.MkdirTemp("", "blood-prof-*")
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				defer os.RemoveAll(tmpDir)
				profPath := filepath.Join(tmpDir, "cpu.prof")

				var out struct {
					Loaded   int    `json:"loaded"`
					Symbols  int    `json:"symbols"`
					Started  int    `json:"started"`
					Checksum string `json:"checksum"`
				}
				if _, err := runCHostJSON(ctx, kit, &out, "profiler", profPath, kit.ProfilerLib); err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
				}
				wantHex := strconv.FormatUint(expectedSpinChecksum(180000), 16)
				if out.Loaded != 1 || out.Symbols != 1 || out.Started != 1 || out.Checksum != wantHex {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("profiler run mismatch: %+v want=%s", out, wantHex)}
				}
				profBytes, err := os.ReadFile(profPath)
				if err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("read cpu.prof failed: %v", err)}
				}
				parsed, err := parseGperftoolsCPUProfile(profBytes)
				if err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("parse cpu.prof failed: %v", err)}
				}
				idx, err := loadELFSymIndex(kit.CHost)
				if err != nil {
					return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
				}
				hits := attributeSamplesToPrefix(parsed, kit.CHost, idx, "nf_spin", "spin_work")
				if parsed.TotalSamples < 10 || hits*2 < parsed.TotalSamples {
					return Observation{
						Kind:          ObsMismatch,
						PrivateDetail: fmt.Sprintf("insufficient Blood CPU attribution: total=%d blood_hits=%d", parsed.TotalSamples, hits),
					}
				}
				return Observation{Kind: ObsSatisfied}
			},
		},
	)

	return probes
}

func allocLeakProbe(id, mode string) Probe {
	return Probe{
		ID:         id,
		Host:       "c",
		Ref:        "anomalyco/blood#950",
		PassDetail: fmt.Sprintf("Trapped %s Blood calls release allocated heap bytes cleanly (verified with glibc allocator controls)", mode),
		Tracked: &TrackedGap{
			Issue:     950,
			Signature: "trap_alloc_retained",
			GapDetail: fmt.Sprintf("Trapped %s Blood calls retain live heap allocation (~100%% of allocated bytes per trap)", mode),
		},
		Run: func(ctx context.Context, kit KitPaths) Observation {
			var out struct {
				AllocSize       int64 `json:"alloc_size"`
				Iters           int   `json:"iters"`
				CtrlRetainedPer int64 `json:"ctrl_retained_per"`
				CtrlAfterFree   int64 `json:"ctrl_after_free"`
				NormOK          int   `json:"norm_ok"`
				NormPer         int64 `json:"norm_per"`
				TrapCodesOK     int   `json:"trap_codes_ok"`
				TrapPer         int64 `json:"trap_per"`
				RecOK           int   `json:"rec_ok"`
			}
			args := []string{"alloc-leak", mode}
			if mode == "cdylib" {
				args = append(args, kit.Cdylib)
			}
			if _, err := runCHostJSON(ctx, kit, &out, args...); err != nil {
				return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
			}
			if out.AllocSize <= 0 || out.NormOK != 1 || out.TrapCodesOK != 1 || out.RecOK != 1 {
				return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("alloc-leak (%s) functional check failed: %+v", mode, out)}
			}
			if out.CtrlRetainedPer < (out.AllocSize*85)/100 || out.CtrlAfterFree > (out.AllocSize*2) {
				return Observation{Kind: ObsInvalid, PrivateDetail: fmt.Sprintf("allocator sensitivity control failed: %+v", out)}
			}
			if out.NormPer > (out.AllocSize*10)/100 {
				return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("normal non-trapping Blood calls leaked %d B/call", out.NormPer)}
			}
			if out.TrapPer <= (out.AllocSize*10)/100 {
				return Observation{Kind: ObsSatisfied}
			}
			if out.TrapPer >= (out.AllocSize*85)/100 && out.TrapPer <= (out.AllocSize*130)/100 {
				return Observation{Kind: ObsTrackedGap, Signature: "trap_alloc_retained"}
			}
			return Observation{
				Kind:          ObsMismatch,
				PrivateDetail: fmt.Sprintf("unexpected trapped retention (%s): %d B/call for %d B alloc", mode, out.TrapPer, out.AllocSize),
			}
		},
	}
}

func dlcloseJoinedProbe(id, kind string) Probe {
	return Probe{
		ID:         id,
		Host:       "c",
		Ref:        "blood-c-abi",
		PassDetail: fmt.Sprintf("5x dlopen, allocating worker join, and dlclose of unretained %s succeeded", kind),
		Run: func(ctx context.Context, kit KitPaths) Observation {
			soPath := kit.CPluginUnretained
			if kind == "cdylib" {
				soPath = kit.Cdylib
			}
			var out struct {
				Cycles   int `json:"cycles"`
				JoinedOK int `json:"joined_ok"`
			}
			if _, err := runCHostJSON(ctx, kit, &out, "dlclose-joined", soPath, kind); err != nil {
				return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
			}
			if out.Cycles != 5 || out.JoinedOK != 1 {
				return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("dlclose-joined (%s) mismatch: %+v", kind, out)}
			}
			return Observation{Kind: ObsSatisfied}
		},
	}
}

func dlcloseLiveThreadProbe(id, kind string) Probe {
	return Probe{
		ID:         id,
		Host:       "c",
		Ref:        "anomalyco/blood#13310",
		PassDetail: fmt.Sprintf("Unretained %s cleanly handles dlclose while an allocating worker thread is still alive", kind),
		Tracked: &TrackedGap{
			Issue:     13310,
			Signature: "dlclose_live_thread_sigsegv",
			GapDetail: fmt.Sprintf("Unretained %s triggers SIGSEGV during TLS destructor when an allocating worker exits after dlclose", kind),
		},
		Run: func(ctx context.Context, kit KitPaths) Observation {
			soPath := kit.CPluginUnretained
			if kind == "cdylib" {
				soPath = kit.Cdylib
			}
			// Guard against a retained (NODELETE) build accidentally masking the unretained dlclose test.
			_, nodelete, err := inspectELFDynamicFlags(soPath)
			if err != nil {
				return Observation{Kind: ObsInvalid, PrivateDetail: fmt.Sprintf("inspect ELF flags on %s: %v", kind, err)}
			}
			if nodelete && kind == "plugin" {
				return Observation{Kind: ObsInvalid, PrivateDetail: "unretained plugin artifact unexpectedly sets DF_1_NODELETE"}
			}
			res, err := runBounded(ctx, 10*time.Second, nil, kit.Dir, kit.CHost, "dlclose-live-thread", soPath, kind)
			if err != nil {
				return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
			}
			if res.TimedOut {
				return Observation{Kind: ObsMismatch, PrivateDetail: "dlclose-live-thread timed out"}
			}
			if res.ExitCode == 0 {
				var out struct {
					DlcloseOK    int `json:"dlclose_ok"`
					WorkerExited int `json:"worker_exited"`
				}
				if err := parseJSONLine(res.Stdout, &out); err != nil {
					return Observation{Kind: ObsMismatch, PrivateDetail: err.Error()}
				}
				if out.DlcloseOK == 1 && out.WorkerExited == 1 {
					return Observation{Kind: ObsSatisfied}
				}
				return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("unexpected clean exit payload: %+v", out)}
			}
			if strings.Contains(res.Stdout, "DLCLOSE_DONE 1") && res.Signal == syscall.SIGSEGV {
				return Observation{Kind: ObsTrackedGap, Signature: "dlclose_live_thread_sigsegv"}
			}
			return Observation{
				Kind:          ObsMismatch,
				PrivateDetail: fmt.Sprintf("unexpected dlclose failure (%s): rc=%d sig=%v stdout=%q", kind, res.ExitCode, res.Signal, strings.TrimSpace(res.Stdout)),
			}
		},
	}
}

func runPythonProbe(ctx context.Context, kit KitPaths, script string, judge func(string) Observation) Observation {
	if kit.PythonBin == "" {
		return Observation{Kind: ObsInvalid, PrivateDetail: "python3 binary not found"}
	}
	res, err := runBounded(ctx, 12*time.Second, nil, kit.Dir, kit.PythonBin, "-I", "-B", "-c", script, kit.Dir)
	if err != nil {
		return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
	}
	if res.TimedOut {
		return Observation{Kind: ObsMismatch, PrivateDetail: "python3 host timed out"}
	}
	if res.ExitCode != 0 {
		return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("python3 exited %d (sig=%v): %s", res.ExitCode, res.Signal, strings.TrimSpace(res.Stderr))}
	}
	return judge(res.Stdout)
}

func runJSProbe(ctx context.Context, kit KitPaths, host, scenario string, judge func(string) Observation) Observation {
	bin := kit.NodeBin
	if host == "bun" {
		bin = kit.BunBin
	}
	if bin == "" {
		return Observation{Kind: ObsInvalid, PrivateDetail: host + " binary not found"}
	}
	res, err := runBounded(ctx, 12*time.Second, nil, kit.Dir, bin, kit.NapiDriver, scenario, kit.NapiAddon)
	if err != nil {
		return Observation{Kind: ObsInvalid, PrivateDetail: err.Error()}
	}
	if res.TimedOut {
		return Observation{Kind: ObsMismatch, PrivateDetail: host + " host timed out"}
	}
	if res.ExitCode == 64 {
		return Observation{Kind: ObsInvalid, PrivateDetail: fmt.Sprintf("%s driver rejected unknown scenario %q", host, scenario)}
	}
	if res.ExitCode != 0 {
		return Observation{Kind: ObsMismatch, PrivateDetail: fmt.Sprintf("%s exited %d (sig=%v): %s", host, res.ExitCode, res.Signal, strings.TrimSpace(res.Stderr))}
	}
	return judge(res.Stdout)
}
