package lua

import (
	"strings"
	"testing"

	"github.com/magisterai/lua/internal/benchmarks"
)

var sourceWorkloads = func() map[string]string {
	result := make(map[string]string)
	for _, workload := range benchmarks.All {
		result[workload.Name] = workload.Source
	}
	return result
}()

func prepareSourceWorkload(test testing.TB, name string) kernelWorkload {
	test.Helper()
	workload := prepareKernelWorkload(test, name)
	loaded, chunk := compileTestSource(test, workload.state, sourceWorkloads[name])
	results, err := workload.state.Call(chunk, nil, nil)
	if err != nil || len(results) != 1 || results[0].Kind() != FunctionKind {
		test.Fatalf("source workload setup: %v", err)
	}
	workload.function = results[0]
	retainTestValue(test, workload.state, workload.function)
	loaded.Close()
	collectTestState(test, workload.state)
	return workload
}

func TestSourceWorkloads(test *testing.T) {
	for _, name := range []string{"Numeric", "Array", "Field", "LuaCall", "HostCall"} {
		test.Run(name, func(test *testing.T) {
			workload := prepareSourceWorkload(test, name)
			results, err := workload.state.Call(workload.function, workload.arguments, nil)
			requireResults(test, results, []Value{Integer(workload.expected)}, err)
		})
	}
}

func BenchmarkSource(benchmark *testing.B) {
	for _, name := range []string{"Numeric", "Array", "Field", "LuaCall", "HostCall"} {
		benchmark.Run(name, func(benchmark *testing.B) {
			workload := prepareSourceWorkload(benchmark, name)
			results := make([]Value, 0, 1)
			var err error
			results, err = workload.state.Call(workload.function, workload.arguments, results)
			requireResults(benchmark, results, []Value{Integer(workload.expected)}, err)
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				results, err = workload.state.Call(workload.function, workload.arguments, results[:0])
				if err != nil {
					benchmark.Fatal(err)
				}
			}
			benchmark.StopTimer()
			requireResults(benchmark, results, []Value{Integer(workload.expected)}, err)
		})
	}
}

func BenchmarkCompile(benchmark *testing.B) {
	for _, name := range []string{"Numeric", "LuaCall"} {
		benchmark.Run(name, func(benchmark *testing.B) {
			benchmark.ReportAllocs()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				if _, err := Compile("benchmark.lua", sourceWorkloads[name]); err != nil {
					benchmark.Fatal(err)
				}
			}
		})
	}
}

// comments make the source long with few tokens. semicolons add many tokens without
// growing the syntax tree. all three chunks compile to the same instructions.
func BenchmarkCompileStorage(benchmark *testing.B) {
	for _, workload := range []struct{ name, source string }{
		{"Comment", "--" + strings.Repeat("x", 1<<20) + "\nreturn 42"},
		{"LongComment", "--[=[" + strings.Repeat("x", 1<<20) + "]=]\nreturn 42"},
		{"Semicolons", strings.Repeat(";", 1<<15) + "return 42"},
	} {
		benchmark.Run(workload.name, func(benchmark *testing.B) {
			benchmark.ReportAllocs()
			for benchmark.Loop() {
				if _, err := Compile("benchmark.lua", workload.source); err != nil {
					benchmark.Fatal(err)
				}
			}
		})
	}
}
