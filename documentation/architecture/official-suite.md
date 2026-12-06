# C Lua's test suite

C Lua ships its own tests, about 18,000 lines in `refrences/lua-c/testes`. `TestOfficialSuite` runs each file as
far as it goes. The files stay in the reference checkout; the test is skipped when the checkout is absent, and
`LUA_TESTS` names another location.

## How a file is run

Each file is one chunk that asserts as it goes, so it stops at the first thing it cannot do. The runner records,
for each file, whether it finished, how many lines it printed, and where and why it stopped. The files print a
line for each group of tests, so the count is a measure of progress. The record is `testdata/official-suite.json`.

The test fails when a file that finished no longer does, or when a file prints fewer lines than its record. A
file that gets further passes and says so; `LUA_UPDATE_BASELINE=1` rewrites the record, which is how progress is
kept.

The runner sets the suite's own switches `_port`, `_soft`, and `_nomsg`, which turn off tests that depend on the
platform or run long. Nearly every file calls `require` in its first lines, for a library or for one of the two
modules that are files of the suite, and the runner lets the package library read the suite's directory.

The files write, read and remove files of their own, so the runner gives them the io and os libraries of the
machine with three things changed: a relative name is a file in a directory made for the run, nothing reaches
the terminal, and `os.exit` is withheld. `files.lua` writes to `/dev/full`, a device of Linux that has no room
for anything; the runner supplies one, so the file finishes on any system.

Seven files are not run: the driver, the tests of the C API and of the C allocator, two that need gigabytes,
and two that are modules.

`main.lua` tests the standalone interpreter, which it starts some seventy times from a shell. It is run by the
[`lua` command](command.md) and not by this runner: `TestTheReferencesTestsOfItsInterpreter` in `cmd/lua`
builds the command and has it run the file, without the suite's switches. Two of its tests are struck: one
loads a C module, and one loads a chunk that another process dumped.

## Record

**All 26 files finish** here, and `main.lua` under the command. Three of the 26 have one assertion struck.
The 26 are `attrib.lua`, `big.lua`, `bitwise.lua`,
`calls.lua`, `closure.lua`, `code.lua`, `constructs.lua`, `coroutine.lua`, `cstack.lua`, `db.lua`,
`errors.lua`, `events.lua`, `files.lua`, `gc.lua`, `gengc.lua`, `goto.lua`, `literals.lua`, `locals.lua`,
`math.lua`, `nextvar.lua`, `pm.lua`, `sort.lua`, `strings.lua`, `tpack.lua`, `utf8.lua`, and `vararg.lua`.
`errors.lua` alone checks about 250 error messages.

### The three assertions that are struck

Every string is interned here, so equal strings are the same object, where C Lua keeps a string longer than
40 bytes apart from its equals. Nothing but the `%p` format can tell, and three files use it to:

| File | Line | What it checks |
| --- | ---: | --- |
| `literals.lua` | 233 | a long string built by concatenation is not the object of an equal literal |
| `pm.lua` | 448 | `gsub` whose replacement function returns each match makes a new string |
| `strings.lua` | 200 | two long strings made by `string.rep` are two objects |

A file stops at its first obstacle, so for as long as these stopped their files, what came after was not
run: little of `pm.lua`, which ends there, but most of `strings.lua`. The runner now makes a comment of each of
these lines before it compiles the file, and fails if a file no longer has the line, so that the rest runs.
That found one more difference, in `strings.lua`: `string.format("%F", 10)` was accepted, and is an invalid
conversion in C Lua.

## Bugs it found

Two were fixed in the change that added the runner:

- **String escapes above the Unicode range.** `"\u{7FFFFFFF}"` is legal Lua and encodes in six bytes; the
  scanner rejected anything above `10FFFF`, and surrogates.
- **Length of a sparse table.** For a table whose keys are the powers of two, `#t` was a border near 2^62, and a
  loop up to it never finished. The probe now doubles with a random low bit, as the reference's does.

A third came with `string.pack`: `table.create(0, n)` for an `n` above 2^30 now fails with `table overflow`, the
reference's message.

The io and os libraries let nine more files run past their first lines, and those found what the comparison
chunks had not asked:

- **A numeric loop over strings.** `for i = "10", "1", "-2"` is legal: a string that spells a number stands for
  it. The loop refused it.
- **Arguments of `__close`.** A variable closed without an error is given no second argument, where it was
  given nil; `select("#", ...)` tells the two apart.
- **`__pairs`** returns four values, the fourth to close when the loop ends, and a handler may yield.
- **`pcall` as the caller of a `__close` handler.** While an error unwinds, the frames that failed are no
  longer part of the stack a handler sees through the debug library.
- **A byte above 127 in a syntax error** was shown as the first byte of its UTF-8 encoding.
- **The line of an error about meaning**, such as a second to-be-closed variable in one list, is that of the
  last token read, not of the token that follows.
- **The call of a generic loop's iterator** is on the line where the loop's expressions begin.
- **The words for two limits**: `too many upvalues (limit is 255)` and `too many registers`.
- **A method whose name is past the 255th constant** is called a field in an error message, as an access by
  any other key is.
- **A long chain of operators.** `a1 + a2 + ... + a256` was refused: each link of a chain took a register and
  a level of the nesting limit. The operand an instruction evaluates first is now computed where the result
  goes, so a chain takes one register, and the limit on depth is for the Go stack alone.
- **What an assignment stores into.** In `t[1] = f()`, where `f` assigns to the local `t`, the reference
  stores into the table `t` then is. The table was copied before the call, so the store went to the old one.
  The same held for a key, for an upvalue and for the environment of a global.
- **Lines.** `db.lua` compares the lines a hook is given for statements that span lines, which were this
  runtime's own. [Source compilation](source.md#lines) says how they became the reference's.
- **200 local variables.** The reference refuses a function with more in scope at once, and its tests check
  that. The parser counts them, because the reference reports the first error in the text and a limit the
  compiler found would come after any syntax error.
- **A `__close` handler that yields while an error unwinds.** `locals.lua` yields from three handlers in a row
  under a `pcall`. The handlers were calls from Go; they are frames now, as at the end of a scope.
- **A coroutine that closes itself inside a host function**, which `coroutine.lua` does from a `gsub`
  replacement under two protected calls. It was refused; the close now leaves the host function as an
  interruption does.
- **The message handler of a suspended `xpcall`** was called for an error raised by a `__close` handler while
  the coroutine was being closed from outside. Those frames will not run again, and the handler is not theirs.
- **Hooks in the registry.** `db.lua` asks the registry for the table C Lua keeps hook functions in. They were
  fields of each thread; they are in that table now, which also showed that a coroutine was calling the hook
  of the thread that made it, where in C Lua it has that thread's events and no function.
- **What a call passes.** A call or return hook reads the arguments and the results through `ftransfer` and
  `ntransfer`, which were zero.
- **A line event with no line.** A function loaded without its lines gave no line events at all.
- **The iterator of `gmatch`** had no upvalues, and `closure.lua` asks for the identity of its first.
