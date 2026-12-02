package lua

import "testing"

const benchmarkIterations = 4096

type kernelWorkload struct {
	state     *State
	function  Value
	arguments []Value
	expected  int64
}

func prepareKernelWorkload(test testing.TB, name string) kernelWorkload {
	test.Helper()
	state := newTestState(test)
	workload := kernelWorkload{state: state}
	iterations := int64(benchmarkIterations)
	switch name {
	case "Numeric":
		workload.function = loadTestProgram(test, state, []Routine{numericRoutine()})
		workload.arguments = []Value{Integer(iterations)}
		workload.expected = iterations * (iterations - 1) / 2
	case "Array", "Field":
		table := newTestTable(test, state, benchmarkIterations)
		retainTestValue(test, state, table)
		workload.arguments = []Value{table, Integer(iterations)}
		if name == "Array" {
			for position := int64(1); position <= iterations; position++ {
				requireSet(test, state, table, Integer(position), Integer(position))
			}
			workload.function = loadTestProgram(test, state, []Routine{arrayRoutine()})
			workload.expected = iterations * (iterations + 1) / 2
		} else {
			field, err := state.String("field")
			if err != nil {
				test.Fatal(err)
			}
			requireSet(test, state, table, field, Integer(7))
			workload.function = loadTestProgram(test, state, []Routine{fieldRoutine()})
			workload.expected = iterations * 7
		}
	case "LuaCall", "HostCall":
		workload.function = loadTestProgram(test, state, callRoutines(name == "HostCall"))
		workload.arguments = []Value{Integer(iterations)}
		workload.expected = iterations * (iterations + 1) / 2
		if name == "HostCall" {
			host, err := state.NewHostFunction(func(call CallContext) (int, error) {
				value, err := AddValues(call.Argument(0), Integer(1))
				if err != nil {
					return 0, err
				}
				return 1, call.SetResult(0, value)
			})
			if err != nil {
				test.Fatal(err)
			}
			retainTestValue(test, state, host)
			workload.arguments = append(workload.arguments, host)
		}
	default:
		test.Fatal("unknown benchmark workload")
	}
	return workload
}

func BenchmarkKernel(benchmark *testing.B) {
	for _, name := range []string{"Numeric", "Array", "Field", "LuaCall", "HostCall"} {
		benchmark.Run(name, func(benchmark *testing.B) {
			workload := prepareKernelWorkload(benchmark, name)
			results := make([]Value, 0, 1)
			var err error
			results, err = workload.state.Call(workload.function, workload.arguments, results)
			if err != nil || !results[0].Equal(Integer(workload.expected)) {
				benchmark.Fatalf("incorrect warmup: %v", err)
			}
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				results, err = workload.state.Call(workload.function, workload.arguments, results[:0])
				if err != nil {
					benchmark.Fatal(err)
				}
			}
			benchmark.StopTimer()
			if !results[0].Equal(Integer(workload.expected)) {
				benchmark.Fatal("benchmark produced the wrong result")
			}
			benchmarkValue = results[0]
		})
	}
}
