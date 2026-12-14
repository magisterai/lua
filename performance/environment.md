# Building a script environment

Invoker builds an environment for the main script, for each module it loads and for each nested Lua
tool call. A compiled tool can run many times. Each call still needs its own globals and library tables.

## What changed

After opening a named library and applying `Only` and `Without`, the runtime records function names
for diagnostics. It used to walk the table with `Next`, sort all the string keys, intern each name
again and look up its value. It now reads the string keys and function values together in one pass
over the hash slots. It sorts the functions by name so a function with aliases keeps the same name
in error messages. Nothing calls Lua or runs the Lua collector during this pass.

The two sorts, for installing host functions and for naming them, use local buffers of 32 entries.
Larger libraries grow the buffers on demand. The list of library names for `package.loaded` is
allocated only when a library needs it. No buffer or table is cached across environments.

## Environment benchmarks

The measurements used an Apple M4 Pro, macOS on arm64, Go 1.27.1 and one Go processor. The
[paired suite](environment-paired.json) ran five alternating pairs of at least 100 ms each.
Each operation creates and closes a state. Base opens only the base library. Restricted opens a
subset of Base, Table, String without `dump`, Math, UTF8 and Coroutine. Nested opens nine such
environments in one state. These benchmarks exclude compilation and script execution.

| Environment | Before, µs | After, µs | Paired time change | Go allocations before | After |
| --- | ---: | ---: | ---: | ---: | ---: |
| Base | 9.40 | 9.09 | −3.3% | 50 | 41 |
| Restricted | 39.50 | 36.45 | −8.9% | 255 | 181 |
| Nested | 279.58 | 240.57 | −12.9% | 1,926 | 1,260 |

In [seven longer pairs](environment-confirmation.json) the restricted and nested cases improved in
every pair, by a median of 10.9% and 12.6% respectively. Base improved by 1.5%. The allocation counts
were the same as in the first run.

## Invoker

The [worker measurements](environment-invoker-paired.json) use Invoker at `0caf9f7` and Lua at
`128848e` before this change. A temporary Go test called `runLuaInvocationWithTools` with local test
providers and checked the output of each invocation. Each measurement includes a new state, the
libraries, compilation, execution and teardown. Process launch and network requests are outside the
measurement. The reduction in total request time depends on how much time the request spends here.

| Script | Before, µs | After, µs | Paired time change | Go allocations before | After |
| --- | ---: | ---: | ---: | ---: | ---: |
| Print one number | 139.2 | 121.6 | −12.6% | 1,016 | 655 |
| Sum 4,096 integers and print | 153.8 | 134.8 | −12.9% | 1,046 | 685 |
| Require a module and print its result | 222.7 | 187.8 | −17.0% | 1,707 | 1,078 |
| Call one Lua tool | 231.6 | 194.1 | −16.5% | 1,746 | 1,117 |
| Call the same Lua tool eight times | 896.2 | 754.5 | −16.1% | 6,197 | 3,692 |

The module returned `1` and the tool ran `print(1)`. Each script ran faster in all seven alternating
pairs of 180 ms samples. Times and allocation counts are medians. Percentage changes are medians of
the paired ratios.

## Execution and regression checks

The paired suite covered 123 runtime benchmarks and [13 library benchmarks](environment-library-paired.json).
For the 35 compiled workloads, the median paired change was +0.4%. The first run flagged a 22.1%
increase in the median time of `Lifecycle/TableAllocation` and five increases of 1 to 14 Go bytes per
operation. None of the 136 benchmarks increased its median allocation count.

Seven pairs of at least 250 ms each repeated the flagged [runtime](environment-confirmation.json) and
[library](environment-library-confirmation.json) cases with the same binaries. Table allocation took
9.58 µs before and 9.44 µs after, a paired change of +0.2%. Only `Registers128` still exceeded the
byte threshold, at 5 and 6 bytes per operation.

Duration-based runs can divide the cost of initial allocations across different numbers of operations.
Five additional pairs fixed the count at 1,000 operations, or 200 for table churn. Each build reported
10 bytes per operation for `Registers128`, 23,975 for table churn, 66,305 for `CoroutineWrap` and 1,156
for `TableList` in every sample. Both builds reported either 742 or 746 for `TablePack`, with medians
of 742 before and 746 after. The regression thresholds are unchanged.

## Four engines

The reference runs [before](environment-before-reference.jsonl) and [after](environment-reference.jsonl)
exclude environment creation. Each sample timed 1,000 calls after 50 warmups, with five samples per
workload and engine. Across 35 workloads the median change in this runtime's own execution time was
−0.1%. The table gives the median ratio of this runtime's time to each reference engine's time.

| Reference engine | Workloads | Before | After |
| --- | ---: | ---: | ---: |
| C Lua 5.5.1 | 35 | 1.704 | 1.745 |
| GopherLua fork | 35 | 0.191 | 0.190 |
| Shopify go-lua | 28 | 0.189 | 0.193 |

The reference runner measured `StringSub` 14.2% slower and `StringUpper` 10.3% slower. The full
paired suite measured +7.6% and −0.1% respectively. In [nine isolated pairs](environment-strings.json)
of at least 320 ms each, the changes were +1.3% and −0.2%. Both still allocated zero bytes per call.
The size of the slowdown varied by run, especially for `StringSub`. The consistent gains were in setup.

## Isolation and limits

The new tests cover a library larger than either local buffer, a removed alias, a numeric key,
replacement of a library in `package.loaded` and the identity of functions in separate environments.
The runtime still opens the libraries on each call and uses the same checked writes and memory charges.

A separate check varied the memory limit from 1 to 40,000 bytes in steps of 113 bytes. Each test
created a host library with one withheld function and 0, 1, 30, 31, 32, 33, 63, 64, 65 or 128 others.
Both builds returned the same outcomes and charged the same bytes in all 3,540 cases. Successful
environments exposed exactly the allowed functions. Collection after dropping each environment
returned the charge to zero.
