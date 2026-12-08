package lua

import (
	"errors"
	"testing"
)

// automatic cycles find __gc handlers pending inside a collector step, where lua cannot be
// called. they run at the next allocating instruction or host call instead.
func TestAutomaticCyclesRunScriptedFinalizers(test *testing.T) {
	sources := map[string]string{
		"lua allocation": `local count = 0
			for index = 1, 3000 do
				local object = setmetatable({index}, {__gc = function(self) count = count + self[1] end})
			end
			collectgarbage()
			return count`,
		"host calls only": `local count = 0
			local meta = {__gc = function(self) count = count + 1 end}
			local function make() return setmetatable(make_table(), meta) end
			for index = 1, 3000 do make() end
			collectgarbage()
			return count`,
		"finalizers that allocate": `local count, kept = 0, {}
			for index = 1, 2000 do
				setmetatable({}, {__gc = function() kept[#kept % 10 + 1] = {index}; count = count + 1 end})
			end
			collectgarbage()
			return count`,
	}
	expected := map[string]int64{
		"lua allocation": 3000 * 3001 / 2, "host calls only": 3000, "finalizers that allocate": 2000,
	}
	for name, source := range sources {
		for _, stress := range []bool{false, true} {
			test.Run(name, func(test *testing.T) {
				state := limitedState(test, 512<<10)
				state.collection.stress = stress
				make := mustHost(test, state, func(call CallContext) (int, error) {
					table, err := call.State().NewTable(0)
					if err != nil {
						return 0, err
					}
					return 1, call.SetResult(0, table)
				})
				function := compileControlSource(test, state, source, map[string]Value{"make_table": make})
				values, err := state.Call(function, nil, nil)
				requireResults(test, values, []Value{Integer(expected[name])}, err)
				verifyHeap(test, state)
				if len(state.collection.finalizeQueue) != 0 || state.collection.running {
					test.Fatal("finalizers stayed queued after an explicit collection")
				}
				stats := collectTestState(test, state)
				if stats.Finalized == 0 {
					test.Fatal("automatic finalization was not reported")
				}
			})
		}
	}
}

func TestScriptedFinalizerFailuresAreWarnings(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `for index = 1, 5 do
			setmetatable({}, {__gc = function() error("finalizer " .. index, 0) end})
		end
		ran = 0
		setmetatable({}, {__gc = function() ran = ran + 1 end})`, nil)
	if _, err := state.Call(function, nil, nil); err != nil {
		test.Fatal(err)
	}
	stats := collectTestState(test, state)
	if stats.Finalized != 6 || len(stats.Warnings) != 5 {
		test.Fatalf("%d finalized with %d warnings, want 6 and 5", stats.Finalized, len(stats.Warnings))
	}
	if len(state.roots) > 2 {
		test.Fatalf("%d roots remain; a finalizer's error value was not released", len(state.roots))
	}
}

// a finalizer shares the instruction budget of the call it interrupts, and exhausting it stops
// that call like any other interruption.
func TestScriptedFinalizersAreBudgeted(test *testing.T) {
	state := newTestState(test)
	state.collection.stress = true
	if err := state.SetLimits(50_000, 100); err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `setmetatable({}, {__gc = function() while true do end end})
		local kept = {}
		for index = 1, 100000 do kept[index % 10 + 1] = {index} end
		return #kept`, nil)
	_, err := state.Call(function, nil, nil)
	if !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("error %v, want the instruction limit from the spinning finalizer", err)
	}
	if thread := &state.thread; len(thread.frames) != 0 || thread.hostDepth != 0 || state.collection.running {
		test.Fatal("an interrupted finalizer left state behind")
	}
	values, err := state.Call(compileControlSource(test, state, `return 1 + 1`, nil), nil, nil)
	requireResults(test, values, []Value{Integer(2)}, err)
}

func TestClosingAStateRunsScriptedFinalizers(test *testing.T) {
	state := NewState()
	environment, err := state.NewEnvironment(Base)
	if err != nil {
		test.Fatal(err)
	}
	ran := 0
	note := mustHost(test, state, func(CallContext) (int, error) { ran++; return 0, nil })
	key, _ := state.String("note")
	if err := state.Set(environment, key, note); err != nil {
		test.Fatal(err)
	}
	program, err := Compile("close.lua", `live = setmetatable({}, {__gc = function() note() end})
		setmetatable({}, {__gc = function() note() end})`)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	function, _ := loaded.Function(0)
	if _, err := state.Call(function, nil, nil); err != nil {
		test.Fatal(err)
	}
	stats, err := state.Close()
	if err != nil || ran != 2 || stats.Finalized != 2 {
		test.Fatalf("closing ran %d finalizers (%d reported): %v", ran, stats.Finalized, err)
	}
}

// handlers queued by an automatic cycle that no later allocation gave a chance to run are run by
// the next explicit collection.
func TestCollectRunsQueuedFinalizers(test *testing.T) {
	state := newTestState(test)
	ran := 0
	note := mustHost(test, state, func(CallContext) (int, error) { ran++; return 0, nil })
	function := compileControlSource(test, state,
		`for index = 1, 40 do setmetatable({}, {__gc = function() note() end}) end`, map[string]Value{"note": note})
	if _, err := state.Call(function, nil, nil); err != nil {
		test.Fatal(err)
	}
	// an automatic cycle up to the end of marking, with no instruction after it.
	state.abandonCycle()
	state.beginCycle()
	state.collection.tracer.drain(1 << 30)
	state.finalizeAutomatically(state.finishMarking(true))
	if len(state.collection.finalizeQueue) != 40 {
		test.Fatalf("%d handlers queued, want 40", len(state.collection.finalizeQueue))
	}
	// the queue alone keeps them alive through the cycles that follow.
	finishCycle(state)
	for range 3 {
		state.reclaim()
	}
	verifyHeap(test, state)
	for _, queued := range state.collection.finalizeQueue {
		if state.validate(queued) != nil {
			test.Fatal("a table waiting for its finalizer was collected")
		}
	}
	stats := collectTestState(test, state)
	if stats.Finalized != 40 || ran != 40 || len(state.collection.finalizeQueue) != 0 {
		test.Fatalf("%d finalized, %d ran, %d still queued", stats.Finalized, ran, len(state.collection.finalizeQueue))
	}
}

// a finalizer that reaches the memory limit gets the full collection any other code gets there,
// which frees what the finalizers before it left behind. each of these leaves 100 tables.
func TestFinalizersCollectAtTheMemoryLimit(test *testing.T) {
	sources := map[string]string{
		"queued by automatic cycles": `local count = 0
			for index = 1, 400 do
				setmetatable({weight = index}, {__gc = function(self)
					for _ = 1, 100 do local garbage = {index, index, index, index} end
					count = count + self.weight
				end})
			end
			collectgarbage()
			return count`,
		"found by one collection": `local count, held = 0, {}
			collectgarbage("stop")
			for index = 1, 400 do
				held[index] = setmetatable({weight = index}, {__gc = function(self)
					for _ = 1, 100 do local garbage = {index, index, index, index} end
					count = count + self.weight
				end})
			end
			collectgarbage("restart")
			held = nil
			collectgarbage()
			return count`,
	}
	for name, source := range sources {
		for _, stress := range []bool{false, true} {
			test.Run(name, func(test *testing.T) {
				state := limitedState(test, 512<<10)
				state.collection.stress = stress
				values, err := state.Call(compileControlSource(test, state, source, nil), nil, nil)
				requireResults(test, values, []Value{Integer(400 * 401 / 2)}, err)
				verifyHeap(test, state)
			})
		}
	}
}

// the object a host's finalizer is given stays through a collection that the finalizer needs.
func TestFinalizedObjectOutlivesACollection(test *testing.T) {
	state := limitedState(test, 128<<10)
	ran := 0
	var failure error
	make := mustHost(test, state, func(call CallContext) (int, error) {
		state := call.State()
		table, err := state.NewTable(1)
		if err != nil {
			return 0, err
		}
		if err := state.Set(table, Integer(1), Integer(7)); err != nil {
			return 0, err
		}
		return 0, state.SetFinalizer(table, func(state *State, value Value) error {
			ran++
			// half the limit: there is room for it only once the script's garbage is gone.
			if _, failure = state.NewTable(4096); failure != nil {
				return failure
			}
			var held Value
			if held, failure = state.Get(value, Integer(1)); failure == nil && held != Integer(7) {
				failure = errors.New("the object being finalized was collected")
			}
			return failure
		})
	})
	function := compileControlSource(test, state, `make_table()
		local kept = {}
		for index = 1, 20000 do kept[index % 10 + 1] = {index, index} end
		return #kept`, map[string]Value{"make_table": make})
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(10)}, err)
	if ran != 1 || failure != nil {
		test.Fatalf("the finalizer ran %d times: %v", ran, failure)
	}
	verifyHeap(test, state)
}
