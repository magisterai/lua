# Value representation and ownership

## Initial representation

`Value` is two `uint64` fields, 16 bytes in total, with no Go pointers. Its zero value is Lua nil. Booleans,
signed 64-bit integers, and binary64 floating-point bit patterns are stored inline without boxing allocations.
No production implementation code uses `unsafe` or encodes Go pointers as integers.

| Value class | Payload, 64 bits | Descriptor, 64 bits |
| --- | --- | --- |
| Nil | Zero | Nil tag |
| Boolean | Zero or one | Boolean tag |
| Integer | Complete integer bit pattern | Integer tag |
| Float | Complete floating-point bit pattern | Float tag |
| Object | Thirty-two-bit generation and thirty-two-bit slot index | Fifty-six-bit owner and eight-bit tag |

Strings, tables, and functions live in typed arenas backed by fixed 32-slot Go-allocated chunks. Slot indices and addresses survive growth.
Reusing a released slot increments its generation. A slot whose generation cannot advance is retired, preventing
an old handle from becoming valid again. An arena lets go of chunks at its high end that have emptied, and
remembers their generations; see [the sweep](collection.md#the-sweep-and-the-size-of-an-arena). State
identities separate handles from different states. State operations reject stale or foreign object values.

Arena growth allocates another chunk without copying existing slots. Internal slot pointers remain valid across
allocation. Collection can invalidate an unrooted slot; a pointer held across a collecting callback still requires
a root. Public handles continue to check generation and ownership.

Typed host access uses one shared checked slot resolver. A successful lookup checks the closed-state flag,
the full owner/type descriptor, and the slot's bounds, occupancy, and generation exactly once. The small resolver
can inline; error classification is outside that path. Valid wrong-type values return the corresponding type
error, while stale/foreign values return `ErrInvalidValue` and closed states return `ErrClosedState`.
Keys, stored values, and call arguments remain independently validated.

`State.Call` checks the function before its arguments and passes its resolved object into frame preparation.
Bytecode calls check the dynamic function type and access a slot whose liveness follows from active stack roots.
The fixed Lua call path caches the loaded routine and constants. Internal raw access omits host ownership and
generation checks only where the verifier, checked inputs, and collector invariants already establish them.

## Lifetime contract

An object `Value` held only by Go code is borrowed. The Lua collector cannot discover integer handles inside
arbitrary Go variables or closures. Use `State.Retain` to obtain a `Reference`, and close it when no longer needed.
Loaded programs, active stack slots, active functions, captured-variable cells reached through closures, and
explicit references supply roots. Returned objects
must be retained before a later collection if needed.

Collection also runs automatically, but only while Lua is executing; see [collection](collection.md).
Host code running outside a call is never interrupted by it. A value created or received inside a host callback
stays alive until that callback returns. A value the host keeps from one call to the next must be retained:
the next call may complete a collection cycle.

Strings are immutable byte sequences and may contain zero bytes or invalid UTF-8. This implementation interns
all strings within a state, making valid same-state raw equality a handle comparison. The intern table does not
keep dead Lua strings alive: sweeping removes their entries. Selective interning cannot be switched on independently: Value.Equal and hash key identity currently rely on
canonical string handles. A long-string experiment must redesign equality and hashing together, then measure
concatenation churn. This change is deliberately deferred rather than silently breaking string equality.

## Numerical correctness and tables

Integer arithmetic wraps modulo 2^64. Floating division always produces a float. Integer floor division and modulo
handle negative operands according to Lua's rules, including the minimum integer divided by minus one. Mixed
integer/float equality and ordering avoid converting both operands to floats, which loses distinctions above
2^53. Float-to-integer conversion has an exclusive upper bound at 2^63. NaN is unequal to every value; positive
and negative zero compare equal.

Table keys normalize exactly integral floats to integers, including negative zero. Assigning nil or NaN keys
fails; reading either produces nil. Nil values remove entries. Storage growth partitions positive integer keys
by density, allowing half-dense ranges to use the array. Existing writes and deletions keep their positions.
`TableLength` searches both partitions for a valid raw Lua border with bounded exponential/binary search.
See [table partitioning](table-partitioning.md) for the growth policy, iteration guarantees, and measurements.

## Why handles remain the initial choice

The representation experiments include both a 24-byte pointer layout and a 16-byte payload-plus-pointer layout
with static scalar type sentinels. The latter removes the value-array storage advantage of handles. It still adds
Go pointer scanning to scalar arrays and does not implement the same explicit-release or stale-handle semantics.
Copying, checked object reads, and whole-Go-GC costs are measured separately. None is a complete runtime comparison.
Handles remain the production representation pending object-heavy workload and lifetime-policy measurements.

The layout supports zero-allocation scalar and warmed execution paths. Keep it as the working baseline while
testing object-heavy programs, string churn, closures, host transfers, and collection pressure. Do not introduce
pointer packing, NaN boxing, or unsafe dereferencing without a demonstrated need and lifetime proof.
The [performance notes](../../performance/README.md) record measurements and their limits.
