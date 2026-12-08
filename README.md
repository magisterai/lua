# Lua 5.5 for Go

The project is a Lua 5.5 runtime written in Go. A Go application embeds it to run Lua scripts. It compiles
Lua source to verified bytecode and runs the bytecode on explicit call frames, so a Lua call does not use a
Go stack frame. It uses only the Go standard library.

[Magister AI](https://www.magisterai.com) develops and maintains the project.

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

- The runtime conforms to C Lua 5.5.1. It passes all 27 files of the C Lua test suite that test the language,
  the standard libraries and the standalone interpreter. It gives the same result as C Lua for 2,446
  comparison chunks. See [Conformance](#conformance).
- The runtime is fast. The median time is 1.76 times the time of C Lua 5.5.1 in 33 workloads. The median
  time is approximately one fifth of the time of the two Go implementations. A workload that has run before
  allocates no memory in 28 of the 33 workloads. See [Performance](#performance).
- The application controls the script. A script has only the libraries that the application lists. A script
  cannot catch the instruction limit or the memory limit. A call stops when its context ends. See
  [A controlled environment](#a-controlled-environment).

## Conformance

The runtime implements the Lua 5.5 language and all ten standard libraries: base, coroutine, debug, io, math,
os, package, string, table and utf8. The reference for its behavior is C Lua 5.5.1, the implementation from
the authors of Lua. The language is specified in the
[reference manual](refrences/documents/lua-5.5-reference-manual.md).

### The C Lua test suite

The authors of Lua publish the test suite that they use for C Lua. The runtime passes all 27 files of the
suite that test the language, the standard libraries and the standalone interpreter.

- The file `main.lua` tests the standalone interpreter. It runs in the [`lua` command](#the-lua-command) of
  this project. Two of its tests are removed. One test loads a C module. One test loads a function that a
  different process dumped.
- The other seven files of the suite are not tests of the language. They test the C API and the C allocator,
  need gigabytes of memory, or are the driver and two modules that other files load.
- Three of the other 26 files have one assertion removed. Each removed assertion checks that two equal
  strings are different objects. In this runtime, equal strings are the same object.
- The suite runs with its own `_port` and `_soft` switches. The switches omit the tests that depend on the
  platform and the tests that run for a long time.

### Comparison with C Lua

- The tests run 2,446 chunks in this runtime and compare each result with the result from C Lua. The results
  must be the same. If C Lua raises an error, the error message and the position must be the same.
- The tests run 77 command lines in the `lua` command and compare the output, the error output and the exit
  status with the `lua` program of C Lua.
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

The table compares four engines. Each engine compiles and runs the same 33 workloads. The engines are this
runtime, C Lua 5.5.1, GopherLua (Lua 5.1), and Shopify go-lua (Lua 5.2). The times are in
microseconds for one call of the workload. Each time is the median of nine samples.

| Workload | This runtime | C Lua 5.5.1 | Times C | GopherLua | Shopify go-lua |
| --- | ---: | ---: | ---: | ---: | ---: |
| Numeric | 12.2 | 7.8 | 1.57 | 95.9 | 107.6 |
| Array | 18.2 | 10.3 | 1.76 | 123.9 | 139.8 |
| Field | 19.3 | 10.3 | 1.88 | 146.8 | 170.7 |
| LuaCall | 60.9 | 31.3 | 1.95 | 317.6 | 299.7 |
| HostCall | 67.3 | 29.6 | 2.28 | 284.7 | 209.5 |
| WhileLoop | 18.5 | 13.4 | 1.37 | 91.4 | 103.5 |
| Float | 17.5 | 5.7 | 3.06 | 95.3 | 107.7 |
| Branches | 31.7 | 16.9 | 1.87 | 382.3 | 414.0 |
| ArrayWrite | 30.7 | 17.4 | 1.77 | 220.4 | 225.3 |
| HashMiss | 40.6 | 22.8 | 1.78 | 192.4 | 172.8 |
| Sparse | 26.6 | 13.4 | 1.99 | 166.6 | 250.2 |
| GenericFor | 36.0 | 38.5 | 0.94 | 368.3 | 202.9 |
| ClosureCall | 66.5 | 37.0 | 1.80 | 342.2 | 314.6 |
| MethodCall | 111.6 | 69.4 | 1.61 | 561.5 | 681.6 |
| TailCall | 2.1 | 1.1 | 2.01 | 4.2 | 4.7 |
| Varargs | 126.0 | 65.2 | 1.93 | 470.7 | 469.1 |
| MultipleResults | 72.0 | 42.8 | 1.68 | 392.9 | 375.5 |
| StringCompare | 32.1 | 43.0 | 0.75 | 168.3 | 136.9 |
| ProtectedSuccess | 166.2 | 96.6 | 1.72 | 613.6 | 851.1 |
| ProtectedFailure | 25.2 | 16.9 | 1.49 | 458.7 | n/a |
| HostReentry | 187.0 | 82.6 | 2.26 | 569.3 | 664.1 |
| TableFields | 248.4 | 219.9 | 1.13 | 1447.7 | 1028.9 |
| TableList | 158.2 | 183.4 | 0.86 | 423.5 | 517.4 |
| TableAppend | 66.5 | 20.7 | 3.21 | 257.1 | 375.2 |
| StringMethod | 105.8 | 49.1 | 2.15 | 426.2 | 397.2 |
| StringByte | 132.0 | 67.4 | 1.96 | 657.0 | 664.9 |
| StringSub | 192.6 | 101.6 | 1.89 | 919.4 | 991.9 |
| StringFormat | 71.8 | 132.0 | 0.54 | 762.7 | 360.2 |
| StringFind | 124.4 | 121.1 | 1.03 | 1133.7 | n/a |
| StringMatch | 120.6 | 78.1 | 1.54 | 998.3 | n/a |
| StringGsub | 161.1 | 128.5 | 1.25 | 1009.8 | n/a |
| StringGmatch | 305.3 | 176.5 | 1.73 | 968.9 | n/a |
| StringUpper | 48.2 | 72.4 | 0.67 | 196.7 | 208.0 |

- The median time of this runtime is 1.76 times the time of C Lua. The range is 0.54 to 3.21.
- The runtime is faster than C Lua in five workloads: StringFormat, StringUpper, StringCompare, TableList
  and GenericFor.
- GopherLua takes 2.0 to 18 times as long as this runtime. The median is 5.2 times.
- Shopify go-lua takes 2.2 to 13 times as long as this runtime in the 28 workloads that it can run. The
  median is 5.1 times.
- The table shows a build without a profile for the compiler. The [`lua` command](#the-lua-command) is
  built with a profile.

The [performance notes](performance/README.md) give the method and the raw records. The
[four-engine comparison](tools/reference/README.md) gives the procedure to run the comparison. The project
measures each change to the interpreter against the previous build. The
[performance record](performance/conformance.md) gives the cost of each feature.

### Memory

The four-engine comparison also records the Go memory that each call of a workload allocates.

| Engine | Smallest | Median | Largest |
| --- | ---: | ---: | ---: |
| This runtime | 0 | 0 | 152 KB |
| GopherLua | 1 KB | 128 KB | 3,406 KB |
| Shopify go-lua, 28 workloads | 2 KB | 131 KB | 1,966 KB |

- A workload that has run before allocates no Go memory when it runs again, in 28 of the 33 workloads. The
  tests check this.
- Two of the workloads that allocate are ProtectedFailure and StringGmatch. A failed protected call
  allocates 128 bytes. A `gmatch` loop allocates 144 bytes when it starts.
- The other three workloads make tables. The runtime makes a new table from the storage of a table that
  the collector has freed. TableFields makes 4,096 tables and allocates Go memory 20 times. TableList makes
  4,096 tables and allocates Go memory 10 times. TableAppend allocates Go memory when its table grows past
  32 items, 14 times for 4,096 items.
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

```sh
go get github.com/magisterai/lua
```

```go
import (
    "github.com/magisterai/lua"
    "github.com/magisterai/lua/library"
)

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

- The runtime is a Go library. The [`lua` command](#the-lua-command) runs scripts from a terminal.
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
- `CallContext.CallHandled` makes a call with a message handler. The handler runs at the position of the
  error, before the stack unwinds, as the handler of `xpcall` does.
- `lua.Raising` marks a context. If a marked context ends, the script gets an error that it can catch, and
  the call continues.
- `CallContext.CloseState` closes the state from a host function. The function `os.exit` uses it.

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

### Known limits

- A script that waits for standard input, a pipe or a terminal stops waiting when its context ends. If the
  application supplies its own type of file, and a read of that file can wait, the type must have the method
  `SetReadDeadline`. Without the method, the read waits until the file returns.
- A write to a file that cannot accept more data waits until the file accepts it. A context does not
  interrupt the write.

See [contexts](documentation/architecture/contexts.md) and
[the io and os libraries](documentation/architecture/io-os-libraries.md).

## The `lua` command

The directory `cmd/lua` contains a command that runs Lua scripts from a terminal. The command accepts the
options of the `lua` program of C Lua and prints the same messages.

```sh
go install github.com/magisterai/lua/cmd/lua@latest
lua script.lua first second
lua -e 'print(_VERSION)'
lua -i
```

The command `go build -o lua ./cmd/lua` builds the command from a copy of the repository.

The directory contains the file `default.pgo`. The file is a profile for the Go compiler, and the Go tool
uses it when it builds the command. The profile makes the standard libraries faster: the string functions
by 1 to 9%, and most of the table and math functions by 4 to 13%. The profile does not change the
interpreter. To use the profile in an application, copy the file into the directory of the main package of
the application. The [record](performance/profile-guided.md) gives the measurements and the procedure to
make the profile.

- The command reads the variables `LUA_INIT`, `LUA_PATH` and `LUA_CPATH`, and it sets the table `arg`.
- The command has the prompt of C Lua, with `_PROMPT` and `_PROMPT2`.
- An error message has a traceback. The exit status is the exit status of C Lua.
- An interrupt from the keyboard raises the error `interrupted!` in the script. A second interrupt stops
  the command.
- The function `os.exit` closes the state if its second argument is true. The variables to close and the
  finalizers run before the command stops.

The command has options that C Lua does not have. Each of these options starts with two hyphens. C Lua
refuses an argument of that form, so a command line for C Lua has the same result here.

| Option | Effect |
| --- | --- |
| `--timeout=5s` | The script stops after this time. |
| `--instructions=n` | The script stops after `n` instructions. |
| `--memory=64m` | The script stops if it uses more memory than this. |
| `--libraries=base,string` | The script gets only the libraries in the list. |
| `--parse` | The command checks the syntax of the scripts and runs nothing. |
| `--list` | The command prints the instructions of the scripts and runs nothing. |

A script cannot catch a stop from the first three options. The command prints the reason and the traceback,
and the exit status is 1.

```sh
lua --timeout=2s --memory=64m --libraries=base,string,table,math tool.lua
```

The command has these differences from the `lua` program of C Lua:

- The line that `-v` prints names this implementation.
- The prompt has no line editor and no history.
- The command does not load C modules.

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
- `cmd/lua` is the `lua` command. It uses only the exported interface of `lua` and `library`.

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
- GitHub runs the tests for each push and each pull request. It runs them on Linux, on macOS and on
  Windows, with the race detector, with 32-bit integers, and against C Lua 5.5.1 that it builds from source.
  The file `.github/workflows/test.yml` contains the steps.
- A separate tool compares timings with a baseline from the same computer.
- The performance suite has more than 100 cases in the root package and 13 cases in `library`. See
  [table partitioning](performance/table-partitioning.md) for the comparison of table layouts.

### Run the comparison with C Lua

An optional test runs the comparison chunks and the command lines in a C Lua 5.5 interpreter that you
select:

```sh
LUA_REFERENCE=/absolute/path/to/lua-5.5 go test -run TestReference -v . ./library ./cmd/lua
```

The standard test suite does not need the interpreter. The repository stores the C Lua results for the 2,446
chunks in the `testdata/conformance.json` file of the root package and of `library`. It stores the results
for the command lines in `cmd/lua/testdata/commands.json`.

An optional [four-engine comparison](tools/reference/README.md) compiles the same workloads in this runtime,
C Lua, GopherLua and Shopify go-lua. The comparison is a separate Go module, so the other engines
are not dependencies of this library. The comparison records the workloads that an engine cannot run.

The directory `refrences/` holds the downloaded reference material and the conversion tools. Git ignores the
directory. No test requires the directory.

## License

The project has the MIT license. The file [LICENSE](LICENSE) contains the text. The copyright holder is
[Magister AI](https://www.magisterai.com).

Lua also has the MIT license. The `lua` command follows the standalone interpreter of C Lua, and the tests
store results from C Lua. The file [NOTICE](NOTICE) contains the copyright notice of Lua.
