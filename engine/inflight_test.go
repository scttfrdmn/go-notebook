package engine

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// rendezvousGraph is a root feeding n sibling cells that each wait (up to
// timeout) until all n have STARTED. If the scheduler really runs siblings
// concurrently, every one of them is in flight at the same moment, so the peak
// is exactly n. Run one at a time, each waits alone and gives up.
func rendezvousGraph(n int, timeout time.Duration) []Node {
	var arrived sync.WaitGroup
	arrived.Add(n)
	all := make(chan struct{})
	go func() { arrived.Wait(); close(all) }()
	nodes := []Node{fnNode{id: "root", in: []Symbol{"x"}, out: []Symbol{"r"},
		run: func(_ context.Context, m Inputs) (Outputs, error) { return Outputs{"r": m["x"]}, nil }}}
	for i := range n {
		out := Symbol(fmt.Sprintf("s%d", i))
		nodes = append(nodes, fnNode{id: CellID(fmt.Sprintf("sib%d", i)), in: []Symbol{"r"}, out: []Symbol{out},
			run: func(_ context.Context, m Inputs) (Outputs, error) {
				arrived.Done()
				select {
				case <-all:
				case <-time.After(timeout):
				}
				return Outputs{out: m["r"]}, nil
			}})
	}
	return nodes
}

func runPeak(t *testing.T, nodes []Node, serial bool) int {
	t.Helper()
	head := NewHead()
	head.Set("x", 1)
	rt := NewRuntime(Config{Nodes: nodes, Leaves: []LeafID{"x"}, Serial: serial}, head, NewMemoStore())
	rt.RunAll(context.Background())
	return rt.PeakInFlight()
}

// TestPeakInFlightReachesFanOut: n independent siblings are all in flight at
// once, so the peak is exactly n (the root ran alone in an earlier level).
func TestPeakInFlightReachesFanOut(t *testing.T) {
	const n = 6
	if got := runPeak(t, rendezvousGraph(n, 5*time.Second), false); got != n {
		t.Fatalf("PeakInFlight = %d, want %d: the siblings did not all run concurrently", got, n)
	}
}

// TestPeakInFlightSerialIsOne is the neuter: under --serial the same graph runs
// one body at a time, so the peak collapses to 1 whatever the fan-out width.
func TestPeakInFlightSerialIsOne(t *testing.T) {
	if got := runPeak(t, rendezvousGraph(6, 20*time.Millisecond), true); got != 1 {
		t.Fatalf("serial PeakInFlight = %d, want 1", got)
	}
}
