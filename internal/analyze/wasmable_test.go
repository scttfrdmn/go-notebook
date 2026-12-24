package analyze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scttfrdmn/go-notebook/internal/graph"
)

// TestWASMability pins the distinct-from-purity analysis: a notebook of pure
// arithmetic is WASM-able; one that touches net/os is not. Decided from the
// graph, not by hand.
func TestWASMability(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		nb       string
		wantOK   bool
		wantCell string // a cell expected on the WASMable side of the verdict
	}{
		{"capacity", true, "utilization"},
		{"seam", false, ""}, // fetches an image over net/http
	}
	for _, tc := range cases {
		dir := filepath.Join(root, "examples", tc.nb)
		g, _, err := TypesAnalyzer{}.Analyze(dir)
		if err != nil {
			t.Fatalf("%s: analyze: %v", tc.nb, err)
		}
		pkg, err := LoadForPurity(dir)
		if err != nil {
			t.Fatalf("%s: load: %v", tc.nb, err)
		}
		WASMability(pkg, g)
		ok, blockers := NotebookWASMable(g)
		if ok != tc.wantOK {
			t.Errorf("%s: NotebookWASMable = %v (blockers %v), want %v", tc.nb, ok, blockers, tc.wantOK)
		}
		if tc.wantCell != "" && !g.Cells[graph.CellID(tc.wantCell)].WASMable {
			t.Errorf("%s: cell %q should be WASM-able", tc.nb, tc.wantCell)
		}
	}
}

// TestWASMabilityIsNotPurity is the finding, pinned: a cell that is impure
// (touches time/rand) can still be WASM-able, because time and randomness work
// in the browser. Purity and WASM-ability must not be conflated.
func TestWASMabilityIsNotPurity(t *testing.T) {
	// time.Now is impure (breaks caching) but perfectly WASM-able (the browser
	// has a clock) — the crux of the finding: WASM-ability ≠ purity. os is
	// neither pure nor WASM-able.
	src := `
import (
	"time"
	"os"
)
// clockCell is impure (time.Now) but perfectly WASM-able.
func clockCell() (t int64) { return time.Now().Unix() }
// fileCell touches os — NOT WASM-able.
func fileCell() (s string) { b, _ := os.ReadFile("/x"); return string(b) }
`
	dir := writeNotebook(t, src)
	g, _, err := TypesAnalyzer{}.Analyze(dir)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := LoadForPurity(dir)
	if err != nil {
		t.Fatal(err)
	}
	WASMability(pkg, g)

	// The finding, pinned: an impure cell (time.Now) is still WASM-able.
	if !g.Cells["clockCell"].WASMable {
		t.Error("time.Now is impure but WASM-able; clockCell should be WASM-able")
	}
	// And genuine host access is correctly disqualified.
	if g.Cells["fileCell"].WASMable {
		t.Error("os.ReadFile is not WASM-able; fileCell must be flagged")
	}
	// (math/rand is also WASM-able in truth, but CHA over-approximates it as
	// non-portable via the global Source interface — the same conservatism as
	// fmt→os in purity. Over-rejection is the safe direction; not asserted here.)
}

// TestWASIRuleIsNotTheBrowserRule pins the reason --target=wasip1 has its own
// rule (#255): WASI has a filesystem, so a cell that reads a file can't go to
// the browser but CAN go to wasip1; a cell that dials out can go to neither,
// because WASI has no sockets.
func TestWASIRuleIsNotTheBrowserRule(t *testing.T) {
	load := func(src string) (*graph.Graph, bool, []graph.CellID) {
		t.Helper()
		dir := writeNotebook(t, src)
		g, _, err := TypesAnalyzer{}.Analyze(dir)
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := LoadForPurity(dir)
		if err != nil {
			t.Fatal(err)
		}
		WASMability(pkg, g)
		ok, blockers := NotebookWASIable(pkg, g)
		return g, ok, blockers
	}

	g, ok, blockers := load(`
import "os"
// fileCell reads a file: not for the browser, fine under WASI.
func fileCell() (s string) { b, _ := os.ReadFile("/x"); return string(b) }
`)
	if g.Cells["fileCell"].WASMable {
		t.Error("os.ReadFile must not be browser-portable")
	}
	if !ok {
		t.Errorf("os.ReadFile should be WASI-able, got blockers %v", blockers)
	}

	_, ok, blockers = load(`
import "net"
// dialCell opens a socket: WASI has none.
func dialCell() (ok bool) { c, err := net.Dial("tcp", "x:1"); if err == nil { c.Close() }; return err == nil }
// fine is pure arithmetic and must not be named as a blocker.
func fine() (n int) { return 1 }
`)
	if ok || len(blockers) != 1 || blockers[0] != "dialCell" {
		t.Errorf("want exactly dialCell blocked under WASI, got ok=%v blockers=%v", ok, blockers)
	}
}

// TestLoadFailureIsNotAVerdict: when a DEPENDENCY fails to load, the notebook
// package itself can look clean while SSA quietly drops it as ill-typed. Then
// every cell came back "not found", and the wasm/wasip1 gates reported that as
// "these cells touch net or os/exec", a portability verdict made from no
// analysis at all. Found by the Burroughs fork: a go1.28 `go` on PATH made every
// stdlib package fail with "requires newer Go version". LoadForPurity must
// refuse the load instead, so the caller reports a load error.
func TestLoadFailureIsNotAVerdict(t *testing.T) {
	dir := writeNotebook(t, `
import "nbtest/broken"
// cell is pure arithmetic over a dependency that doesn't type-check.
func cell() (n int) { return broken.One }
`)
	if err := os.MkdirAll(filepath.Join(dir, "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, "broken"), "broken.go",
		"package broken\n\nconst One = 1\n\nfunc bad() int { return \"not an int\" }\n")

	pkg, err := LoadForPurity(dir)
	if err == nil {
		g, _, aerr := TypesAnalyzer{}.Analyze(dir)
		if aerr != nil {
			t.Fatalf("LoadForPurity accepted a broken dependency (and Analyze said %v)", aerr)
		}
		ok, blockers := NotebookWASIable(pkg, g)
		t.Fatalf("LoadForPurity accepted a package whose dependency failed to type-check; "+
			"the WASI gate then said ok=%v blockers=%v from a failed analysis", ok, blockers)
	}
	if !strings.Contains(err.Error(), "broken") {
		t.Errorf("the load error should name the failing package, got: %v", err)
	}
}
