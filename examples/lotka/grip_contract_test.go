package lotka

import (
	"testing"

	"github.com/scttfrdmn/go-notebook/internal/gripcheck"
)

// The grip coordinate contract (docs/reference-controls.md): every grip, read
// back through the chart's data-grip-frame, lands on the leaf element it stands
// for. The browser client sends undragged grips back exactly that way, so a
// chart that fails this moves points the user never touched (#245).
func TestGripContract(t *testing.T) {
	// The axes fit the orbit, and the orbit follows the start point, so check a
	// dragged start too: the frame must move with the axes.
	for _, at := range []Pt{start().Value[0], {X: 45, Y: 32}} {
		ic := start().WithLeaf("ic")
		ic.Value = []Pt{at}
		run := trajectory(alphaCenti(), betaCenti(), gammaCenti(), deltaCenti(), ic, horizonTenths())
		gripcheck.Check(t, portrait(run, ic).Render().Data, "ic", gripPoints(ic.Value))
	}
}

func gripPoints(ps []Pt) []gripcheck.Point {
	out := make([]gripcheck.Point, len(ps))
	for i, p := range ps {
		out[i] = gripcheck.Point{X: p.X, Y: p.Y}
	}
	return out
}
