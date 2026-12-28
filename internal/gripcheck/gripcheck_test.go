package gripcheck

import (
	"strings"
	"testing"
)

// rec records failures instead of stopping, so a test can assert Check fails.
type rec struct {
	testing.TB
	msgs []string
}

func (r *rec) Helper()                   {}
func (r *rec) Errorf(f string, a ...any) { r.msgs = append(r.msgs, f) }
func (r *rec) Fatalf(f string, a ...any) { r.msgs = append(r.msgs, f) }
func (r *rec) failed(t *testing.T, want bool) {
	t.Helper()
	if (len(r.msgs) > 0) != want {
		t.Fatalf("failed=%v, want %v: %v", len(r.msgs) > 0, want, r.msgs)
	}
}

// A 0..10 square drawn into a 100×100 viewBox with pad 10: data (5,5) is the
// centre, (0,0) the bottom-left corner of the plot rect.
const head = `<svg viewBox="0 0 100 100" data-grip-frame="10 10 90 90 0 10 0 10">`

func svg(body string) string { return head + body + `</svg>` }

func TestConformingChartPasses(t *testing.T) {
	r := &rec{}
	Check(r, svg(`<circle cx="50.0" cy="50.0" data-grip="p:0"/><circle cx="10" cy="90" data-grip="p:1"/>`),
		"p", []Point{{5, 5}, {0, 0}})
	r.failed(t, false)
}

// The #245 bug: a chart drawn with one pad and read with another. Off by 4
// viewBox units is 0.5 data units here, far past the half-unit rounding slack.
func TestWrongPadFails(t *testing.T) {
	r := &rec{}
	Check(r, svg(`<circle cx="54" cy="50" data-grip="p:0"/>`), "p", []Point{{5, 5}})
	r.failed(t, true)
}

// The bayes bug: grips for only the first n elements of a longer leaf.
func TestSubsetOfElementsFails(t *testing.T) {
	r := &rec{}
	Check(r, svg(`<circle cx="50" cy="50" data-grip="p:0"/>`), "p", []Point{{5, 5}, {0, 0}})
	r.failed(t, true)
}

// No frame means the client's legacy geometry, which fits only curvefit.
func TestMissingFrameFails(t *testing.T) {
	r := &rec{}
	Check(r, `<svg viewBox="0 0 100 100"><circle cx="50" cy="50" data-grip="p:0"/></svg>`, "p", []Point{{5, 5}})
	r.failed(t, true)
	if !strings.Contains(r.msgs[0], "grip contract") {
		t.Fatalf("unexpected message %q", r.msgs[0])
	}
}

// A frame on an ancestor <g> applies to the grips inside it, and only those.
func TestFrameOnAncestorScopes(t *testing.T) {
	r := &rec{}
	Check(r, `<svg viewBox="0 0 200 100"><g data-grip-frame="0 0 100 100 0 1 0 1"><circle cx="50" cy="50" data-grip="a:0"/></g>`+
		`<g data-grip-frame="100 0 200 100 0 2 0 2"><circle cx="150" cy="50" data-grip="b:0"/></g></svg>`,
		"a", []Point{{0.5, 0.5}})
	Check(r, `<svg viewBox="0 0 200 100"><g data-grip-frame="0 0 100 100 0 1 0 1"><circle cx="50" cy="50" data-grip="a:0"/></g>`+
		`<g data-grip-frame="100 0 200 100 0 2 0 2"><circle cx="150" cy="50" data-grip="b:0"/></g></svg>`,
		"b", []Point{{1, 1}})
	r.failed(t, false)
}

func TestBadFrameFails(t *testing.T) {
	for _, f := range []string{"10 10 90 90 0 10 0", "10 10 10 90 0 10 0 10", "10 10 90 90 0 x 0 10"} {
		r := &rec{}
		Check(r, `<svg data-grip-frame="`+f+`"><circle cx="50" cy="50" data-grip="p:0"/></svg>`, "p", []Point{{5, 5}})
		r.failed(t, true)
	}
}
