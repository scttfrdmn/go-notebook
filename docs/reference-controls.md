# Controls

*How a value becomes an interactive input, and which control it renders as. The decision is made by the value's **type** — the methods it carries — never by a directive. A directive ([see directives](reference-directives.html)) only refines an input that already exists.*

## What makes a value an input

A cell is an **input** (a "leaf") when it is a parameterless cell whose result the rest of the graph consumes, and whose type is *editable*. Editability is decided by capability — the methods the type implements — probed the same way the analyzer probes everything else. A plain scalar with no special methods is the simplest input: a number or a string.

```go
//notebook:slider min=-40 max=120 step=1
func celsius() (c int) { return 20 }     // a scalar input → slider / number box
```

You do not register an input or flag it. The type says whether it is one; the graph position says whether it is shown.

## The control types

Each control comes from a method the value's type carries. The analyzer classifies by capability, and the client renders the matching widget:

| Type carries… | Control | Meaning |
|---------------|---------|---------|
| (a bare number / string) | slider or text box | a scalar input; `//notebook:slider` refines its range |
| underlying `bool` | checkbox | a toggle |
| `Options()` + a scalar field | **select** | one choice from a list |
| `Options()` + a slice field | **multi** | many choices from a list |
| `Bounds()` | **range** | a from/to span (a two-handled slider) |
| a slice `Value` field + `Grip()` | **draggable** | direct-manipulation points you drag |
| a slice `Value` field of structs | **table** | an editable grid (columns from the struct's fields) |

The order matters: `Options()` wins over `Bounds()`, which wins over `Grip()`, which wins over a plain slice. This is why a value that is both choosable and bounded renders as a choice.

### The capability methods, exactly

There is no interface to import — the analyzer matches these method *shapes*
structurally, so the signatures below are the contract. Declare them on the
**value** receiver, and match the return types exactly:

```go
Options() []string        // select / multi — the choices
Bounds() (lo, hi float64) // range — float64 even for an integer range
Grip(i int) Ref           // draggable — the leaf-index handle for the i-th point
Reconcile(saved any) any  // how a saved value re-enters after a rebuild
```

The runtime reads the value back through a real Go interface
(`Bounds() (lo, hi float64)` etc.), so the **return types are the contract**.
`check` enforces this: a near-miss like `Bounds() (lo, hi int)` — named right,
shaped wrong — is reported as an error naming the actual and required signatures
(`cell "rate" declares Bounds() (int, int), but a control requires
Bounds() (float64, float64)`), so you learn it before you run, not from a silently
missing control. Match the signatures above exactly. (`Bounds`, `Options`, and
`Reconcile` are signature-checked; `Grip`'s `Ref` return is a type the notebook
defines, with no fixed engine contract, so only its presence is used — see the
[`draggable`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/draggable) recipe.)

## Cookbook — need this UI, write this shape

Each row links to a complete, buildable notebook in
[`examples/minimal/`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal)
— copy one and change the domain.

| Need this UI | Write this shape | Complete example |
|--------------|------------------|------------------|
| Number / text input | a parameterless cell returning a bare scalar: `func x() (n int)` | [`slider`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/slider), [`textinput`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/textinput) |
| Bounded slider | add `//notebook:slider min=… max=… step=…` | [`slider`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/slider) |
| Checkbox | return a `bool` scalar | [`checkbox`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/checkbox) |
| Select (one choice) | a type with `Options() []string` + a scalar `Value` field | [`selectbox`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/selectbox) |
| Multi-select | `Options() []string` + a **slice** `Value` field | [`multiselect`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/multiselect) |
| Range (from/to) | a type with `Bounds() (lo, hi float64)` | [`rangecontrol`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/rangecontrol) |
| Draggable points | a slice `Value` + a `Grip(i)` method, drawn as `Handle` grips in a `Render` | [`draggable`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/draggable) |
| Editable table | a type with a slice-of-struct `Value` field | [`table`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/table) |

A few specifics the table can't hold:

- **Use value receivers.** The probe reflects over the exact value a cell
  returns. A cell returns a value (`func v() (view T)`), and a value does not
  carry pointer-receiver methods — so `func (t T) Bounds()` is found but
  `func (t *T) Bounds()` is not. Declare the capability methods on the value
  receiver.
- **Numeric types.** Any Go numeric kind works as a scalar input, including named
  scalar types (`type Erlangs float64`) — the kind is read structurally, so a
  named type keeps its control.
- **`Bounds()` returns `float64`.** Even an integer range declares `Bounds() (lo,
  hi float64)`; the client rounds to the step.
- **What crosses the wire.** A saved selection arrives in `Reconcile` as a
  JSON-decoded value: a select as a `string`, a multi as `[]string`, a range as
  `[]float64`, a draggable as a flat `[]float64` (`[x0,y0,x1,y1,…]`, in data
  units — see [the grip contract](#draggable-grips--the-coordinate-contract)), a table as
  `[]map[string]any`. Type-assert it (see each example's `Reconcile`); if the
  assertion fails, return the fresh default — never keep a stale value.

## Bounds — a ranged slider

A type with a `Bounds()` method renders as a range control on its own — no directive needed.

```go
type Rate struct{ V, Lo, Hi int }
func (r Rate) Bounds() (lo, hi float64) { return float64(r.Lo), float64(r.Hi) }
```

The method returns `float64` even for an integer range — that is the exact
shape the runtime probes for (`Bounds() (lo, hi float64)`); a `Bounds() (lo, hi int)`
would be detected as a range by name but never deliver its bounds. See the
[`rangecontrol`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/rangecontrol) recipe.

## Options — select and multi

A type with `Options()` becomes a chooser. If its editable `Value` is a single value, it is a **select** (one choice); if a slice, a **multi** (several).

```go
type Pick struct{ Value string; All []string }
func (p Pick) Options() []string { return p.All }
```

## Draggable grips — the coordinate contract

A draggable is drawn by a different cell's `Render`: the view emits one SVG
element per leaf element, marked `data-grip="leaf:index"` (what `Ref.MarshalText`
returns) with its position in `cx`/`cy`. The client cannot know where your plot
sits in the SVG or what its axes mean, so the chart says so with one attribute,
on the `<svg>` or any ancestor of the grips:

```go
// data-grip-frame="left top right bottom  xmin xmax ymin ymax"
fmt.Fprintf(&b, `<svg viewBox="0 0 %g %g" data-grip-frame="%g %g %g %g %g %g %g %g">`,
	w, h, pad, pad, w-pad, h-pad, xmin, xmax, ymin, ymax)
```

The first four numbers are the plot rectangle in viewBox units. The last four
are the data values at its edges, with `ymin` at the **bottom** edge. With that,
a drag works like this:

1. The pointer goes to viewBox units through the SVG's own screen transform, so
   CSS scaling and letterboxing don't matter.
2. It goes from viewBox units to data units through the frame.
3. On every move the client sends the leaf's **whole** point set as a flat
   `[x0,y0,x1,y1,…]` in data units, in index order. The dragged grip is read from
   the pointer; every other grip from its drawn `cx`/`cy`, through its frame.

`Reconcile` therefore receives data units, which it pairs back into points. The
rules a chart has to keep follow from step 3:

- **Draw a grip for every element.** The set the client sends is the grips it
  finds, so a chart that draws only some elements hands `Reconcile` a short
  array. To hide one, keep the grip and add `display="none"`
  ([`bayes`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/bayes)
  draws only the observations in use, and carries the rest hidden).
- **A grip must read back as its element.** An undragged grip is sent back as
  its `cx`/`cy` through the frame. If the chart draws it somewhere the frame
  doesn't map back to its value, dragging one point moves the others.
  In this repo, `internal/gripcheck.Check` asserts both rules from an example's
  own test without a browser; every draggable example's `grip_contract_test.go`
  uses it.
- **Axes may follow the data.** A frame is per render, so a chart may rescale as
  the drag changes the data
  ([`lotka`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/lotka)'s
  phase portrait fits the orbit its dragged start point sets). The client reads a
  drag in the frame of the render the user grabbed, frozen until release. If it
  re-read each move through the latest frame, the axes would grow, the same
  pointer position would mean a bigger value, and the point would run away.
- **A constrained axis is the notebook's job.** The client always sends both
  coordinates. A grip that should move only vertically (clt's population bars)
  keeps its x in `Reconcile`.

With no `data-grip-frame` the client falls back to the geometry it once
hard-coded: a 40-unit pad over a 0..1 domain on both axes. It fits exactly one
chart (curvefit's original), so don't rely on it; `gripcheck` rejects a grip
without a frame.

One open edge: a draggable whose default is a random draw keeps its dragged
positions when the seed changes, because the arity, the only sameness test, is
unchanged
([#268](https://github.com/scttfrdmn/go-notebook/issues/268)).

## Reconcile — stateful widgets

A widget that carries state across edits (the current selection, the dragged positions, the table rows) implements `Reconcile(saved any) any`: given the value that arrived over the wire, it returns the reconciled widget. This is how a `Multi`, a `Range`, a `Table`, or a draggable keeps its state as the notebook recomputes. `Reconcile` is not what *makes* something an input (`Bounds`/`Options` do that) — it is how a stateful input survives a wave.

```go
type Series struct{ CSV string }
func (s Series) Reconcile(saved any) any {
	if str, ok := saved.(string); ok {
		return Series{CSV: str}
	}
	return s
}
```

## The degradation ladder

Every richer control degrades to a simpler one without losing correctness. A draggable is still a set of numbers you can type; a select is still a value. Strip the widget methods and you get a plain scalar input — the value still flows through the graph. **Losing the control costs interaction polish, never the computation.** The same ladder governs [rendering](reference-rendering.html) on the output side.
