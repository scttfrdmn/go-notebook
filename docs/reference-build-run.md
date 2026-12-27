# Build & run

*The three toolchain verbs, the flags a built binary understands, and the one file / three topologies idea: the same notebook is an interactive browser app, a headless batch job, and a served page — distinguished only by where you point the compiler.*

## The three verbs

The toolchain is `go tool notebook` (after `go get -tool …`) or `go run github.com/scttfrdmn/go-notebook/cmd/notebook`:

```bash
go tool notebook check .    # analyze — print the dependency graph, report errors
go tool notebook run   .    # build and serve in a browser; edit the source, it rebuilds
go tool notebook build .    # compile a standalone binary
```

### `check`

Analyzes the notebook and prints the derived dependency graph — every cell, its inputs (with the producer each wires to), and its output. It is how you see the graph without running anything, and how wiring errors surface with a pointed message. `--timing` prints the graph-derivation wall time.

For the two-cell `hello` notebook, success looks like:

```
graph: 2 cells

  celsius  [pure]
    label: Temperature in Celsius.
    out  c float64

  fahrenheit  [pure]
    label: Temperature in Fahrenheit — wired in by the parameter name `c`.
    in   c float64  <- celsius
    out  f float64
```

The `<- celsius` on `fahrenheit`'s input is the edge — the graph read back to you. A wiring mistake prints a pointed diagnostic here instead (see [troubleshooting](troubleshooting.html)).

The `[pure]` tag is the analyzer reporting that it proved each cell a pure function of its inputs — no I/O, no clock, no global state — so the engine can cache the result and skip recomputing it while nothing upstream changes. A cell that reads a file, the time, or randomness is marked `[impure]` and always recomputes (see the [`csv-native`](https://github.com/scttfrdmn/go-notebook/tree/main/examples/minimal/csv-native) recipe, whose file-reading `rows` cell is `[impure]`). Purity is derived, never declared — you never annotate it.

### `run`

Builds the notebook, serves it over HTTP, and **opens it in your browser** — then rebuilds on every source edit. This is the one command for "compile and run interactively": `go tool notebook run ./mynotebook`. Flags: `--addr` (listen address, default `127.0.0.1:8080`), `--no-open` (serve but don't launch a browser), `--timing`.

### `build`

Compiles the notebook. Flags:

| Flag | Meaning |
|------|---------|
| `-o <path>` | output path (a binary, a directory for `--target=wasm`, a `.wasm` file for `--target=wasip1`) |
| `-target native\|wasm\|wasip1` | native binary (default), a self-contained browser host directory, or a batch-only WASI module |
| `--showcase` | (wasm) lead with the dependency graph open — for gallery demos |
| `--timing` | print codegen + compile wall time |

## The built binary's flags

A native binary you built is itself runnable, with its own flags:

```bash
./tempconv                          # serve it (like `run`, but the standalone binary)
./tempconv --headless --json        # run once, print final cell values as JSON, exit
./tempconv --headless --set c=100 --json   # override an input by its RESULT name
```

| Flag | Meaning |
|------|---------|
| `--headless` | run once and exit, no server |
| `--json` | print final cell values as JSON (implies `--headless`) |
| `--set leaf=value` | override an input by its result name; repeatable |
| `--addr` | listen address when serving |
| `--head <file>` | where slider positions persist between runs |
| `--serial` | run cells one at a time instead of fanning sibling cells out to goroutines |
| `--token` | require an access token on the served endpoints (see [ports](reference-ports.html)) |

`--set` names the input by its **result name** — the same name that is the edge in the graph. `--set c=100` sets the cell whose result is `c`.

A **headless** run (`--headless`/`--json`) is a pure function of the source and its `--set` overrides: it starts from a fresh head and does **not** read a `notebook-head.json` in the working directory, so the same binary and flags always emit the same result — the reproducibility the provenance record claims. A **served** (interactive) run does load and persist that file, so slider positions survive a restart. Pass `--head <file>` explicitly to opt a headless run back into a saved head — the deliberate, reproducible-by-path case.

A `--json` run prints the final values (and a provenance record):

```json
{
  "provenance": {"sourceHash":"56f8…19bc","commit":"77cd3cc","dirty":true,"builtAt":"2026-07-19T11:03:31Z","goVersion":"go1.26.5"},
  "values": {
    "c": 20,
    "f": 68
  }
}
```

Keys under `values` are result names, so a downstream tool reads `f` the same way a cell wired to `f` does.

### When a cell fails

A cell that returns an error fails a headless run. Each failed cell is named on stderr, and the process **exits 1**, so a scheduler or a pipeline sees the failure. With `--json`, the output gains an `errors` object, cell to message:

```bash
./errorcell --json --set c=4      # negative discriminant: roots has no real solution
notebook: cell roots failed: negative discriminant: no real roots
```

```json
{
  "provenance": {"sourceHash":"…","commit":"…","dirty":false,"builtAt":"…","goVersion":"go1.27.5"},
  "values": {
    "a": 1,
    "b": 0,
    "c": 4,
    "d": -16
  },
  "errors": {"roots":"negative discriminant: no real roots"}
}
```

Cells that don't depend on the failure keep their values (`d` above). Cells downstream of it are blocked: they have no value and aren't listed, because the failure that blocked them is. A run with no failures has no `errors` key at all and exits 0.

A saved head (`--head`, or the `notebook-head.json` a served run keeps) is retyped when it loads, through the same coercion `--set` uses. A saved value that no longer fits its leaf, because the leaf was renamed or its type changed, is ignored with a note on stderr, and that leaf starts from its source default.

### Watching the scheduler

Cells that don't depend on each other sit on the same level of the graph, and the scheduler runs each level's cells concurrently, one goroutine apiece. Set `NOTEBOOK_STATS=1` and a headless run prints one line on **stderr** after it finishes (stdout is untouched, so `--json` output stays clean):

```bash
NOTEBOOK_STATS=1 ./ensemble --json >/dev/null
{"event":"stats","gomaxprocs":14,"peakInFlight":8,"serial":false,"wallMs":110}
```

`peakInFlight` is the most cells that were running at the same moment. It counts **concurrency, not parallelism**: a cell is in flight from when it starts until it returns, whether or not it has a core. Natively the eight sibling cells of [ensemble](https://github.com/scttfrdmn/go-notebook/tree/main/examples/ensemble) read 8 even at `GOMAXPROCS=1`; what changes is the wall time (110 ms on 14 cores, about 800 ms on one, measured on an M4 Pro). `--serial` reads 1 with identical output. To see parallelism, compare `wallMs` across `GOMAXPROCS` values, not `peakInFlight`.

## One file, three topologies

The same notebook file compiles three ways, differing only in the compiler target:

- **Interactive (WASM):** `build -target=wasm` → a directory you serve over HTTP; the notebook runs entirely client-side, no server. Getting that directory online — the required MIME type, caching, GitHub Pages / S3 / static hosts — is [publish & deploy](deployment.html).
- **Headless (batch):** the native binary with `--headless --json` → run once, emit values; `scp` it to a cluster and `sbatch` it.
- **Served (HTTP):** `run`, or the native binary serving → a live page backed by the process.

A fourth target is a variant of headless rather than a new topology: `build -target=wasip1` compiles the **same** native main for `GOOS=wasip1 GOARCH=wasm`, one `.wasm` module that any WASI runtime runs. It is batch only. WASI has no sockets, so the module can't serve, and started without `--headless` or `--json` it says so and exits 2:

```bash
go tool notebook build -target=wasip1 -o ensemble.wasm ./examples/ensemble
wazero run ensemble.wasm --json --set n=300      # or: wasmtime run ensemble.wasm --json --set n=300
```

On a stock WASI runtime the module has one thread, so sibling cells take turns (`peakInFlight` 1). The values are the ones the native binary prints, bit for bit, as long as the cells' arithmetic doesn't depend on FMA fusion; see the note on [ensemble](https://github.com/scttfrdmn/go-notebook/tree/main/examples/ensemble) for how a notebook guarantees that.

(These are three **build targets**. The design doc counts topologies on a different axis — a *toolchain × compute* 2×2 (local/local, local/remote, remote/remote, remote/browser) — so it says "four." Same system, two framings: three ways to compile the file, four places the compiler and the compute can sit. See [the design](design.html) for the 2×2.)

## The WASM portability gate

A notebook compiles to the browser only if **no cell's call graph reaches `net`, `os`, or cgo** — there is no browser equivalent. The toolchain derives this from the graph; you do not annotate it. `build -target=wasm` refuses a notebook that isn't portable and names the offending cells.

A common false positive: a cell that calls `fmt` on a number is flagged, because `fmt` transitively reaches `os`. The fix is to keep `fmt` in a `Render()` method (not a cell) — see [rendering](reference-rendering.html) — or use `strconv` in the cell body.

`build -target=wasip1` has a gate of its own, derived the same way from the call graph, and it is a **different** rule: WASI has a filesystem, clocks and randomness, so `os` is allowed, but it has no sockets and no processes, so a cell that reaches `net`, `net/http` or `os/exec` is refused, by name. A notebook that reads a file can't go to the browser but can go to WASI; one that fetches over HTTP can go to neither.

## Provenance

Every headless run and every built page carries a provenance record — see [provenance](reference-provenance.html) — so a figure can be traced to the exact source and toolchain that produced it.

## Getting it online

A `--target=wasm` build is a directory of static files. [Publish & deploy](deployment.html) covers serving it — the three emitted files, the one required `application/wasm` MIME type, the caching rule, GitHub Pages / S3+CloudFront / any static host, and a copy-paste GitHub Actions workflow.
