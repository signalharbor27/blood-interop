package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const kitRecipeVersion = "native-kit-recipe-v2"

//go:embed hosts/*
var embeddedHosts embed.FS

// HostDecl declares each embedded host's shared library artifact and exact permitted dynamic exports.
type HostDecl struct {
	Name        string
	ArtifactRel string
	Exports     []string
}

var requiredHostDecls = []HostDecl{
	{
		Name:        "c",
		ArtifactRel: "c_plugin.so",
		Exports:     []string{"plugin_alloc", "plugin_checksum", "plugin_trap_probe"},
	},
	{
		Name:        "cpython",
		ArtifactRel: "_nf_py.so",
		Exports:     []string{"PyInit__nf_py"},
	},
	{
		Name:        "node",
		ArtifactRel: "nf_napi.node",
		Exports:     []string{"napi_register_module_v1"},
	},
	{
		Name:        "bun",
		ArtifactRel: "nf_napi.node",
		Exports:     []string{"napi_register_module_v1"},
	},
}

type KitManifest struct {
	SchemaVersion int               `json:"schema_version"`
	BloodVersion  string            `json:"blood_version"`
	InputsSHA256  string            `json:"inputs_sha256"`
	Hosts         map[string]string `json:"hosts"`
	PythonBin     string            `json:"python_bin"`
	NodeBin       string            `json:"node_bin"`
	BunBin        string            `json:"bun_bin"`
}

type KitPaths struct {
	Dir               string
	ManifestPath      string
	StaticLib         string
	Header            string
	PrefixedStaticLib string
	PrefixedHeader    string
	Cdylib            string
	CdylibHeader      string
	ObsSym            string
	ObsStripped       string
	CHost             string
	CPlugin           string
	CPluginUnretained string
	PyExt             string
	NapiAddon         string
	NapiDriver        string
	PythonBin         string
	NodeBin           string
	BunBin            string
	ProfilerLib       string
	Manifest          KitManifest
}

func kitPathsFor(dir string) KitPaths {
	abs, err := filepath.Abs(dir)
	if err == nil {
		dir = abs
	}
	return KitPaths{
		Dir:               dir,
		ManifestPath:      filepath.Join(dir, "manifest.json"),
		StaticLib:         filepath.Join(dir, "libnf.a"),
		Header:            filepath.Join(dir, "nf.h"),
		PrefixedStaticLib: filepath.Join(dir, "libnf_prefixed.a"),
		PrefixedHeader:    filepath.Join(dir, "nf_prefixed.h"),
		Cdylib:            filepath.Join(dir, "libnf_cdylib.so"),
		CdylibHeader:      filepath.Join(dir, "nf_cdylib.h"),
		ObsSym:            filepath.Join(dir, "nf_obs_sym"),
		ObsStripped:       filepath.Join(dir, "nf_obs_stripped"),
		CHost:             filepath.Join(dir, "c_host"),
		CPlugin:           filepath.Join(dir, "c_plugin.so"),
		CPluginUnretained: filepath.Join(dir, "c_plugin_unretained.so"),
		PyExt:             filepath.Join(dir, "_nf_py.so"),
		NapiAddon:         filepath.Join(dir, "nf_napi.node"),
		NapiDriver:        filepath.Join(dir, "napi_driver.cjs"),
	}
}

func findExecutable(candidates ...string) string {
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if strings.Contains(c, "/") {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return c
			}
			continue
		}
		if p, err := lookPathWithExtras(c); err == nil && p != "" {
			return p
		}
	}
	return ""
}

func lookPathWithExtras(name string) (string, error) {
	home, _ := os.UserHomeDir()
	pathEnv := os.Getenv("PATH")
	extras := []string{
		filepath.Join(home, ".blood", "bin"),
		filepath.Join(home, ".bun", "bin"),
		filepath.Join(home, ".local", "bin"),
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
	}
	dirs := append(strings.Split(pathEnv, ":"), extras...)
	for _, d := range dirs {
		if d == "" {
			continue
		}
		cand := filepath.Join(d, name)
		st, err := os.Stat(cand)
		if err == nil && !st.IsDir() && (st.Mode()&0o111) != 0 {
			return cand, nil
		}
	}
	return "", fmt.Errorf("%s not found", name)
}

func discoverBloodCC() (string, error) {
	if cc := strings.TrimSpace(os.Getenv("BLOOD_CC")); cc != "" {
		if p := findExecutable(cc); p != "" {
			return p, nil
		}
		return "", fmt.Errorf("BLOOD_CC=%q not found", cc)
	}
	if p := findExecutable("clang-18", "clang"); p != "" {
		return p, nil
	}
	return "", errors.New("clang-18 or clang not found")
}

func discoverPythonInclude(ctx context.Context, pyBin string) (string, error) {
	res, err := runBounded(ctx, 5*time.Second, nil, "", pyBin, "-I", "-B", "-c", "import sysconfig; print(sysconfig.get_path('include'))")
	if err != nil || res.ExitCode != 0 {
		return "", fmt.Errorf("python include discovery failed: %v %s", err, strings.TrimSpace(res.Stderr))
	}
	inc := strings.TrimSpace(res.Stdout)
	if inc == "" {
		return "", errors.New("empty python include path")
	}
	if _, err := os.Stat(filepath.Join(inc, "Python.h")); err != nil {
		return "", fmt.Errorf("Python.h missing under %s", inc)
	}
	return inc, nil
}

func discoverNodeInclude(nodeBin string) (string, error) {
	var candidates []string
	if envDir := strings.TrimSpace(os.Getenv("NODE_INCLUDE_DIR")); envDir != "" {
		candidates = append(candidates, envDir)
	}
	if realBin, err := filepath.EvalSymlinks(nodeBin); err == nil {
		candidates = append(candidates, filepath.Clean(filepath.Join(filepath.Dir(realBin), "..", "include", "node")))
	}
	candidates = append(candidates,
		filepath.Clean(filepath.Join(filepath.Dir(nodeBin), "..", "include", "node")),
		"/usr/include/node",
		"/usr/local/include/node",
	)
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "node_api.h")); err == nil {
			return dir, nil
		}
	}
	return "", errors.New("node_api.h not found")
}

func discoverProfilerLib(ctx context.Context) string {
	if envLib := strings.TrimSpace(os.Getenv("NATIVE_LIBPROFILER")); envLib != "" {
		if st, err := os.Stat(envLib); err == nil && !st.IsDir() {
			return envLib
		}
		return ""
	}
	res, err := runBounded(ctx, 5*time.Second, nil, "", "ldconfig", "-p")
	if err == nil && res.ExitCode == 0 {
		for _, line := range strings.Split(res.Stdout, "\n") {
			if !strings.Contains(line, "libprofiler.so") {
				continue
			}
			parts := strings.Split(line, "=>")
			if len(parts) == 2 {
				cand := strings.TrimSpace(parts[1])
				if st, err := os.Stat(cand); err == nil && !st.IsDir() {
					return cand
				}
			}
		}
	}
	for _, pat := range []string{
		"/usr/lib/x86_64-linux-gnu/libprofiler.so.0",
		"/usr/lib/x86_64-linux-gnu/libprofiler.so",
		"/usr/lib/aarch64-linux-gnu/libprofiler.so.0",
		"/usr/lib/libprofiler.so.0",
		"/usr/lib/libprofiler.so",
	} {
		if st, err := os.Stat(pat); err == nil && !st.IsDir() {
			return pat
		}
	}
	return ""
}

func computeInputsDigest(rootDir string) (string, error) {
	if strings.TrimSpace(rootDir) == "" {
		return "", errors.New("rootDir is required for kit digest")
	}
	h := sha256.New()
	h.Write([]byte("recipe:" + kitRecipeVersion + "\n"))
	for _, hd := range requiredHostDecls {
		h.Write([]byte("decl:" + hd.Name + ":" + hd.ArtifactRel + ":" + strings.Join(hd.Exports, ",") + "\n"))
	}

	var embeddedNames []string
	err := fs.WalkDir(embeddedHosts, "hosts", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		embeddedNames = append(embeddedNames, path)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(embeddedNames)
	for _, name := range embeddedNames {
		data, err := embeddedHosts.ReadFile(name)
		if err != nil {
			return "", err
		}
		h.Write([]byte("embed:" + name + "\n"))
		h.Write(data)
		h.Write([]byte("\n"))
	}

	fixtureDir := filepath.Join(rootDir, "apps", "native_fixture")
	entries, err := os.ReadDir(fixtureDir)
	if err != nil {
		return "", fmt.Errorf("read apps/native_fixture: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".blood") && !strings.HasSuffix(e.Name(), "_tests.blood") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return "", fmt.Errorf("no .blood sources found under %s", fixtureDir)
	}
	sort.Strings(names)
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(fixtureDir, name))
		if err != nil {
			return "", err
		}
		h.Write([]byte("fixture:" + name + "\n"))
		h.Write(data)
		h.Write([]byte("\n"))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeVersionScript(path string, exports []string) error {
	var b strings.Builder
	b.WriteString("{\n  global:\n")
	for _, sym := range exports {
		b.WriteString("    ")
		b.WriteString(sym)
		b.WriteString(";\n")
	}
	b.WriteString("  local:\n    *;\n};\n")
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func extractHostSources(outDir string) error {
	entries, err := embeddedHosts.ReadDir("hosts")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := embeddedHosts.ReadFile("hosts/" + e.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(outDir, e.Name()), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func detectVersionLine(ctx context.Context, bin string, args ...string) (string, error) {
	argv := append([]string{bin}, args...)
	res, err := runBounded(ctx, 5*time.Second, nil, "", argv...)
	if err != nil || res.ExitCode != 0 {
		return "", fmt.Errorf("version check %s failed: %v %s", bin, err, strings.TrimSpace(res.Stderr))
	}
	line := strings.TrimSpace(strings.Split(strings.TrimSpace(res.Stdout), "\n")[0])
	if line == "" {
		line = strings.TrimSpace(strings.Split(strings.TrimSpace(res.Stderr), "\n")[0])
	}
	return line, nil
}

func parseBloodVersion(raw string) string {
	fields := strings.Fields(raw)
	for _, f := range fields {
		clean := strings.TrimPrefix(f, "v")
		if len(clean) > 0 && clean[0] >= '0' && clean[0] <= '9' && strings.Contains(clean, ".") {
			return clean
		}
	}
	return strings.TrimSpace(raw)
}

// Prepare builds the complete release kit into outDir, invalidating any stale manifest first
// and writing manifest.json atomically last.
func Prepare(ctx context.Context, rootDir, outDir string) error {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return err
	}
	kp := kitPathsFor(outDir)
	if err := os.MkdirAll(kp.Dir, 0o755); err != nil {
		return err
	}
	_ = os.Remove(kp.ManifestPath)

	bloodBin := findExecutable("blood")
	if bloodBin == "" {
		return errors.New("blood compiler not found in PATH or ~/.blood/bin")
	}
	ccBin, err := discoverBloodCC()
	if err != nil {
		return err
	}
	stripBin := findExecutable("strip")
	if stripBin == "" {
		return errors.New("strip (binutils) not found")
	}
	pyBin := findExecutable("python3")
	if pyBin == "" {
		return errors.New("python3 not found")
	}
	pyInc, err := discoverPythonInclude(ctx, pyBin)
	if err != nil {
		return err
	}
	nodeBin := findExecutable("node")
	if nodeBin == "" {
		return errors.New("node not found")
	}
	nodeInc, err := discoverNodeInclude(nodeBin)
	if err != nil {
		return err
	}
	bunBin := findExecutable("bun")
	if bunBin == "" {
		return errors.New("bun not found")
	}

	bloodRaw, err := detectVersionLine(ctx, bloodBin, "--version")
	if err != nil {
		return err
	}
	bloodVer := parseBloodVersion(bloodRaw)
	pyVer, err := detectVersionLine(ctx, pyBin, "--version")
	if err != nil {
		return err
	}
	nodeVer, err := detectVersionLine(ctx, nodeBin, "--version")
	if err != nil {
		return err
	}
	bunVer, err := detectVersionLine(ctx, bunBin, "--version")
	if err != nil {
		return err
	}

	if err := extractHostSources(kp.Dir); err != nil {
		return err
	}

	buildEnv := append(os.Environ(), "BLOOD_CC="+ccBin)
	runMust := func(dir string, argv ...string) error {
		res, err := runBounded(ctx, 120*time.Second, buildEnv, dir, argv...)
		if err != nil {
			return err
		}
		if res.ExitCode != 0 {
			return fmt.Errorf("command %s failed (rc=%d): %s", filepath.Base(argv[0]), res.ExitCode, strings.TrimSpace(res.Stderr+"\n"+res.Stdout))
		}
		return nil
	}

	buildShared := func(src, mapPath, outPath string, retain bool, extraArgs ...string) error {
		argv := []string{ccBin, "-O2", "-fPIC", "-shared", "-I" + kp.Dir}
		argv = append(argv, extraArgs...)
		argv = append(argv, src, kp.PrefixedStaticLib, "-Wl,--version-script="+mapPath)
		if retain {
			argv = append(argv, "-Wl,-z,nodelete")
		}
		argv = append(argv, "-Wl,--build-id=sha1", "-pthread", "-ldl", "-lm", "-o", outPath)
		return runMust(kp.Dir, argv...)
	}

	// 1. Default-prefix staticlib + header.
	if err := runMust(absRoot, bloodBin, "build", "native_fixture", "--release", "--emit", "staticlib", "--emit-header", kp.Header, "--symbols", "-o", kp.StaticLib); err != nil {
		return fmt.Errorf("build staticlib: %w", err)
	}
	// 2. Runtime-prefixed staticlib + header (--rt-prefix hostrt).
	if err := runMust(absRoot, bloodBin, "build", "native_fixture", "--release", "--emit", "staticlib", "--emit-header", kp.PrefixedHeader, "--symbols", "--rt-prefix", "hostrt", "-o", kp.PrefixedStaticLib); err != nil {
		return fmt.Errorf("build prefixed staticlib: %w", err)
	}
	// 3. Compiler cdylib + header.
	if err := runMust(absRoot, bloodBin, "build", "native_fixture", "--release", "--emit", "cdylib", "--emit-header", kp.CdylibHeader, "--symbols", "-o", kp.Cdylib); err != nil {
		return fmt.Errorf("build cdylib: %w", err)
	}
	// 4. Standalone observability executable + stripped copy.
	if err := runMust(absRoot, bloodBin, "build", "native_fixture.main", "--release", "--symbols", "-o", kp.ObsSym); err != nil {
		return fmt.Errorf("build obs exe: %w", err)
	}
	symBytes, err := os.ReadFile(kp.ObsSym)
	if err != nil {
		return err
	}
	if err := os.WriteFile(kp.ObsStripped, symBytes, 0o755); err != nil {
		return err
	}
	if err := runMust(absRoot, stripBin, kp.ObsStripped); err != nil {
		return fmt.Errorf("strip obs exe: %w", err)
	}

	// 5. Write version scripts from single HostDecl allowlists.
	pluginMap := filepath.Join(kp.Dir, "c_plugin.map")
	pyMap := filepath.Join(kp.Dir, "py_ext.map")
	napiMap := filepath.Join(kp.Dir, "napi_addon.map")
	if err := writeVersionScript(pluginMap, hostDeclByName("c").Exports); err != nil {
		return err
	}
	if err := writeVersionScript(pyMap, hostDeclByName("cpython").Exports); err != nil {
		return err
	}
	if err := writeVersionScript(napiMap, hostDeclByName("node").Exports); err != nil {
		return err
	}

	// 6. Compile version-scripted shared libraries via single link helper.
	if err := buildShared(filepath.Join(kp.Dir, "c_plugin.c"), pluginMap, kp.CPlugin, true); err != nil {
		return fmt.Errorf("build c_plugin.so: %w", err)
	}
	if err := buildShared(filepath.Join(kp.Dir, "c_plugin.c"), pluginMap, kp.CPluginUnretained, false); err != nil {
		return fmt.Errorf("build c_plugin_unretained.so: %w", err)
	}
	if err := buildShared(filepath.Join(kp.Dir, "py_ext.c"), pyMap, kp.PyExt, true, "-I"+pyInc); err != nil {
		return fmt.Errorf("build _nf_py.so: %w", err)
	}
	if err := buildShared(filepath.Join(kp.Dir, "napi_addon.c"), napiMap, kp.NapiAddon, true, "-DNODE_GYP_MODULE_NAME=nf_napi", "-I"+nodeInc); err != nil {
		return fmt.Errorf("build nf_napi.node: %w", err)
	}

	// 7. Compile C host executable (with -g -rdynamic so gperftools resolves nf_spin).
	cHostSrc := filepath.Join(kp.Dir, "c_host.c")
	if err := runMust(kp.Dir, ccBin, "-O2", "-g", "-rdynamic", "-I"+kp.Dir, cHostSrc, kp.StaticLib,
		"-Wl,--build-id=sha1", "-pthread", "-ldl", "-lm", "-o", kp.CHost); err != nil {
		return fmt.Errorf("build c_host: %w", err)
	}

	inputsDigest, err := computeInputsDigest(absRoot)
	if err != nil {
		return err
	}
	manifest := KitManifest{
		SchemaVersion: 1,
		BloodVersion:  bloodVer,
		InputsSHA256:  inputsDigest,
		Hosts: map[string]string{
			"c":       filepath.Base(ccBin),
			"cpython": pyVer,
			"node":    nodeVer,
			"bun":     bunVer,
		},
		PythonBin: pyBin,
		NodeBin:   nodeBin,
		BunBin:    bunBin,
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	tmpManifest := kp.ManifestPath + ".tmp"
	if err := os.WriteFile(tmpManifest, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmpManifest, kp.ManifestPath)
}

func hostDeclByName(name string) HostDecl {
	for _, h := range requiredHostDecls {
		if h.Name == name {
			return h
		}
	}
	panic("unknown host declaration: " + name)
}

func LoadAndVerifyKit(ctx context.Context, rootDir, kitDir string) (KitPaths, error) {
	kp := kitPathsFor(kitDir)
	raw, err := os.ReadFile(kp.ManifestPath)
	if err != nil {
		return kp, fmt.Errorf("missing kit manifest (run native-oracle --prepare): %w", err)
	}
	if err := json.Unmarshal(raw, &kp.Manifest); err != nil {
		return kp, fmt.Errorf("corrupt kit manifest: %w", err)
	}
	if kp.Manifest.SchemaVersion != 1 || kp.Manifest.InputsSHA256 == "" || kp.Manifest.BloodVersion == "" {
		return kp, errors.New("invalid kit manifest schema")
	}
	want, err := computeInputsDigest(rootDir)
	if err != nil {
		return kp, fmt.Errorf("verify kit inputs digest: %w", err)
	}
	if want != kp.Manifest.InputsSHA256 {
		return kp, errors.New("stale native kit manifest: rerun native-oracle --prepare")
	}
	bloodBin := findExecutable("blood")
	if bloodBin == "" {
		return kp, errors.New("blood compiler not found to verify kit version")
	}
	liveRaw, err := detectVersionLine(ctx, bloodBin, "--version")
	if err != nil {
		return kp, fmt.Errorf("verify live blood version: %w", err)
	}
	if liveVer := parseBloodVersion(liveRaw); liveVer != kp.Manifest.BloodVersion {
		return kp, fmt.Errorf("stale native kit: built with Blood %s, live compiler is %s", kp.Manifest.BloodVersion, liveVer)
	}

	for _, p := range []string{
		kp.StaticLib, kp.Header, kp.PrefixedStaticLib, kp.PrefixedHeader,
		kp.Cdylib, kp.CdylibHeader, kp.ObsSym, kp.ObsStripped,
		kp.CHost, kp.CPlugin, kp.CPluginUnretained, kp.PyExt, kp.NapiAddon, kp.NapiDriver,
	} {
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			return kp, fmt.Errorf("missing kit artifact %s", filepath.Base(p))
		}
	}
	for label, binPath := range map[string]string{
		"python3": kp.Manifest.PythonBin,
		"node":    kp.Manifest.NodeBin,
		"bun":     kp.Manifest.BunBin,
	} {
		if binPath == "" {
			return kp, fmt.Errorf("kit manifest missing %s path", label)
		}
		if st, err := os.Stat(binPath); err != nil || st.IsDir() {
			return kp, fmt.Errorf("recorded %s binary missing: %s", label, binPath)
		}
	}
	kp.PythonBin = kp.Manifest.PythonBin
	kp.NodeBin = kp.Manifest.NodeBin
	kp.BunBin = kp.Manifest.BunBin
	kp.ProfilerLib = discoverProfilerLib(ctx)
	return kp, nil
}
