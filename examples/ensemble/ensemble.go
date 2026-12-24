// Eight reaction-diffusion regimes at once.
//
// The same Gray-Scott model as turing, run at eight (feed, kill) points, each in
// its own cell. The eight cells share one input (the step count) and nothing
// else, so they are independent SIBLINGS: one level of the dependency graph,
// which the scheduler runs concurrently. That is the parallelism this project
// actually has, and this notebook exists to exercise it (#257):
//
//   - **Real thread-scaling work.** Each cell is a whole simulation, tens to
//     hundreds of milliseconds, so running eight at once pays where splitting
//     one small step does not (see turing, #252). Built natively, the cells run
//     on separate cores. In the browser (GOOS=js) and on a stock WASI runtime
//     there is one thread, so they take turns; a threaded Wasm runtime is what
//     would let them run in parallel there too.
//
//   - **Bit-reproducible output.** An implementation may fuse x*y+z into one FMA
//     instruction, so arm64 and wasm can differ in the last bit, and a chaotic
//     PDE amplifies that over thousands of steps. Every product in the kernel
//     is wrapped in an explicit float64() conversion, which the Go spec says
//     rounds and so forbids the fusion. Every target computes the same bits,
//     and each pattern publishes a hash of its raw field plus integer summaries
//     next to the floats, so two runs compare exactly. The tests pin the
//     fingerprint and run it natively on amd64 and arm64, under GOOS=js, and as
//     a wasip1 module.
//
// Run it headless and watch the scheduler: NOTEBOOK_STATS=1 prints the peak
// number of cells in flight on stderr; --serial must bring it to 1 with
// byte-identical output.
//
// Demonstrates: sibling-cell fan-out, deterministic floating point, a
// thread-scaling benchmark workload. See docs/reference-build-run.html.
//
//go:notebook
package ensemble

import (
	"fmt"
	"hash/fnv"
	"math"
	"strconv"
	"strings"
)

type Rendered struct{ MIME, Data string }

// grid is the side of the square field. Fixed, so the workload is comparable
// across runs and targets.
const grid = 96

// Steps per simulation. Every regime runs this many; drag it to scale the work.
//
//notebook:slider min=100 max=8000 step=100
func steps() (n int) { return 3000 }

// Pattern is one regime's outcome. The floats are for reading; Active, MeanPPB
// and Hash are exact, so a native run and a Wasm run compare with ==.
type Pattern struct {
	Name     string
	Feed     float64
	Kill     float64
	Coverage float64 // fraction of cells with V > 0.2
	Mean     float64 // mean V concentration
	Active   int     // cells with V > 0.2 (exact)
	MeanPPB  int64   // Mean in parts per billion, rounded (exact)
	Hash     string  // FNV-1a 64 of every float64 of the final V field, as raw bits
}

func (p Pattern) Render() Rendered {
	return Rendered{"text/plain", fmt.Sprintf("%-8s F=%.4f k=%.4f  coverage %5.1f%%  hash %s",
		p.Name, p.Feed, p.Kill, 100*p.Coverage, p.Hash[:12])}
}

// Eight regimes, parameters from the Gray-Scott literature (Pearson 1993 and
// later surveys). The names are conventional, not guarantees: at 96×96 and a
// few thousand steps a regime may not have settled into its textbook form.

// Mitosis: spots that grow and divide.
func mitosis(n int) (mit Pattern) { return run("mitosis", 0.0367, 0.0649, n) }

// Coral: branching growth.
func coral(n int) (cor Pattern) { return run("coral", 0.0545, 0.062, n) }

// Maze: labyrinthine stripes.
func maze(n int) (maz Pattern) { return run("maze", 0.029, 0.057, n) }

// Spots: stable isolated spots.
func spots(n int) (spo Pattern) { return run("spots", 0.030, 0.062, n) }

// Worms: short wriggling segments.
func worms(n int) (wor Pattern) { return run("worms", 0.046, 0.063, n) }

// Holes: a field with holes punched in it.
func holes(n int) (hol Pattern) { return run("holes", 0.039, 0.058, n) }

// Chaos: turbulent, never settling.
func chaos(n int) (cha Pattern) { return run("chaos", 0.026, 0.051, n) }

// Waves: travelling fronts.
func waves(n int) (wav Pattern) { return run("waves", 0.014, 0.045, n) }

// Ensemble is the eight outcomes together, with one fingerprint over all of them.
type Ensemble struct {
	Patterns    []Pattern
	Fingerprint string // FNV-1a 64 over the eight hashes, in order
}

func (e Ensemble) Render() Rendered {
	var b strings.Builder
	b.WriteString("| regime | F | k | coverage | mean V | hash |\n|---|---|---|---|---|---|\n")
	for _, p := range e.Patterns {
		fmt.Fprintf(&b, "| %s | %.4f | %.4f | %.1f%% | %.4f | `%s` |\n",
			p.Name, p.Feed, p.Kill, 100*p.Coverage, p.Mean, p.Hash[:12])
	}
	fmt.Fprintf(&b, "\nFingerprint of all eight: `%s`", e.Fingerprint)
	return Rendered{"text/markdown", b.String()}
}

// All eight regimes, and one hash that changes if any bit of any field does.
func summary(mit, cor, maz, spo, wor, hol, cha, wav Pattern) (all Ensemble) {
	ps := []Pattern{mit, cor, maz, spo, wor, hol, cha, wav}
	h := fnv.New64a()
	for _, p := range ps {
		h.Write([]byte(p.Hash))
	}
	return Ensemble{Patterns: ps, Fingerprint: hex16(h.Sum64())}
}

// run simulates one regime and summarises it exactly.
func run(name string, feed, kill float64, n int) Pattern {
	v := simulate(feed, kill, n)
	var sum float64
	active := 0
	h := fnv.New64a()
	var buf [8]byte
	for _, x := range v {
		sum += x
		if x > 0.2 {
			active++
		}
		bits := math.Float64bits(x)
		for i := range buf {
			buf[i] = byte(bits >> (8 * i))
		}
		h.Write(buf[:])
	}
	mean := sum / float64(len(v))
	return Pattern{
		Name: name, Feed: feed, Kill: kill,
		Coverage: float64(active) / float64(len(v)),
		Mean:     mean,
		Active:   active,
		MeanPPB:  int64(math.Round(mean * 1e9)),
		Hash:     hex16(h.Sum64()),
	}
}

// hex16 formats u as 16 zero-padded hex digits. strconv, not fmt: fmt's
// interface dispatch makes the call-graph walk conservatively reach os, which
// would mark these pure cells impure (see internal/analyze/purity.go).
func hex16(u uint64) string {
	s := strconv.FormatUint(u, 16)
	return strings.Repeat("0", 16-len(s)) + s
}

const (
	diffU = 0.16
	diffV = 0.08
)

// simulate runs n Gray-Scott steps on a toroidal grid seeded with U=1 and a
// central square of V, and returns the V field.
func simulate(feed, kill float64, n int) []float64 {
	u := make([]float64, grid*grid)
	v := make([]float64, grid*grid)
	for i := range u {
		u[i] = 1
	}
	for y := grid/2 - 6; y < grid/2+6; y++ {
		for x := grid/2 - 6; x < grid/2+6; x++ {
			v[y*grid+x] = 0.25
			u[y*grid+x] = 0.5
		}
	}
	nu := make([]float64, grid*grid)
	nv := make([]float64, grid*grid)
	for range n {
		step(u, v, nu, nv, feed, kill)
		u, nu = nu, u
		v, nv = nv, v
	}
	return v
}

// step advances one timestep (dt = 1). Every product that feeds an add or a
// subtract is wrapped in float64(): an explicit conversion rounds to float64,
// which the Go spec says prevents fusing it into an FMA. That is what makes the
// result bit-identical on targets that fuse (arm64) and ones that don't (wasm).
func step(u, v, outU, outV []float64, feed, kill float64) {
	for y := range grid {
		ym := (y - 1 + grid) % grid
		yp := (y + 1) % grid
		for x := range grid {
			xm := (x - 1 + grid) % grid
			xp := (x + 1) % grid
			c := y*grid + x
			uc, vc := u[c], v[c]
			lapU := float64(0.2*(u[y*grid+xm]+u[y*grid+xp]+u[ym*grid+x]+u[yp*grid+x])) +
				float64(0.05*(u[ym*grid+xm]+u[ym*grid+xp]+u[yp*grid+xm]+u[yp*grid+xp])) - uc
			lapV := float64(0.2*(v[y*grid+xm]+v[y*grid+xp]+v[ym*grid+x]+v[yp*grid+x])) +
				float64(0.05*(v[ym*grid+xm]+v[ym*grid+xp]+v[yp*grid+xm]+v[yp*grid+xp])) - vc
			// Wrapped even though it's assigned first: the spec allows fusion
			// "possibly across statements", so uvv would otherwise be fusable into
			// the subtract below.
			uvv := float64(float64(uc*vc) * vc)
			outU[c] = uc + (float64(diffU*lapU) - uvv + float64(feed*(1-uc)))
			outV[c] = vc + (float64(diffV*lapV) + uvv - float64((kill+feed)*vc))
		}
	}
}
