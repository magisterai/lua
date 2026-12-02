package lua

import "testing"

func BenchmarkErrorBoundary(benchmark *testing.B) {
	for _, name := range []string{"EscapedValue", "ReentryTransfer"} {
		benchmark.Run(name, func(benchmark *testing.B) {
			state := newTestState(benchmark)
			function := compileControlSource(benchmark, state, `return error(23)`, nil)
			if name == "ReentryTransfer" {
				inner := function
				var err error
				function, err = state.NewHostFunction(func(call CallContext) (int, error) {
					_, err := call.Call(inner, nil, nil)
					return 0, err
				})
				if err != nil {
					benchmark.Fatal(err)
				}
			}
			roots := len(state.roots)
			run := func() {
				_, err := state.Call(function, nil, nil)
				failure, ok := err.(*LuaError)
				if !ok {
					benchmark.Fatalf("error boundary: %v", err)
				}
				value, err := failure.Value()
				if err != nil || !value.Equal(Integer(23)) {
					benchmark.Fatal("error payload changed")
				}
				failure.Close()
			}
			run()
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				run()
			}
			benchmark.StopTimer()
			if len(state.roots) != roots {
				benchmark.Fatal("error boundary leaked roots")
			}
		})
	}
}
