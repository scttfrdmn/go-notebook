package bayes

import (
	"testing"

	"github.com/scttfrdmn/go-notebook/internal/gripcheck"
)

// The grip coordinate contract (docs/reference-controls.md): every grip, read
// back through the chart's data-grip-frame, lands on the leaf element it stands
// for. The browser client sends undragged grips back exactly that way, so a
// chart that fails this moves points the user never touched (#245).
func TestGripContract(t *testing.T) {
	// Every observation carries a grip at every n, hidden past n: the client
	// sends the leaf's whole set, so a grip per USED point would hand Reconcile
	// a short array (#244).
	d := data(seed()).WithLeaf("points")
	for _, n := range []int{0, visible(), 40} {
		post := posterior(evidence(d), n, priorPrecision(), noisePrecision())
		gripcheck.Check(t, dataSpace(d, n, post, seed()).Render().Data, "points", gripPoints(d.Value))
	}
}

func gripPoints(ps []Pt) []gripcheck.Point {
	out := make([]gripcheck.Point, len(ps))
	for i, p := range ps {
		out[i] = gripcheck.Point{X: p.X, Y: p.Y}
	}
	return out
}
