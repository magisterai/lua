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

// a table with a finalizer is finalized by the automatic cycle that finds it unreachable and
// released by a later one. Collect reports what automatic cycles finalized since it last ran.
func TestAutomaticCyclesRunFinalizers(test *testing.T) {
	for _, stress := range []bool{false, true} {
		state := limitedState(test, 512<<10)
		state.cycle.stress = stress
		log := newTestTable(test, state, 0)
		retainTestValue(test, state, log)
		finalized, watched := 0, []Value{}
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
			watched = append(watched, table)
			err = call.State().SetFinalizer(table, func(state *State, value Value) error {
				finalized++
				child, err := state.Get(value, Integer(1))
				if err != nil || state.validate(child) != nil {
					return errors.New("a finalized table lost what it referenced")
				}
				if _, err := state.Collect(); !errors.Is(err, ErrCollectionActive) {
					return errors.New("a finalizer could start a collection")
				}
				// what a finalizer allocates and stores must survive the sweep that follows.
				note, err := state.String(fmt.Sprintf("finalized %d", finalized))
				if err != nil {
					return err
				}
				if err := state.Set(log, Integer(int64(finalized)), note); err != nil {
					return err
				}
				if finalized%10 == 0 {
					return fmt.Errorf("warning %d", finalized)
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
		verifyHeap(test, state)
		if finalized != 30 {
			test.Fatalf("automatic cycles ran %d finalizers, want 30", finalized)
		}
		if len(state.thread.hostRoots) != 0 {
			test.Fatal("values a finalizer created stayed rooted")
		}
		released := 0
		for _, table := range watched {
			if state.validate(table) != nil {
				released++
			}
		}
		if released != 30 {
			test.Fatalf("%d finalized tables were released by later cycles, want 30", released)
		}
		stats := collectTestState(test, state)
		if stats.Finalized != 30 || len(stats.Warnings) != 3 {
			test.Fatalf("collect reported %d finalized and %d warnings, want 30 and 3", stats.Finalized,
				len(stats.Warnings))
		}
		if again := collectTestState(test, state); again.Finalized != 0 || len(again.Warnings) != 0 {
			test.Fatal("automatic finalization was reported twice")
		}
		for index := int64(1); index <= 30; index++ {
			note, err := state.Get(log, Integer(index))
			if text, _ := state.Text(note); err != nil || text != fmt.Sprintf("finalized %d", index) {
				test.Fatalf("log entry %d is %q", index, text)
			}
		}
	}
}

// an emergency cycle keeps finalizer tables alive without running them: it can run inside a
// callback, where another host callback must not start.
func TestEmergencyCollectionDefersFinalizers(test *testing.T) {
	state := limitedState(test, 256<<10)
	finalized := 0
	watched := newTestTable(test, state, 0)
	if err := state.SetFinalizer(watched, func(*State, Value) error { finalized++; return nil }); err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, collectionWorkloads["table churn"], nil)
	state.cycle.threshold = 1 << 60
	state.reclaim()
	if finalized != 0 || state.validate(watched) != nil {
		test.Fatal("an emergency cycle finalized or released a table with a finalizer")
	}
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(20 + 20000)}, err)
	if finalized != 1 {
		test.Fatalf("%d finalizers ran, want the one the next ordinary cycle owed", finalized)
	}
}

// stack and frame growth past the limit first collects: garbage must not make a deep call fail.
func TestStackGrowthCollectsBeforeRefusing(test *testing.T) {
	source := `local function fill() for index = 1, 5000 do local garbage = {index, index} end end
		local function descend(depth) if depth == 0 then return 0 end; return 1 + descend(depth - 1) end
		fill(); return descend(DEPTH)`
	run := func(depth string, prepare func(*State)) ([]Value, error, *State) {
		state := limitedState(test, 1<<20)
		function := compileControlSource(test, state, strings.ReplaceAll(source, "DEPTH", depth), nil)
		prepare(state)
		values, err := state.Call(function, nil, nil)
		return values, err, state
	}
	unpaced := func(state *State) { state.cycle.threshold = 1 << 60 }
	values, err, state := run("1500", unpaced)
	requireResults(test, values, []Value{Integer(1500)}, err)
	verifyHeap(test, state)

	_, err, _ = run("1500", func(state *State) {
		unpaced(state)
		if err := state.SetAutomaticCollection(false); err != nil {
			test.Fatal(err)
		}
	})
	if !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit: the fixture must need the collection", err)
	}

	_, err, state = run("9000", unpaced)
	if !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a stack that is live", err)
	}
	if state.thread.suspended != 0 {
		test.Fatal("a refused growth left a suspended budget behind")
	}
	// the failed call's stack is given back: the state is usable and a collection settles it.
	collectTestState(test, state)
	if used, _ := state.MemoryUsage(); used > 64<<10 {
		test.Fatalf("%d bytes stay charged after the failed call", used)
	}
	small := compileControlSource(test, state, `return 7`, nil)
	values, err = state.Call(small, nil, nil)
	requireResults(test, values, []Value{Integer(7)}, err)
}

func TestInstructionBudgetSurvivesAStackCollection(test *testing.T) {
	source := `local function fill() for index = 1, 5000 do local garbage = {index, index} end end
		local function descend(depth) if depth == 0 then return 0 end; return 1 + descend(depth - 1) end
		fill(); return descend(1500)`
	spent := func(limit uint64) uint64 {
		state := newTestState(test)
		if err := state.SetMemoryLimit(limit); err != nil {
			test.Fatal(err)
		}
		function := compileControlSource(test, state, source, nil)
		state.cycle.threshold = 1 << 60
		values, err := state.Call(function, nil, nil)
		requireResults(test, values, []Value{Integer(1500)}, err)
		return state.thread.instructionLimit - state.thread.remaining
	}
	if unlimited, limited := spent(0), spent(1<<20); unlimited != limited {
		test.Fatalf("%d instructions with a collection at stack growth, %d without", limited, unlimited)
	}
}

func TestCallbackRootsAreCharged(test *testing.T) {
	state := limitedState(test, 256<<10)
	_, inner := compileTestSource(test, state, `return "text", 1, "more", 2.5`)
	retainTestValue(test, state, inner)
	var growth, failure error
	loops := 3
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		before, _ := call.State().MemoryUsage()
		roots := len(call.thread.hostRoots)
		for range loops {
			if _, err := call.Call(inner, nil, nil); err != nil {
				failure = err
				return 0, err
			}
		}
		after, _ := call.State().MemoryUsage()
		rooted := len(call.thread.hostRoots) - roots
		if rooted != 2*loops || after-before < uint64(rooted*valueBytes) {
			growth = fmt.Errorf("%d roots charged %d bytes", rooted, after-before)
		}
		return 0, nil
	})
	if err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `work()`, map[string]Value{"work": host})
	if _, err := state.Call(function, nil, nil); err != nil || growth != nil {
		test.Fatal(err, growth)
	}
	collectTestState(test, state)
	settled, _ := state.MemoryUsage()
	if _, err := state.Call(function, nil, nil); err != nil {
		test.Fatal(err)
	}
	collectTestState(test, state)
	if used, _ := state.MemoryUsage(); used != settled {
		test.Fatalf("%d bytes charged after the callback returned, want %d", used, settled)
	}
	// every result is held until the callback returns, so enough of them reach the limit.
	loops = 1 << 20
	_, err = state.Call(function, nil, nil)
	if !errors.Is(err, ErrMemoryLimit) || !errors.Is(failure, ErrMemoryLimit) {
		test.Fatalf("errors %v and %v, want the memory limit", err, failure)
	}
	collectTestState(test, state)
	if used, _ := state.MemoryUsage(); used != settled {
		test.Fatalf("%d bytes charged after the failed callback, want %d", used, settled)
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

// one large allocation owes the collector as many steps as its size is worth. with a single step
// per allocation, a program that allocates in large pieces would outrun a cycle on a large heap.
func TestLargeAllocationsPayForCollection(test *testing.T) {
	state := newTestState(test)
	if err := state.SetLimits(1<<40, 100); err != nil {
		test.Fatal(err)
	}
	serial := 0
	large := mustHost(test, state, func(call CallContext) (int, error) {
		serial++
		text, err := call.State().String(fmt.Sprintf("%08d%s", serial, strings.Repeat("x", 64<<10)))
		if err != nil {
			return 0, err
		}
		return 1, call.SetResult(0, text)
	})
	function := compileControlSource(test, state, `local kept = {}
		for index = 1, 100000 do kept[index] = {index} end
		local before = collectgarbage("count")
		local peak = 0
		for index = 1, 1500 do
			local garbage = large()
			local now = collectgarbage("count") - before
			if now > peak then peak = now end
		end
		return peak, before`, map[string]Value{"large": large})
	values, err := state.Call(function, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	// a cycle starts when garbage reaches one and a half times what survived the last one. what
	// is allocated while a cycle runs survives it and comes on top: about five megabytes here
	// when each allocation pays its share, and several times that when it pays for one step.
	peak, _ := values[0].Float()
	live, _ := values[1].Float()
	if allowance := live*1.5 + 8*1024; peak > allowance {
		test.Fatalf("garbage peaked at %.0f KiB over a live heap of %.0f KiB; at most %.0f expected", peak, live, allowance)
	}
}
