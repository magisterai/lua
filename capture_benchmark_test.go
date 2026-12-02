package lua

import (
	"fmt"
	"testing"
)

// This benchmark uses only the public API so it also builds against the saved baseline.
func BenchmarkCapturedRecursion(benchmark *testing.B) {
	for _, depth := range []int{2000, 4000, 8000} {
		benchmark.Run(fmt.Sprint(depth), func(benchmark *testing.B) {
			state := NewState()
			defer state.Close()
			program, err := Compile("captures.lua", `
				local function recurse(depth)
					if depth==0 then return 0 end
					local value=depth
					local function read() return value end
					return recurse(depth-1)+read()
				end
				return recurse`)
			if err != nil {
				benchmark.Fatal(err)
			}
			loaded, err := state.Load(program)
			if err != nil {
				benchmark.Fatal(err)
			}
			defer loaded.Close()
			chunk, _ := loaded.Function(0)
			results, err := state.Call(chunk, nil, nil)
			if err != nil {
				benchmark.Fatal(err)
			}
			function := results[0]
			root, err := state.Retain(function)
			if err != nil {
				benchmark.Fatal(err)
			}
			defer root.Close()
			arguments := []Value{Integer(int64(depth))}
			// Warm stack, frames, arenas, and capture lookup storage on both implementations.
			results, err = state.Call(function, arguments, results[:0])
			if err != nil {
				benchmark.Fatal(err)
			}
			if _, err := state.Collect(); err != nil {
				benchmark.Fatal(err)
			}
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				results, err = state.Call(function, arguments, results[:0])
				if err != nil || len(results) != 1 || !results[0].Equal(Integer(int64(depth*(depth+1)/2))) {
					benchmark.Fatalf("capture recursion: %v", err)
				}
				benchmark.StopTimer()
				if _, err := state.Collect(); err != nil {
					benchmark.Fatal(err)
				}
				benchmark.StartTimer()
			}
		})
	}
}
