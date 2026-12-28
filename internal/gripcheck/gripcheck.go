// Package gripcheck checks a rendered chart against the grip coordinate
// contract (docs/reference-controls.md, "Draggable grips"), so an example's test
// can hold its chart to the contract without a browser.
//
// The browser client (internal/webui, bindGrips) turns a grip's (cx, cy) into
// data units through the nearest data-grip-frame, and on every drag sends the
// whole point set of the leaf, undragged grips included. So a chart conforms when
// every grip, read back through its frame, lands on the leaf element it stands
// for. If it doesn't, dragging one grip moves the others, and the value under
// the pointer is not the value the notebook receives (#245).
package gripcheck

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"
)

// Point is a position in data units.
type Point struct{ X, Y float64 }

// frame is a parsed data-grip-frame: the plot rect in viewBox units (left, top,
// right, bottom) and the data values at its edges (xmin, xmax, ymin, ymax), ymin
// at the bottom.
type frame struct{ l, t, r, b, x0, x1, y0, y1 float64 }

func (f frame) data(vx, vy float64) Point {
	return Point{
		X: f.x0 + (vx-f.l)/(f.r-f.l)*(f.x1-f.x0),
		Y: f.y0 + (f.b-vy)/(f.b-f.t)*(f.y1-f.y0),
	}
}

// tol is the data-unit slack for a coordinate the chart printed rounded to whole
// viewBox units or finer: just over half a unit, scaled to the frame. A wrong pad
// or a wrong range misses by far more than this.
func (f frame) tol() Point {
	return Point{0.51 * math.Abs((f.x1-f.x0)/(f.r-f.l)), 0.51 * math.Abs((f.y1-f.y0)/(f.b-f.t))}
}

func parseFrame(s string) (frame, error) {
	fs := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' })
	if len(fs) != 8 {
		return frame{}, fmt.Errorf("data-grip-frame %q: want 8 numbers, have %d", s, len(fs))
	}
	var v [8]float64
	for i, f := range fs {
		x, err := strconv.ParseFloat(f, 64)
		if err != nil || math.IsInf(x, 0) || math.IsNaN(x) {
			return frame{}, fmt.Errorf("data-grip-frame %q: %q is not a finite number", s, f)
		}
		v[i] = x
	}
	fr := frame{v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7]}
	if fr.r == fr.l || fr.b == fr.t || fr.x1 == fr.x0 || fr.y1 == fr.y0 {
		return frame{}, fmt.Errorf("data-grip-frame %q: an empty rect or range maps nothing", s)
	}
	return fr, nil
}

type grip struct {
	at  Point // data units, through the frame
	tol Point
}

// grips parses svg and returns each data-grip handle, keyed "leaf:index", read
// through its nearest data-grip-frame. A grip with no frame is an error: the
// client would fall back to curvefit's legacy geometry.
func grips(svg string) (map[string]grip, error) {
	d := xml.NewDecoder(strings.NewReader(svg))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	var stack []*frame // the frame in force at each open element
	out := map[string]grip{}
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch e := tok.(type) {
		case xml.StartElement:
			var cur *frame
			if len(stack) > 0 {
				cur = stack[len(stack)-1]
			}
			if cur, err = element(e, cur, out); err != nil {
				return nil, err
			}
			stack = append(stack, cur)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

// element reads one start tag: a data-grip-frame on it replaces the inherited
// frame cur, and a data-grip on it is recorded in out through that frame. It
// returns the frame in force inside the element.
func element(e xml.StartElement, cur *frame, out map[string]grip) (*frame, error) {
	attr := map[string]string{}
	for _, a := range e.Attr {
		attr[a.Name.Local] = a.Value
	}
	if s, ok := attr["data-grip-frame"]; ok {
		f, err := parseFrame(s)
		if err != nil {
			return nil, err
		}
		cur = &f
	}
	ref, ok := attr["data-grip"]
	if !ok {
		return cur, nil
	}
	if cur == nil {
		return nil, fmt.Errorf("grip %q has no data-grip-frame on it or an ancestor", ref)
	}
	cx, err1 := strconv.ParseFloat(attr["cx"], 64)
	cy, err2 := strconv.ParseFloat(attr["cy"], 64)
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("grip %q: cx=%q cy=%q are not numbers", ref, attr["cx"], attr["cy"])
	}
	if _, dup := out[ref]; dup {
		return nil, fmt.Errorf("grip %q drawn twice", ref)
	}
	out[ref] = grip{at: cur.data(cx, cy), tol: cur.tol()}
	return cur, nil
}

// Check asserts that svg draws one grip per element of leaf, indexed 0 through
// len(want)-1 with none missing (the client sends the whole set, so a chart
// that draws only some elements hands Reconcile a short array), and that each
// grip, read through its data-grip-frame, lands on want[i].
func Check(t testing.TB, svg, leaf string, want []Point) {
	t.Helper()
	gs, err := grips(svg)
	if err != nil {
		t.Fatalf("grip contract: %v", err)
	}
	n := 0
	for ref := range gs {
		if strings.HasPrefix(ref, leaf+":") {
			n++
		}
	}
	if n != len(want) {
		t.Errorf("grip contract: leaf %q has %d grips, want one per element (%d)", leaf, n, len(want))
	}
	for i, w := range want {
		ref := leaf + ":" + strconv.Itoa(i)
		g, ok := gs[ref]
		if !ok {
			t.Errorf("grip contract: no grip %q", ref)
			continue
		}
		if math.Abs(g.at.X-w.X) > g.tol.X || math.Abs(g.at.Y-w.Y) > g.tol.Y {
			t.Errorf("grip contract: %s reads back as (%.4g, %.4g) through its frame, want (%.4g, %.4g)",
				ref, g.at.X, g.at.Y, w.X, w.Y)
		}
	}
}
