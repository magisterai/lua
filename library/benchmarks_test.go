package library

import (
	"testing"

	"github.com/magisterai/lua"
)

// libraryWorkloads are functions that spend their time inside one library function each. the
// benchmarks of the runtime's own package cover the string functions.
var libraryWorkloads = []struct{ name, source string }{
	{"TableSort", `local t = {}
		return function() for i = 1, 1000 do t[i] = (i * 7919) % 1009 end; table.sort(t); return t[1] end`},
	{"TableSortComparator", `local t = {}; local function descending(a, b) return a > b end
		return function() for i = 1, 1000 do t[i] = (i * 7919) % 1009 end; table.sort(t, descending); return t[1] end`},
	{"TableConcat", `local t = {}; for i = 1, 1000 do t[i] = "item" .. i end
		return function() return #table.concat(t, ",") end`},
	{"TableInsertRemove", `local t = {}
		return function() for i = 1, 1000 do table.insert(t, i) end
			local total = 0; for i = 1, 1000 do total = total + table.remove(t) end; return total end`},
	{"TableInsertFront", `local t = {}; for i = 1, 200 do t[i] = i end
		return function() for i = 1, 100 do table.insert(t, 1, i); table.remove(t, 1) end; return #t end`},
	{"TableUnpack", `local t = {}; for i = 1, 200 do t[i] = i end
		return function() local total = 0
			for i = 1, 100 do total = total + select("#", table.unpack(t)) end; return total end`},
	{"TableMove", `local t = {}; for i = 1, 1000 do t[i] = i end
		return function() table.move(t, 1, 999, 2); return t[1000] end`},
	{"TablePack", `return function() local total = 0
		for i = 1, 1000 do total = total + table.pack(i, 2, 3, 4, 5, 6, 7, 8).n end; return total end`},
	{"MathFunctions", `return function() local total = 0
		for i = 1, 1000 do total = total + math.floor(i / 3) + math.max(i, 500) + math.abs(-i) end; return total end`},
	{"MathRandom", `math.randomseed(7)
		return function() local total = 0; for i = 1, 1000 do total = total + math.random(100) end; return total end`},
	{"UTF8Codes", `local s = ("häß€"):rep(250)
		return function() local total = 0; for _, code in utf8.codes(s) do total = total + code end; return total end`},
	{"UTF8Length", `local s = ("häß€"):rep(250)
		return function() local total = 0; for i = 1, 100 do total = total + utf8.len(s) end; return total end`},
	{"StringPack", `return function() local total = 0
		for i = 1, 1000 do total = total + string.unpack("<i4", string.pack("<i4", i)) end; return total end`},
}

func BenchmarkLibrary(benchmark *testing.B) {
	for _, workload := range libraryWorkloads {
		benchmark.Run(workload.name, func(benchmark *testing.B) {
			state := newState(benchmark)
			if err := state.SetLimits(1<<60, 200); err != nil {
				benchmark.Fatal(err)
			}
			chunk, err := compiled(benchmark, state, workload.name, workload.source)
			if err != nil {
				benchmark.Fatal(err)
			}
			made, err := state.Call(chunk, nil, nil)
			if err != nil {
				benchmark.Fatal(err)
			}
			function := made[0]
			if _, err := state.Retain(function); err != nil {
				benchmark.Fatal(err)
			}
			results := make([]lua.Value, 0, 4)
			benchmark.ReportAllocs()
			for benchmark.Loop() {
				if _, err := state.Call(function, nil, results); err != nil {
					benchmark.Fatal(err)
				}
			}
		})
	}
}
