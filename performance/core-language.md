# Core language and base library: performance

This revision adds the remaining operators, statements, base functions, and metamethods, and changes error
messages and positions. Against the previous commit, 95 of 96 benchmarks move by less than 5% and every timing
check passes the 15% gate. Nine allocation checks fail, all by small amounts with known causes. See
[the design](../documentation/architecture/core-language.md).

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor and normal Go garbage collection.
The [paired record](core-language-paired.json) alternates the binary of commit `ff5f67d` and the final binary for
nine pairs with 200ms samples. The machine's load average was between 3.7 and 4.2, so changes under about 3%
are not meaningful. No threshold was changed.

## Timing

The largest increases:

| Benchmark | Before | After | Median paired change |
| --- | ---: | ---: | ---: |
| Error value escaping to Go | 193.5 ns | 208.5 ns | +7.47% |
| Error transferred through host reentry | 394.1 ns | 411.6 ns | +4.45% |
| Activation, 16 registers | 105.3 µs | 109.4 µs | +4.03% |
| Kernel Lua calls | 98.1 µs | 101.2 µs | +3.50% |
| Kernel host calls | 120.7 µs | 125.2 µs | +3.27% |
| Closure call | 89.0 µs | 92.3 µs | +3.27% |
| Empty Lua call from the host | 26.67 ns | 27.51 ns | +3.15% |
| Table allocation lifecycle | 11.49 µs | 11.79 µs | +3.14% |

The five source workloads range from -1.4% to +1.7%, and method calls are 3.6% faster.

The error benchmarks run `return error(23)`. A host function called in tail position now keeps the calling
frame, so the error has a position to report, and recording it is one more allocation. The first version of this
revision was far slower on these paths, +101% and +54%, with protected failures +26%: the position rule tested
error types by reflection, and the error handed to Go formatted its message eagerly. A type test replaced the
reflection, and the message is now built only when asked for.

Calls gained one test: whether a function entered with frame reuse is a host function.

## Allocation checks

| Benchmark | Before | After | Cause |
| --- | ---: | ---: | --- |
| New state, first call | 12,968 B | 13,112 B | The state's output writer, globals, and finalizer queue |
| Compile, Lua call workload | 15,240 B, 137 | 15,416 B, 138 | Labels and pending jumps per function |
| Compile, numeric workload | 8,472 B, 92 | 8,584 B, 93 | The same |
| Error value escaping to Go | 160 B, 6 | 184 B, 7 | The error's position |
| Error through host reentry | 9 | 10 | The same |
| Activation, 250 registers | 12 B | 13 B | Rounding of an amortized allocation |

## Instruction budgets

The exact budgets of 24 of the 25 pinned workloads are unchanged. The generic-loop workload costs three more
instructions per loop, 12,301 instead of 12,298: `ipairs(items)` might supply a closing value, so the loop
stores it, marks it, and closes it when the loop ends.

Two budgets change for programs outside the pinned set. A host function called in tail position costs one more
instruction, the return that follows it. `load` costs one unit per byte of source it compiles.

## Limits of these measurements

No benchmark exercises the new features themselves: bitwise operators, `goto`, to-be-closed variables,
finalizers, or `load`. Their cost on the paths that existed before is what is measured here.
