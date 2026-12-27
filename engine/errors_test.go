package engine

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

// TestErrorsTracksTheLatestRun pins Runtime.Errors (#264), which a headless run
// reports and exits non-zero on: it lists the cells whose most recent run
// failed, clears a cell when it succeeds, and clears it when it is merely
// blocked, so an old error is never reported for a cell that didn't run.
func TestErrorsTracksTheLatestRun(t *testing.T) {
	// x -> up -> mid -> down. up fails when x == 3; mid fails when x == 1.
	up := fnNode{
		id: "up", in: []Symbol{"x"}, out: []Symbol{"u"},
		run: func(_ context.Context, in Inputs) (Outputs, error) {
			if in["x"].(int) == 3 {
				return nil, errors.New("up failed")
			}
			return Outputs{"u": in["x"]}, nil
		},
	}
	mid := fnNode{
		id: "mid", in: []Symbol{"u"}, out: []Symbol{"m"},
		run: func(_ context.Context, in Inputs) (Outputs, error) {
			if in["u"].(int) == 1 {
				return nil, errors.New("mid failed")
			}
			return Outputs{"m": in["u"]}, nil
		},
	}
	down := fnNode{
		id: "down", in: []Symbol{"m"}, out: []Symbol{"d"},
		run: func(_ context.Context, in Inputs) (Outputs, error) {
			return Outputs{"d": in["m"]}, nil
		},
	}
	rt := NewRuntime(Config{
		Nodes:  []Node{up, mid, down},
		Leaves: []LeafID{"x"},
		Levels: [][]CellID{{"up"}, {"mid"}, {"down"}},
	}, NewHead(), NewMemoStore())
	ctx := context.Background()

	steps := []struct {
		x    int
		want map[CellID]string
	}{
		{1, map[CellID]string{"mid": "mid failed"}}, // down is blocked, not listed
		{2, map[CellID]string{}},                    // mid succeeds: cleared
		{1, map[CellID]string{"mid": "mid failed"}},
		{3, map[CellID]string{"up": "up failed"}}, // mid is blocked now: its old error must go
	}
	for _, s := range steps {
		rt.Set(ctx, "x", s.x)
		if got := rt.Errors(); !reflect.DeepEqual(got, s.want) {
			t.Errorf("after x=%d: Errors() = %v, want %v", s.x, got, s.want)
		}
	}
}
