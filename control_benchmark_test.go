package lua

import (
	"testing"

	"github.com/magisterai/lua/internal/benchmarks"
)

func prepareControlWorkload(test testing.TB, specification benchmarks.Workload) kernelWorkload {
	state := newTestState(test)
	chunk := compileControlSource(test, state, specification.Source, nil)
	values, err := state.Call(chunk, nil, nil)
	if err != nil || len(values) != 1 {
		test.Fatalf("control factory: %v", err)
	}
	function := values[0]
	retainTestValue(test, state, function)
	arguments := []Value{Integer(int64(specification.Iterations))}
	if specification.Input == "reentry" {
		host, err := state.NewHostFunction(func(call CallContext) (int, error) {
			arguments := [1]Value{call.Argument(1)}
			var destination [1]Value
			results, err := call.Call(call.Argument(0), arguments[:], destination[:0])
			if err != nil {
				return 0, err
			}
			return 1, call.SetResult(0, results[0])
		})
		if err != nil {
			test.Fatal(err)
		}
		retainTestValue(test, state, host)
		arguments = append(arguments, host)
	}
	return kernelWorkload{state: state, function: function, arguments: arguments, expected: specification.Expected}
}

func BenchmarkControl(benchmark *testing.B) {
	for _, name := range []string{"ProtectedSuccess", "ProtectedFailure", "HostReentry"} {
		benchmark.Run(name, func(benchmark *testing.B) {
			workload := prepareControlWorkload(benchmark, benchmarks.Find(name))
			results := make([]Value, 0, 1)
			var err error
			results, err = workload.state.Call(workload.function, workload.arguments, results)
			requireResults(benchmark, results, []Value{Integer(workload.expected)}, err)
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				results, err = workload.state.Call(workload.function, workload.arguments, results[:0])
				if err != nil || len(results) != 1 || !results[0].Equal(Integer(workload.expected)) {
					benchmark.Fatalf("control result: %v", err)
				}
			}
		})
	}
}
