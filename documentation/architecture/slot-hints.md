# Slot hints and float results

Two changes to the interpreter loop for the workloads furthest from C Lua: reads and writes of a constant key,
and float arithmetic. Measurements are in the [performance record](../../performance/slot-hints.md).

## Slot hints

`t.name` reads a constant key. Before, every such read hashed the key and probed the table. Most of that cost is
the hash: it mixes the key with a per-table seed through two multiplications, which is what makes a table's
layout unpredictable to a script, and it cannot be precomputed because the seed differs per table.

Each loaded routine now has one hint per instruction: the hash slot where that instruction last found its key.
A read looks there first. If the slot's key is the instruction's key and the slot holds a value, that value is
the answer and nothing was hashed. Otherwise the ordinary lookup runs and records where it found the key.

A hint is never trusted. It is checked against the table at hand each time, so it is correct whatever table the
instruction is applied to next, whatever happened to the table in between, and whatever the collector did. A
wrong hint costs one failed comparison. It holds a slot number, not a pointer, so it keeps nothing alive.

A write of a constant key uses the same hint when the key is present with a value and the new value is not nil.
Replacing a present value changes no counts and never consults `__newindex`, so it can be done in place. Writing
nil, or writing a key that is absent, takes the ordinary path.

What a hint does not help:

- **A missing key.** Absence can only be shown by probing, so a miss costs the failed check on top of the
  lookup it always needed. The hash-miss workload is about 8% slower.
- **Showing a receiver lacks a method.** A method found through `__index` still costs one probe of the receiver.
  The two lookups after it are hinted too: the instruction remembers where the class keeps the method, and the
  metatable where it keeps `__index`.
- **Integer and computed keys.** Only instructions with a constant key have a hint.

Global variables are constant keys of the environment table, so every global read and every call of a global
function is a hit. That is why protected calls and `string.format` got faster too.

## Float results

An arithmetic instruction used to hand its result to the common code at the end of the loop, which stores it in
the destination register. For a float that meant moving the sum from a floating-point register to an integer
one to build the value, on every iteration of a loop. The four float cases now store their result directly,
which the compiler turns into a store from the floating-point register.

The operands still cross the other way: Go loads a value's payload as an integer and moves it across. Removing
that would need the payload read as a float from memory, which Go does not generate for this code and which
this project's rule against `unsafe` rules out doing by hand. That crossing is most of what remains of the float
loop's distance from C.

## Verification

- Seventeen conformance chunks apply one instruction to tables that defeat its hint in different ways: other
  layouts, a removed key, a key that reappears, growth and shrinkage, `__index` and `__newindex`, weak tables
  cleared by the collector, methods redefined, and globals. All agree with C Lua 5.5.1.
- A Go test checks that writes through a hint leave the table's count of live entries exact.
- The write-barrier test has a case for a store through a hint during marking.
- Of 10 rules deliberately broken, all make a test fail.
