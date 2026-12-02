package lua

import "testing"

func BenchmarkBoundary(benchmark *testing.B) {
	for _, name := range []string{"EmptyLua", "EmptyHost", "Arguments64", "Results64"} {
		benchmark.Run(name, func(benchmark *testing.B) {
			state := newTestState(benchmark)
			var function Value
			var arguments []Value
			expected := 0
			switch name {
			case "EmptyHost":
				function, _ = state.NewHostFunction(func(CallContext) (int, error) { return 0, nil })
			case "EmptyLua":
				_, function = compileTestSource(benchmark, state, `return`)
			case "Arguments64":
				_, function = compileTestSource(benchmark, state, `return`)
				arguments = make([]Value, 64)
			case "Results64":
				_, function = compileTestSource(benchmark, state, `return ...`)
				arguments = make([]Value, 64)
				expected = 64
			}
			results := make([]Value, 0, 64)
			var err error
			results, err = state.Call(function, arguments, results)
			if err != nil || len(results) != expected {
				benchmark.Fatal("boundary warmup")
			}
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				results, err = state.Call(function, arguments, results[:0])
				if err != nil || len(results) != expected {
					benchmark.Fatalf("boundary result: %v", err)
				}
			}
		})
	}
}
