# Table array and hash partitioning

Tables keep a Value array and an open-addressed hash part. Positive integer keys can occupy either part;
strings, object keys, non-integral floats, zero, negative integers, and sufficiently large integers stay hashed.
Public access still validates ownership and normalizes exactly integral floats before reaching table storage.

## Storage policy

Lookup and writes to existing array positions retain their direct path. Existing hash entries are replaced
in place. Deleting an entry never changes its slot or the partition boundaries, including deletion by weak
collection. Hash tombstones preserve the key needed to resume Next after deletion, without tracing it as a root.

A genuinely new key triggers repartitioning when the hash part would reach 75% used-slot occupancy. Used slots
include tombstones; rebuilding can compact deleted entries as well as grow storage. A temporary histogram counts
live positive integer keys in ranges ending at powers of two. No persistent density counters are added to table
objects, ordinary writes, or collector paths.

An array slot costs one 16-byte Value. A hash slot costs two Values and requires unused slots for probing.
At 75% occupancy the approximate hash cost is 8/3 Values per live key. New arrays therefore require 3/8 density.
Once an array exists, a lower 1/4 threshold allows growth or retention. This hysteresis avoids constructing a
series of temporary overflow hashes between array doublings. Partitioning is history dependent, as Lua permits;
it is not a promise of identical layouts for different insertion orders.

When eight slots can hold every entry, the initial array reservation matches the hash part's minimum slot count
at half its backing-storage cost. Small mixed tables retain compact arrays instead of that reservation.
Histogram counts include every key covered by it. Consecutive appends with
no live hashed entries extend the array directly, growing a full one of 256 slots or more to the next power of
two, and avoid a histogram scan. The first
key ineligible for array storage also allocates hash storage directly, without scanning a preallocated array.

The selected array size is bounded by 2^24 slots, matching the existing array-capacity limit. Larger keys remain
valid hash keys. Repartitioning copies the retained array prefix, moves any live suffix into the new hash part,
then places each live old hash entry in its selected partition. Tombstones are discarded. Allocation does not
invoke Lua callbacks or the explicit Lua collector, so temporary old/new backing storage needs no additional
Lua roots. Automatic collection would need to revisit that allocation boundary.

If only the incoming key enters a growing array and the hash needs neither migration nor compaction, its
existing storage is reused. Adding one array element to a small mixed table must not allocate/copy its hash.

## Rejected experiment

The first prototype chose the exact smallest sum of rounded array and hash capacities. At a hash-capacity
boundary it could save memory by moving just a few keys into an array while leaving the hash nearly full.
The next insertion then rebuilt the table again. Construction benchmarks exposed severe allocation and time
regressions despite faster lookups. The density rule and separate growth threshold give the algorithm useful
headroom instead of chasing those local capacity savings. Failed measurements are retained.

## Length and iteration

Array length is a storage boundary, not a Lua sequence length. A valid Lua border can lie in either partition.
The search of the array part is the reference's: it begins at the border last found, looks at the four
positions on either side, and halves the rest of the way, down from an absent position or up to an absent
last one. A table made with room, by a constructor or `table.create`, begins in the middle, as there. With
the last array position present, exponential search finds an absent integer key beyond it, then binary
search finds a border. The integer maximum is handled explicitly so doubling and successor checks cannot
overflow.

Where the search begins is observable in a table with holes, which has several borders: `#{1, 2, 3, 4, 5, 6,
nil, nil, nil, 10}` is 6 in the reference and here, and was 10 when the search began at the end.

This search does not assume a sequence without holes: it maintains endpoint facts and can return any valid
border. Tables with holes can have several valid answers. Dense sequences still return their unique length.

Next traverses the array followed by the hash slots. Updates, deletion of the current entry, and weak-value
clearing preserve continuation positions. Insertion can change the layout and invalidate traversal order,
consistent with the existing API contract. Repartitioning does not alter weakness or finalizer registration.

## Evidence and next step

Tests compare mixed numeric-key churn with an independent map, validate every returned border, and check for
duplicates or missing entries in traversal. They cover deletion during iteration, weak values, noncollectible
integer weak keys, integer overflow, float/integer key equivalence, and native Lua border predicates.
The benchmark matrix measures lookup, construction with explicit collection, retained backing storage, and
traversal across six densities and three insertion orders. The complete runtime comparison remains separate
from those focused measurements. Three additional cases cover small mixed tables and the order of introducing
their array element. See [the performance record](../../performance/table-partitioning.md).

The final binary has a reproducible checked dense-array lookup regression despite unchanged lookup instructions;
the interpreter's source array workload stays nearly flat. Investigate that checked boundary before expanding
semantics. Metamethod fallback remains the next language milestone, beginning with __index and __newindex through
the existing continuation protocol. Keep raw table storage separate from that semantic fallback.
