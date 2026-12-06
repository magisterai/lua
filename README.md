# Lua 5.5 for Go

The project is a Lua 5.5 runtime written in Go. A Go application embeds it to run Lua scripts. It compiles
Lua source to verified bytecode and runs the bytecode on explicit call frames, so a Lua call does not use a
Go stack frame. It uses only the Go standard library.

## What problem does this solve?

An application that runs Lua scripts has these requirements:

- The scripts must behave as the Lua 5.5 reference manual specifies.
- The scripts must run fast and use little memory.
- The application must control what a script can use and how long a script can run.

The C implementation of Lua is fast and is the reference for the language. A Go application must call the C
implementation through cgo. The C implementation then runs outside the Go runtime, so the Go memory manager,
the Go scheduler and Go contexts do not apply to it.

The project measured two Lua implementations written in Go. One implements Lua 5.1 and the other implements
Lua 5.2. The two implementations take approximately five times as long as this runtime to run the same
workloads.

This runtime addresses the three requirements:

- The runtime conforms to C Lua 5.5.1. It passes all 26 files of the C Lua test suite that test the language
  and the standard libraries. It gives the same result as C Lua for 2,397 comparison chunks. See
  [Conformance](#conformance).
- The runtime is fast. The median time is 1.9 times the time of C Lua 5.5.1 in 30 workloads. The median
  time is approximately one fifth of the time of the two Go implementations. A workload that has run before
  allocates no memory in 28 of the 30 workloads. See [Performance](#performance).
- The application controls the script. A script has only the libraries that the application lists. A script
  cannot catch the instruction limit or the memory limit. A call stops when its context ends. See
  [A controlled environment](#a-controlled-environment).

## Conformance

The runtime implements the Lua 5.5 language and all ten standard libraries: base, coroutine, debug, io, math,
os, package, string, table and utf8. The reference for its behavior is C Lua 5.5.1, the implementation from
the authors of Lua. The language is specified in the
[reference manual](refrences/documents/lua-5.5-reference-manual.md).

### The C Lua test suite

The authors of Lua publish the test suite that they use for C Lua. The runtime passes all 26 files of the
suite that test the language and the standard libraries.

- The other eight files of the suite are not tests of the language. They test the standalone interpreter,
  the C API and the C allocator, need gigabytes of memory, or are the driver and two modules that other
  files load.
- Three of the 26 files have one assertion removed. Each removed assertion checks that two equal strings are
  different objects. In this runtime, equal strings are the same object.
- The suite runs with its own `_port` and `_soft` switches. The switches omit the tests that depend on the
  platform and the tests that run for a long time.

### Comparison with C Lua

- The tests run 2,397 chunks in this runtime and compare each result with the result from C Lua. The results
  must be the same. If C Lua raises an error, the error message and the position must be the same.
- The repository stores the C Lua results, so each test run makes the comparison.
- An error message names the same variable as C Lua. A line hook gets the same lines as C Lua.
- The project fuzzes the libraries. One fuzz target computes the math functions a second time in Go. One
  fuzz target compares the table functions with a model. One fuzz target calls the library functions with
  arguments of each type.

### Differences

The file [TODO.md](TODO.md) lists the differences from C Lua and the reason for each difference. The largest
differences are these:

- The runtime does not load C modules.
- A dumped function is not in the C Lua format.
- The runtime has one collector.
- A stack overflow occurs at a different depth.

## Performance

The table compares four engines. Each engine compiles and runs the same 30 workloads. The engines are this
runtime, C Lua 5.5.1, GopherLua (Lua 5.1), and Shopify go-lua (Lua 5.2). The times are in
microseconds for one call of the workload. Each time is the median of nine samples.

| Workload | This runtime | C Lua 5.5.1 | Times C | GopherLua | Shopify go-lua |
| --- | ---: | ---: | ---: | ---: | ---: |
| Numeric | 12.2 | 7.7 | 1.59 | 96.2 | 109.4 |
| Array | 18.4 | 10.3 | 1.79 | 125.2 | 138.8 |
| Field | 19.4 | 10.2 | 1.90 | 152.1 | 175.9 |
| LuaCall | 76.2 | 31.2 | 2.44 | 306.4 | 298.7 |
| HostCall | 69.8 | 29.8 | 2.34 | 284.7 | 208.1 |
| WhileLoop | 18.3 | 13.4 | 1.37 | 91.1 | 103.5 |
| Float | 17.4 | 5.7 | 3.05 | 95.9 | 110.7 |
| Branches | 31.8 | 16.8 | 1.89 | 359.0 | 407.0 |
| ArrayWrite | 29.6 | 17.3 | 1.71 | 222.3 | 224.2 |
| HashMiss | 40.7 | 22.5 | 1.81 | 191.9 | 173.9 |
| Sparse | 26.5 | 13.3 | 1.99 | 167.7 | 255.5 |
| GenericFor | 35.7 | 38.1 | 0.94 | 370.6 | 204.9 |
| ClosureCall | 82.4 | 36.8 | 2.24 | 323.4 | 307.1 |
| MethodCall | 133.1 | 69.1 | 1.93 | 563.0 | 685.8 |
| TailCall | 2.3 | 1.1 | 2.12 | 4.1 | 4.7 |
| Varargs | 134.1 | 64.7 | 2.07 | 475.7 | 465.7 |
| MultipleResults | 89.1 | 42.8 | 2.08 | 381.3 | 369.4 |
| StringCompare | 32.6 | 43.3 | 0.75 | 169.9 | 139.1 |
| ProtectedSuccess | 164.4 | 97.2 | 1.69 | 605.8 | 859.2 |
| ProtectedFailure | 27.1 | 16.6 | 1.63 | 459.0 | n/a |
| HostReentry | 202.1 | 78.2 | 2.58 | 565.6 | 669.9 |
| StringMethod | 108.6 | 49.2 | 2.21 | 418.8 | 393.8 |
| StringByte | 135.0 | 67.8 | 1.99 | 654.5 | 663.1 |
| StringSub | 201.5 | 100.9 | 2.00 | 908.8 | 993.9 |
| StringFormat | 74.0 | 132.2 | 0.56 | 755.8 | 356.9 |
| StringFind | 208.5 | 120.8 | 1.73 | 1125.1 | n/a |
| StringMatch | 134.7 | 78.1 | 1.72 | 991.7 | n/a |
| StringGsub | 195.4 | 128.3 | 1.52 | 1015.3 | n/a |
| StringGmatch | 337.8 | 177.0 | 1.91 | 975.9 | n/a |
| StringUpper | 69.2 | 72.0 | 0.96 | 196.7 | 210.3 |

- The median time of this runtime is 1.89 times the time of C Lua. The range is 0.56 to 3.05.
- The runtime is faster than C Lua in four workloads: StringFormat, StringCompare, GenericFor and
  StringUpper.
- GopherLua takes 1.8 to 17 times as long as this runtime. The median is 4.9 times.
- Shopify go-lua takes 2.0 to 13 times as long as this runtime in the 25 workloads that it can run. The
  median is 4.9 times.

The [performance notes](performance/README.md) give the method and the raw records. The
[four-engine comparison](tools/reference/README.md) gives the procedure to run the comparison. The project
measures each change to the interpreter against the previous build. The
[performance record](performance/conformance.md) gives the cost of each feature.

### Memory

The four-engine comparison also records the Go memory that each call of a workload allocates.

| Engine | Smallest | Median | Largest |
| --- | ---: | ---: | ---: |
| This runtime | 0 | 0 | 74 KB |
| GopherLua | 1 KB | 128 KB | 2,087 KB |
| Shopify go-lua, 25 workloads | 2 KB | 131 KB | 721 KB |

- A workload that has run before allocates no Go memory when it runs again, in 28 of the 30 workloads. The
  tests check this.
- The two workloads that allocate are ProtectedFailure and StringGmatch. A failed protected call allocates
  128 bytes. A `gmatch` loop allocates 144 bytes when it starts.
- A new state uses approximately 2 KB of Go memory. A state with the base library uses approximately 14 KB.
  A state with the base, string, table and math libraries uses approximately 35 KB. A state with all ten
  libraries uses approximately 64 KB.
- A Lua value is 16 bytes and contains no Go pointer.
- The collector is incremental. A collector step pauses a program for 8 to 75 µs when the heap holds ten
  thousand to one million tables.
- The application can set a memory limit for a state. See
  [How long a script can run](#how-long-a-script-can-run).

## Example and embedding

The example runs a script that does not return. The application lists the libraries, sets the limits and
sets a deadline. The example omits error handling. The file `example_test.go` contains the complete example,
and the test suite runs it.

```go
program, _ := lua.Compile("tool.lua", `
    local total = 0
    while true do total = total + price("widget") end
`)
state := lua.NewState()
defer state.Close()
state.SetLimits(1<<40, 200) // the deadline limits this script; the call depth is 200 at most
state.SetMemoryLimit(8 << 20)

host := lua.NewLibrary("", func(state *lua.State, members lua.Value) error {
    return state.SetFunctions(members, map[string]lua.HostFunction{
        "price": func(call lua.CallContext) (int, error) { return call.Return(lua.Integer(3)) },
    })
})
// the script has only these libraries: no io, no os, no debug and no require.
environment, _ := state.NewEnvironment(lua.Base, library.String, library.Table, host)
loaded, _ := state.LoadWithEnvironment(program, environment)
defer loaded.Close()
chunk, _ := loaded.Function(0)

ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
defer cancel()
_, err := state.CallWithContext(ctx, chunk, nil, nil)

errors.Is(err, context.DeadlineExceeded) // true
lua.Traceback(err)                       // stack traceback: ... tool.lua:3: in main chunk
```

### Embedding notes

- The runtime is a Go library. The project has no command-line interpreter.
- Use `Compile(name, source)` and `State.Load`, or use `State.LoadWithEnvironment` to supply an environment.
  The file `example_test.go` shows the complete sequence.
- `Program.Listing()` prints the instructions of a compiled chunk. The opcode constructors are not public
  API.
- An object value is a borrowed handle. Use `State.Retain` if the application must keep an object alive
  across a collection. Close each state explicitly.
- `State.NewUserdata` wraps a Go value for a script. See [userdata](documentation/architecture/userdata.md).
- `State.NewCoroutine` and `State.Resume` run a coroutine from the application, one yield at a time. A host
  function yields with `CallContext.Yield`.
- `State.NewEnvironment` makes the table of globals for a script from the libraries that the application
  lists. The libraries are `lua.Base`, `lua.Coroutine`, `lua.Debug`, `lua.Package`, the `String`, `Table`,
  `Math`, `UTF8`, `IO` and `OS` libraries of package `library`, and the libraries of the application.
- `print` writes to the standard output of the process unless `State.SetOutput` sets a different writer.
- A host function can call Lua through `CallContext.Call`. The call uses the limits of the call in progress.
- `State.CallWithContext` runs a call with a `context.Context`. A host function reads the context with
  `CallContext.Context`. See [contexts](documentation/architecture/contexts.md).
- An error that returns to Go owns a root for its Lua value. Close the `Error` after use. See
  [calls and error ownership](documentation/architecture/continuations.md).
- `lua.Traceback` returns the stack of the script at the error. See
  [tracebacks](documentation/architecture/tracebacks.md).

## A controlled environment

The runtime is for an application that does not fully trust the scripts that it runs. An example is an agent
that writes a tool and then runs it. The application gives the script a budget and a deadline. If the script
fails, the application gets an error and continues.

The [example](#example-and-embedding) sets the list of libraries, the limits and a deadline for a script.
The subsections that follow describe each control.

### What a script can use

- A state does not read files, the clock, environment variables or processes unless the application gives
  it a library that does.
- The application opens each library by name. `Only` and `Without` limit a library to selected functions.
- A state can give different environments to different scripts.
- The application supplies the files, the clock and the command runner that the `io` and `os` libraries use.
  If the application supplies none, a script cannot use them.
- The `require` function reads modules through a function that the application supplies.
- The runtime does not load C modules.
- A binary chunk loads only in the process that wrote it. A script cannot give the interpreter instructions
  that the compiler did not make.
- The runtime code does not use the Go `unsafe` package.

### How long a script can run

- Each call has an instruction limit and a call-depth limit. The application can also set a memory limit
  for a state.
- A script cannot catch the instruction limit or the memory limit. `pcall` does not catch them, and
  `__close` handlers do not run.
- The application can give a call a `context.Context`. If the context is cancelled or its deadline passes,
  the call stops.
- A call stops 7 to 21 µs after cancellation in a loop. A call stops approximately 1 ms after cancellation
  in a string function.
- A context adds 16 ns to the start of a call.
- A host function can give a shorter deadline to a part of a script. If that part exceeds its deadline, the
  host function gets an error and the script continues.
- The library functions use the instruction budget of the call. The runtime stops a pattern that backtracks
  without end.
- If a script recurses too deeply, the script gets a Lua error. The Go stack does not overflow.

### What the application learns when a script stops

An error that stops a call includes the Lua stack of the script. This applies to a limit, to a deadline and
to an error that the script raises. `lua.Traceback(err)` returns the stack as text.

### How a script waits for the application

A script can wait for the application and not occupy a goroutine. The application runs the script as a
coroutine. A host function yields a request to the application. The application resumes the script with the
result.

### Known limit

If a script reads from a file that has no data yet, the read blocks until the file returns. A context does
not interrupt the read. See [contexts](documentation/architecture/contexts.md) and
[the io and os libraries](documentation/architecture/io-os-libraries.md).

## Layout

The repository has these packages:

- `lua`, the root package, is the runtime and the embedding interface. The package contains the values, the
  heap, the collector, the interpreter, and the base, coroutine, debug and package libraries.
- `library` contains the string, table, math, utf8, io and os libraries. The libraries use only the exported
  interface that the host functions of an application use.
- `internal/syntax` parses source into a tree.
- `internal/compiler` converts the tree into instructions.
- `internal/bytecode` defines the instructions, verifies a compiled program and prints a listing.
- `internal/conformance` contains the code that the tests of `lua` and `library` share to compare results
  with C Lua.

The packages `internal/syntax`, `internal/compiler` and `internal/bytecode` do not import the runtime.
[Where to start reading](documentation/architecture/README.md#where-to-start-reading) lists the files by
subject.

- [Project rules](AGENTS.md)
- [What is missing](TODO.md)
- [Architecture](documentation/architecture/README.md)
- [Source compilation, supported syntax, and embedding](documentation/architecture/source.md)
- [Core language and base library](documentation/architecture/core-language.md)
- [Implementation review](documentation/architecture/review.md)
- [Performance results and regression checks](performance/README.md)
- [Reference index](refrences/README.md)
- [Lua 5.5 reference manual](refrences/documents/lua-5.5-reference-manual.md)

## Development

The project requires Go 1.26 or later. The measurements use Go 1.27.1. The implementation and the
performance tools use only the standard library. Run the commands from the repository root.

```sh
go test ./...
go test -race ./...
go vet ./...
go test -run '^$' -bench . -benchmem -count 9 -cpu 1 . ./library
```

- The standard tests check that scalar operations, table operations, workloads that have run before,
  successful protected calls and host reentry allocate no memory.
- The race detector changes allocation, so the allocation checks do not run with `-race`. The functional
  tests run with `-race`.
- A separate tool compares timings with a baseline from the same computer.
- The performance suite has more than 100 cases in the root package and 13 cases in `library`. See
  [table partitioning](performance/table-partitioning.md) for the comparison of table layouts.

### Run the comparison with C Lua

An optional test runs the comparison chunks in a C Lua 5.5 interpreter that you select:

```sh
LUA_REFERENCE=/absolute/path/to/lua-5.5 go test -run TestReference -v . ./library
```

The standard test suite does not need the interpreter. The repository stores the C Lua results for the 2,397
chunks in the `testdata/conformance.json` file of the root package and of `library`.

An optional [four-engine comparison](tools/reference/README.md) compiles the same workloads in this runtime,
C Lua, GopherLua and Shopify go-lua. The comparison is a separate Go module, so the other engines
are not dependencies of this library. The comparison records the workloads that an engine cannot run.

The directory `refrences/` holds the downloaded reference material and the conversion tools. Git ignores the
directory. No test requires the directory.
