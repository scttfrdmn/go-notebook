package analyze

import (
	"golang.org/x/tools/go/callgraph/cha"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/scttfrdmn/go-notebook/internal/graph"
)

// WASM-ability is NOT the same question as purity, and conflating them would be
// a bug. Purity asks "is this cell's output a function of its inputs alone" —
// it disqualifies time, rand, and I/O, because all of those break caching.
// WASM-ability asks "can this cell's code run client-side in a browser" — and
// there, time and randomness are FINE (js/wasm has working clocks and
// crypto/rand); only genuine host access is disqualifying: the network, the
// filesystem, and cgo. A notebook can be impure yet perfectly WASM-able.
//
// So this reuses purity's CHA-walk machinery (see reaches) with a different
// primitive set. It does not reuse RefinePurity's verdict — that was the
// finding: purity cannot answer this question, because math/rand and time.Now
// are impure but WASM-able.

// nonPortablePackages are packages whose use makes a cell unable to run in the
// browser. Conservative (over-rejection is the safe direction, as with purity):
// the network and the filesystem have no browser equivalent, and cgo can't
// cross-compile to wasm at all.
var nonPortablePackages = map[string]bool{
	"os":       true, // filesystem / process — no browser equivalent
	"net":      true, // sockets
	"net/http": true, // real HTTP client/server
	"os/exec":  true, // subprocesses
}

// NOTE: syscall is deliberately NOT in the set. The analysis builds its call
// graph from the NATIVE package load (LoadForPurity), and on native, benign
// std functions reach syscall transitively — math/rand's global source seeds
// through it, for instance. Under GOOS=js those paths are replaced by the wasm
// runtime, so flagging syscall would false-positive perfectly WASM-able cells
// (math/rand, time) as non-portable. The genuinely-disqualifying primitives —
// the network, the filesystem, subprocesses — have no browser form regardless
// of build, so keying on those is both sound and not fooled by the native SSA.

// WASMability marks every cell in g with whether it can run under GOOS=js
// GOARCH=wasm, from the call graph — not by hand, and not from the purity pass.
// A cell is WASM-able iff it transitively reaches none of the non-portable
// primitives. Results are written to graph.Cell.WASMable.
//
// Best-effort like RefinePurity: a cell whose SSA function can't be found keeps
// the safe default (false — not provably portable). Requires a package loaded
// with full dependency source (use [LoadForPurity]).
func WASMability(pkg *packages.Package, g *graph.Graph) {
	for id, reached := range cellsReaching(pkg, g, isNonPortable) {
		g.Cells[id].WASMable = !reached
	}
}

// cellsReaching builds the package's SSA and CHA call graph once and reports,
// for every cell whose SSA function is found, whether it transitively reaches a
// function the predicate flags. A cell whose function can't be found is absent
// from the map; callers treat absence as "not provably portable".
func cellsReaching(pkg *packages.Package, g *graph.Graph, flag func(*ssa.Function) bool) map[graph.CellID]bool {
	prog, ssaPkgs := ssautil.AllPackages([]*packages.Package{pkg}, ssa.InstantiateGenerics)
	prog.Build()

	var nbPkg *ssa.Package
	for _, p := range ssaPkgs {
		if p != nil && p.Pkg == pkg.Types {
			nbPkg = p
			break
		}
	}
	out := make(map[graph.CellID]bool)
	if nbPkg == nil {
		return out
	}
	cg := cha.CallGraph(prog)
	for id := range g.Cells {
		if fn := nbPkg.Func(string(id)); fn != nil {
			out[id] = reaches(cg, fn, flag)
		}
	}
	return out
}

// nonWASIPackages are the packages whose use makes a cell unable to run under
// GOOS=wasip1 (#255). It is a DIFFERENT set from the browser's: WASI has a
// filesystem (preopened directories), clocks and randomness, so os is fine, but
// it has no sockets and no processes. cgo can't target wasm at all, which the
// build itself surfaces.
var nonWASIPackages = map[string]bool{
	"net":      true,
	"net/http": true,
	"os/exec":  true,
}

func isNonWASI(fn *ssa.Function) bool {
	if fn.Pkg == nil || fn.Pkg.Pkg == nil {
		return false
	}
	return nonWASIPackages[fn.Pkg.Pkg.Path()]
}

// NotebookWASIable reports whether every runnable cell can run under
// GOOS=wasip1, from the call graph, returning the cells that can't (in graph
// order) so the caller can name them. A cell whose SSA function can't be found
// is a blocker: not provably portable, the same safe default as WASMability.
// Requires a package loaded with full dependency source ([LoadForPurity]).
func NotebookWASIable(pkg *packages.Package, g *graph.Graph) (ok bool, blockers []graph.CellID) {
	reached := cellsReaching(pkg, g, isNonWASI)
	for _, id := range g.Order {
		if r, found := reached[id]; !found || r {
			blockers = append(blockers, id)
		}
	}
	return len(blockers) == 0, blockers
}

// isNonPortable reports whether an SSA function belongs to a package that can't
// run client-side. (cgo is caught upstream: a cgo notebook won't cross-compile
// to wasm at all, which the build surfaces directly.)
func isNonPortable(fn *ssa.Function) bool {
	if fn.Pkg == nil || fn.Pkg.Pkg == nil {
		return false
	}
	return nonPortablePackages[fn.Pkg.Pkg.Path()]
}

// NotebookWASMable reports whether the whole notebook can run in the browser:
// every runnable cell must be WASM-able. It returns the offending cells (not
// WASM-able) so the caller can name them. A notebook with a fold or other
// deferred feature is judged on its runnable cells only.
func NotebookWASMable(g *graph.Graph) (ok bool, blockers []graph.CellID) {
	for _, id := range g.Order {
		if !g.Cells[id].WASMable {
			blockers = append(blockers, id)
		}
	}
	return len(blockers) == 0, blockers
}
