# Execution and bytecode

## Programs and state

The internal bytecode constructor copies and validates routine specifications. The resulting immutable program is shared
across states. `State.Load` creates state-owned functions and interns their string constants. A `LoadedProgram`
owns explicit roots until closed. Runtime closures reference shared loaded code and their captured-variable cells.
The loaded code has a weak cache for legacy noncapturing `LoadFunction` instructions. Retaining a closure does not
retain sibling closure objects. Loaded constants are conservatively retained as a whole while any closure uses
that loaded code. The collector visits those constants once per loaded-code object per collection.

The verifier checks operations, register windows, constant and function indices, jump targets, call operands,
return ranges, closure capture descriptors, source-location counts, and fallthrough past the instruction array.
Every routine has between 1 and 256 registers. Open argument/result ranges additionally require runtime bounds
checks because their lengths depend on a preceding call or vararg instruction.
Malformed instruction streams fail at construction rather than panic during execution. Execution still checks
dynamic operand types, exact instruction budgets, and frame limits. Host boundaries establish ownership and lifetime.

## Instruction layout

Each instruction is a `uint32`. The low eight bits identify the operation. The remaining bits have these forms;
this is an internal encoding, not the C Lua binary chunk format.

| Form | Remaining bits | Uses |
| --- | --- | --- |
| Three operands | Destination, left operand, right operand; eight bits each | Arithmetic and table operations |
| Indexed | Destination; sixteen-bit index | Constant and function loads |
| Unconditional branch | Signed twenty-four-bit displacement | Jump |
| Conditional branch | Condition register; signed sixteen-bit displacement | Jump if false |
| Constant operand | Destination, source register, eight-bit constant index | Add, field lookup, field write |
| Fused comparison | Comparison flags and two operands, followed by a Jump word | Compare and branch |

Branch displacements are relative to the following instruction. The verifier validates these forms and rejects
branches into a fused instruction's extension word.

What each operation does with its operands is written once, in the table of `internal/bytecode/operations.go`:
the form, what each operand addresses (a register read, a register written, a constant, a function, a captured
variable, a count), which registers the instruction leaves a value in, and whether it calls. The verifier checks
every operand against that table and adds only what one operation alone requires. The runtime reads the same
table when it names the variable behind a failed operand, when it decides how much of a waiting frame is live,
and when a fallback fetches an instruction's operands. `Program.Listing()` prints a chunk's instructions from it:

```
    5  [3]  CompareJump equal r3 k2  ; 2
    6  [3]  Jump -> 21
    7  [3]  GetTableConstant r4 r0 k3  ; "x"
```
A fused comparison consumes its displacement word without another dispatch or budget charge. Per-instruction
line/column metadata uses two uint32 fields (8 bytes); each routine stores its source name once.

Arithmetic covers addition, subtraction, multiplication, floating division, floor division, modulo, raw equality,
and numeric less-than. Unsupported coercions return explicit errors. An operation its raw rule cannot finish
continues through its metamethod, as [language features](language-features.md) describes. Table instructions use
trusted raw operations after the verifier and checked host boundaries have established
operand lifetime and ownership. Dynamic Lua types and key semantics remain checked. Public methods validate first
and delegate to the same underlying table implementation.

Instructions that produce one value compute it before publishing to the destination register. On an error, that
register retains its value, including any changes made by earlier calls. This lets the compiler target a local
directly without changing the value observed by an escaped closure during error cleanup. Control flow, calls,
and multi-value instructions manage their explicit windows separately.

## Stack and calls

An execution thread owns a contiguous `[]Value`, a logical stackTop, and a separate frame slice.
The slice retains high-water storage; only slots below stackTop are collector roots. `resizeStack` is the only
place the stack's top rises, and it keeps one 256-slot register window of storage beyond the top.
Every frame base can therefore address a complete window. Each allocation reserves 64 further slots, so a new
thread's first call allocates once: its minimum stack is about 5 KiB. Returning from a call adjusts
the live top without clearing dead Values. Entering a frame still initializes every newly active register:
generation checks cannot turn stale data into nil. Go-pointer-bearing frame entries are cleared when popped.
Frames store indices, instruction positions,
the active function, and the expected result window. Stack growth does not invalidate saved slot indices.
Fixed Lua-to-Lua calls use a dedicated entry path that initializes the callee's registers with loops.
Variadic calls, host calls, tail reuse, and callees with more than 128 registers use the general path, whose bulk
copy and clear are faster for large windows. The routing is decided once, when a routine is loaded.
Frames cache loaded routine metadata and its materialized constants, avoiding a function-arena lookup per constant.
Lua calls push explicit frames. Tail calls copy arguments before shrinking the old register window and reuse
the current frame. Tests exercise deep calls and twenty thousand tail calls under a one-frame limit.

Fixed call operands identify the function register, argument count, and result count. Separate instructions handle
open argument/result lists, so existing fixed-count encodings remain unambiguous. Missing parameters/results become
nil; excess results are discarded when a fixed count is requested. A frame's `top` records the end of its most recent
open result list relative to its base. The three bounded counts use 32 bits; absolute stack indices remain full-width.
The continuation discriminator fits in the same 64-byte frame.
Varargs occupy a prefix before the frame's registers, preserving them during stack growth and
open result writes. Tail calls with varargs use a reusable argument scratch slice before relocating the window.
The outer host call appends results to a caller-provided destination slice. Reusing that slice and the state's
warmed stack avoids per-call allocation. One call passes or returns at most 1,000,000 values, C Lua's limit on
its stack, and a host function may return as many.

Captured locals share cells indexed by their owning thread and stack index. Open cells are kept in ascending
stack order; lookup uses binary search and insertion handles captures encountered out of order. Closing a suffix
pops cells from the tail, so unwinding does not repeatedly scan captures in lower frames. Block exit, return,
tail replacement, and error cleanup close those cells before their slots are reused. Open cells store their
stack index as an integer in the same storage that holds a closed value; the non-nil
thread pointer distinguishes the states. This keeps each cell at 24 bytes without unsafe representation tricks.
Closed cells store values directly. The collector
traces both open and closed cells through reachable closures. Ordinary uncaptured locals allocate no cells.

`HostFunction` receives a borrowed `CallContext` and writes results through `SetResult`. The result window grows
only as needed, up to the experimental limit of 256 slots. Results overlap argument slots: callbacks must read
arguments before overwriting them. Contexts cannot outlive the callback. Callbacks may allocate or collect;
active arguments, results, and functions are roots. CallContext.Call permits synchronous host reentry with shared
limits; activation tokens reject expired or suspended contexts. Yielding remains unsupported.

The default budget is one million instructions and ten thousand frames. Hosts can set positive limits outside
execution. These are kernel safeguards, not a complete sandbox: host callback running time is not bounded.
A call can also be given a [context](contexts.md), which ends it when it is cancelled or its deadline passes.

## Interpreter loop

The interpreter is one Go switch with exactly one case per operation. While a Lua frame runs, its code,
constants, register window, instruction position, and remaining budget are locals of the instruction loop.
The position and budget are stored back before anything else can observe them: an error, a call, a return,
variable-argument loading, or a host callback. Operations that change the frame stack or can grow the value
stack then restart from the innermost frame, which derives every local again. No loop local is reassigned
while a frame runs. Host frames advance in `advanceHost`, outside the instruction loop.

The active frame's registers are converted once to a pointer to a 256-element array. Operands are eight bits,
so register accesses need no further bounds checks, and the conversion itself fails safely if the stack ever
lacked the window. An operand beyond a routine's register count would still address stack storage, never other
memory; the verifier rejects such operands before execution.

Common operand kinds are decided by small inlined rules: integer and float arithmetic, integer ordering,
equality of identical non-float representations, and array-part table slots. Each rule has one implementation.
The interpreter applies it directly, and the complete operation (`AddValues`, `Value.Equal`, `tableObject.get`,
`rawSet`, and the others) begins with the same call before handling the remaining kinds. A case never restates
semantics that a complete operation owns. New semantics such as metamethods belong in the operation's single
case and its complete operation, not in a parallel fast path.

No value computed per instruction may stay live across a call. The compiler would otherwise store it to the
stack on every instruction: one such value cost the call benchmarks about 8%. A case that needs an operand after a
call reads it first. A failed instruction returns through `rescue`, which rereads the instruction from the frame,
continues it through its metamethod where one applies, and asks `run` to enter the interpreter again.

**The usual call and the usual return make no call of their own.** `enterFixed` enters a Lua function of a
fixed number of arguments, and `finish` returns a few results to a Lua frame that waits for nothing else. Each
makes one test for everything else, a function that takes the general entry, storage that has to grow, a frame
limit reached, results without a fixed count, a caller with a continuation, and hands all of it to a second
function as the last thing it does. The Go compiler keeps a value that is live across a call in memory, and it
stores the value where every path that needs it again has passed: with a call on a rare path in the middle,
the usual path stored seven values it never read back. The frame record is written field by field where it
stands. Built as a value and appended, it was zeroed, filled, checked for the collector and copied. Together
these made a Lua call 16 to 22% faster; [the record](../../performance/call-path.md) has the measurements.

The instruction budget stays exact. One unit is one instruction or one host activation; a fused comparison and
its branch word are one unit, and a numeric loop spends one unit per iteration. A test pins the exact units
consumed by all 25 workloads.

## Dispatch decision

The production interpreter uses a central Go switch. An experimental benchmark compares a switch and a function
table over the same numerical instruction stream with shared handlers. That experiment includes handler overhead
and is not the production loop. It has not established a reliable switch advantage.

Two alternatives were measured and rejected for the loop above. Writing the fixed Lua call inline, with the frame
locals reassigned inside the loop, made the source workloads 7–13% slower than calling `enterFixed` and restarting.
A separate fast loop in front of the general switch was faster on calls and field reads but implemented every
common operation twice. The [interpreter loop review](interpreter-loop-review.md) records both.

Native-code compilation can wait. Constant operands and comparison/branch fusion are implemented.
The next execution work is semantic: Lua close behavior and resumable calls. Protected calls, rooted errors,
loops, and metamethod dispatch are implemented. Closing captured
locals during cleanup is not an implementation of Lua `__close` or coroutine unwinding.

The [continuation protocol](continuations.md) describes result delivery, error ownership, protected calls,
host reentry, comparison handlers, and the remaining boundary for yieldable callbacks.
