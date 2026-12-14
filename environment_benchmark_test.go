package lua_test

import (
	"testing"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
)

// the execution benchmarks load the environment before timing. here a call makes a fresh
// state and either one environment or one for the caller and eight for nested scripts.
func BenchmarkEnvironment(benchmark *testing.B) {
	restricted := []lua.Library{
		lua.Base.Only("_G", "assert", "error", "ipairs", "pairs", "pcall", "select", "tostring", "type"),
		library.Table, library.String.Without("dump"), library.Math, library.UTF8, lua.Coroutine,
	}
	for _, workload := range []struct {
		name         string
		libraries    []lua.Library
		environments int
	}{
		{"Base", []lua.Library{lua.Base}, 1},
		{"Restricted", restricted, 1},
		{"Nested", restricted, 9},
	} {
		benchmark.Run(workload.name, func(benchmark *testing.B) {
			benchmark.ReportAllocs()
			for benchmark.Loop() {
				state := lua.NewState()
				for range workload.environments {
					if _, err := state.NewEnvironment(workload.libraries...); err != nil {
						benchmark.Fatal(err)
					}
				}
				if _, err := state.Close(); err != nil {
					benchmark.Fatal(err)
				}
			}
		})
	}
}
