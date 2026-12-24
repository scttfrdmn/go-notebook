package ensemble

import "testing"

// goldenN and goldenFingerprint pin the whole ensemble's output bits at a small
// step count. The value was computed on darwin/arm64 (which fuses x*y+z into FMA
// wherever the spec allows) and under wasip1 (which never does), and the two
// agreed. CI runs this on linux/amd64 and linux/arm64 too, so a kernel edit that
// lets the compiler fuse a product shows up here as a mismatch on arm64.
const (
	goldenN           = 300
	goldenFingerprint = "3f40245dc5f4d97c"
)

func all(n int) Ensemble {
	return summary(mitosis(n), coral(n), maze(n), spots(n), worms(n), holes(n), chaos(n), waves(n))
}

func TestFingerprintIsPinnedAcrossTargets(t *testing.T) {
	if got := all(goldenN).Fingerprint; got != goldenFingerprint {
		t.Fatalf("fingerprint at n=%d = %s, want %s: the kernel's bits changed "+
			"(an un-wrapped product fused into an FMA, or the model itself changed)",
			goldenN, got, goldenFingerprint)
	}
}

// TestPinIsNotTheSeed guards the golden test against a kernel that does
// nothing: the hash must move with the step count, so it can't be the hash of
// the initial field.
func TestPinIsNotTheSeed(t *testing.T) {
	seed := run("x", 0.0367, 0.0649, 0).Hash
	if h := run("x", 0.0367, 0.0649, goldenN).Hash; h == seed {
		t.Fatalf("hash after %d steps equals the seed's: the simulation didn't run", goldenN)
	}
	if run("x", 0.0367, 0.0649, goldenN).Hash == run("x", 0.0367, 0.0649, goldenN+1).Hash {
		t.Fatal("one more step left the field's bits unchanged")
	}
}

// TestRegimesDiffer: the eight cells really are eight different workloads, not
// one computed eight times.
func TestRegimesDiffer(t *testing.T) {
	seen := map[string]string{}
	for _, p := range all(goldenN).Patterns {
		if prev, dup := seen[p.Hash]; dup {
			t.Errorf("%s and %s produced the same field", prev, p.Name)
		}
		seen[p.Hash] = p.Name
	}
	if len(seen) != 8 {
		t.Errorf("want 8 distinct regimes, got %d", len(seen))
	}
}

// TestExactFieldsAgreeWithFloats: Active and MeanPPB are the exact restatements
// of Coverage and Mean; if they drift apart, one of them is wrong.
func TestExactFieldsAgreeWithFloats(t *testing.T) {
	for _, p := range all(goldenN).Patterns {
		if got := float64(p.Active) / (grid * grid); got != p.Coverage {
			t.Errorf("%s: Active/cells = %v, Coverage = %v", p.Name, got, p.Coverage)
		}
		if d := float64(p.MeanPPB) - p.Mean*1e9; d < -0.5 || d > 0.5 {
			t.Errorf("%s: MeanPPB %d is not Mean %v rounded to ppb", p.Name, p.MeanPPB, p.Mean)
		}
	}
}

func TestHex16Pads(t *testing.T) {
	for u, want := range map[uint64]string{0: "0000000000000000", 0xab: "00000000000000ab", ^uint64(0): "ffffffffffffffff"} {
		if got := hex16(u); got != want {
			t.Errorf("hex16(%#x) = %q, want %q", u, got, want)
		}
	}
}
