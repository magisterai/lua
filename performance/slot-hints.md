# Slot hints and float results: performance

This revision adds a remembered hash slot to instructions with a constant key and stores float results
directly. Field reads are 33% faster, method calls 12%, protected calls 9%, and the float loop 6%. A read of a
missing key is 8% slower. Against C Lua 5.5.1, field reads go from 2.96 times slower to 1.90 and method calls
from 3.00 to 2.38. See [the design](../documentation/architecture/slot-hints.md).

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor and normal Go garbage collection,
on a quiet machine. The [paired record](slot-hints-paired.json) alternates the binary of commit `b83b023` and the
new binary for nine pairs with 200ms samples over the full suite. The
[four-engine record](slot-hints-reference.jsonl) is nine samples of identical source in this runtime, C Lua
5.5.1, GopherLua, and Shopify go-lua. No threshold was changed.

## Against the previous commit

| Benchmark | Before | After | Median paired change |
| --- | ---: | ---: | ---: |
| Field read | 29.03 µs | 19.28 µs | -33.49% |
| `string.format` | 82.04 µs | 71.02 µs | -13.49% |
| Method call through `__index` | 192.4 µs | 169.8 µs | -11.53% |
| Protected call, success | 185.1 µs | 168.6 µs | -9.19% |
| Float loop | 18.66 µs | 17.54 µs | -6.01% |
| Protected call, failure | 43.79 µs | 41.49 µs | -4.91% |
| While loop | 17.63 µs | 18.52 µs | +4.80% |
| Hash miss | 39.97 µs | 43.08 µs | +7.98% |

The protected-call and `format` gains come from globals: `pcall` and `string` are constant keys of the
environment table, so each lookup of them is a hit. The hash-miss cost is the failed check before a lookup the
instruction needed anyway. The while loop reads no table; its change is a placement effect of the kind recorded
before, in a loop that has moved by this much in both directions across recent revisions.

Four checks fail:

- **`ValueCopy`, 41.5% slower.** This benchmark is one 64 KiB `copy`. Run alone it gives between 620 and 980 ns
  in any one binary, including the previous commit's, depending on where its two buffers land. It measures the
  allocator's placement, not this runtime, and has now failed this way in two records.
- **A new state's first call** allocates 13,144 bytes in 22 allocations, from 13,112 in 21: the hints of the
  routine it loads.
- **Activation with 250 registers** rounds to 12 bytes per operation, from 11.

## Against C Lua

Time relative to C Lua 5.5.1, where 1.00 is equal and lower is faster:

| Workload | Before | After | Workload | Before | After |
| --- | ---: | ---: | --- | ---: | ---: |
| Field read | 2.96 | 1.90 | Protected call, success | 1.92 | 1.77 |
| Method call | 3.00 | 2.38 | Protected call, failure | 2.70 | 2.57 |
| Float loop | 3.21 | 3.05 | `string.format` | 0.63 | 0.56 |
| Hash miss | 1.84 | 1.94 | | | |

The median over the 30 shared workloads is 2.07 times C. The workloads still above twice C are the float loop
3.05, host reentry 2.73, failed protected calls 2.57, Lua calls and host calls 2.53, method calls 2.38, closure
calls 2.32, branches, varargs, multiple results, and array writes 2.13 to 2.15, string `sub`, `byte`, and
method calls 2.08 to 2.15, tail calls 2.07, and sparse keys 2.06.

## Verification

The ordinary suite, the race suite, and the reference tests pass. Four fuzz targets ran for 45 seconds each
without a failure.
