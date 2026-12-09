package lua

import (
	"reflect"
	"testing"
)

// what was put last is taken first, with its size, and what nothing took for a whole cycle is
// let go of.
func TestSpareRunsGiveTheLastPutFirst(test *testing.T) {
	var list spareRuns[string]
	list.put("small", 8)
	list.put("large", 400)
	if list.held != 408 {
		test.Fatalf("%d kept, want 408", list.held)
	}
	if run, size := list.take(); run != "large" || size != 400 || list.held != 8 {
		test.Fatalf("took %q of size %d and left %d, want the one put last", run, size, list.held)
	}
	if run, size := list.take(); run != "small" || size != 8 {
		test.Fatalf("took %q of size %d, want the one put first", run, size)
	}
	if run, size := list.take(); run != "" || size != 0 || list.held != 0 {
		test.Fatal("an empty list gave something")
	}
	list.put("small", 8)
	list.put("large", 400)
	list.age()
	list.put(list.take())
	list.age()
	if list.held != 400 || len(list.runs) != 1 {
		test.Fatalf("%d kept after two sweeps, want the 400 that were in use", list.held)
	}
	list.age()
	list.age()
	if run, _ := list.take(); list.held != 0 || run != "" {
		test.Fatal("a run kept that nothing took for a whole cycle")
	}
}

// a kept stack that is too small for what is asked is let go of, and one that is large enough
// is given empty.
func TestKeptStacksAreGivenBySize(test *testing.T) {
	spare := new(spareStorage)
	spare.stacks.put(make([]Value, 3, 8), 8)
	spare.stacks.put(make([]Value, 5, 400), 400)
	if stack := spare.takeStack(300); len(stack) != 0 || cap(stack) != 400 {
		test.Fatalf("a stack of %d values with room for %d, want the one put last, empty", len(stack), cap(stack))
	}
	if spare.takeStack(300) != nil || spare.stacks.held != 0 || spare.takeStack(1) != nil {
		test.Fatal("a stack too small for what was asked was given or kept")
	}
	var none *spareStorage
	if none.takeStack(1) != nil || none.takeFrames() != nil || none.takeThread() != nil {
		test.Fatal("a state with no reserve gave storage")
	}
}

// a coroutine made after another has ended is given that one's stack and frames, and one made
// after others were collected the thread of one of them. go's allocator was asked for three
// pieces of storage for each, and is asked for a thread when more coroutines were made in a
// cycle than the reserve has room to keep the threads of.
func TestCoroutinesUseKeptStorage(test *testing.T) {
	sources := map[string]string{
		"ended": `local body = function(a) return a end
			local total = 0
			for index = 1, 1000 do
				local done, value = coroutine.resume(coroutine.create(body), index)
				total = total + value
			end
			return total`,
		"collected while suspended": `local body = function(a) coroutine.yield(a) end
			local total = 0
			for index = 1, 1000 do
				local done, value = coroutine.resume(coroutine.create(body), index)
				total = total + value
			end
			return total`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := newTestState(test)
			function := compileCoroutineSource(test, state, source)
			results := make([]Value, 0, 1)
			var err error
			call := func() {
				if results, err = state.Call(function, nil, results[:0]); err != nil {
					test.Fatal(err)
				}
			}
			for range 10 {
				call()
			}
			if allocations := testing.AllocsPerRun(20, call); allocations > 500 {
				test.Fatalf("%v allocations for 1000 coroutines: their storage is not reused", allocations)
			}
			requireResults(test, results, []Value{Integer(500500)}, err)
			verifyHeap(test, state)
		})
	}
}

// kept stacks are charged to nothing, and a coroutine given one is charged what any coroutine
// is: the charge comes back to where it was when the coroutines are gone.
func TestKeptThreadStorageLeavesTheChargeExact(test *testing.T) {
	state := newTestState(test)
	function := compileCoroutineSource(test, state, `local held = {}
		for index = 1, 500 do
			local ended = coroutine.wrap(function(a) return a end)
			ended(index)
			held[index % 20 + 1] = coroutine.create(function(a) local b = coroutine.yield(a); return b end)
			coroutine.resume(held[index % 20 + 1], index)
		end`)
	retainTestValue(test, state, function)
	if _, err := state.Call(function, nil, nil); err != nil {
		test.Fatal(err)
	}
	collectTestState(test, state)
	before := state.memoryUsed
	for range 3 {
		if _, err := state.Call(function, nil, nil); err != nil {
			test.Fatal(err)
		}
		collectTestState(test, state)
	}
	if state.memoryUsed != before {
		test.Fatalf("%d bytes charged after the coroutines are gone, %d before them", state.memoryUsed, before)
	}
}

// the stacks of many coroutines that end at once are kept within the bound of the reserve, the
// stack of one that ran deep is not kept at all, and a full collection gives everything back.
func TestKeptThreadStorageIsBounded(test *testing.T) {
	state := newTestState(test)
	function := compileCoroutineSource(test, state, `local held = {}
		for index = 1, 400 do
			held[index] = coroutine.create(function(a) coroutine.yield(a) end)
			coroutine.resume(held[index], index)
		end
		local function deep(n) if n == 0 then return 0 end return 1 + deep(n - 1) end
		local done, depth = coroutine.resume(coroutine.create(deep), 2000)
		return depth`)
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(2000)}, err)
	// the bound is that of the state as the cycle finds it, with its coroutines still charged.
	bound := state.spareBound()
	if !state.reclaim() {
		test.Fatal("no cycle ran")
	}
	spare := state.spare
	if spare.stacks.held == 0 || spare.frames.held == 0 {
		test.Fatal("no storage was kept of hundreds of coroutines dropped")
	}
	if spare.bytes() > bound || spare.bytes() < bound/2 {
		test.Fatalf("%d bytes kept, with a bound of %d that 400 stacks would fill", spare.bytes(), bound)
	}
	for _, stack := range spare.stacks.runs {
		if cap(stack.run) > maximumSpareStack || cap(stack.run) != stack.size {
			test.Fatalf("a stack of %d values kept as one of %d", cap(stack.run), stack.size)
		}
	}
	for _, frames := range spare.frames.runs {
		if cap(frames.run) > maximumSpareFrames || cap(frames.run) != frames.size {
			test.Fatalf("storage of %d frames kept as that of %d", cap(frames.run), frames.size)
		}
		for _, frame := range frames.run[:cap(frames.run)] {
			if frame != (callFrame{}) {
				test.Fatal("kept frame storage still holds a frame")
			}
		}
	}
	collectTestState(test, state)
	if spare.bytes() != 0 {
		test.Fatalf("%d bytes kept after a full collection", spare.bytes())
	}
}

// a thread the collector kept is as a new one, but that its host calls are numbered on from
// those of the coroutine it was the thread of: a call context a host kept from that coroutine
// stays inactive in the coroutine that is given the thread.
func TestAKeptThreadIsAsNew(test *testing.T) {
	state := newTestState(test)
	environment := newTestEnvironment(test, state, Base, Coroutine)
	retainTestValue(test, state, environment)
	var stale CallContext
	var given, active bool
	bind := func(name string, function HostFunction) {
		host, err := state.NewHostFunction(function)
		if err != nil {
			test.Fatal(err)
		}
		key, err := state.String(name)
		if err != nil {
			test.Fatal(err)
		}
		requireSet(test, state, environment, key, host)
	}
	bind("keep", func(call CallContext) (int, error) {
		stale = call
		return 0, nil
	})
	bind("check", func(call CallContext) (int, error) {
		given, active = call.thread == stale.thread, stale.active()
		return 0, nil
	})
	run := func(source string) {
		program, err := Compile("threads.lua", source)
		if err != nil {
			test.Fatal(err)
		}
		loaded, err := state.LoadWithEnvironment(program, environment)
		if err != nil {
			test.Fatal(err)
		}
		defer loaded.Close()
		function, err := loaded.Function(0)
		if err != nil {
			test.Fatal(err)
		}
		if _, err := state.Call(function, nil, nil); err != nil {
			test.Fatal(err)
		}
	}
	run(`local dropped = coroutine.create(function(value) local captured = function() return value end
			keep()
			coroutine.yield(captured)
		end)
		coroutine.resume(dropped, {})`)
	if !state.reclaim() {
		test.Fatal("no cycle ran")
	}
	spare := state.spare
	if spare.threads.held != 1 || spare.threads.runs[0].run != stale.thread {
		test.Fatalf("%d threads kept, want that of the one coroutine dropped", spare.threads.held)
	}
	kept := stale.thread
	if kept.nextHost < stale.activation || !reflect.DeepEqual(*kept, executionThread{nextHost: kept.nextHost}) {
		test.Fatalf("a kept thread is not as new after host call %d: %+v", stale.activation, *kept)
	}
	run(`coroutine.wrap(check)()`)
	if !given || active {
		test.Fatalf("thread given again: %v; the context kept from its last coroutine active: %v", given, active)
	}
	verifyHeap(test, state)
}
