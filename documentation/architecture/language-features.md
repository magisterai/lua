# Memory limits, loops, and metamethods

This revision adds a memory limit, numeric and generic `for` loops, and metamethod dispatch. Each follows the
interpreter's existing rule: one case per operation, with a raw rule decided inline where it is common.
Measurements are in the [performance record](../../performance/language-features.md).

## Memory limit

`State.SetMemoryLimit(bytes)` bounds the bytes charged to a state; zero removes the limit. `MemoryUsage` reports
the charge. Exceeding the limit raises `ErrMemoryLimit`, which `pcall` cannot catch, like the instruction limit.

The charge is an estimate built from fixed sizes, each at least the storage it stands for:

| Storage | Charge |
| --- | --- |
| String | 64 bytes plus its length |
| Table | 128 bytes, 16 per array slot of capacity, 32 per hash slot |
| Function | 64 bytes plus 32 per captured variable |
| Value stack | 16 bytes per slot of capacity |
| Call frames | 64 bytes per frame of capacity |

Sizes known in advance are refused before allocating: concatenation results, host-created strings and tables.
Table growth is charged after it happens, because a write does not know how the table will repartition. One
write can therefore pass the limit by the storage that write allocated; the tests bound the total at three times
the limit. Stack and frame growth cannot return an error through their inlined callers. They spend the
instruction budget instead, and the interpreter's budget exit names the memory limit as the cause.

Garbage stays charged until a collection releases it. [Automatic collection](collection.md) paces itself by
this charge and completes a cycle before the limit is reported, so the limit bounds live memory rather than
total allocation. Uncharged storage is bounded by other limits: loaded constants by the source the host chooses
to compile and by the 1 MiB limit on a chunk a script loads, the tail-call argument buffer by the 65,536-value
call limit, and open-capture bookkeeping by the stack it mirrors.

## Loops

A numeric loop evaluates its start, limit, and step once into three registers. `NumericForPrepare` rewrites them
as an iteration count (or a float limit), the step, and the control variable. `NumericForLoop` then advances one
iteration per instruction. Counting iterations up front means an integer loop cannot wrap around. Lua 5.5 makes
the control variable read-only, so it is also the loop index and needs no copy; assigning to it is a compile
error. A float limit is clipped toward the direction of travel, and a zero step is an error, as in C Lua.

A generic loop keeps the iterator and its state in two registers below the loop variables. `GenericForCall`
copies them and the control value into the call window, so the results land on the variables; `GenericForLoop`
continues while the first variable is not nil. When the iterator is the one `ipairs` or `pairs` returned, the
step runs in place without a host call; a step that needs a handler or fails takes the ordinary call.
The fourth value of the expression list, Lua's closing value, is [closed when the loop ends](core-language.md).

`NumericForLoop` checks that all three registers hold integers before adjusting them. Compiled code always
prepares them, but verified hand-built bytecode need not, and adjusting the payload of any other value would
forge an object handle. Fuzzing found this; its input is kept as a regression seed.

## Metamethods

A table holds its metatable; only tables have them. Event names are interned when a state first assigns a
metatable. `SetMetatable` and `Metatable` are the host interface, and `__mode` sets weakness when a metatable
is assigned.

Dispatch never runs inside the instruction loop. Every case first applies its raw rule. When that rule cannot
finish the operation, the case reports an error, and the interpreter returns through `rescue`. `fallback` then
continues the operation: it produces a value, or enters a handler, or returns the original error when no handler
applies. Two operations finish raw yet still need a metatable: reading or writing a missing key, and comparing
two different tables. They report an internal sentinel that never leaves the package. A read follows a chain of
`__index` tables without leaving the loop, because that is how every inherited method is found; only a handler
that must be called takes the fallback.

| Event | When it applies |
| --- | --- |
| `__index`, `__newindex` | The key is missing, including a nil array slot. Table handlers are followed as a chain. |
| `__add` … `__idiv`, `__unm`, `__concat` | The raw operation rejected an operand. The left handler is preferred. |
| `__len` | The operand is a table with a metatable. |
| `__eq` | Both operands are tables and are not the same table. |
| `__lt`, `__le` | The operands are not two numbers or two strings. |
| `__call` | The called value is not a function. Resolved when the frame is entered, so every call form has it. |
| `__pairs`, `__metatable` | `pairs`, and `getmetatable`/`setmetatable`. |

Handlers run on explicit frames. Their arguments are placed above the live stack and the result is delivered to
the operation's destination like any call result. A comparison needs more: its result becomes a boolean and may
drive a fused branch. The receiving frame carries a continuation tag, and result delivery completes the
comparison. Recursion through handlers is limited by the frame limit only and ends in a catchable
`stack overflow`; C Lua stops the same programs at its C stack limit. Handler chains stop after 2,000 steps.

Host functions that follow `__index` or call `__pairs` use synchronous reentry, so those handlers cannot yield
and count against the host call depth. `State.Get`, `Set`, and `Call` remain raw.

## Verification

- The regular and race suites, `go vet`, and `gofmt` pass. Warmed workloads allocate nothing.
- Against C Lua 5.5.1: 31 loop cases and 40 metamethod cases agree, including integer overflow at both limits.
- Every growth path stops at the memory limit: strings, arrays, hashes, tables, closures, call depth, variable
  arguments, and growth inside `pcall`. Accounting returns to the same value after each collection.
- Fuzzing ran with loop and metamethod seeds and a memory limit. It found the loop-register defect above.
- The exact instruction budgets of 25 workloads are pinned; the while-loop and tail-call workloads are unchanged.

## Later additions

The [core language revision](core-language.md) added the remaining metamethods (`__pow`, the bitwise events,
`__tostring`, `__name`, `__close`, `__gc`), numeric-string coercion, and the closing of a generic loop's fourth
value. Strings still have no metatable.
