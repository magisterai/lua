# Four-engine source comparison

This optional, separate Go module compares our current compiler/runtime, the pinned MagisterAI GopherLua fork,
Shopify go-lua, and native C Lua 5.5. They compile the same source from `internal/benchmarks`. It adds no reference
dependencies to the runtime module. The original Go fork targets Lua 5.1 and Shopify targets Lua 5.2.

The small C adapter measures C Lua through its native embedding API. This avoids adding cgo overhead and lets
all four engines perform their outer measurement loop in the host language. Every timed call checks its result.
Each sample runs 1,000 calls after 50 warmup calls. Most programs use 4,096 inner iterations; tail recursion uses
128 and protected failure uses 256. Every workload's source, inputs, iteration count, and expected result are
recorded in the metadata. Setup, compilation, and process startup are excluded. Engine order rotates and reverses
across nine samples, reversing after each complete rotation through the active engines. Tests check that each
engine occupies every position equally over two cycles. Normal garbage collection stays enabled; Go garbage
from previous samples is collected before each timed Go sample. C allocation counts are
not measured and are omitted from its rows.

From the project root on macOS, build the pinned C reference and adapter:

```sh
cc -O2 -std=c99 -DMAKE_LIB -DLUA_USE_MACOSX -I refrences/lua-c \
  tools/reference/native/runner.c refrences/lua-c/onelua.c -lm -o /tmp/lua-native-reference
cd tools/reference
go build -o /tmp/lua-reference-comparison .
/tmp/lua-reference-comparison -native /tmp/lua-native-reference \
  -output ../../performance/results/reference.jsonl
```

Create the output directory first. Existing output files are never overwritten. The first JSONL row records
execution metadata, binary hashes, and the C adapter's compiled platform and protection mode. Use the matching
Lua platform configuration on other operating systems. A generic build can use a much slower setjmp path for
protected calls; do not use that build to represent the normal platform runtime.
The remaining rows contain per-engine samples. An interrupted run can
leave a partial file: a complete default run has 1,197 sample rows plus metadata. Twenty-eight workloads run in
all four engines and seven run in three. Shopify converts numeric error objects into location-prefixed
strings, so the unchanged ProtectedFailure program fails its result check, it does not implement string
patterns, so the find, match, gsub, and gmatch workloads fail, and it does not implement coroutines, which two
workloads use. Those reference/workload pairs are
explicitly excluded in metadata and shown as not comparable in the report. They have no fabricated timing sample.
The suite covers numeric types, branches, array reads/writes, hash hits/misses, sparse keys, closures, tail calls,
varargs, multiple results, string comparisons, protected success/failure, host reentry, three workloads that
make tables and leave their collection to each engine, two that make coroutines and switch between them, and
nine string workloads restricted to what Lua 5.1 through 5.5 share. Four allocation and
collection workloads remain in our paired suite: explicit Lua collection is not comparable to automatic GC
simply by placing all engines in the same table.

The Shopify adapter retains its function and arguments on its Lua stack, invokes through ProtectedCall, checks
the result, and removes only that result. Its Go callback reentry also uses ProtectedCall. State lifetime is
managed by Go's collector; the adapter clears retained stack values after each workload. Go adapter tests execute
every supported program repeatedly with collection between calls. The pinned numeric-error mismatch has its own
compatibility test so a future upstream fix prompts removal of the exclusion.

Reference versions are recorded in `refrences/README.md`; the Shopify module uses a local replacement with its
commit-derived pseudo-version. The measurements describe these workloads and the local
machine, not full-language performance. Repeat a complete run before relying on an engine ranking. In particular,
do not mix these host-loop measurements with historical records that timed a Lua outer loop for C Lua.
