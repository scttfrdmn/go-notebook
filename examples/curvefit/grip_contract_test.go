package curvefit

import (
	"testing"

	"github.com/scttfrdmn/go-notebook/internal/gripcheck"
)

// The grip coordinate contract (docs/reference-controls.md): every grip, read
// back through the chart's data-grip-frame, lands on the leaf element it stands
// for. The browser client sends undragged grips back exactly that way, so a
// chart that fails this moves points the user never touched (#245).
func TestGripContract(t *testing.T) {
	obs := samples()
	for _, n := range []int{degree(), 3, 7} { // the arity follows the degree
		ctrl := controlPoints(obs, n).WithLeaf("ctrl")
		gripcheck.Check(t, editor(obs, ctrl, curve(ctrl)).Render().Data, "ctrl", gripPoints(ctrl.Value))
	}
}

func gripPoints(ps []Pt) []gripcheck.Point {
	out := make([]gripcheck.Point, len(ps))
	for i, p := range ps {
		out[i] = gripcheck.Point{X: p.X, Y: p.Y}
	}
	return out
}
