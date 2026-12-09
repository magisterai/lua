package lua

import (
	"testing"

	"github.com/magisterai/lua/internal/benchmarks"
)

func prepareExtendedWorkload(test testing.TB, specification benchmarks.Workload) kernelWorkload {
	test.Helper()
	state := newTestState(test)
	var chunk Value
	if specification.Strings {
		chunk = stringSource(test, state, specification.Source, nil)
	} else if specification.Coroutines {
		chunk = compileCoroutineSource(test, state, specification.Source)
	} else if specification.Base {
		chunk = compileControlSource(test, state, specification.Source, nil)
	} else {
		_, chunk = compileTestSource(test, state, specification.Source)
	}
	created, err := state.Call(chunk, nil, nil)
	if err != nil || len(created) != 1 {
		test.Fatalf("workload factory: %v", err)
	}
	function := created[0]
	retainTestValue(test, state, function)
	arguments := []Value{Integer(int64(specification.Iterations))}
	if specification.Input != "" {
		capacity := 0
		if specification.Input == "array" {
			capacity = specification.Iterations
		}
		table := newTestTable(test, state, capacity)
		retainTestValue(test, state, table)
		if specification.Input == "field" {
			key, err := state.String("field")
			if err != nil {
				test.Fatal(err)
			}
			requireSet(test, state, table, key, Integer(7))
		} else {
			for index := 1; index <= specification.Iterations; index++ {
				key := index
				if specification.Input == "sparse" {
					key *= 2
				}
				requireSet(test, state, table, Integer(int64(key)), Integer(int64(index)))
			}
		}
		arguments = []Value{table, Integer(int64(specification.Iterations))}
	}
	collectTestState(test, state)
	return kernelWorkload{state: state, function: function, arguments: arguments, expected: specification.Expected}
}

// these three need the host fixtures BenchmarkControl prepares.
var controlWorkloads = map[string]bool{"ProtectedSuccess": true, "ProtectedFailure": true, "HostReentry": true}

func extendedWorkloads(lifecycle bool) []benchmarks.Workload {
	var result []benchmarks.Workload
	for index, specification := range benchmarks.All {
		if index < 5 || controlWorkloads[specification.Name] || specification.Collect != lifecycle {
			continue
		}
		result = append(result, specification)
	}
	return result
}

func TestExtendedWorkloads(test *testing.T) {
	for _, lifecycle := range []bool{false, true} {
		for _, specification := range extendedWorkloads(lifecycle) {
			test.Run(specification.Name, func(test *testing.T) {
				workload := prepareExtendedWorkload(test, specification)
				values, err := workload.state.Call(workload.function, workload.arguments, nil)
				requireResults(test, values, []Value{Integer(workload.expected)}, err)
				collectTestState(test, workload.state)
			})
		}
	}
}

func runExtendedBenchmarks(benchmark *testing.B, lifecycle bool) {
	for _, specification := range extendedWorkloads(lifecycle) {
		benchmark.Run(specification.Name, func(benchmark *testing.B) {
			workload := prepareExtendedWorkload(benchmark, specification)
			results := make([]Value, 0, 1)
			var err error
			results, err = workload.state.Call(workload.function, workload.arguments, results)
			requireResults(benchmark, results, []Value{Integer(workload.expected)}, err)
			collectTestState(benchmark, workload.state)
			counts := workload.state.Objects()
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				results, err = workload.state.Call(workload.function, workload.arguments, results[:0])
				if err != nil || len(results) != 1 || !results[0].Equal(Integer(workload.expected)) {
					benchmark.Fatalf("workload result: %v", err)
				}
				if lifecycle {
					if _, err := workload.state.Collect(); err != nil {
						benchmark.Fatal(err)
					}
				}
			}
			benchmark.StopTimer()
			if lifecycle && counts != workload.state.Objects() {
				benchmark.Fatal("lifecycle retained garbage")
			}
		})
	}
}

func BenchmarkExtended(benchmark *testing.B)  { runExtendedBenchmarks(benchmark, false) }
func BenchmarkLifecycle(benchmark *testing.B) { runExtendedBenchmarks(benchmark, true) }
