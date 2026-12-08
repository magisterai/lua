# The sweep, and a state after a peak

A state that had held 100,000 tables and dropped them made a table of two fields in 251 ns, where a new
state made it in 50 and C Lua in 45. This is the record of the change that removed the difference, of what
it cost, and of a weakness in finalizers that it brought out and that was fixed with it. The design is in
[the collection note](../documentation/architecture/collection.md#the-sweep-and-the-size-of-an-arena).

## Method

Apple M4 Pro, macOS, Go 1.27.1. The paired suite is the build before and the build after, nine times each,
in alternation. The four-engine comparison took nine samples of each workload, for the build before and the
build after one after the other. The small programs below were timed with the `lua` command and with C Lua's
own interpreter, 2 million turns of a loop each, the best of three.

One benchmark was added so that the change stays measured: `CollectionAfterPeak` runs the three programs of
`CollectionAutomatic`, which discard what they allocate, in a state that has first held 100,000 tables,
strings and closures and collected them. The build before is the revision before with this benchmark added
to it.

## Where the time went

The occupied flag and the mark of an object were fields of its slot, and a sweep read every slot the arena
had ever given out to find them. After a peak the state is small again, so its cycles are short and many,
and each of them went over every slot of the peak: 100,000 empty slots of 120 bytes for each few hundred
tables made.

## The change

An arena keeps an occupied bit and a mark bit for each slot in two words for each chunk of 32 slots, apart
from the slots. A sweep works on the words and reads the slots it releases and no other. It goes from the
high end of the arena down, and the slots it frees are given out lowest first, so that objects gather at the
low end. When a sweep of an arena begins, the chunks at the high end that held nothing for the whole cycle
are let go of, but for a quarter as many as are in use.

The quarter was measured. Without it the churn of tables made seven chunks again in each call, 26 KB of Go
memory on top of the 24 KB the call allocated in all, because a cycle uses one chunk more or less than the
one before.

## Result

Timed with the `lua` command, for one turn of a loop that makes an object and drops it:

| | Before | After | C Lua |
| --- | ---: | ---: | ---: |
| `{x = i, y = i}` in a new state | 49 ns | 49 ns | 46 ns |
| after 100,000 tables were made and dropped | 248 ns | 49 ns | 45 ns |
| after 1,000,000 tables were made and dropped | 279 ns | 49 ns | 44 ns |
| after 200,000 strings were made and dropped | 265 ns | 49 ns | 45 ns |
| while 100,000 strings are alive | 206 ns | 98 ns | 48 ns |
| while 100,000 tables are alive | 115 ns | 119 ns | 47 ns |
| while 31,250 tables are alive, one in each chunk of a million | 162 ns | 154 ns | 46 ns |
| `"s" .. i` in a new state | 85 ns | 85 ns | 99 ns |
| after 200,000 strings were made and dropped | 130 ns | 86 ns | 99 ns |
| while 100,000 strings are alive | 187 ns | 142 ns | 124 ns |
| a closure in a new state | 40 ns | 40 ns | 39 ns |
| after 200,000 closures were made and dropped | 63 ns | 36 ns | 38 ns |

A table made while 100,000 strings are alive takes half the time it took for a second reason: marking an
object that is marked already reads its bit and not its slot.

[In the paired suite](arena-sweep-paired.json):

| | Before | After | Change |
| --- | ---: | ---: | ---: |
| the churn of tables after a peak | 3,863 µs | 1,490 µs | -61% |
| the churn of closures after a peak | 1,448 µs | 1,321 µs | -8% |
| a cycle over 1,000,000 tables in groups | 19.0 ms | 15.4 ms | -18% |
| a cycle over 1,000,000 tables in one array | 14.9 ms | 12.3 ms | -18% |
| a cycle over 100,000 tables in groups | 1,319 µs | 1,208 µs | -9% |
| a cycle over 10,000 tables in groups | 127.6 µs | 113.5 µs | -10% |
| the churn of tables in a new state | 1,511 µs | 1,506 µs | 0% |
| a full collection of a state with 256 tables | 3.48 µs | 3.59 µs | +3% |

Of the suite's 118 benchmarks 90 are within 3% and 106 within 5%. Outside 5%, apart from the gains, are
these:

- **The churn of strings after a peak takes 1,737 µs where it took 695.** It took 695 because nothing was
  collected: the build before allocated 32 bytes of Go memory in a call that makes 20,000 strings, where a
  new state allocates 242 KB. A cycle of that state was so long that the strings of one call were still
  there for the next, which found them and made none. The state after a peak now takes what a new state
  takes, 1,751 µs, and collects what a new state collects.
- **`table.insert` at the front is 10% slower**, 323 µs to 361, in [the libraries'
  benchmarks](arena-sweep-library-paired.json) in two runs. Its code is what it was, and its time was
  already known to move by a third with where the code around it lies.
- **Lookups of 5 ns** by the host move by 3 to 8% each way, and `ValueCopy` by 13%, as in every record.

Inside 5% and measured three times are a Lua call, 58.9 µs to 61.4 for the workload, and a host call, 66.5 µs
to 68.6: 3 to 4%. Method calls, closure calls and tail calls are where they were. The cause is where things
lie in memory and not what the new code does, which three builds show. The build before with three unused
words added to each arena, and no other change, has the Lua call 3% slower. The build after with 48 unused
bytes before the thread in the state has both calls where they were, and with any other multiple of 8 bytes
up to 56 it does not. A build with each chunk's flags beside the pointer to the chunk, which leaves an arena
the size it was, has the Lua call 5% slower. None of the three was kept. The comparison with C Lua, which
is another program built of the same code, shows no change in either call.

A new state is 136 bytes larger, 2,128 bytes for 1,992: 24 for each of five arenas and 16 for the root of
the finalizer fix below, which by itself moves neither call. `Activation/ColdState` allocates 24 objects
for 22 and 272 bytes more. Allocating an object and releasing it takes 0.8 ns more for the bit it sets,
7.4 ns to 8.2 for a table with no storage.

[Against C Lua](arena-sweep-reference.jsonl), with the build before
[measured the same way](arena-sweep-before-reference.jsonl), the median over the 33 workloads is 1.76 times
C where it was 1.77. No workload of the comparison holds a state through a peak, and none moved by more than
its noise: a Lua call is 1.97 times C in both and a host call 2.29 in both.

## A finalizer at the memory limit

A test that runs finalizers which allocate, in a state limited to 512 KiB, failed with the new sweep. The
sweep was not wrong. The test had passed because the old sweep happened to bring the state to its limit
between two finalizers, where a full collection is allowed, and the new one brought it there inside a
finalizer, where none was. That was a weakness already listed: a finalizer that reached the limit got no
collection, though the state held garbage enough.

A full collection in an emergency now runs under a finalizer as it runs anywhere else, as C Lua's does. It
runs no finalizer itself. The object being finalized is a root while its finalizer runs, and the objects
whose finalizers have yet to run are kept, as that collection keeps every object with a finalizer. Five test
cases that fail on the build before pass: finalizers that each leave 100 tables behind, queued by automatic
cycles and found by one collection, each with a collector step at every allocation and without, and a host's
finalizer that needs half the limit and then reads the object it was given.

## What was tried and left out

**The flags beside the pointer to the chunk**, in one list of 16 bytes for each chunk, so that an arena is
the size it was. Method calls were 3% slower and a Lua call 5%. A slot is then found through an element of
16 bytes and not of 8, on the path of every table access.

**Padding the state** to where calls measure fastest. One offset of eight tried gives the calls their time
back. Nothing says the next change to the state leaves it there.

## What else was found

- **A table made while 100,000 tables are alive takes 119 ns against C's 47**, and this change does nothing
  for it. Each cycle marks the 100,000, and a table of two fields here is 376 bytes where C's is about 130:
  the live heap is 38 MB and no longer fits in the cache.
- **An arena gives back its high end only.** With one table kept in each chunk of a million, nothing is
  given back, and a table takes 154 ns to make: the state is charged for little, so its cycles are many,
  and each still has 31,250 chunks to go over.
