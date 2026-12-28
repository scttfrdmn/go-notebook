package kmeans

import (
	"testing"

	"github.com/scttfrdmn/go-notebook/internal/gripcheck"
)

// The grip coordinate contract (docs/reference-controls.md): every grip, read
// back through the chart's data-grip-frame, lands on the leaf element it stands
// for. The browser client sends undragged grips back exactly that way, so a
// chart that fails this moves points the user never touched (#245).
func TestGripContract(t *testing.T) {
	pts := data()
	for _, k := range []int{clusterCount(), 6} {
		init := centroids(k, seed()).WithLeaf("init")
		gripcheck.Check(t, plot(pts, init, cluster(pts, init, iterations())).Render().Data, "init", gripPoints(init.Value))
	}
}

func gripPoints(ps []Pt) []gripcheck.Point {
	out := make([]gripcheck.Point, len(ps))
	for i, p := range ps {
		out[i] = gripcheck.Point{X: p.X, Y: p.Y}
	}
	return out
}
