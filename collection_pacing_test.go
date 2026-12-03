package lua

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func limitedState(test *testing.T, limit uint64) *State {
	test.Helper()
	state := newTestState(test)
	if err := state.SetLimits(1<<40, 10_000); err != nil {
		test.Fatal(err)
	}
	if err := state.SetMemoryLimit(limit); err != nil {
		test.Fatal(err)
	}
	return state
}

// a loop whose only allocations happen inside host callbacks must still be collected: no lua
// instruction in it allocates, so nothing else would ever run a collector step.
func TestHostAllocationsAreCollected(test *testing.T) {
	makers := map[string]func(state *State, serial int) (Value, error){
		"strings": func(state *State, serial int) (Value, error) {
			return state.String(fmt.Sprintf("%06d%s", serial, strings.Repeat("x", 200)))
		},
		"tables": func(state *State, serial int) (Value, error) { return state.NewTable(8) },
		"functions": func(state *State, serial int) (Value, error) {
			return state.NewHostFunction(func(CallContext) (int, error) { return 0, nil })
		},
	}
	// paced: no limit, so only steps at callback entry bound the garbage. emergency: the pacing
	// threshold is out of reach, so only a collection at the refused allocation can succeed.
	for name, create := range makers {
		for _, mode := range []string{"paced", "stressed", "emergency"} {
			test.Run(name+" "+mode, func(test *testing.T) {
				limit := uint64(256 << 10)
				state := limitedState(test, limit)
				state.cycle.stress = mode == "stressed"
				if mode == "paced" {
					if err := state.SetMemoryLimit(0); err != nil {
						test.Fatal(err)
					}
				}
				serial := 0
				host, err := state.NewHostFunction(func(call CallContext) (int, error) {
					serial++
					value, err := create(call.State(), serial)
					if err != nil {
						return 0, err
					}
					return 1, call.SetResult(0, value)
				})
				if err != nil {
					test.Fatal(err)
				}
				function := compileControlSource(test, state, `local last
					for index = 1, 20000 do last = make() end
					return last ~= nil`, map[string]Value{"make": host})
				if mode == "emergency" {
					state.cycle.threshold = 1 << 60
				}
				values, err := state.Call(function, nil, nil)
				requireResults(test, values, []Value{Boolean(true)}, err)
				verifyHeap(test, state)
				if used, _ := state.MemoryUsage(); used > limit {
					test.Fatalf("%d bytes charged; collection should hold it under %d", used, limit)
				}
			})
		}
	}
}

func TestLiveMemoryOverTheLimitStillFails(test *testing.T) {
	sources := map[string]string{
		"tables":    `local kept = {}; for index = 1, 100000 do kept[index] = {index} end; return #kept`,
		"strings":   `local kept = {}; for index = 1, 100000 do kept[index] = "item" .. index end; return #kept`,
		"closures":  `local kept = {}; for index = 1, 100000 do kept[index] = function() return index end end`,
		"one table": `local kept = {}; for index = 1, 1000000 do kept[index] = index end; return #kept`,
		"protected": `return pcall(function() local kept = {}
			for index = 1, 100000 do kept[index] = {index} end end)`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := limitedState(test, 256<<10)
			function := compileControlSource(test, state, source, nil)
			_, err := state.Call(function, nil, nil)
			if !errors.Is(err, ErrMemoryLimit) {
				test.Fatalf("error %v, want the memory limit", err)
			}
			verifyHeap(test, state)
			// what the failed call held is garbage now, and the state stays usable.
			collectTestState(test, state)
			small := compileControlSource(test, state, `return #{1, 2, 3}`, nil)
			values, err := state.Call(small, nil, nil)
			requireResults(test, values, []Value{Integer(3)}, err)
		})
	}
}

func TestDisabledAutomaticCollectionNeverCollects(test *testing.T) {
	state := limitedState(test, 256<<10)
	if err := state.SetAutomaticCollection(false); err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, collectionWorkloads["table churn"], nil)
	if _, err := state.Call(function, nil, nil); !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit: nothing may collect the garbage", err)
	}
	if state.cycle.phase != collectionPaused || state.thread.marking {
		test.Fatal("a cycle started while automatic collection was disabled")
	}
	if err := state.SetAutomaticCollection(true); err != nil {
		test.Fatal(err)
	}
	collectTestState(test, state)
	values, err := state.Call(compileControlSource(test, state, collectionWorkloads["table churn"], nil), nil, nil)
	requireResults(test, values, []Value{Integer(20 + 20000)}, err)
}

// finalizers are host callbacks and run only from Collect, so an automatic cycle must neither
// release a table that has one nor run it.
func TestFinalizerTablesWaitForAnExplicitCollection(test *testing.T) {
	for _, stress := range []bool{false, true} {
		state := limitedState(test, 512<<10)
		state.cycle.stress = stress
		finalized := 0
		host, err := state.NewHostFunction(func(call CallContext) (int, error) {
			table, err := call.State().NewTable(0)
			if err != nil {
				return 0, err
			}
			child, err := call.State().NewTable(0)
			if err != nil {
				return 0, err
			}
			if err := call.State().Set(table, Integer(1), child); err != nil {
				return 0, err
			}
			err = call.State().SetFinalizer(table, func(state *State, value Value) error {
				finalized++
				child, err := state.Get(value, Integer(1))
				if err != nil || state.validate(child) != nil {
					return errors.New("a finalized table lost what it referenced")
				}
				return nil
			})
			return 0, err
		})
		if err != nil {
			test.Fatal(err)
		}
		function := compileControlSource(test, state, `for index = 1, 30 do watched() end
			`+collectionWorkloads["table churn"], map[string]Value{"watched": host})
		values, err := state.Call(function, nil, nil)
		requireResults(test, values, []Value{Integer(20 + 20000)}, err)
		if finalized != 0 {
			test.Fatalf("%d finalizers ran during automatic collection", finalized)
		}
		verifyHeap(test, state)
		stats := collectTestState(test, state)
		if finalized != 30 || stats.Finalized != 30 || len(stats.Warnings) != 0 {
			test.Fatalf("finalized %d (%d reported, warnings %v), want 30", finalized, stats.Finalized, stats.Warnings)
		}
	}
}

func TestCallbackRootsAreReleasedOnReturn(test *testing.T) {
	state := newTestState(test)
	_, inner := compileTestSource(test, state, `return {}, "text"`)
	retainTestValue(test, state, inner)
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		for range 50 {
			if _, err := call.State().NewTable(0); err != nil {
				return 0, err
			}
			if _, err := call.Call(inner, nil, nil); err != nil {
				return 0, err
			}
		}
		if len(call.thread.hostRoots) < 150 {
			return 0, errors.New("values the callback holds are not rooted")
		}
		return 0, errors.New("failed on purpose")
	})
	if err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `local caught = 0
		for index = 1, 10 do if not pcall(work) then caught = caught + 1 end end
		return caught`, map[string]Value{"work": host})
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(10)}, err)
	if len(state.thread.hostRoots) != 0 {
		test.Fatalf("%d callback roots outlived their callbacks", len(state.thread.hostRoots))
	}
	before := state.Objects().Tables
	collectTestState(test, state)
	if released := before - state.Objects().Tables; released < 500 {
		test.Fatalf("released %d tables, want the 1000 the callbacks discarded", released)
	}
}

// an explicit collection inside a callback replaces whatever automatic cycle was under way and
// must keep everything the interrupted lua frames and the callback still use.
func TestExplicitCollectionInsideACallback(test *testing.T) {
	state := newTestState(test)
	state.cycle.stress = true
	collections := 0
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		held, err := call.State().NewTable(0)
		if err != nil {
			return 0, err
		}
		if _, err := call.State().Collect(); err != nil {
			return 0, err
		}
		collections++
		if call.State().cycle.phase != collectionPaused {
			return 0, errors.New("an explicit collection left a cycle in progress")
		}
		return 1, call.SetResult(0, held)
	})
	if err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `local kept, total = {}, 0
		for index = 1, 200 do
			local item = {value = index, name = "n" .. index}
			local fresh = collect()
			fresh.item = item
			kept[index % 10 + 1] = fresh
			total = total + #kept[index % 10 + 1].item.name
		end
		for _, entry in ipairs(kept) do total = total + entry.item.value end
		return total`, map[string]Value{"collect": host})
	values, err := state.Call(function, nil, nil)
	names := 9*2 + 90*3 + 101*4
	requireResults(test, values, []Value{Integer(int64(names + (191+200)*10/2))}, err)
	if collections != 200 {
		test.Fatalf("%d collections, want 200", collections)
	}
	verifyHeap(test, state)
}

func TestDeepRecursionDuringCollection(test *testing.T) {
	for _, stress := range []bool{false, true} {
		state := limitedState(test, 4<<20)
		state.cycle.stress = stress
		function := compileControlSource(test, state, `local function build(depth)
				if depth == 0 then return {depth = 0} end
				local garbage = {depth, "level" .. depth}
				local below = build(depth - 1)
				return {depth = below.depth + 1, below = below, text = garbage[2]}
			end
			local total = 0
			for round = 1, 20 do
				local top = build(1500)
				total = total + top.depth + #top.below.below.text
			end
			return total`, nil)
		values, err := state.Call(function, nil, nil)
		requireResults(test, values, []Value{Integer(20 * (1500 + 9))}, err)
		verifyHeap(test, state)
	}
}

// with a limit, a cycle has to start early enough to finish before the limit is reached.
func TestLimitLowersTheCycleThreshold(test *testing.T) {
	state := limitedState(test, 1<<20)
	kept := newTestTable(test, state, 0)
	retainTestValue(test, state, kept)
	for index := int64(1); index <= 2000; index++ {
		requireSet(test, state, kept, Integer(index), newTestTable(test, state, 4))
	}
	collectTestState(test, state)
	used, limit := state.MemoryUsage()
	if used < limit/4 || used > limit/2 {
		test.Fatalf("the fixture holds %d bytes; it should sit between a quarter and half of the limit", used)
	}
	if state.cycle.threshold != limit/2 {
		test.Fatalf("threshold %d, want half the limit: %d", state.cycle.threshold, limit/2)
	}
	if err := state.SetMemoryLimit(0); err != nil {
		test.Fatal(err)
	}
	collectTestState(test, state)
	if want := used / 100 * pausePercent; state.cycle.threshold != want {
		test.Fatalf("threshold %d without a limit, want %d", state.cycle.threshold, want)
	}
}
