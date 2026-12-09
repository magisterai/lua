//go:build !race

package lua

import (
	"github.com/magisterai/lua/internal/benchmarks"
	"testing"
)

// Allocation contracts measure the normal runtime, without race instrumentation.
func TestScalarAndTableOperationsDoNotAllocate(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 1)
	allocations := testing.AllocsPerRun(1000, func() {
		value, err := AddValues(Integer(1000), Integer(2000))
		if err != nil {
			panic(err)
		}
		if err := state.Set(table, Integer(1), value); err != nil {
			panic(err)
		}
		benchmarkValue, err = state.Get(table, Integer(1))
		if err != nil {
			panic(err)
		}
	})
	if allocations != 0 {
		test.Fatalf("scalar/table allocation regression: %g allocations", allocations)
	}
}

func TestWarmedKernelCallsDoNotAllocate(test *testing.T) {
	for _, name := range []string{"Numeric", "Array", "Field", "LuaCall", "HostCall"} {
		test.Run(name, func(test *testing.T) {
			workload := prepareKernelWorkload(test, name)
			results := make([]Value, 0, 1)
			allocations := testing.AllocsPerRun(10, func() {
				var err error
				results, err = workload.state.Call(workload.function, workload.arguments, results[:0])
				if err != nil || !results[0].Equal(Integer(workload.expected)) {
					test.Fatalf("kernel result: %v", err)
				}
			})
			if allocations != 0 {
				test.Fatalf("warmed execution allocated %g times", allocations)
			}
		})
	}
}

func TestWarmedSourceCallsDoNotAllocate(test *testing.T) {
	for _, name := range []string{"Numeric", "Array", "Field", "LuaCall", "HostCall"} {
		test.Run(name, func(test *testing.T) {
			workload := prepareSourceWorkload(test, name)
			results := make([]Value, 0, 1)
			allocations := testing.AllocsPerRun(10, func() {
				var err error
				results, err = workload.state.Call(workload.function, workload.arguments, results[:0])
				if err != nil || len(results) != 1 || !results[0].Equal(Integer(workload.expected)) {
					test.Fatalf("source result: %v", err)
				}
			})
			if allocations != 0 {
				test.Fatalf("warmed source execution allocated %g times", allocations)
			}
		})
	}
}

// gmatch creates a function, with its state and the two values it captures, for every loop.
// formatting grows its buffer when a result first exceeds it. a table is made of the storage an
// earlier one left, but for a few in a cycle of the collector, and an array part that grows
// past what is kept is allocated each time it doubles. a coroutine is given the stack of one
// that ended and the thread of one that was collected, when one is kept, and coroutine.wrap
// allocates the value its function captures.
var allowedWorkloadAllocations = map[string]float64{
	"StringGmatch": 4.1 * 512, "StringFormat": 0.1 * 1024,
	"TableFields": 0.02 * 4096, "TableList": 0.02 * 4096, "TableAppend": 16,
	"CoroutineWrap": 1.1 * 1024, "CoroutineSwitch": 8,
}

func TestWarmedExtendedWorkloadsDoNotAllocate(test *testing.T) {
	for _, specification := range extendedWorkloads(false) {
		test.Run(specification.Name, func(test *testing.T) {
			workload := prepareExtendedWorkload(test, specification)
			results := make([]Value, 0, 1)
			allocations := testing.AllocsPerRun(10, func() {
				var err error
				results, err = workload.state.Call(workload.function, workload.arguments, results[:0])
				if err != nil || len(results) != 1 || !results[0].Equal(Integer(workload.expected)) {
					test.Fatal(err)
				}
			})
			if allocations > allowedWorkloadAllocations[specification.Name] {
				test.Fatalf("warmed allocations: %g", allocations)
			}
		})
	}
}

func TestWarmedProtectedCallsAndReentryDoNotAllocate(test *testing.T) {
	for _, name := range []string{"ProtectedSuccess", "HostReentry"} {
		test.Run(name, func(test *testing.T) {
			workload := prepareControlWorkload(test, benchmarks.Find(name))
			results := make([]Value, 0, 1)
			allocations := testing.AllocsPerRun(10, func() {
				var err error
				results, err = workload.state.Call(workload.function, workload.arguments, results[:0])
				if err != nil || len(results) != 1 || !results[0].Equal(Integer(workload.expected)) {
					test.Fatal(err)
				}
			})
			if allocations != 0 {
				test.Fatalf("warmed control allocations: %g", allocations)
			}
		})
	}
}

// joining values into a string that exists allocates nothing: the string is built on the stack
// and looked up there, for two values and for a chain, with numbers among them.
func TestJoiningIntoAnExistingStringDoesNotAllocate(test *testing.T) {
	for _, source := range []string{
		`local a, b = "alpha", "beta" return function() local s for i = 1, 100 do s = a .. b end return s end`,
		`local a, b, c = "alpha", "beta", "gamma"
			return function() local s for i = 1, 100 do s = a .. b .. c end return s end`,
		`local a = "item" return function() local s for i = 1, 100 do s = a .. 12 .. "/" .. 2.5 .. a end return s end`,
	} {
		state := newTestState(test)
		made, err := runBaseSource(test, state, source)
		if err != nil {
			test.Fatal(err)
		}
		function := made[0]
		retainTestValue(test, state, function)
		results := make([]Value, 0, 1)
		if results, err = state.Call(function, nil, results[:0]); err != nil {
			test.Fatal(err)
		}
		// the result is held here, so that the string it names is not collected between runs.
		retainTestValue(test, state, results[0])
		allocations := testing.AllocsPerRun(10, func() {
			if results, err = state.Call(function, nil, results[:0]); err != nil {
				test.Fatal(err)
			}
		})
		if allocations != 0 {
			test.Errorf("%s\nallocated %g times", source, allocations)
		}
	}
}
