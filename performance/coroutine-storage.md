# Coroutine storage kept for reuse

Making a coroutine with `coroutine.wrap` and running it took 2.6 µs, where C Lua takes 0.13: the largest gap
the search for [table storage](table-storage.md#what-else-was-found) had turned up. This is the record of
where that time went, of the change that removed most of it, and of a charge that was never given back,
which was found on the way. The design is in
[the coroutine note](../documentation/architecture/coroutines.md#storage-kept-for-the-next-coroutine).

## Method

Apple M4 Pro, macOS, Go 1.27.1. The paired suite is the build before and the build after, nine times each,
in alternation. The four-engine comparison took nine samples of each workload, for the build before and the
build after one after the other. The small programs below were timed with the `lua` command and with C Lua's
own interpreter, a million turns of a loop each, the best of three.

Two workloads were added to the benchmarks so that the change could be measured and stays measured:
`CoroutineWrap` makes a coroutine with `coroutine.wrap` and runs it to its end, 1,024 times, and
`CoroutineSwitch` resumes one coroutine that yields, 4,096 times. The comparison with C Lua now has 35
workloads. Shopify go-lua has no coroutines and runs neither. The build before is the revision before with
these two workloads added to it.

## Where the time went

The switch was never slow: a resume and the yield that answers it took 56 ns against C's 50. What was slow
was a coroutine's first resume, and Go's allocator said why. A coroutine made with `coroutine.wrap` and run
took six pieces of Go memory, 6 KB in all:

| Piece | Bytes |
| --- | ---: |
| the stack | 5,376 |
| the thread | 512 |
| the frames | 64 |
| the function `coroutine.wrap` returns, in three pieces | 56 |

The stack is 89% of it. A stack holds a window of 256 registers past its top, so that an instruction can
address any register without a check, and a new one is 328 values whatever the coroutine does with it. C
Lua's is 40 values. Each stack came from Go's allocator cold, was cleared, and went back to Go's collector.

## The change

The state's reserve, which keeps the storage of the tables its collector frees, keeps the storage of
coroutines too, within the same bound. In the order they were made, each step timed with the `lua` command
in one run:

| | Stacks and frames kept | And not cleared | And threads kept |
| --- | ---: | ---: | ---: |
| `coroutine.create` | 136 ns | 136 ns | 97 ns |
| create and run | 219 ns | 196 ns | 165 ns |
| wrap and run | 254 ns | 235 ns | 184 ns |
| wrap a new closure and run | 364 ns | 337 ns | 220 ns |
| create, yield, drop | 437 ns | 417 ns | 393 ns |

- **The stack and the frames of a coroutine that ends are kept**, and the next coroutine's first call takes
  them. With this step `coroutine.wrap` returns one function of the library's that captures the coroutine,
  in one piece of memory where it took three. This is nine tenths of the gain.
- **A stack is not cleared.** A stack that was taken was cleared up to its length, 4 KB, as a new one is by
  Go. Only the values below a thread's top are live, and a call writes its registers before anything reads
  them: a thread that returns from one call and makes another relies on the same.
- **The thread of a coroutine the sweep frees is kept.** It is reset to what a new thread is. A first trial
  that kept 256 threads at most gave 3 to 7% for a coroutine that runs to its end. The reserve's own bound,
  which at its floor of 256 KiB has room for 512 threads, gave the figures above: with fewer, a cycle of the
  collector frees more threads than are kept, and the rest are allocated again.

## Result

Timed with the `lua` command, for one turn of a loop:

| | Before | After | C Lua |
| --- | ---: | ---: | ---: |
| `coroutine.create` | 136 ns | 97 ns | 77 ns |
| create and run | 1,280 ns | 164 ns | 106 ns |
| wrap and run | 2,626 ns | 184 ns | 125 ns |
| wrap a new closure and run | 3,022 ns | 222 ns | 178 ns |
| create, yield once, run to the end | 2,747 ns | 240 ns | 185 ns |
| create, yield once, drop | 1,690 ns | 411 ns | 166 ns |
| a generator of ten values, for each value | 268 ns | 87 ns | 75 ns |
| wrap and run, while 10,000 coroutines are suspended | 2,498 ns | 333 ns | 258 ns |
| wrap and run, after 10,000 coroutines were dropped | 2,751 ns | 178 ns | 127 ns |
| resume and yield | 56 ns | 57 ns | 50 ns |
| resume and yield with three values each way | 65 ns | 65 ns | 63 ns |

[In the paired suite](coroutine-storage-paired.json):

| | Before | After | Change |
| --- | ---: | ---: | ---: |
| `CoroutineWrap` | 832.3 µs | 208.2 µs | -75% |
| `CoroutineSwitch` | 256.7 µs | 251.0 µs | -2% |

A call of `CoroutineWrap` allocated 6,170 KB of Go memory in 6,151 pieces and allocates 66 KB in 1,028: one
piece of 64 bytes for each function `coroutine.wrap` returns. A call of `CoroutineSwitch` allocated 6 KB in
8 pieces and allocates 0.6 KB in 2.

Of the suite's 120 benchmarks 102 are within 3% and 113 within 5%. Outside 5%, apart from the gain, are six
that were measured a second time:

- **Building a table by the host**, four of eighteen cases 3 to 7% slower. In the second run all eighteen
  are within 1.2%.
- **`Next` over an array part** 8% faster in one case and 5% slower in the next. In the second run 4% faster
  and 3% slower.
- **A lookup of 5 ns** by the host 11% slower in one case of eighteen, and `ValueCopy` 10%, as in every
  record.

A Lua call is 3% faster, 61.7 µs to 59.5, which is the 3% it lost to where things lay in the record before
this one. In [the libraries' benchmarks](coroutine-storage-library-paired.json) `table.insert` at the front
is 11% faster, 361 µs to 321, which is the 10% it lost there: neither is this change's doing.

[Against C Lua](coroutine-storage-reference.jsonl), with the build before
[measured the same way](coroutine-storage-before-reference.jsonl):

| | Before | After |
| --- | ---: | ---: |
| `CoroutineWrap` | 6.54 | 1.18 |
| `CoroutineSwitch` | 1.17 | 1.12 |

The median over the 35 workloads is 1.77 times C, and the comparison was run twice to say so: the build
before gave 1.75 and 1.78, the build after 1.77 and 1.77. Three workloads that make no coroutine moved the
same way in both runs: `MultipleResults` is 5% slower, 72 µs to 76, `string.sub` 4.5% faster, 205 µs to 196,
and a Lua call 3 to 6% faster. The paired suite, which is another program built of the same code, has the
first two within 2%. The code they run is what it was, and where it lies in the program is not.

GopherLua takes 20 times as long as this runtime for `CoroutineWrap` and allocates 115 MB in a call.

## A charge that was never given back

`coroutine.wrap` charged the state 32 bytes for the value its function captures, which the function's own
charge covers already. The function gave back its own charge when it was collected and nothing gave back
the 32. A script that called `coroutine.wrap` in a loop came 32 bytes nearer its memory limit with each
call, and a state with no limit reported more memory in use than it had. A test that makes 500 wrapped
coroutines three times over and compares the charge fails on the build before.

## What else was found

- **A coroutine dropped while it is suspended takes 411 ns against C's 166.** Its stack goes to the next
  coroutine as any other does. But a suspended coroutine is charged for a stack of 5.2 KB, where C Lua's is
  about 1 KB, so a program that drops them reaches the collector's threshold about five times as often.
- **With 10,000 coroutines suspended a coroutine takes 333 ns to make and run where it takes 178 with
  none**, and C Lua goes from 127 to 258. Each cycle marks the stacks of all of them.
- **A coroutine is charged 256 bytes and its thread is 504.** The charge is what it was.
- **`coroutine.status` and `coroutine.running` take 31 ns against C's 14**, which is the host call they are.
