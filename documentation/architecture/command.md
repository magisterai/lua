# The `lua` command

`cmd/lua` is a command that runs Lua scripts as C Lua's `lua` does: the same options, the same messages, the
same prompt and the same exit status. It is written against the exported interface of `lua` and `library`
alone, so it is also the largest example of a host.

## What it follows

The command is a port of `lua.c`, function by function. `collectOptions` is `collectargs`, and reads the
arguments up to the script's name without running anything. `main` is `pmain`: the table `arg`, `LUA_INIT`,
the options `-e`, `-l` and `-W` in their order, the script, and then the prompt or standard input when there
was nothing else to run. As in the reference, all of it happens inside one host function that the state
calls, so the stack a traceback shows ends with that function, written `[C]: in ?`.

Every chunk runs under a message handler, the reference's `msghandler`, through
[`CallContext.CallHandled`](tracebacks.md#differences-from-c-lua). The handler runs where the error was
raised: it describes an error value that is not text by its `__tostring`, and adds the stack.

The functions the command needs to load a chunk, call one and describe an error come from an environment of
its own: `load`, `pcall`, `warn` and `debug.traceback`. Nothing a script does to its globals changes how the
command works, and a script that is given no debug library still gets a traceback.

## Input and output

- **Standard input** is read through one buffer that the prompt, `debug.debug`, a script read from standard
  input and the io library share, so that none takes what another is to read.
- **Standard output** is one writer for `print`, the io library and the prompt, so that what they write comes
  out in order. To a terminal nothing is kept back. To a file or a pipe output is kept until there is a
  buffer of it, as a C program's is, and `print` writes it out after every line, as the reference's does.
- **`debug.debug`** is the command's: the library leaves it out because it reads the keyboard.

## How a program ends

- **`os.exit(code, true)`** closes the state through
  [`CallContext.CloseState`](io-os-libraries.md#differences-from-c-lua) before the process ends.
- **An interrupt from the keyboard** cancels a [context that raises](contexts.md#a-context-that-raises): the
  error `interrupted!` is raised in the script, which may catch it. A second interrupt while the same chunk
  runs ends the process with status 130.
- **At the end** the state is closed, so finalizers run and an error in one is a warning under `-W`.

## Options of its own

`--timeout`, `--instructions` and `--memory` are the [context](contexts.md) of the whole run and the two
limits of the state. `--libraries` is the list given to `NewEnvironment`. `--parse` and `--list` compile the
scripts and run nothing; the second prints `Program.Listing`. The reference refuses any argument that begins
with two dashes and goes on, so none of these changes what a command line it accepts means.

## How it is built

The directory holds `default.pgo`, a profile the Go tool gives the compiler when it builds the command. It
names only the libraries and the accessors of a host function, so the compiler inlines the one into the
other and leaves the interpreter as it is: a profile of the whole runtime makes method calls 12% slower.
[The record](../../performance/profile-guided.md) has the measurements and how the profile is made.

## Differences from C Lua's `lua`

They are listed in [what is missing](../../TODO.md#the-lua-command): no line editor, the version line, the
buffering of standard output under `setvbuf`, how a second interrupt ends the process, and how a terminal is
recognized.

## Verification

`TestCommandLinesAsTheReference` runs 77 command lines and compares what is written to each output, and the
status, with what C Lua's `lua` did, recorded in `testdata/commands.json`; `TestReferenceCommandLines`
compares the record with a real interpreter when `LUA_REFERENCE` names one.
`TestTheReferencesTestsOfItsInterpreter` has the command run `main.lua` of
[C Lua's suite](official-suite.md). `TestOptionsOfThisCommand` covers the options the reference does not
have, and `TestAnInterruptIsAnErrorTheScriptCatches` sends a real interrupt.
