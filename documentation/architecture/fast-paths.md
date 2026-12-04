# Fast paths

This revision removes work from paths that had none to spare, found by comparing 47 small programs with C Lua
rather than the 30 shared workloads alone. Nothing here changes what a program computes; each section says what
keeps that true. Measurements are in [the performance record](../../performance/fast-paths.md).

## Errors described on demand

A raised value used to become a Go error at once: its text formatted, a position attached, three small objects
allocated. A script that catches the error with `pcall` wants only the value, and those objects were garbage.

A raised value now carries what describing it takes: the state, and a routine and instruction for the position.
The description is made when something asks for it, through `Error` or `Unwrap`. An error that reaches the host
is described on the way out if its value is a string, because a host may close the error and read its text
later, after the string is gone; any other value describes itself from its own bits. A caught error allocates
two objects where it allocated five.

## Methods found through `__index`

`object:method()` reads a constant key that the receiver does not have. Showing that still takes a probe of the
receiver. What followed was two more probes: the metatable for `__index`, and the class for the method.

- **The class.** The receiver does not have the key, so the instruction's [slot hint](slot-hints.md) for it is
  unused. It now remembers where the class keeps the method. The receiver is still checked against the hint
  first, so an object that does have the field is read correctly.
- **The metatable.** Each table remembers the slot that held `__index` when it was last asked for it as a
  metatable, in two bytes that were padding.

Both are hints in the sense slot hints are: checked against the table at hand before they are believed, and
holding a slot number, which keeps nothing alive. A method call hashes once where it hashed three times.

## Conditions as branches

A condition that was not a comparison was computed into a temporary register and then tested, and a loop
condition was negated first, because the only conditional jump took its branch on false. Conditions now compile
to control flow directly:

- `not x` branches on `x` the other way.
- `a and b` and `a or b` branch on each operand in turn, with the same short-circuit order.
- A local is tested in its own register, with no copy.
- `while true` is a jump, and `if false` skips its body without a test.
- `JumpIfTrue` exists beside `JumpIfFalse`.

A value computed into a temporary is tested by `ConsumeJumpIfFalse` or `ConsumeJumpIfTrue`, which leave a boolean
in the register. This matters: the collector treats every register of a frame as live, so a tested value left
in a temporary would stay reachable through a loop body that never touches that register. C Lua's own suite has
such a loop, waiting for a weak table's entry to be collected, and it did not end until the test consumed its
operand. `and` and `or` used as values, as in `x = a or b`, are compiled as before.

## Operators applied in place

The interpreter decided integer and float addition, subtraction, and multiplication itself and called a
function for everything else. It now also decides, without a call:

- `/` on any two numbers;
- `//` and `%` on integers with a positive divisor, which cannot be zero and cannot overflow;
- `&`, `|`, `~`, and shifts by 0 to 63 on integers;
- `+`, `-`, and `*` on an integer and a float.

Comparison of a float with a float, or with an integer a float holds exactly, is decided at the top of the
complete rule, which picks by the left operand's type. An integer beyond 2^53 keeps the exact comparison it had.
Every other case reaches the same complete rule as before.

## Appending to a table

`t[#t + 1] = v` paid for accounting it did not need and for Go's growth policy:

- An append into storage the table already has is stored directly. The storage was charged when it was
  allocated, so there is nothing to account.
- A full array part of 256 slots or more grows to the next power of two, as the reference's does. Go grows a
  large slice by a quarter, which copied a long array several times while it was being filled. A smaller one
  is left to Go's own growth, which doubles it and starts at one slot: a first version started at four, and a
  workload of many one-element tables allocated 17% more.
- A table with nothing hashed has its border at the end of its array part, and says so without a lookup.
- A table remembers the border it last found inside its array part and tries it and its successor first, which
  is what a table used as a stack asks for.

The table object did not grow for its two hints. A first version added eight bytes, and a collection cycle
over a million tables took 60% longer; the hash part's two counts now take half a word each, which a hash part
of at most 2^30 slots allows, and the object is the size it was.

Doubling also showed a gap in the memory limit. A write to a table that has a metatable reaches the table
through the metamethod fallback, and when such a write grew the table past the limit, the error stood: only a
plain write got a full collection and a second attempt. A step of a quarter rarely crossed the limit in one
write; a doubling did, in an existing test of a weak cache. The fallback now gets the same collection and
second attempt.

## Metamethod calls

A metamethod is reached by an instruction's rule failing, and that path had avoidable steps: a map lookup to
find the event for an operation, now an array; several comparisons of error values before the usual reason was
recognised, now tested first; the general call entry for a Lua handler, now the entry a Lua caller uses; and a
return out of the interpreter loop and back, now a continue within it. `__call` on a Lua function takes the
same entry.

## Calls from the host

- A frame that is discarded has its one pointer cleared instead of all 64 bytes.
- A callback that calls a Lua function enters it by the fixed entry.
- The budget charge of a library function inlines again. It had grown past the compiler's limit when it learned
  about stack growth; the rare part is now a separate function.

## Compiling

The scanner's token shrank from 80 bytes to 64 and is passed by reference; before, every look at the current
token copied it. Keywords are recognised by a switch on the text, not a search of a list. A quoted string's text
for an error message is built only if the message is. The token list is allocated once for most chunks.

## Verification

Each change has comparison chunks against C Lua 5.5.1 that aim at what could go wrong with it:

| Change | Chunks | What they vary |
| --- | ---: | --- |
| Operators in place | 27 | 16 operators on 39 by 39 operands of every numeric shape |
| Conditions | 45 | 34 condition shapes on 36 pairs of truth values, logging evaluation order |
| Method hints | 11 | classes and metatables changed under one running instruction |

The loops that wait for collection are among the condition chunks. `protected_calls_test.go` reads an error's text
after closing it and reusing its string's slot. A mutation check breaks each new rule in turn.
