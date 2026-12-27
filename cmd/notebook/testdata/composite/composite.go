// composite is the fixture for TestBatchSetCompositeLeaf: lego's shape (a
// generic Multi[T] leaf whose options are derived from an upstream cell, with a
// filtering Reconcile) without lego's network fetch. The test used to build
// lego itself, and a transient failure fetching lego's CSV read as "the
// composite --set did not flow" (#263).
//
//go:notebook
package composite

import "slices"

type Theme string

func (t Theme) Label() string { return string(t) }

type Item struct {
	Name  string
	Theme Theme
}

// The data, in memory.
func items() (all []Item) {
	return []Item{
		{"a", "City"}, {"b", "City"}, {"c", "Space"}, {"d", "Castle"}, {"e", "Space"},
	}
}

// Themes to include. The options are derived from the data, so this leaf has a
// parameter.
func themePicker(all []Item) (themes Multi[Theme]) {
	var opts []Theme
	for _, it := range all {
		if !slices.Contains(opts, it.Theme) {
			opts = append(opts, it.Theme)
		}
	}
	slices.Sort(opts)
	return Multi[Theme]{All: opts, Value: opts}
}

// Items in the chosen themes.
func subset(all []Item, themes Multi[Theme]) (rows []Item) {
	for _, it := range all {
		if slices.Contains(themes.Value, it.Theme) {
			rows = append(rows, it)
		}
	}
	return rows
}

// Multi is lego's multi-select: options plus a selection, reconciled by
// filtering the saved labels against the fresh options.
type Multi[T interface{ Label() string }] struct {
	All   []T
	Value []T
}

func (m Multi[T]) Options() []string { return labels(m.All) }

func (m Multi[T]) Reconcile(saved any) any {
	sel, ok := saved.([]string)
	if !ok {
		return m
	}
	var kept []T
	for _, opt := range m.All {
		if slices.Contains(sel, opt.Label()) {
			kept = append(kept, opt)
		}
	}
	m.Value = kept
	return m
}

type WidgetView struct {
	Value   any
	Options []string
}

func (m Multi[T]) WidgetView() WidgetView {
	return WidgetView{Value: labels(m.Value), Options: labels(m.All)}
}

func labels[T interface{ Label() string }](in []T) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = v.Label()
	}
	return out
}
