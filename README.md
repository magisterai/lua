# Lua experiment

A Go implementation of Lua 5.5 for embedding, with performance and conformance developed together.
It compiles Lua source to validated register bytecode and runs it on explicit call frames, never on the Go stack.
The language is complete apart from the points in [what is missing](TODO.md): coroutines, metamethods, `goto`,
integer and float arithmetic, to-be-closed variables, and an incremental collector with weak tables and finalizers.
The base, string, table, math, utf8, coroutine, debug and package libraries are provided, each opened separately.
A state reads no files and no clock, and every call is bounded by instruction, call-depth and memory limits.
A call can be given a context, which ends it when it is cancelled or its deadline passes.

The code is in five packages and one for tests. The root package `lua` is the runtime and the embedding interface:
values, the heap and its collector, the interpreter, and the base and coroutine libraries, which are its own
machinery. `library` holds the string, table, math and utf8 libraries, written with the interface a host's own
functions get and nothing else. `internal/syntax` parses source into a tree, `internal/compiler` turns the tree into
instructions, and `internal/bytecode` defines the instructions, checks a compiled program, and can print a listing of
one. None of those three imports the runtime. `internal/conformance` is what the tests of `lua` and `library` share to
compare results with C Lua's.
[Where to start reading](documentation/architecture/README.md#where-to-start-reading) lists the files by subject.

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

Go 1.26 or later; the initial measurements used Go 1.27.1. The implementation and performance tooling use only
the standard library. Run commands from this directory.

```sh
go test ./...
go test -race ./...
go vet ./...
go test -run '^$' -bench . -benchmem -count 9 -cpu 1 . ./library
```

Normal tests include zero-allocation contracts for scalar/table operations, five warmed kernel/source workloads,
ten additional source workloads, successful protected calls, and host reentry.
Allocation assertions are excluded under race instrumentation, which changes allocation behavior. Race runs
still exercise the functional tests. Timing regression checks use the separate matching-machine baseline tool.
The performance suite has 122 cases in the root package, including a table-density/insertion-order matrix and
retained backing-storage checks, and 13 in `library` for the table, math and utf8 functions. See
[table partitioning](performance/table-partitioning.md) for the comparison of table layouts.

The runtime is a Go library, without a command-line Lua interpreter. Use `Compile(name, source)` and `State.Load`,
or `State.LoadWithEnvironment` to supply a global environment; `example_test.go` shows the whole path.
`Program.Listing()` prints the instructions a chunk compiled to. See `source_test.go` for more compiled-source
examples and `kernel_test.go` for internal bytecode fixtures. Opcode constructors are not public API.
Object values are borrowed handles:
use `State.Retain` when a host must keep an object alive across collection, and explicitly close states.
`State.NewUserdata` wraps a Go value for a script to hold; see [userdata](documentation/architecture/userdata.md).
`State.NewCoroutine` and `State.Resume` drive a coroutine from the host, one yield at a time, and a host
function yields with `CallContext.Yield`.

`State.NewEnvironment` makes the table of globals a script runs with from the libraries its host lists:
`lua.Base`, `lua.Coroutine`, `lua.Debug`, `lua.Package`, the `String`, `Table`, `Math` and `UTF8` of package
`library`, and the host's own.
`Only` and `Without` narrow a library to some of its members, so an environment has exactly what was listed.
`print` writes to the process's standard
output unless `State.SetOutput` names another writer. `State.SetMemoryLimit` bounds the memory a state's Lua
values may hold.
Host callbacks can call Lua through their active `CallContext.Call`, sharing execution limits.
`State.CallWithContext` runs a call under a `context.Context`, and a host function reads it with
`CallContext.Context`; see [contexts](documentation/architecture/contexts.md).
Errors escaping to Go own an `Error` root that must be closed
when handled or discarded. See [calls and error ownership](documentation/architecture/continuations.md).
`lua.Traceback` gives the stack a script had when an error ended it, a limit or a context included; see
[tracebacks](documentation/architecture/tracebacks.md).

An optional differential test runs the same source against an explicitly selected C Lua 5.5 interpreter:

```sh
LUA_REFERENCE=/absolute/path/to/lua-5.5 go test -run TestReference -v . ./library
```

The ordinary suite requires no downloaded reference interpreter: the results C Lua gave for its 2,360 chunks are
kept in the `testdata/conformance.json` of the root package and of `library`, and every run is compared with them.

An optional [four-engine comparison](tools/reference/README.md) compiles the same workloads in this runtime,
native C Lua, the original MagisterAI Go fork, and Shopify go-lua. Unsupported reference cases are recorded explicitly.
It lives in a separate module so reference dependencies do not enter this library.
The [performance notes](performance/README.md) include raw records and measurement limits.

All downloaded reference material and conversion tooling lives in ignored `refrences/`. Downloaded non-code
documentation is Markdown; original document files have been removed from the working directories after conversion.
Original upstream Git objects remain intact. No reference sources or benchmark suites are dependencies of our tests.
