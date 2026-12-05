package lua

import (
	"fmt"
	"strings"
	"testing"
)

// The warmed workloads hide what a thread's first call costs: allocating the value stack, including
// the register window beyond its top. This measures a new state through its first call and closure.
func benchmarkColdState(benchmark *testing.B) {
	program, err := Compile("cold.lua", `return 1`)
	if err != nil {
		benchmark.Fatal(err)
	}
	benchmark.ReportAllocs()
	for iteration := 0; iteration < benchmark.N; iteration++ {
		state := NewState()
		loaded, err := state.Load(program)
		if err != nil {
			benchmark.Fatal(err)
		}
		entry, err := loaded.Function(0)
		if err != nil {
			benchmark.Fatal(err)
		}
		if results, err := state.Call(entry, nil, nil); err != nil || len(results) != 1 {
			benchmark.Fatalf("cold call: %v", err)
		}
		loaded.Close()
		if _, err := state.Close(); err != nil {
			benchmark.Fatal(err)
		}
	}
}

// wideCalleeSource declares its extra registers in a branch that never runs, so entering the callee
// initializes them without executing more instructions.
func wideCalleeSource(registers int) string {
	unused := ""
	if registers != 0 {
		// a function has at most 200 locals, so past that the registers are filled by the
		// arguments of a call, in a branch that is never taken.
		names := make([]string, min(registers, 190))
		for index := range names {
			names[index] = fmt.Sprintf("unused%d", index)
		}
		result := "unused0"
		if extra := registers - len(names); extra > 0 {
			result = "callee(" + strings.TrimSuffix(strings.Repeat("nil,", extra), ",") + ")"
		}
		unused = "if value<0 then local " + strings.Join(names, ",") + "; return " + result + " end; "
	}
	return "local function callee(value) " + unused + "return value+1 end; return function(limit) " +
		"local index,total=0,0; while index<limit do total=total+callee(index); index=index+1 end; return total end"
}

func BenchmarkActivation(benchmark *testing.B) {
	benchmark.Run("ColdState", benchmarkColdState)
	for _, registers := range []int{0, 16, 64, 128, 250} {
		benchmark.Run(fmt.Sprintf("Registers%d", registers), func(benchmark *testing.B) {
			state := newTestState(benchmark)
			_, chunk := compileTestSource(benchmark, state, wideCalleeSource(registers))
			created, err := state.Call(chunk, nil, nil)
			if err != nil || len(created) != 1 {
				benchmark.Fatalf("activation factory: %v", err)
			}
			function := created[0]
			retainTestValue(benchmark, state, function)
			arguments, results := []Value{Integer(benchmarkIterations)}, make([]Value, 0, 1)
			expected := Integer(benchmarkIterations * (benchmarkIterations + 1) / 2)
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				results, err = state.Call(function, arguments, results[:0])
				if err != nil || len(results) != 1 || !results[0].Equal(expected) {
					benchmark.Fatalf("activation result: %v", err)
				}
			}
		})
	}
}
