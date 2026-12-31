package main

import (
	"bufio"
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	elfDFStaticTLS = 0x10
	elfDF1Nodelete = 0x08
)

// parseNmDefinedGlobals parses `nm -D --defined-only -P` output and returns sorted symbol names.
func parseNmDefinedGlobals(out string) ([]string, error) {
	seen := make(map[string]struct{})
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[0]
		symType := fields[1]
		if idx := strings.Index(name, "@"); idx >= 0 {
			name = name[:idx]
		}
		switch symType {
		case "T", "D", "B", "R", "W", "V", "G", "S", "u", "i":
			if name != "" {
				seen[name] = struct{}{}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	res := make([]string, 0, len(seen))
	for s := range seen {
		res = append(res, s)
	}
	sort.Strings(res)
	return res, nil
}

func readELFDynamicExports(soPath string) ([]string, error) {
	f, err := elf.Open(soPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	syms, err := f.DynamicSymbols()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	for _, s := range syms {
		bind := elf.ST_BIND(s.Info)
		vis := elf.ST_VISIBILITY(s.Other)
		if (bind != elf.STB_GLOBAL && bind != elf.STB_WEAK) || s.Section == elf.SHN_UNDEF {
			continue
		}
		if vis == elf.STV_HIDDEN || vis == elf.STV_INTERNAL {
			continue
		}
		if s.Name != "" {
			seen[s.Name] = struct{}{}
		}
	}
	res := make([]string, 0, len(seen))
	for s := range seen {
		res = append(res, s)
	}
	sort.Strings(res)
	return res, nil
}

func checkExactSymbolSet(got, want []string) (extra, missing []string) {
	wantSet := make(map[string]struct{}, len(want))
	for _, s := range want {
		wantSet[s] = struct{}{}
	}
	gotSet := make(map[string]struct{}, len(got))
	for _, s := range got {
		gotSet[s] = struct{}{}
		if _, ok := wantSet[s]; !ok {
			extra = append(extra, s)
		}
	}
	for _, s := range want {
		if _, ok := gotSet[s]; !ok {
			missing = append(missing, s)
		}
	}
	sort.Strings(extra)
	sort.Strings(missing)
	return extra, missing
}

func inspectDynamicExports(ctx context.Context, soPath string, expected []string) ([]string, []string, error) {
	elfSyms, err := readELFDynamicExports(soPath)
	if err != nil {
		return nil, nil, fmt.Errorf("debug/elf dynamic symbols on %s: %w", soPath, err)
	}
	nmRes, err := runBounded(ctx, 5*time.Second, nil, "", "nm", "-D", "--defined-only", "-P", soPath)
	if err != nil || nmRes.ExitCode != 0 {
		return nil, nil, fmt.Errorf("nm failed on %s", soPath)
	}
	nmSyms, err := parseNmDefinedGlobals(nmRes.Stdout)
	if err != nil {
		return nil, nil, err
	}
	unionMap := make(map[string]struct{}, len(elfSyms)+len(nmSyms))
	for _, s := range elfSyms {
		unionMap[s] = struct{}{}
	}
	for _, s := range nmSyms {
		unionMap[s] = struct{}{}
	}
	union := make([]string, 0, len(unionMap))
	for s := range unionMap {
		union = append(union, s)
	}
	sort.Strings(union)
	extra, missing := checkExactSymbolSet(union, expected)
	return extra, missing, nil
}

// inspectELFDynamicFlags uses debug/elf to read DT_FLAGS (STATIC_TLS) and DT_FLAGS_1 (NODELETE).
func inspectELFDynamicFlags(soPath string) (staticTLS bool, nodelete bool, err error) {
	f, err := elf.Open(soPath)
	if err != nil {
		return false, false, err
	}
	defer f.Close()
	if vals, err := f.DynValue(elf.DT_FLAGS); err == nil {
		for _, v := range vals {
			if v&elfDFStaticTLS != 0 {
				staticTLS = true
			}
		}
	}
	if vals, err := f.DynValue(elf.DT_FLAGS_1); err == nil {
		for _, v := range vals {
			if v&elfDF1Nodelete != 0 {
				nodelete = true
			}
		}
	}
	return staticTLS, nodelete, nil
}

var forbiddenIETLSRelocs = map[string]struct{}{
	"R_X86_64_TPOFF64":                   {},
	"R_X86_64_TPOFF32":                   {},
	"R_X86_64_GOTTPOFF":                  {},
	"R_AARCH64_TLS_TPREL":                {},
	"R_AARCH64_TLSIE_ADR_GOTTPREL_PAGE21": {},
}

func scanInitialExecTLSRelocsReader(r io.Reader) ([]string, error) {
	seen := make(map[string]struct{})
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		for _, tok := range strings.Fields(scanner.Text()) {
			if _, isBad := forbiddenIETLSRelocs[tok]; isBad {
				seen[tok] = struct{}{}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	hits := make([]string, 0, len(seen))
	for k := range seen {
		hits = append(hits, k)
	}
	sort.Strings(hits)
	return hits, nil
}

func streamCheckInitialExecTLSRelocs(ctx context.Context, path string) ([]string, error) {
	seen := make(map[string]struct{})
	err := streamCommandLines(ctx, 20*time.Second, func(line string) {
		for _, tok := range strings.Fields(line) {
			if _, isBad := forbiddenIETLSRelocs[tok]; isBad {
				seen[tok] = struct{}{}
			}
		}
	}, "readelf", "-r", "-W", path)
	if err != nil {
		return nil, err
	}
	hits := make([]string, 0, len(seen))
	for k := range seen {
		hits = append(hits, k)
	}
	sort.Strings(hits)
	return hits, nil
}

// readELFBuildIDAndDebugSections reads NT_GNU_BUILD_ID and DWARF section presence directly via debug/elf.
func readELFBuildIDAndDebugSections(path string) (buildID string, hasDebugInfo bool, hasDebugLine bool, err error) {
	f, err := elf.Open(path)
	if err != nil {
		return "", false, false, err
	}
	defer f.Close()
	hasDebugInfo = f.Section(".debug_info") != nil
	hasDebugLine = f.Section(".debug_line") != nil

	for _, sec := range f.Sections {
		if sec.Type != elf.SHT_NOTE {
			continue
		}
		data, err := sec.Data()
		if err != nil {
			continue
		}
		if id := parseELFBuildIDNote(data, f.ByteOrder); id != "" {
			buildID = id
			break
		}
	}
	return buildID, hasDebugInfo, hasDebugLine, nil
}

func parseELFBuildIDNote(data []byte, order binary.ByteOrder) string {
	off := 0
	for off+12 <= len(data) {
		namesz := int(order.Uint32(data[off : off+4]))
		descsz := int(order.Uint32(data[off+4 : off+8]))
		noteType := order.Uint32(data[off+8 : off+12])
		off += 12
		nameEnd := off + namesz
		nameAligned := off + ((namesz + 3) &^ 3)
		descEnd := nameAligned + descsz
		descAligned := nameAligned + ((descsz + 3) &^ 3)
		if nameEnd > len(data) || descEnd > len(data) || descAligned < off {
			break
		}
		name := strings.TrimRight(string(data[off:nameEnd]), "\x00")
		if name == "GNU" && noteType == 3 && descsz > 0 {
			return hex.EncodeToString(data[nameAligned:descEnd])
		}
		off = descAligned
	}
	return ""
}

// extractBacktraceFramePCs extracts 0x... PCs from `#N ...` backtrace lines.
func extractBacktraceFramePCs(stderr string) []uint64 {
	var out []uint64
	for _, line := range strings.Split(stderr, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		for _, tok := range strings.Fields(trimmed) {
			clean := strings.Trim(tok, "(),;:")
			if strings.HasPrefix(clean, "0x") || strings.HasPrefix(clean, "0X") {
				if v, err := strconv.ParseUint(clean[2:], 16, 64); err == nil && v > 0 {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// extractExplicitLoadBases extracts explicitly labelled load-base addresses anywhere in crash stderr
// (e.g. "load base: 0x55...", "base=0x55...", "load_base=0x55...").
func extractExplicitLoadBases(stderr string) []uint64 {
	var bases []uint64
	for _, line := range strings.Split(stderr, "\n") {
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "base") {
			continue
		}
		for _, tok := range strings.Fields(line) {
			clean := strings.Trim(tok, "(),;:")
			if eq := strings.Index(clean, "="); eq >= 0 {
				if !strings.Contains(strings.ToLower(clean[:eq]), "base") {
					continue
				}
				clean = clean[eq+1:]
			}
			if strings.HasPrefix(clean, "0x") || strings.HasPrefix(clean, "0X") {
				if v, err := strconv.ParseUint(clean[2:], 16, 64); err == nil && v > 0 {
					bases = append(bases, v)
				}
			}
		}
	}
	return bases
}

// extractExplicitModuleOffsets extracts `+0x...` module-relative offsets from backtrace lines.
func extractExplicitModuleOffsets(stderr string) []uint64 {
	var offs []uint64
	for _, line := range strings.Split(stderr, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		for _, tok := range strings.Fields(trimmed) {
			clean := strings.Trim(tok, "(),;:")
			if idx := strings.Index(clean, "+0x"); idx >= 0 {
				hexPart := clean[idx+3:]
				if v, err := strconv.ParseUint(hexPart, 16, 64); err == nil && v > 0 {
					offs = append(offs, v)
				}
			}
		}
	}
	return offs
}

// resolvesOfflineViaExplicitMetadata checks whether crash stderr contains either an explicit
// load base (allowing framePC - base to resolve to a fixture symbol) or an explicit `+0x...`
// module-relative offset that resolves to a fixture symbol. Never subtracts arbitrary frame PCs.
func resolvesOfflineViaExplicitMetadata(stderr string, ranges []symRange, needle string) bool {
	matchesRange := func(va uint64) bool {
		for _, r := range ranges {
			if va >= r.Start && va < r.End && strings.Contains(r.Name, needle) {
				return true
			}
		}
		return false
	}
	for _, off := range extractExplicitModuleOffsets(stderr) {
		if matchesRange(off) {
			return true
		}
	}
	bases := extractExplicitLoadBases(stderr)
	if len(bases) == 0 {
		return false
	}
	pcs := extractBacktraceFramePCs(stderr)
	for _, base := range bases {
		for _, pc := range pcs {
			if pc > base && matchesRange(pc-base) {
				return true
			}
		}
	}
	return false
}

// hasStructuredCrashRecord checks whether crash output contains a JSON object carrying the
// binary's GNU Build-ID in a `build_id` field plus structured crash metadata (`frames`, `pcs`, or `trap`).
func hasStructuredCrashRecord(output, wantBuildID string) bool {
	want := strings.ToLower(strings.TrimSpace(wantBuildID))
	if want == "" {
		return false
	}
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			continue
		}
		bid, _ := obj["build_id"].(string)
		if strings.ToLower(strings.TrimSpace(bid)) != want {
			continue
		}
		if frames, ok := obj["frames"].([]any); ok && len(frames) > 0 {
			return true
		}
		if pcs, ok := obj["pcs"].([]any); ok && len(pcs) > 0 {
			return true
		}
		if trap, ok := obj["trap"].(string); ok && strings.TrimSpace(trap) != "" {
			return true
		}
	}
	return false
}

type procMapEntry struct {
	Start  uint64
	End    uint64
	Offset uint64
	Path   string
}

type profileSample struct {
	Count uint64
	PCs   []uint64
}

type parsedCPUProfile struct {
	Period       uint64
	TotalSamples uint64
	Samples      []profileSample
	Maps         []procMapEntry
}

// parseGperftoolsCPUProfile parses a 64-bit binary gperftools CPU profile (v2 format)
// including its trailing `/proc/self/maps` text block, keeping per-stack samples intact.
func parseGperftoolsCPUProfile(data []byte) (parsedCPUProfile, error) {
	var out parsedCPUProfile
	if len(data) < 5*8 {
		return out, errors.New("profile shorter than 5-word header")
	}
	readU64 := func(off int) uint64 {
		return binary.LittleEndian.Uint64(data[off : off+8])
	}
	if readU64(0) != 0 || readU64(8) < 3 || readU64(16) != 0 {
		return out, errors.New("unexpected gperftools profile header")
	}
	hdrWords := int(readU64(8))
	out.Period = readU64(24)
	off := (2 + hdrWords) * 8
	if off > len(data) {
		return out, errors.New("truncated gperftools profile header")
	}

	trailerReached := false
	for off+16 <= len(data) {
		count := readU64(off)
		depth := readU64(off + 8)
		off += 16
		if count == 0 && depth == 1 {
			if off+8 > len(data) || readU64(off) != 0 {
				return out, errors.New("malformed gperftools profile trailer")
			}
			off += 8
			trailerReached = true
			break
		}
		if depth == 0 || depth > 4096 || off+int(depth)*8 > len(data) {
			return out, fmt.Errorf("invalid stack depth %d at offset %d", depth, off)
		}
		pcs := make([]uint64, depth)
		for i := uint64(0); i < depth; i++ {
			pcs[i] = readU64(off + int(i)*8)
		}
		out.TotalSamples += count
		out.Samples = append(out.Samples, profileSample{Count: count, PCs: pcs})
		off += int(depth) * 8
	}
	if !trailerReached {
		return out, errors.New("missing gperftools binary trailer")
	}

	if off < len(data) {
		scanner := bufio.NewScanner(bytes.NewReader(data[off:]))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 5 {
				continue
			}
			rng := strings.Split(fields[0], "-")
			if len(rng) != 2 {
				continue
			}
			start, err1 := strconv.ParseUint(rng[0], 16, 64)
			end, err2 := strconv.ParseUint(rng[1], 16, 64)
			fileOff, err3 := strconv.ParseUint(fields[2], 16, 64)
			if err1 != nil || err2 != nil || err3 != nil {
				continue
			}
			path := ""
			if len(fields) >= 6 {
				path = fields[5]
			}
			out.Maps = append(out.Maps, procMapEntry{
				Start:  start,
				End:    end,
				Offset: fileOff,
				Path:   path,
			})
		}
	}
	return out, nil
}

type symRange struct {
	Name  string
	Start uint64
	End   uint64
}

type loadSeg struct {
	Off    uint64
	Filesz uint64
	Vaddr  uint64
}

type elfSymIndex struct {
	Ranges []symRange
	Loads  []loadSeg
}

func loadELFSymIndex(elfPath string) (elfSymIndex, error) {
	f, err := elf.Open(elfPath)
	if err != nil {
		return elfSymIndex{}, err
	}
	defer f.Close()

	var idx elfSymIndex
	for _, p := range f.Progs {
		if p.Type == elf.PT_LOAD && p.Filesz > 0 {
			idx.Loads = append(idx.Loads, loadSeg{
				Off:    p.Off,
				Filesz: p.Filesz,
				Vaddr:  p.Vaddr,
			})
		}
	}
	addSyms := func(syms []elf.Symbol) {
		for _, s := range syms {
			if elf.ST_TYPE(s.Info) != elf.STT_FUNC || s.Size == 0 || s.Value == 0 {
				continue
			}
			idx.Ranges = append(idx.Ranges, symRange{
				Name:  s.Name,
				Start: s.Value,
				End:   s.Value + s.Size,
			})
		}
	}
	if syms, err := f.Symbols(); err == nil {
		addSyms(syms)
	}
	if syms, err := f.DynamicSymbols(); err == nil {
		addSyms(syms)
	}
	if len(idx.Ranges) == 0 {
		return elfSymIndex{}, errors.New("no ELF function symbols loaded")
	}
	return idx, nil
}

func fileOffToVaddr(fileOff uint64, loads []loadSeg) (uint64, bool) {
	for _, seg := range loads {
		if fileOff >= seg.Off && fileOff < seg.Off+seg.Filesz {
			return seg.Vaddr + (fileOff - seg.Off), true
		}
	}
	return 0, false
}

// attributeSamplesToPrefix counts each profile sample AT MOST ONCE if any frame in its stack
// resolves (via PT_LOAD-converted virtual address) to an ELF function containing any needle.
func attributeSamplesToPrefix(prof parsedCPUProfile, binaryPath string, idx elfSymIndex, needles ...string) uint64 {
	var execMaps []procMapEntry
	for _, m := range prof.Maps {
		if m.Path == binaryPath || (m.Path != "" && strings.HasSuffix(m.Path, "/"+strings.TrimPrefix(binaryPath, "/"))) {
			execMaps = append(execMaps, m)
		}
	}
	matchName := func(name string) bool {
		for _, n := range needles {
			if strings.Contains(name, n) {
				return true
			}
		}
		return false
	}
	pcMatches := func(pc uint64) bool {
		vaddrs := []uint64{pc}
		for _, m := range execMaps {
			if pc >= m.Start && pc < m.End {
				fileOff := (pc - m.Start) + m.Offset
				if va, ok := fileOffToVaddr(fileOff, idx.Loads); ok {
					vaddrs = append(vaddrs, va)
				} else {
					vaddrs = append(vaddrs, fileOff)
				}
			}
		}
		for _, va := range vaddrs {
			for _, r := range idx.Ranges {
				if va >= r.Start && va < r.End && matchName(r.Name) {
					return true
				}
			}
		}
		return false
	}

	var hits uint64
	for _, sample := range prof.Samples {
		for _, pc := range sample.PCs {
			if pcMatches(pc) {
				hits += sample.Count
				break
			}
		}
	}
	return hits
}
