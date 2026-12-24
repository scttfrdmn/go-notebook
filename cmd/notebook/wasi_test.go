package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// wasiRunner returns a command that runs module under a WASI runtime on PATH
// (wazero, then wasmtime) with env set and args passed through. With no runtime
// it skips, unless NOTEBOOK_REQUIRE_WASI is set (CI sets it), in which case a
// missing runtime is a failure: a test that silently skips in CI proves nothing.
func wasiRunner(t *testing.T, module string, env []string, args ...string) *exec.Cmd {
	t.Helper()
	if p, err := exec.LookPath("wazero"); err == nil {
		argv := []string{"run"}
		for _, e := range env {
			argv = append(argv, "-env", e)
		}
		return exec.Command(p, append(append(argv, module), args...)...)
	}
	if p, err := exec.LookPath("wasmtime"); err == nil {
		argv := []string{"run"}
		for _, e := range env {
			argv = append(argv, "--env", e)
		}
		return exec.Command(p, append(append(argv, module), args...)...)
	}
	if os.Getenv("NOTEBOOK_REQUIRE_WASI") != "" {
		t.Fatal("NOTEBOOK_REQUIRE_WASI is set but neither wazero nor wasmtime is on PATH")
	}
	t.Skip("no WASI runtime (wazero or wasmtime) on PATH")
	return nil
}

type statsLine struct {
	Event        string `json:"event"`
	PeakInFlight int    `json:"peakInFlight"`
	GOMAXPROCS   int    `json:"gomaxprocs"`
	Serial       bool   `json:"serial"`
}

// parseStats finds the NOTEBOOK_STATS line on stderr.
func parseStats(t *testing.T, stderr []byte) statsLine {
	t.Helper()
	for _, line := range strings.Split(string(stderr), "\n") {
		var s statsLine
		if json.Unmarshal([]byte(line), &s) == nil && s.Event == "stats" {
			return s
		}
	}
	t.Fatalf("no stats line on stderr:\n%s", stderr)
	return statsLine{}
}

// runSplit runs cmd and returns stdout and stderr separately.
func runSplit(t *testing.T, cmd *exec.Cmd) (stdout, stderr []byte) {
	t.Helper()
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v: %v\n%s", cmd.Args, err, e.Bytes())
	}
	return o.Bytes(), e.Bytes()
}

// TestWASIEnsembleMatchesNative is #255 and #257 end to end: the same notebook
// built natively and for wasip1 computes the same bits, and the scheduler's
// fan-out is visible natively and gone under --serial with identical output.
func TestWASIEnsembleMatchesNative(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a native binary and a wasip1 module; skipped in -short mode")
	}
	root := repoRoot(t)
	tmp := t.TempDir()
	nb := filepath.Join(root, "examples", "ensemble")
	bin := filepath.Join(tmp, "ens")
	mod := filepath.Join(tmp, "ens.wasm")
	if code := cmdBuild([]string{"-o", bin, nb}); code != 0 {
		t.Fatalf("native build returned %d", code)
	}
	if code := cmdBuild([]string{"--target=wasip1", "-o", mod, nb}); code != 0 {
		t.Fatalf("wasip1 build returned %d", code)
	}
	args := []string{"--json", "--set", "n=300"}

	native := exec.Command(bin, args...)
	native.Env = append(os.Environ(), "NOTEBOOK_STATS=1")
	nOut, nErr := runSplit(t, native)

	serial := exec.Command(bin, append(args, "--serial")...)
	serial.Env = append(os.Environ(), "NOTEBOOK_STATS=1")
	sOut, sErr := runSplit(t, serial)

	wOut, wErr := runSplit(t, wasiRunner(t, mod, []string{"NOTEBOOK_STATS=1"}, args...))

	nv, sv, wv := jsonValues(t, nOut), jsonValues(t, sOut), jsonValues(t, wOut)
	if len(nv) != 10 {
		t.Fatalf("want 10 values (leaf + 8 regimes + summary), got %d", len(nv))
	}
	// encoding/json writes the shortest decimal that round-trips, so equal
	// decoded values mean equal float64 bits; the Hash fields are exact anyway.
	if !reflect.DeepEqual(nv, wv) {
		t.Errorf("wasip1 values differ from native:\nnative %v\nwasip1 %v", nv, wv)
	}
	if !reflect.DeepEqual(nv, sv) {
		t.Errorf("--serial changed the values:\nfan-out %v\nserial  %v", nv, sv)
	}

	// Concurrency, not parallelism: natively the eight siblings are all started
	// before the first one finishes; --serial runs them one at a time.
	if s := parseStats(t, nErr); s.PeakInFlight < 2 || s.Serial {
		t.Errorf("native: peakInFlight=%d serial=%v, want >= 2 and false", s.PeakInFlight, s.Serial)
	}
	if s := parseStats(t, sErr); s.PeakInFlight != 1 || !s.Serial {
		t.Errorf("--serial: peakInFlight=%d serial=%v, want 1 and true", s.PeakInFlight, s.Serial)
	}
	// Recorded, not asserted: a stock WASI runtime has one thread and no
	// preemption, so this reads 1 today. A threaded runtime is meant to change it.
	ws := parseStats(t, wErr)
	t.Logf("wasip1: peakInFlight=%d gomaxprocs=%d", ws.PeakInFlight, ws.GOMAXPROCS)

	// The module can't serve (no sockets), so started bare it must say so and
	// exit 2 rather than fail somewhere inside net.
	var e bytes.Buffer
	bare := wasiRunner(t, mod, nil)
	bare.Stderr = &e
	err := bare.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Errorf("bare wasip1 run: want exit 2, got %v\n%s", err, e.Bytes())
	}
	if !strings.Contains(e.String(), "batch only") {
		t.Errorf("bare wasip1 run should explain it is batch only; stderr:\n%s", e.Bytes())
	}
}

// TestBuildWASIRejectsNonPortable: seam fetches over net/http, which WASI has no
// sockets for, so the wasip1 build must refuse it from the call graph and write
// nothing.
func TestBuildWASIRejectsNonPortable(t *testing.T) {
	if testing.Short() {
		t.Skip("loads full deps; skipped in -short mode")
	}
	root := repoRoot(t)
	out := filepath.Join(t.TempDir(), "seam.wasm")
	if code := cmdBuild([]string{"--target=wasip1", "-o", out, filepath.Join(root, "examples", "seam")}); code == 0 {
		t.Error("build --target=wasip1 should refuse seam (touches net/http), got exit 0")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused wasip1 build still wrote a module")
	}
}

func TestBuildUnknownTarget(t *testing.T) {
	if code := cmdBuild([]string{"--target=riscv", filepath.Join(repoRoot(t), "examples", "capacity")}); code != 2 {
		t.Errorf("unknown --target: want exit 2, got %d", code)
	}
}
