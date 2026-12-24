package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/scttfrdmn/go-notebook/internal/analyze"
	"github.com/scttfrdmn/go-notebook/internal/gen"
)

// cmdBuild implements `notebook build <dir|file>`: analyze → codegen → overlay
// → `go build`, emitting a binary. The user's source tree is never modified.
//
// Flags:
//
//	-o <path>   output binary path (default: ./<pkgname>)
//	--timing    print codegen + build wall time to stderr
func cmdBuild(args []string) int {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	out := fs.String("o", "", "output path (binary, a directory for --target=wasm, a .wasm file for --target=wasip1)")
	target := fs.String("target", "native", "build target: native | wasm | wasip1")
	timing := fs.Bool("timing", false, "print codegen + build wall time")
	showcase := fs.Bool("showcase", false, "(wasm) lead with the dependency graph open, for gallery demos")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir, code := targetDir(fs, "build")
	if code != 0 {
		return code
	}

	res, err := analyze.LoadPackage(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: %v\n", err)
		return 1
	}
	// Errors block the build; notices (deferred features) are printed but the
	// runnable subset still compiles.
	if reportDiagnostics(res.Diagnostics, "build") {
		return 1
	}

	// Derive purity so the generated registry ships pure:true for pure cells and
	// the engine cache actually fires (cacheability is derived, not declared).
	// This is the heavy NeedDeps load, kept off the interactive path but afforded
	// by the one-shot build. Best-effort: a failure leaves cells at the safe
	// impure default (a cache miss, never a wrong answer), so it must not abort.
	if err := analyze.RefineGraphPurity(dir, res.Graph); err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: purity analysis skipped (%v); cache disabled for this build\n", err)
	}

	moduleRoot, err := findModuleRoot(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: %v\n", err)
		return 1
	}

	switch *target {
	case "native":
	case "wasm":
		return buildWASM(res, moduleRoot, *out, *timing, *showcase)
	case "wasip1":
		return buildWASI(res, moduleRoot, *out)
	default:
		fmt.Fprintf(os.Stderr, "notebook build: unknown --target %q (want native, wasm or wasip1)\n", *target)
		return 2
	}

	genStart := time.Now()
	overlay, err := gen.Build(res.Graph, res.Package, moduleRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: codegen: %v\n", err)
		return 1
	}
	defer overlay.Cleanup()
	genElapsed := time.Since(genStart)

	outPath := *out
	if outPath == "" {
		outPath = "./" + res.Package.Name
	}
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: %v\n", err)
		return 1
	}

	buildStart := time.Now()
	cmd := exec.Command("go", "build", "-overlay="+overlay.JSONPath, "-o", absOut, overlay.MainDir)
	cmd.Dir = moduleRoot
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: go build: %v\n", err)
		return 1
	}
	buildElapsed := time.Since(buildStart)

	fmt.Fprintf(os.Stderr, "built %s\n", absOut)
	if *timing {
		fmt.Fprintf(os.Stderr, "codegen: %v   go build: %v   total: %v\n",
			genElapsed, buildElapsed, genElapsed+buildElapsed)
	}
	return 0
}

// findModuleRoot walks up from dir to the directory containing go.mod.
func findModuleRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(abs, "go.mod")); err == nil {
			return abs, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", fmt.Errorf("no go.mod found above %s", dir)
		}
		abs = parent
	}
}

// buildWASI builds the NATIVE target (the same generated main: --headless,
// --json, --set, --serial) for GOOS=wasip1 GOARCH=wasm, as one WASI module
// (#255). Gated on a portability rule of its own, derived from the call graph:
// WASI allows the filesystem but has no sockets or processes. The module runs
// batch only, since serving needs sockets; the generated main says so if it is
// started without --headless/--json.
func buildWASI(res analyze.Analysis, moduleRoot, out string) int {
	pkg, err := analyze.LoadForPurity(res.Package.Dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: %v\n", err)
		return 1
	}
	if ok, blockers := analyze.NotebookWASIable(pkg, res.Graph); !ok {
		fmt.Fprintf(os.Stderr, "notebook build --target=wasip1: %q can't run under WASI.\n", res.Package.Name)
		fmt.Fprintf(os.Stderr, "  These cells transitively touch net or os/exec, which WASI doesn't have:\n    %v\n", blockers)
		return 1
	}
	overlay, err := gen.Build(res.Graph, res.Package, moduleRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: codegen: %v\n", err)
		return 1
	}
	defer overlay.Cleanup()

	outPath := out
	if outPath == "" {
		outPath = "./" + res.Package.Name + ".wasm"
	}
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: %v\n", err)
		return 1
	}
	cmd := exec.Command("go", "build", "-overlay="+overlay.JSONPath, "-o", absOut, overlay.MainDir)
	cmd.Dir = moduleRoot
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "notebook build: go build: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "built %s (wasip1; batch only: run with --headless or --json)\n", absOut)
	return 0
}
