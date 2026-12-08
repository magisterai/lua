# Core language and base library

This revision completes the operators, statements, and base functions of Lua 5.5 that the runtime lacked, and
makes error messages follow C Lua's wording and positions. Every behavior here was compared with the C Lua 5.5.1
interpreter; see [conformance](#conformance). What was missing then has its own notes: the other libraries,
[coroutines](coroutines.md), and [userdata](userdata.md).

## Operators and conversions

Exponentiation, the five binary bitwise operators, and bitwise not have instructions of their own. They are not
common enough to deserve inline rules, so one out-of-line function, `binaryArithmetic`, serves them and is also
how every arithmetic operation is recomputed after a string operand has been converted. Precedence follows the
manual: unary operators bind tighter than every binary operator except `^`, which is right associative.

Bitwise operators convert a float with an exact integer value and reject any other float. Shifts are logical, a
negative distance shifts the other way, and a distance of 64 or more clears the value. Each operator has its
metamethod (`__pow`, `__band`, `__bor`, `__bxor`, `__shl`, `__shr`, `__bnot`).

A string that spells a number is an arithmetic operand, but not a bitwise one. C Lua implements this in the
string library's metamethods; here the fallback tries the conversion after finding no handler, which gives the
same results, including the order in which a table's handler and the conversion are tried. The parser for these
strings is separate from the compiler's: it accepts surrounding white space and one sign, wraps hexadecimal
integers, turns an oversized decimal integer into a float, and rejects the spellings Go accepts and Lua does not
(underscores, `inf`, `nan`).

A float converts to a string with fifteen significant digits, or seventeen when fifteen do not read back to the
same value, and keeps a `.0` when it would otherwise look like an integer. A not-a-number produced by `%` or `^`
gets the bit pattern the hardware produces, so a script cannot tell which routine made it.

## Error messages and positions

Runtime errors carry C Lua's messages: `attempt to index a nil value`, `attempt to compare number with table`,
`attempt to add a 'string' with a 'number'`, `bad 'for' limit (number expected, got string)`, and so on. A
metatable's `__name` replaces the type name where C Lua uses it. The Go sentinels (`ErrNumberExpected`,
`ErrTableExpected`, …) remain the causes, so `errors.Is` works as before.

C Lua also names the variable an operand came from, as in `(local 't')`, `(global 'x')`, `(field 'y')`,
`(method 'm')`, `(upvalue 'u')`, and `(constant 'c')`. The compiler records each local's name, register, and the
instructions over which it is in scope, the name of each captured variable, and which table reads are method
lookups. When an error is reported, `variableInfo` applies C Lua's rule: a register holding a local in scope is
that local; otherwise the instruction that last wrote the register, ignoring writes a forward jump could skip,
says what the value is. This runs only for errors and costs nothing otherwise. The debug information is charged
to the memory limit with the rest of the loaded code.

The message a script sees is `source:line: message`; the Go error keeps the column as well. The position is
where the failing Lua function was. For a host function it is where its caller was, if the caller is a Lua
function: so `pcall(error, "x")` has no position and `error("x")` in a function has that function's. Errors the
core raises while a host function runs, such as `table index is nil` from `rawset`, have none.

For this to work in tail position, a host function called by `return f(...)` no longer replaces the calling
frame. The frame stays, as in C Lua, and the instruction after the tail call returns the results; the compiler
emits that instruction after every tail call and the verifier requires it. Tail calls to Lua functions still
reuse the frame.

## Syntax errors

A chunk that does not compile is reported in C Lua's words: `unexpected symbol near 'x'`,
`'end' expected (to close 'if' at line 3) near <eof>`, `unfinished string near '"abc'`. Programs match on this
text, since it is what `load` returns. Three things had to agree with the reference for the messages to:

- **What the message is about.** A scanner error shows the text read so far, an escape as it was written up to
  the character that is wrong, and a string with its delimiters, cut at a zero byte as C cuts it.
- **Which line.** The line is where the token in question ends, not where it begins, and for an unfinished
  long string the line where the text ran out.
- **Which error.** The reference compiles in one pass and stops at the first thing wrong. Here the scanner
  hands tokens to the parser as they are asked for, so that of a syntax error and a later scanner error the
  first is reported. Errors about meaning (`break` outside a loop excepted, which the parser checks) are still
  found after the whole chunk has parsed; see `TODO.md`.

When a metamethod turns out not to be callable, the message names it: `attempt to call a number value
(metamethod 'add')`.

## Base library

`lua.Base` installs `assert`, `collectgarbage`, `error`, `getmetatable`, `ipairs`, `load`, `next`, `pairs`,
`pcall`, `print`, `rawequal`, `rawget`, `rawlen`, `rawset`, `select`, `setmetatable`, `tonumber`, `tostring`,
`type`, `xpcall`, `_G`, and `_VERSION`. `dofile`, `loadfile` and `require` read files, which a state does only
through its host: they are in the [package library](source.md#modules).

- **`print`** writes to the writer set with `State.SetOutput`. A new state writes to the process's standard
  output; an embedder that must not print sets another writer or nil.
- **`tostring`** honors `__tostring` and `__name`. A table or function prints as its type and fourteen hexadecimal
  digits taken from its handle. They identify the object among live ones and reveal no address.
- **`load`** compiles text, and reads the binary chunks `string.dump` writes; see
  [dumped functions](string-library.md#dumped-functions). The chunk may be a string or a function that returns
  pieces. Compiling costs one unit of the instruction budget per byte of source, so a script cannot spend
  unbounded time in the compiler. The loaded code is charged to the memory limit while any function refers to
  it.
- **`xpcall`** runs its message handler where the error is raised, before the stack is unwound, so the handler
  can look at the functions that failed; see [message handlers](continuations.md#message-handlers). An error
  inside the handler goes to the handler again, as in C Lua; see [stack overflow](stack-overflow.md).
- **`warn`** hands each complete message to the handler the host set with `SetWarningHandler`, and writes
  nothing itself. Setting a handler turns warnings on; `warn("@off")` and `warn("@on")` work as in C Lua. The
  message is built in host memory, so its length is charged to the instruction budget and must fit under the
  memory limit.
- **`collectgarbage`** supports every option of C Lua with its results: `collect`, `count`, `step`,
  `isrunning`, `stop`, `restart`, `incremental`, `generational`, and `param`. The parameters of the incremental
  collector take effect; the generational mode is a name over the same collector. See
  [collection](collection.md). Inside a finalizer every option fails, as in C Lua. `stop` outlasts the call
  that made it; `SetAutomaticCollection(true)` undoes it.
- **`assert`** raises through the same path as `error`, so a string message gains the caller's position.

Argument errors name the function as the caller wrote it; see [the string library](string-library.md).

## Statements

**`goto` and labels.** A label is visible in its block and the blocks nested in it. A `goto` to a label already
seen jumps back; otherwise it reserves two instructions, one to close the scopes it turns out to leave and one
to jump, and is resolved when the label appears or reported when its function ends. Jumping into the scope of a
local is an error, except to a label followed only by other labels to the end of its block.

**Attributes.** `<const>` makes a local read-only at compile time. `<close>` makes it to-be-closed; see below.

**Global declarations.** `global` is a keyword only where it can begin a declaration, as in the reference
implementation's compatibility mode, so it remains usable as a name. Declarations live in the compiler's scope
list beside locals and own no register. A name with no declaration of its own is global by default, unless a
`global *` covers it or some other global declaration is in scope, which makes using it an error. `<const>`
makes assignment a compile error. An initialization (`global x = 1`, `global function f`) checks at run time that
the global is not already defined.

## Vararg tables

Lua 5.5 lets a function name the table of its extra arguments: `function f(...t)`. The name is a read-only
local, `t.n` is the count, and once the table exists the expression `...` reads from it, so a function that
changes `t` changes what `...` yields.

Most such functions only index the table. For those no table is created: `t[i]` and `t.n` read the arguments
where they lie on the stack, and a call allocates nothing. The compiler finds out which kind a function is by
trying: it compiles the function as if the table were never needed, and a use of the name other than indexing
it abandons that attempt and compiles the function again with a real table, created on entry. Capturing the
name in a nested function, assigning it to a variable, passing it, and using it as `_ENV` all need the table.

## To-be-closed variables

`MarkClose` records the stack index of a variable whose value is not nil or false, after checking that it has a
`__close` handler. `CloseScope` leaves the scopes at and above a register: it closes captured variables, enters
the innermost pending handler, and arranges to run again, so handlers run one at a time on ordinary frames until
none is left. The compiler emits it wherever a scope with such a variable ends: at the end of the block, before
`break` and `goto`, and before `return`. A function with one in scope computes its return values first and makes
no tail call.

A generic loop's fourth value is closed the same way. It is kept in a register below the loop's others and
closed where the loop ends, which every `break` also reaches. This costs a loop three instructions when its
expression list might supply a fourth value, which includes `pairs(t)` and `ipairs(t)`.

A handler is called with the value alone when its variable is closed without an error, and with the value and
the error when one is being raised, so `select("#", ...)` tells the two apart, as in C Lua.

When an error unwinds, the handlers of the frames being discarded run before those frames go, each receiving the
error, and an error raised by a handler replaces it. This happens at a `pcall`, at the boundary of a host
function's call into Lua, and when an error leaves the outermost call. An interruption (instruction, frame, or
memory limit, or a [context](contexts.md) that is done) runs no handlers: there is no budget to run them with.

**Under a `pcall` each handler is a frame, not a call from Go**, so it can yield as any function of a coroutine
can, and handlers do not nest Go calls however many there are. The protected call that caught the error keeps
a record of it: the error in force, and how far it has got. A handler is entered above the frames that failed,
on top of a frame that belongs to no function and is only what the handler returns to. There the next handler
is entered, or with none left the frames are discarded and `pcall` returns false and the error. An error a
handler raises is caught by the same protected call, takes the earlier error's place in the record, and the
closing goes on. `catch` and `closeNext` in `closing.go` are the whole of it.

The frames that failed are still on the stack while the handlers run, because a handler has the room the
failed calls left and no more; [stack overflow](stack-overflow.md) depends on that. They are marked, and the
debug library does not count a marked frame: a handler finds itself called by `pcall`, as in the reference,
where those frames are gone by then. Handlers that raise without end therefore run out of frames, with
`stack overflow`, as they run out of stack in C Lua.

At the boundary of a host function's call, when an error leaves the outermost call, and when a coroutine is
closed, the handlers are called from Go. Nothing could yield across those in any case.

## Finalizers

A table whose metatable has a `__gc` field when the metatable is assigned is marked for finalization, as in
C Lua. `Collect` and `Close` call the handler directly. An automatic cycle finds it inside a collector step,
where Lua cannot be called, so the table is queued and kept alive, and the handler runs at the next allocating
instruction or host call. The collector does not step while a handler runs. A handler shares the instruction
budget of the call it interrupts; an error it raises is a warning to the host's handler, `error in __gc`
and the message as in C Lua, and is among the warnings of the next `Collect`.

Finalizers made it visible that the collector kept values alive through registers that were no longer in use.
A Lua frame waiting for a call it made now has only the registers up to the called function's marked, and the
rest cleared: the compiler places a call's operands at the top of the registers in use, and the callee works on
its own copy of the arguments. This depends on the compiler, not on anything the verifier checks.
[Host calls in place](host-calls.md) rely on the same property.

## Conformance

`TestConformance` runs 2,446 chunks and compares each result, or the fact of an error, with what C Lua 5.5.1
returned: 1,651 about the language and the runtime's own libraries in the root package, and 746 about the libraries
of package `library`. The io and os chunks need a reference built for POSIX, which has pipes. Each package records
the reference's results in its `testdata/conformance.json`, so the ordinary suite needs no interpreter. With
`LUA_REFERENCE` set, `TestReferenceGolden` checks the file against a real one, and with `LUA_UPDATE_GOLDEN=1`
rewrites it. **A reference that gave no answer is not an answer.** Only an interpreter that ran a chunk to its end
and reported failure has said the chunk fails; one that could not be started, was stopped by a signal, or did not
finish in two minutes fails the test with what happened to it. It was given five seconds, and a chunk that overflows
the stack five times took longer on a machine busy with other tests: that was read as the chunk failing, and with
`LUA_UPDATE_GOLDEN=1` would have been recorded as such. The reference loads each chunk under the name this runtime
compiles it with, so positions in messages are compared too. `internal/conformance` holds what the two packages
share: the recorded results, the encoding of a result, and the running of the reference. The root package's chunks
also seed the execution fuzzer.

Go tests cover what a chunk cannot return: output, object names, the accounting of loaded code, closing and
finalization under a collector step at every allocation, interruptions, and the host boundaries. Of 26 rules
introduced here, removing any of 25 makes a test fail or hang. The exception is the check in stack marking that
the frame above is the callee of the call being waited for; no compiled program was found that needs it.
