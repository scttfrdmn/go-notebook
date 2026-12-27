package engine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestHeadRestoreRetypesAndDrops pins Head.Restore (#265): restored JSON values
// are retyped through the coercer, a value the coercer rejects is dropped (its
// leaf falls back to the source default) and returned as an error, and neither
// the epoch nor the file changes.
func TestHeadRestoreRetypesAndDrops(t *testing.T) {
	path := filepath.Join(t.TempDir(), "head.json")
	const saved = `{"c":120,"gone":"x"}`
	if err := os.WriteFile(path, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := OpenHead(path)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := h.Get("c"); v != float64(120) {
		t.Fatalf("premise: JSON restores c as float64 120, got %#v", v)
	}
	errs := h.Restore(func(leaf LeafID, raw any) (any, error) {
		if leaf != "c" {
			return nil, errors.New("unknown leaf " + string(leaf))
		}
		return int(raw.(float64)), nil
	})
	if v, _ := h.Get("c"); v != 120 {
		t.Errorf("c = %#v after Restore, want int 120", v)
	}
	if _, ok := h.Get("gone"); ok {
		t.Error("a value the coercer rejected must be dropped")
	}
	if len(errs) != 1 {
		t.Errorf("want 1 error (gone), got %v", errs)
	}
	if h.Epoch() != 0 {
		t.Errorf("Restore bumped the epoch to %d", h.Epoch())
	}
	if b, _ := os.ReadFile(path); string(b) != saved {
		t.Errorf("Restore rewrote the head file: %s", b)
	}
}
