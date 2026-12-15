# Parser memory

The parser reserved a token for every five bytes of input, plus eight. It kept each token until
parsing finished. A long comment could reserve megabytes for tokens that never existed. A sequence
of short tokens could exhaust the reservation and copy the whole slice several times as it grew.

The parser now has space for two pending tokens. It keeps the previous token's position and final
line for diagnostics and instruction locations. An opening token needed after a nested body is a
value on the parser's call stack. The only rewind was for a `global` declaration. Reading the
attribute once and passing it to the name list removed that rewind. The lexer also stopped copying
the body of a long comment into a string that it discarded.

The bound applies to token history. Input strings, nested calls, literal values, syntax trees and
compiled programs still take space. Source size, nesting, instruction and memory limits are unchanged.

## Compilation

The [compilation measurements](parser-compilation.json) compare Lua at `3345ec6` with the new
parser on an Apple M4 Pro, macOS arm64, Go 1.27.1, with one Go processor. Each of seven pairs
alternated the order of the binaries. Each sample ran for at least 160 ms. The table gives median
Go bytes allocated per operation and median paired changes in time. These bytes measure cumulative
allocation during compilation. They exclude the input and do not measure peak or retained memory.

| Input | Sources | Bytes before | Bytes after | Change in bytes | Change in time |
| --- | ---: | ---: | ---: | ---: | ---: |
| Invoker worker tests | 135 | 2,141,878 | 1,360,306 | −36.5% | −11.5% |
| Conformance cases | 2,460 | 37,625,867 | 24,086,836 | −36.0% | −10.2% |
| C Lua test files | 26 | 25,029,190 | 14,603,451 | −41.7% | −6.8% |
| Numeric loop | 1 | 7,912 | 6,504 | −17.8% | +2.2% |
| Lua helper call | 1 | 12,016 | 9,968 | −17.0% | −1.5% |

For each of the first three rows a temporary benchmark sorted the sources and compiled the whole
set once per operation, including sources meant to fail. The Invoker set contains the string literals
passed as the first argument to `runLua*` functions in worker tests at `0caf9f7`. The conformance
sets are the keys in `testdata/conformance.json` and `library/testdata/conformance.json`. The C Lua
files are the ones listed in `testdata/official-suite.json`.

## Source with little code

`BenchmarkCompileStorage` compiles `return 42` after each of three prefixes. The same instructions
are emitted in all three cases. Both comments contain 1 MiB of text, plus their delimiters.

| Prefix | Bytes before | Bytes after | Go allocations before | After |
| --- | ---: | ---: | ---: | ---: |
| Single-line comment | 10,070,157 | 2,176 | 29 | 28 |
| Long bracketed comment | 15,311,744 | 2,176 | 62 | 28 |
| 32,768 semicolons | 6,949,008 | 2,176 | 36 | 28 |

## Cost inside Invoker

The [worker measurements](parser-invoker-paired.json) repeat the five [environment workloads](environment.md)
with the environment improvements in both binaries. Each operation creates a state, opens the libraries,
compiles and runs the script, then closes the state. Process launch and network requests are excluded.
The scripts are short and spend little time compiling. Across seven pairs per workload, the median
paired time changes ranged from −1.9% to +1.7%. The benefit grows with the amount of source compiled.

| Workload | Go bytes before | After | Change in bytes |
| --- | ---: | ---: | ---: |
| Print one number | 184,106 | 183,643 | −0.3% |
| Sum 4,096 integers and print | 188,810 | 185,733 | −1.6% |
| Require a module | 278,547 | 277,228 | −0.5% |
| Call one Lua tool | 289,534 | 286,447 | −1.1% |
| Call the same tool eight times | 851,665 | 847,761 | −0.5% |

## Runtime checks

The [full suite](parser-paired.json) ran five alternating pairs of at least 100 ms each. None of the
126 cases exceeded the 15% timing threshold or increased its median allocation count. For the 35
compiled workloads the median paired time change was +0.7%. Nine cases exceeded the byte threshold by
1 to 29 bytes per operation.

The [fixed-count checks](parser-fixed.txt) repeated those nine cases and `TableAppend` with the same
binaries in seven alternating pairs. Each sample ran 1,000 operations, or 200 for string churn after
a peak. Both builds reported the same median bytes and allocation counts for all ten workloads. The
median paired timing changes ranged from −4.2% to +1.2%. No threshold was changed.

## Four engines

Both reference runs timed execution after compilation. The runs [before](parser-before-reference.jsonl)
and [after](parser-reference.jsonl) each checked 665 samples, with five samples per supported workload
and engine. Each sample timed 1,000 calls after 50 warmups. For this runtime the median change over
35 workloads was +0.25%. The table gives the median of this runtime's time divided by each reference
engine's time across the workloads that both could run.

| Reference engine | Workloads | Before | After |
| --- | ---: | ---: | ---: |
| C Lua 5.5.1 | 35 | 1.767 | 1.749 |
| GopherLua fork | 35 | 0.190 | 0.188 |
| Shopify go-lua | 28 | 0.192 | 0.188 |

## Correctness

A temporary test ran the previous and current parsers and compilers side by side. The syntax trees,
compiled programs and errors matched for all 2,621 sources and 52,000 variants made by truncating
or inserting text at five positions. A further 896 combinations of declarations, expressions,
spacing, comments, newlines and malformed suffixes produced identical programs or errors.

The permanent tests cover shared attributes, named and positional table fields, opening positions
across long bodies, multiline tokens, the first error and allocation counts as ignored text grows.
