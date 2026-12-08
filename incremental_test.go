package lua

import (
	"errors"
	"testing"
)

// verifyHeap checks that nothing reachable refers to a released object. a missing write barrier
// or a wrongly colored allocation shows up here as a stale handle inside a live object.
func verifyHeap(test testing.TB, state *State) {
	test.Helper()
	seen, work := map[Value]bool{}, []Value{}
	visit := func(value Value, from string) {
		if !value.isObject() || seen[value] {
			return
		}
		if err := state.validate(value); err != nil {
			test.Fatalf("%s holds a released %v", from, value.Kind())
		}
		seen[value] = true
		work = append(work, value)
	}
	for _, value := range state.roots {
		visit(value, "a host root")
	}
	for _, value := range state.thread.stack[:state.thread.stackTop] {
		visit(value, "the stack")
	}
	for len(work) != 0 {
		value := work[len(work)-1]
		work = work[:len(work)-1]
		switch value.Kind() {
		case TableKind:
			table := &state.tables.at(value.index()).value
			visit(table.metatable, "a metatable slot")
			for _, element := range table.array {
				if !table.weakValues {
					visit(element, "a table")
				}
			}
			for _, entry := range table.entries.slots {
				if entry.value.Kind() == NilKind {
					continue
				}
				if !table.weakKeys {
					visit(entry.key, "a table key")
				}
				if !table.weakValues && !table.weakKeys {
					visit(entry.value, "a table")
				}
			}
		case UserdataKind:
			userdata := &state.userdata.at(value.index()).value
			visit(userdata.metatable, "a userdata's metatable")
			for _, kept := range userdata.userValues {
				visit(kept, "a userdata's user value")
			}
		case FunctionKind:
			function := &state.functions.at(value.index()).value
			for _, capture := range function.upvalues {
				visit(capturedValue(capture), "a captured variable")
			}
			if function.routine != nil {
				for _, constant := range function.routine.constants {
					visit(constant, "a constant")
				}
			}
		}
	}
}

func stressCases() []sourceCase {
	cases := append([]sourceCase(nil), protectedCases...)
	cases = append(cases, loopCases...)
	return append(cases, metamethodCases...)
}

// every case runs with a collector step at each allocating instruction, in each of three starting
// phases, and must produce the result it produces without collection.
func TestCollectionStepsPreserveResults(test *testing.T) {
	for _, example := range stressCases() {
		test.Run(example.name, func(test *testing.T) {
			var expected []Value
			for attempt := 0; attempt < 4; attempt++ {
				state := newTestState(test)
				bindings := loopEnvironment(test, state)
				for name, value := range metamethodEnvironment(test, state) {
					bindings[name] = value
				}
				function := compileControlSource(test, state, example.source, bindings)
				state.collection.stress = attempt != 0
				if err := state.SetAutomaticCollection(attempt != 0); err != nil {
					test.Fatal(err)
				}
				for range attempt - 1 {
					// start the run in a different phase of a cycle each time.
					state.step()
				}
				values, err := state.Call(function, nil, nil)
				if err != nil {
					test.Fatal(err)
				}
				retained := make([]*Reference, len(values))
				for index, value := range values {
					retained[index] = retainTestValue(test, state, value)
				}
				verifyHeap(test, state)
				collectTestState(test, state)
				verifyHeap(test, state)
				encoded := make([]Value, len(values))
				for index, value := range values {
					encoded[index] = value
					if value.Kind() == StringKind {
						text, _ := state.Text(value)
						encoded[index] = Integer(int64(len(text)))
					} else if value.isObject() {
						encoded[index] = Boolean(true)
					}
				}
				if attempt == 0 {
					expected = encoded
				} else {
					requireResults(test, encoded, expected, nil)
				}
			}
		})
	}
}

var collectionWorkloads = map[string]string{
	"string churn": `local kept = ""; for index = 1, 20000 do local text = "item" .. index
		if index % 4000 == 0 then kept = kept .. text end end; return #kept`,
	"table churn": `local kept = {}; for index = 1, 20000 do local item = {index, name = "n" .. index % 7}
		if index % 1000 == 0 then kept[#kept + 1] = item end end; return #kept + kept[20][1]`,
	"closure churn": `local total = 0; for index = 1, 20000 do local read = function() return index end
		total = total + read() end; return total`,
	"linked list": `local head; for index = 1, 800 do head = {next = head, value = index} end
		local total = 0; while head do total = total + head.value; head = head.next end; return total`,
	"overwritten fields": `local holder = {}; for index = 1, 20000 do holder.current = {index}
		holder[index % 50 + 1] = {value = holder.current} end; return holder.current[1] + holder[1].value[1]`,
	"captured cells": `local readers = {}; for index = 1, 8000 do local cell = {index}
		readers[index % 20 + 1] = function() return cell[1] end end
		local total = 0; for _, read in ipairs(readers) do total = total + read() end; return total`,
	"metatables": `local total = 0; for index = 1, 5000 do
		local object = setmetatable({}, {__index = {value = index}, __add = function(a, b) return a.value + b end})
		total = total + (object + 1) end; return total`,
	"large table": `local large, total = {}, 0
		for round = 1, 12 do
			for index = 1, 1500 do large[index] = {index}; large["k" .. index] = large[index] end
			for index = 1, 1500, 3 do large[index] = nil; large["k" .. index] = nil end
			for index = 1500, 1, -1 do local item = large[index]; if item then total = total + item[1] end end
			if round % 4 == 0 then large = {} end
		end; return total`,
	"weak cache": `local cache = setmetatable({}, {__mode = "v"}); local kept = {}
		for index = 1, 5000 do local item = {index}; cache[index] = item
			if index % 500 == 0 then kept[#kept + 1] = item end end
		local alive = 0; for index = 1, 5000, 500 do if cache[index + 499] then alive = alive + 1 end end
		return alive`,
}

// automatic collection keeps a program that discards what it allocates inside a limit far below
// its total allocation, both when paced normally and when stepping at every allocation.
func TestAutomaticCollectionBoundsGarbage(test *testing.T) {
	for name, source := range collectionWorkloads {
		for _, stress := range []bool{false, true} {
			test.Run(name, func(test *testing.T) {
				reference := newTestState(test)
				if err := reference.SetAutomaticCollection(false); err != nil {
					test.Fatal(err)
				}
				expected, err := reference.Call(compileControlSource(test, reference, source, nil), nil, nil)
				if err != nil {
					test.Fatal(err)
				}
				uncollected, _ := reference.MemoryUsage()

				state := newTestState(test)
				state.collection.stress = stress
				function := compileControlSource(test, state, source, nil)
				if err := state.SetLimits(1<<40, 10_000); err != nil {
					test.Fatal(err)
				}
				limit := uint64(512 << 10)
				if err := state.SetMemoryLimit(limit); err != nil {
					test.Fatal(err)
				}
				values, err := state.Call(function, nil, nil)
				requireResults(test, values, expected, err)
				verifyHeap(test, state)
				if used, _ := state.MemoryUsage(); used > limit {
					test.Fatalf("%d bytes charged under a %d byte limit", used, limit)
				}
				if name != "linked list" && name != "weak cache" && uncollected < 2*limit {
					test.Fatalf("the workload only allocates %d bytes; it does not exercise the limit", uncollected)
				}
			})
		}
	}
}

func TestHostValuesSurviveCollectionDuringTheirCallback(test *testing.T) {
	state := newTestState(test)
	state.collection.stress = true
	var churn Value
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		created, err := call.State().NewTable(0)
		if err != nil {
			return 0, err
		}
		text, err := call.State().String("made inside the callback")
		if err != nil {
			return 0, err
		}
		results, err := call.Call(churn, nil, nil)
		if err != nil {
			return 0, err
		}
		if _, err := call.Call(churn, nil, nil); err != nil {
			return 0, err
		}
		// a complete cycle now: only the callback's own roots keep these three alive.
		call.State().reclaim()
		for _, value := range []Value{created, text, results[0]} {
			if err := call.State().validate(value); err != nil {
				return 0, errors.New("a value held by the callback was collected")
			}
		}
		if err := call.State().Set(created, text, results[0]); err != nil {
			return 0, err
		}
		return 1, call.SetResult(0, created)
	})
	if err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `local total = 0
		for round = 1, 20 do
			local made = make()
			for key, value in pairs(made) do total = total + #key + #value end
		end
		return total`, map[string]Value{"make": host})
	_, churnChunk := compileTestSource(test, state, `local kept = {}
		for index = 1, 200 do kept[index % 5 + 1] = {"garbage" .. index} end; return kept`)
	churn = churnChunk
	retainTestValue(test, state, churn)
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(20 * (24 + 5))}, err)
	verifyHeap(test, state)
}

func TestCollectAbandonsAnAutomaticCycle(test *testing.T) {
	state := newTestState(test)
	kept := newTestTable(test, state, 0)
	retainTestValue(test, state, kept)
	for index := int64(1); index <= 100; index++ {
		requireSet(test, state, kept, Integer(index), newTestTable(test, state, 0))
	}
	dropped := newTestTable(test, state, 0)
	for phase := 0; phase < 40; phase++ {
		state.collection.stress = true
		state.step()
		before := state.Objects().Tables
		stats := collectTestState(test, state)
		verifyHeap(test, state)
		if state.collection.phase != collectionPaused || state.thread.marking {
			test.Fatal("an explicit collection left a cycle in progress")
		}
		if phase == 0 && (stats.Released != 1 || state.validate(dropped) == nil) {
			test.Fatalf("released %d objects, want the one dropped table", stats.Released)
		}
		if phase != 0 && (stats.Released != 0 || state.Objects().Tables != before) {
			test.Fatalf("phase %d released %d live objects", phase, stats.Released)
		}
		for step := 0; step < phase; step++ {
			state.step()
		}
	}
}

// midMark starts a cycle and traverses everything reachable, leaving the marking phase open:
// every reachable object is now black, and an object created earlier but not reachable is white.
func midMark(state *State) {
	state.abandonCycle()
	state.beginCycle()
	state.collection.tracer.drain(1 << 30)
}

// finishCycle completes the cycle the way automatic collection would.
func finishCycle(state *State) {
	if state.collection.phase == collectionMarking {
		state.finishMarking(false)
	}
	for !state.sweepStep(1 << 30) {
	}
}

// each case stores a white object into a black one and then drops every other reference.
// without the write barrier at that store, the sweep would release an object still in use.
func TestWriteBarriersKeepStoredObjects(test *testing.T) {
	stores := map[string]func(test *testing.T, state *State, black, white Value){
		"host table value": func(test *testing.T, state *State, black, white Value) {
			requireSet(test, state, black, Integer(99), white)
		},
		"host table key": func(test *testing.T, state *State, black, white Value) {
			requireSet(test, state, black, white, Integer(1))
		},
		"host metatable": func(test *testing.T, state *State, black, white Value) {
			if err := state.SetMetatable(black, white); err != nil {
				test.Fatal(err)
			}
		},
		"array slot": func(test *testing.T, state *State, black, white Value) {
			callSource(test, state, `return function(black, white) local index = 1; black[index] = white end`,
				black, white)
		},
		"hash slot": func(test *testing.T, state *State, black, white Value) {
			callSource(test, state, `return function(black, white) black.added = white end`, black, white)
		},
		"present field of an object": func(test *testing.T, state *State, black, white Value) {
			callSource(test, state, `return function(black, white) black.present = white end`, black, white)
		},
		"field by a remembered slot": func(test *testing.T, state *State, black, white Value) {
			callSource(test, state, `return function(black, white)
				for round = 1, 2 do black.present = round == 2 and white or 0 end end`, black, white)
		},
		"new field of a table with room": func(test *testing.T, state *State, black, white Value) {
			callSource(test, state, `return function(black, white) black.plain.added = white end`, black, white)
		},
		"removed field stored again": func(test *testing.T, state *State, black, white Value) {
			callSource(test, state, `return function(black, white)
				black.plain.held = nil; black.plain.held = white end`, black, white)
		},
		"new key that is an object": func(test *testing.T, state *State, black, white Value) {
			callSource(test, state, `return function(black, white) black.plain[white] = true end`, black, white)
		},
		"table key": func(test *testing.T, state *State, black, white Value) {
			callSource(test, state, `return function(black, white) black[white] = true end`, black, white)
		},
		"closed upvalue": func(test *testing.T, state *State, black, white Value) {
			callSource(test, state, `return function(black, white) black.write(white) end`, black, white)
		},
	}
	for name, store := range stores {
		test.Run(name, func(test *testing.T) {
			state := newTestState(test)
			if err := state.SetAutomaticCollection(false); err != nil {
				test.Fatal(err)
			}
			created := callSource(test, state, `return function()
				local cell = 0
				return {0, present = 0, plain = {held = 0}, write = function(value) cell = value end,
					read = function() return cell end}
			end`)
			black := created[0]
			retainTestValue(test, state, black)
			if err := state.SetMetatable(black, newTestTable(test, state, 0)); err != nil {
				test.Fatal(err)
			}
			white := newTestTable(test, state, 0)
			midMark(state)
			if !state.thread.marking {
				test.Fatal("the cycle is not marking")
			}
			store(test, state, black, white)
			finishCycle(state)
			if err := state.validate(white); err != nil {
				test.Fatal("the stored object was released")
			}
			verifyHeap(test, state)
		})
	}
}

func callSource(test *testing.T, state *State, source string, arguments ...Value) []Value {
	test.Helper()
	_, chunk := compileTestSource(test, state, source)
	function := chunk
	if created, err := state.Call(chunk, nil, nil); err != nil || len(created) != 1 {
		test.Fatalf("factory: %v", err)
	} else {
		function = created[0]
	}
	values, err := state.Call(function, arguments, nil)
	if err != nil {
		test.Fatal(err)
	}
	return values
}

// a captured local is a stack slot until its scope ends. closing it copies the value into a cell
// whose closure may already be black, after which the stack slot is gone.
func TestClosingACaptureKeepsItsValue(test *testing.T) {
	state := newTestState(test)
	ballast := newTestTable(test, state, 0)
	retainTestValue(test, state, ballast)
	for index := int64(1); index <= 500; index++ {
		requireSet(test, state, ballast, Integer(index), newTestTable(test, state, 0))
	}
	white := newTestTable(test, state, 0)
	state.collection.stress = true
	state.abandonCycle()
	state.beginCycle()
	// the closure is created and traversed while its variable holds a number. the white table is
	// assigned afterwards, with no allocation between that and the return that closes the capture.
	values := callSource(test, state, `return function(white)
		local cell = 1
		local read = function() return cell end
		local first, second, third = {}, {}, {}
		cell = white
		return read
	end`, white)
	if !state.thread.marking {
		test.Fatal("marking ended before the capture closed")
	}
	retainTestValue(test, state, values[0])
	state.collection.stress = false
	finishCycle(state)
	if err := state.validate(white); err != nil {
		test.Fatal("the closed capture's value was released")
	}
	verifyHeap(test, state)
}

// the stack has no write barrier. an object that reaches it during marking is found only
// because the roots are marked again when marking finishes.
func TestObjectsOnTheStackSurviveTheEndOfMarking(test *testing.T) {
	state := newTestState(test)
	holder := newTestTable(test, state, 0)
	retainTestValue(test, state, holder)
	store := callSource(test, state, `return function() return function(holder, white)
		local first, second = {}, {}
		holder.kept = white
	end end`)[0]
	retainTestValue(test, state, store)
	white := newTestTable(test, state, 0)
	midMark(state)
	state.collection.stress = true
	// marking has nothing left to do, so the first allocation finishes it while white is only
	// an argument; white is stored into the holder once the sweep is under way.
	if _, err := state.Call(store, []Value{holder, white}, nil); err != nil {
		test.Fatal(err)
	}
	if state.collection.phase != collectionSweeping {
		test.Fatal("marking did not finish during the call")
	}
	state.collection.stress = false
	finishCycle(state)
	if err := state.validate(white); err != nil {
		test.Fatal("an object that was live on the stack was released")
	}
	verifyHeap(test, state)
}

func TestSweepDoesNotReleaseWhatIsFoundAgain(test *testing.T) {
	state := newTestState(test)
	if _, err := state.String("found again"); err != nil {
		test.Fatal(err)
	}
	program, err := NewProgram([]Routine{
		{Registers: 1, Instructions: []Instruction{EncodeIndexed(LoadFunction, 0, 1), Encode(Return, 0, 1, 0)}},
		{Registers: 1, Instructions: []Instruction{Encode(Return, 0, 0, 0)}},
	})
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.Load(program)
	if err != nil {
		test.Fatal(err)
	}
	function, err := loaded.Function(0)
	if err != nil {
		test.Fatal(err)
	}
	retainTestValue(test, state, function)
	// without the loaded program's roots, only the weak cache refers to the inner function.
	loaded.Close()
	midMark(state)
	state.finishMarking(false)
	// both the string and the cached inner function are garbage the sweep has not reached.
	text, err := state.String("found again")
	if err != nil {
		test.Fatal(err)
	}
	values, err := state.Call(function, nil, nil)
	if err != nil || len(values) != 1 {
		test.Fatalf("second call: %v", err)
	}
	finishCycle(state)
	if state.validate(text) != nil || state.validate(values[0]) != nil {
		test.Fatal("an object handed out during the sweep was released by it")
	}
}
