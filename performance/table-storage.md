# Table storage kept for reuse

The 30 shared workloads made no tables. A program that makes them, which is most programs, was further from
C Lua than any of the 30 said: a constructor of two fields took 2.3 times C's time and one of eight fields 3.1
times. This is the record of finding where that time went, of the change that removed most of it, and of
what else the search turned up. The design is in
[the architecture note](../documentation/architecture/table-storage.md).

## Method

Apple M4 Pro, macOS, Go 1.27.1. The paired suite is the build before and the build after, nine times each,
in alternation. The four-engine comparison took nine samples of each workload, for the build before and the
build after one after the other. The small programs below were timed with the `lua` command and with C Lua's
own interpreter, 4 million turns of a loop each, the best of three.

Three workloads were added to the benchmarks so that the change could be measured and stays measured:
`TableFields` makes a table of two fields in each turn, `TableList` a list of three items, and `TableAppend`
appends 4,096 items to one table. The comparison with C Lua now has 33 workloads. The build before is the
revision before with these three workloads added to it.

## Where the time went

The time of a constructor followed the bytes it allocated and not the fields it stored:

| Constructor | Bytes of storage | Before | C Lua |
| --- | ---: | ---: | ---: |
| `{}` | 0 | 16 ns | 17 ns |
| `{i, i, i}` | 48 | 37 ns | 38 ns |
| `{x = i}` | 256 | 88 ns | 39 ns |
| `{x = i, y = i}` | 256 | 103 ns | 44 ns |
| four fields | 256 | 143 ns | 55 ns |
| eight fields | 512 | 268 ns | 87 ns |

A table with no storage costs what C's costs. Storing the fields themselves was a small part: a store that
walked the hash part once, where it walked it three times, took 4 ns off each field. The rest was the
storage, which came from Go's allocator cold and went back to Go's collector, where C Lua's `free` and
`malloc` hand the same block round.

Two guesses about the collector were measured and were not it. Go's collector made to run an eighth as often
took 30 ns off a table and left 59. Go's collector turned off took less off than that, because the heap then
grows through memory the program has never touched.

## The change

The state keeps the storage of the tables its collector frees and makes the next tables of it. The reserve
is bounded: 256 KiB, or a quarter of what the state held after its last cycle if that is more, and never more
than a quarter of a memory limit. What no table takes for a whole cycle is let go of.

The bound of 256 KiB was measured. It is what the tables of one cycle of a small state come to:

| Bound | `{x = i}` | `{x = i, y = i}` | eight fields |
| --- | ---: | ---: | ---: |
| none kept | 85 ns | 102 ns | 263 ns |
| 32 KiB | 71 ns | 80 ns | 207 ns |
| 64 KiB | 71 ns | 77 ns | 206 ns |
| 128 KiB | 58 ns | 65 ns | 186 ns |
| 256 KiB | 45 ns | 54 ns | 154 ns |
| 512 KiB to 2 MiB | 45 ns | 54 ns | 153 ns |

## Result

Timed with the `lua` command, for one turn of a loop that makes the table and drops it:

| | Before | After | C Lua |
| --- | ---: | ---: | ---: |
| `{x = i}` | 88 ns | 44 ns | 39 ns |
| `{x = i, y = i}` | 103 ns | 51 ns | 44 ns |
| four fields | 143 ns | 77 ns | 55 ns |
| eight fields | 268 ns | 146 ns | 87 ns |
| `{i, i, i}` | 37 ns | 32 ns | 38 ns |
| `{i, i, x = i}` | 109 ns | 55 ns | 54 ns |
| `setmetatable({x = i, y = i}, P)` | 136 ns | 85 ns | 55 ns |
| `{}`, then two fields | 104 ns | 55 ns | 94 ns |
| `{x = i}`, then two more fields | 122 ns | 63 ns | 117 ns |
| `{}`, then ten appends, for each append | 29 ns | 26 ns | 24 ns |
| `table.pack(i, i, i)` | 148 ns | 99 ns | 71 ns |
| a function that returns `{x = a.x + b.x, y = a.y + b.y}` | 133 ns | 84 ns | 57 ns |

[In the paired suite](table-storage-paired.json):

| | Before | After | Change |
| --- | ---: | ---: | ---: |
| `TableFields` | 401.8 µs | 247.5 µs | -39% |
| a loop that makes and drops tables, with the collector on | 2,270 µs | 1,500 µs | -34% |
| `TableList` | 198.1 µs | 157.9 µs | -20% |
| `TableAppend` | 63.4 µs | 62.2 µs | -2% |
| `table.pack`, in [the libraries' benchmarks](table-storage-library-paired.json) | 169.3 µs | 123.2 µs | -27% |

Of the suite's 115 benchmarks 91 are within 3% and 99 within 5%. Outside 5%, apart from the gains, are these:

- **A call of a function with 128 or 250 registers** measured 15% faster and 72% slower in one run, and 4%
  slower and 23% faster in the next. It measures where the allocator puts a stack, as `ValueCopy` does.
- **`Next` over an array part is 7 to 10% slower**, 8.1 µs to 8.6 for 4,096 elements, and a write to an
  array part by the host 4 to 5%, 2.76 ns to 2.88, in two runs each. Their code is what it was.
- **Lookups of 5 ns** by the host move by 3 to 9% each way, which
  [says more about the machine than the code](conformance.md#the-rest-of-the-suite).

A full collection that the host asks for of a state with 256 tables takes 4% longer, 3.35 µs to 3.49. A new
state takes the time and the memory it took: the reserve is made when the collector first has storage to
keep.

[Against C Lua](table-storage-reference.jsonl), with the build before
[measured the same way](table-storage-before-reference.jsonl):

| | Before | After |
| --- | ---: | ---: |
| `TableFields` | 1.80 | 1.13 |
| `TableList` | 1.07 | 0.86 |
| `TableAppend` | 3.13 | 3.21 |

The median over the 33 workloads is 1.76 times C, and over the 30 there were before 1.76: the change is to
two workloads, and the median stands among the others. A call of `TableFields` allocated 1,050 KB of Go
memory and allocates 2 KB; a call of `TableList` 197 KB and 1 KB.

## What was tried and left out

**A hash part of the size the constructor needs**, two slots for one field and four for two, where both get
eight. With the reserve in place it took `{x = i}` from 43 ns to 35 and `{x = i, y = i}` from 51 to 48. It
made a table that gets two fields more after its constructor 155 ns where it is 64, for the rebuilding. And
it made a test fail that had a state of 512 KiB whose finalizers allocate: with smaller tables more of them
wait for their finalizers at once, and a finalizer that reaches the limit gets no collection. It was left out.

**The interpreter's loop.** One turn of an empty `for` loop takes 1.7 ns against C's 0.6. Three accounts of
that were each put to a measurement and none held: the five branches the step of the loop takes where two
would do, the wait of the next instruction's address on the word of the jump that leads to it, and the wait
of a load on the store before it. A step with two branches took what the step with five took. This processor
runs a counter kept in memory as fast as one kept in a register, 0.24 ns a turn, and a jump read from memory
in 0.31 ns. Nothing was changed.

## What else was found

The small programs that found the constructors found these, each timed with the `lua` command against C Lua
and none looked at further:

| | This runtime | C Lua | Times C |
| --- | ---: | ---: | ---: |
| `{x = i, y = i}` after 100,000 tables were made and dropped | 251 ns | 45 ns | 5.6 |
| `{x = i, y = i}` while 100,000 tables are alive | 124 ns | 48 ns | 2.6 |
| making a coroutine with `coroutine.wrap` and running it | 2,811 ns | 167 ns | 17 |
| `t[#t + 1] = i`, for 1,000 items | 18.1 ns | 5.5 ns | 3.3 |
| `string.rep` of 100 characters | 612 ns | 157 ns | 3.9 |
| `i ^ 2` | 13.4 ns | 2.2 ns | 6.0 |
| a field read that calls an `__index` function | 43 ns | 11 ns | 3.9 |
| `__add`, `__lt` and `__call` handlers | 25 to 41 ns | 9 to 12 ns | 2.8 to 3.5 |
| `select("#", ...)` and `select(2, ...)` in a function | 58 to 60 ns | 19 to 20 ns | 3.0 |
| `tonumber("12")` | 40 ns | 13 ns | 3.2 |
| `t[1]` read, and `t[2] = i` | 6.3 and 7.4 ns | 2.2 and 2.0 ns | 2.9 and 3.7 |
| `i - 1`, `i * 2`, `i % 3`, `i // 2`, `i / 2` | 4.8 to 5.1 ns | 2.1 to 2.6 ns | 2.0 to 2.4 |
| `fib(27)` | 11.9 ms | 4.6 ms | 2.6 |

The first is the collector's sweep, which goes over every slot a state has ever used in every cycle. The
operators with a constant operand load the constant with an instruction of its own, which C Lua's have in
them, and a constant index goes the way a constant name does and misses.
