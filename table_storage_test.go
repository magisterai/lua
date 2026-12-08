package lua

import "testing"

// what is kept is given out cleared and of the size asked for, and only sizes that are kept go in.
func TestSpareListKeepsPowersOfTwo(test *testing.T) {
	var list spareList[Value]
	for _, size := range []int{0, 3, 5, 48, 64} {
		list.put(make([]Value, size))
	}
	if list.held != 0 {
		test.Fatalf("%d elements kept of sizes that are not kept", list.held)
	}
	for _, size := range []int{1, 2, 4, 8, 16, 32, 8} {
		storage := make([]Value, size)
		for index := range storage {
			storage[index] = Integer(7)
		}
		list.put(storage)
	}
	if list.held != 71 {
		test.Fatalf("%d elements kept, want 71", list.held)
	}
	for _, size := range []int{8, 8, 32, 1} {
		storage := list.take(size)
		if len(storage) != size {
			test.Fatalf("storage of %d elements for %d asked", len(storage), size)
		}
		for _, value := range storage {
			if value != Nil() {
				test.Fatal("kept storage was given out with a value in it")
			}
		}
	}
	if list.take(8) != nil || list.take(3) != nil || list.take(64) != nil || list.take(0) != nil {
		test.Fatal("storage given that was not kept")
	}
	if list.held != 22 {
		test.Fatalf("%d elements kept after taking, want 22", list.held)
	}
	// what a sweep finds untouched since the sweep before is let go of: here the storage of two
	// elements, where one of the two of sixteen was taken and put back in between.
	list.age()
	list.put(list.take(16))
	list.put(make([]Value, 16))
	list.age()
	if list.held != 32 || list.take(2) != nil || list.take(4) != nil || list.take(16) == nil {
		test.Fatalf("%d elements kept after two sweeps, want the 32 that were in use", list.held)
	}
	list.age()
	list.age()
	if list.held != 0 || list.take(16) != nil {
		test.Fatal("storage kept that nothing took for a whole cycle")
	}
}

// a program that makes tables and drops them leaves the state storage for the next ones, no
// more than the bound allows, and an explicit collection gives it all back.
func TestKeptStorageIsBoundedAndGivenBack(test *testing.T) {
	for _, stress := range []bool{false, true} {
		state := newTestState(test)
		state.collection.stress = stress
		function := compileControlSource(test, state, `local kept = {}
			for round = 1, 30000 do
				local item = {x = round, y = {round, round}, z = {a = 1, b = 2, c = 3, d = 4, e = 5, f = 6, g = 7}}
				if round % 1000 == 0 then kept[#kept + 1] = item end
			end
			return #kept`, nil)
		values, err := state.Call(function, nil, nil)
		requireResults(test, values, []Value{Integer(30)}, err)
		verifyHeap(test, state)
		// the loop may end with everything kept taken again. a cycle of the collector's own,
		// as an allocation starts one, sweeps the tables the loop made last.
		if !state.reclaim() {
			test.Fatal("no cycle ran")
		}
		spare := state.spare
		if spare.bytes() == 0 {
			test.Fatal("no storage was kept of thousands of tables dropped")
		}
		if bound := state.spareBound(); spare.bytes() > bound || bound > max(spareFloor, int(state.memoryUsed/4)) {
			test.Fatalf("%d bytes kept, with a bound of %d", spare.bytes(), bound)
		}
		held := 0
		for class, storages := range spare.slots.classes {
			for _, storage := range storages {
				if len(storage) != 1<<class {
					test.Fatalf("storage of %d slots kept as %d", len(storage), 1<<class)
				}
				held += len(storage)
			}
		}
		if held != spare.slots.held {
			test.Fatalf("%d slots counted as kept, %d are", spare.slots.held, held)
		}
		collectTestState(test, state)
		if spare.bytes() != 0 {
			test.Fatalf("%d bytes kept after a full collection", spare.bytes())
		}
	}
}

// tables made after others were dropped are made of what those left: go's allocator is asked
// for far fewer than one piece of storage for each.
func TestConstructorsUseKeptStorage(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `local last
		for round = 1, 4000 do last = {x = round, y = round} end
		return last.x + last.y`, nil)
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
	if allocations := testing.AllocsPerRun(20, call); allocations > 2000 {
		test.Fatalf("%v allocations for 4000 tables: their storage is not reused", allocations)
	}
	requireResults(test, results, []Value{Integer(8000)}, err)
}

// kept storage is charged to nothing, and a table made of it is charged what any table is: the
// charge comes back to where it was when the tables are gone.
func TestKeptStorageLeavesTheChargeExact(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `for round = 1, 20000 do
			local item = {x = round, y = {round, round, round}}
			local grown = {}; grown.a = round; grown[1] = round; grown[2] = round; grown[3] = round
		end`, nil)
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
		test.Fatalf("%d bytes charged after the tables are gone, %d before them", state.memoryUsed, before)
	}
}

// a state with a memory limit keeps no more than a quarter of the limit.
func TestKeptStorageFollowsTheMemoryLimit(test *testing.T) {
	state := limitedState(test, 512<<10)
	function := compileControlSource(test, state, `for round = 1, 20000 do
			local item = {x = round, y = {round, round}, z = {a = 1, b = 2, c = 3, d = 4, e = 5, f = 6, g = 7}}
		end`, nil)
	if _, err := state.Call(function, nil, nil); err != nil {
		test.Fatal(err)
	}
	if !state.reclaim() {
		test.Fatal("no cycle ran")
	}
	if kept := state.spare.bytes(); kept == 0 || kept > 128<<10 {
		test.Fatalf("%d bytes kept under a limit of 512 KiB", kept)
	}
}
