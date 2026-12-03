# Variable names and the string library: performance

This revision records debug information for error messages and adds the string library. Neither touches the
interpreter loop. Against the previous commit, 93 of 96 benchmarks move by less than 5% and every timing check
passes the 15% gate; five allocation checks fail, four of them in the compiler by design. See the designs for
[variable names](../documentation/architecture/core-language.md#error-messages-and-positions) and
[the string library](../documentation/architecture/string-library.md).

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor and normal Go garbage collection.
The [paired record](string-library-paired.json) alternates the binary of commit `98352ba` and the final binary
for nine pairs with 200ms samples, with the load average falling from 3.1 to 2.9. No threshold was changed.

## Timing

The three changes above 5%:

| Benchmark | Before | After | Median paired change |
| --- | ---: | ---: | ---: |
| While loop | 18.36 µs | 19.34 µs | +6.28% |
| Public array update | 5.24 ns | 5.50 ns | +5.08% |
| Integer round trip | 0.30 ns | 0.31 ns | +9.87% |

None of them runs code this revision changed. The interpreter loop and the public table write compile to the
same instructions in both binaries; only their addresses differ. The first two reproduced in a second run, so
they are placement effects of the kind seen before, not noise, and a later change may reverse them. The third is
one hundredth of a nanosecond.

The five source workloads range from -2.6% to +1.8%.

Compilation is 3.8% and 4.0% slower on the two measured programs. That is the cost of recording each local's
name and scope, the names of captured variables, and the method lookups.

## Allocation checks

| Benchmark | Before | After | Cause |
| --- | ---: | ---: | --- |
| Compile, Lua call workload | 15,416 B, 138 | 16,552 B, 143 | Debug information |
| Compile, numeric workload | 8,584 B, 93 | 9,272 B, 96 | The same |
| Activation, 250 registers | 11 B | 12 B | Rounding of an amortized allocation |

## The previous revision, measured again

The [core language record](core-language.md) was taken on a busy machine. The
[same comparison on a quiet one](core-language-quiet-paired.json) agrees with it: 93 of 96 benchmarks within
5%, error values escaping to Go +9.9%, errors through host reentry +5.4%, and the five source workloads between
-1.4% and +1.8%.

## Limits of these measurements

No benchmark calls a string function or raises an error whose message names a variable, so the cost of the new
code itself is not measured here. A method call on a string takes the interpreter's fallback path on every
call, which is expected to be slow and is listed in `TODO.md`.
