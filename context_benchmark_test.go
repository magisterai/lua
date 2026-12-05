package lua

import (
	"context"
	"testing"
)

// BenchmarkContext runs source workloads as a host with a deadline runs them. Plain is the call
// under no context, Background a context that can never be done, which is not watched, and
// Cancellable one that can: the thread then runs its budget a slice at a time and looks between
// slices. Short is a call that does nothing, where what a context costs is beginning to watch it.
func BenchmarkContext(benchmark *testing.B) {
	cancellable, cancel := context.WithCancel(context.Background())
	defer cancel()
	modes := []struct {
		name string
		ctx  context.Context
	}{{"Plain", nil}, {"Background", context.Background()}, {"Cancellable", cancellable}}
	for _, name := range []string{"Short", "Numeric", "Field", "LuaCall", "HostCall"} {
		for _, mode := range modes {
			benchmark.Run(name+"/"+mode.name, func(benchmark *testing.B) {
				var workload kernelWorkload
				if name == "Short" {
					workload = kernelWorkload{state: newTestState(benchmark), expected: 1}
					workload.function = compileControlSource(benchmark, workload.state, `return 1`, nil)
				} else {
					workload = prepareSourceWorkload(benchmark, name)
				}
				state := workload.state
				// a host that bounds a script by time sets the instruction limit out of the way.
				if err := state.SetLimits(1<<60, 200); err != nil {
					benchmark.Fatal(err)
				}
				run := func(results []Value) ([]Value, error) {
					if mode.ctx == nil {
						return state.Call(workload.function, workload.arguments, results)
					}
					return state.CallWithContext(mode.ctx, workload.function, workload.arguments, results)
				}
				results, err := run(make([]Value, 0, 1))
				requireResults(benchmark, results, []Value{Integer(workload.expected)}, err)
				benchmark.ReportAllocs()
				benchmark.ResetTimer()
				for iteration := 0; iteration < benchmark.N; iteration++ {
					if results, err = run(results[:0]); err != nil {
						benchmark.Fatal(err)
					}
				}
				benchmark.StopTimer()
				requireResults(benchmark, results, []Value{Integer(workload.expected)}, err)
			})
		}
	}
}

// BenchmarkErrorTraceback is an error that reaches the host from ten functions down. Escaped
// pays for the copy of the stack that every such error is given, and Text also for the
// traceback made of it, which only a host that asks pays. Caught is the same error under a
// protected call, which is given no stack.
func BenchmarkErrorTraceback(benchmark *testing.B) {
	const descend = `local function descend(depth)
			if depth == 0 then error("bottom") end
			return 1 + descend(depth - 1)
		end
		`
	for _, name := range []string{"Escaped", "Text", "Caught"} {
		benchmark.Run(name, func(benchmark *testing.B) {
			state := newTestState(benchmark)
			source := descend + `return descend(10)`
			if name == "Caught" {
				source = descend + `return pcall(descend, 10)`
			}
			function := compileControlSource(benchmark, state, source, nil)
			length := 0
			run := func() {
				_, err := state.Call(function, nil, nil)
				if name == "Caught" {
					if err != nil {
						benchmark.Fatal(err)
					}
					return
				}
				failure, ok := err.(*Error)
				if !ok {
					benchmark.Fatalf("error boundary: %v", err)
				}
				if name == "Text" {
					length += len(failure.Traceback())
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
			if name == "Text" && length == 0 {
				benchmark.Fatal("no traceback")
			}
		})
	}
}
