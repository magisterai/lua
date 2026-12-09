package lua

import (
	"errors"
	"testing"
)

func TestCoroutinesUnderCollection(test *testing.T) {
	sources := []string{
		// generators whose values exist only on a suspended stack between resumes.
		`local function items(n) return coroutine.wrap(function()
				for i = 1, n do local item = {i, "item" .. i}; coroutine.yield(item) end end) end
			local total, text = 0, ""
			for item in items(120) do local junk = {item}; total = total + item[1]; text = item[2] end
			return total, text`,
		// a closure outlives the coroutine whose local it captured.
		`local readers = {}
			for i = 1, 60 do
				local co = coroutine.create(function() local held = {i}; readers[i] = function() return held[1] end
					coroutine.yield(); return held end)
				coroutine.resume(co)
			end
			collectgarbage(); local total = 0
			for i = 1, 60 do total = total + readers[i]() end
			return total`,
		// a write through a shared variable reaches a coroutine that is suspended.
		`local setters, getters = {}, {}
			local cos = {}
			for i = 1, 40 do
				cos[i] = coroutine.create(function() local slot; setters[i] = function(v) slot = v end
					getters[i] = function() return slot end; coroutine.yield() end)
				coroutine.resume(cos[i])
			end
			for round = 1, 5 do for i = 1, 40 do setters[i]({round * i}) end end
			local total = 0; for i = 1, 40 do total = total + getters[i]()[1] end
			return total`,
		// yields from inside protected calls, metamethods and iterators.
		`local proxy = setmetatable({}, {__index = function(_, k) return coroutine.yield({k}) end})
			local co = coroutine.wrap(function()
				local out = {}
				for round = 1, 40 do
					local ok, value = pcall(function() return proxy["k" .. round] end)
					out[#out + 1] = tostring(ok) .. value
				end
				return table.concat(out, ",") end)
			local request = co()
			while type(request) == "table" do request = co(request[1]:upper()) end
			return #request, request:sub(1, 20)`,
		// coroutines that are abandoned mid-run, with variables still to be closed.
		`local closed = 0
			for i = 1, 200 do
				local co = coroutine.create(function()
					local guard <close> = setmetatable({}, {__close = function() closed = closed + 1 end})
					coroutine.yield({i}) end)
				coroutine.resume(co)
				if i % 2 == 0 then coroutine.close(co) end
			end
			collectgarbage(); return closed`,
		// suspended coroutines are the only holders of what is on their stacks, across full
		// collections, whether a table or only a wrapping function refers to them.
		`local cos = {}
			for i = 1, 50 do
				cos[i] = coroutine.wrap(function() local held = {i, "s" .. i}; coroutine.yield(); return held[1] .. held[2] end)
				cos[i]()
			end
			local kept = coroutine.create(function() local held = {7}; coroutine.yield(); return held[1] end)
			coroutine.resume(kept)
			collectgarbage(); collectgarbage()
			local junk = {}; for i = 1, 300 do junk[i] = {i, "j" .. i} end
			local total = 0; for i = 1, 50 do total = total + #cos[i]() end
			return total, select(2, coroutine.resume(kept))`,
		// errors inside coroutines, kept and closed later.
		`local messages = {}
			for i = 1, 50 do
				local co = coroutine.create(function() local t = {i}; error({code = t}) end)
				local ok, value = coroutine.resume(co); local junk = {}
				messages[#messages + 1] = value.code[1]
				local closedOk, again = coroutine.close(co)
				assert(not closedOk and again == value)
			end
			return #messages, messages[50]`,
	}
	for _, source := range sources {
		reference := newTestState(test)
		reference.SetAutomaticCollection(false)
		expected, err := reference.Call(librarySource(test, reference, source), nil, nil)
		if err != nil {
			test.Fatal(err)
		}
		state := newTestState(test)
		state.collection.stress = true
		values, err := state.Call(librarySource(test, state, source), nil, nil)
		if err != nil || len(values) != len(expected) {
			test.Fatalf("%d results: %v\n%s", len(values), err, source)
		}
		for index, value := range values {
			want, _ := reference.Text(expected[index])
			if text, _ := state.Text(value); value.Kind() == StringKind && text != want {
				test.Fatalf("result %d is %q, want %q", index, text, want)
			} else if value.Kind() != StringKind && value != expected[index] {
				test.Fatalf("result %d differs\n%s", index, source)
			}
		}
		verifyHeap(test, state)
		if state.current != &state.thread || len(state.thread.hostRoots) != 0 {
			test.Fatal("the call left a coroutine running or roots behind")
		}
	}
}

// every coroutine runs on the one budget of the call that resumed it.
func TestCoroutinesShareTheInstructionBudget(test *testing.T) {
	sources := map[string]string{
		"a loop inside": `coroutine.wrap(function() while true do end end)()`,
		"switching": `local co = coroutine.wrap(function() while true do
			coroutine.yield() end end); while true do co() end`,
		"work inside": `local co = coroutine.wrap(function() while true do for i = 1, 20000 do end; coroutine.yield() end end)
			for i = 1, 100 do co() end`,
		"nested":   `coroutine.wrap(function() coroutine.wrap(function() while true do end end)() end)()`,
		"creating": `while true do coroutine.wrap(function() end)() end`,
		"in a handler": `local co = coroutine.create(function()
			local x <close> = setmetatable({}, {__close = function() while true do end end}); coroutine.yield() end)
			coroutine.resume(co); coroutine.close(co)`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := newTestState(test)
			if err := state.SetLimits(200_000, 100); err != nil {
				test.Fatal(err)
			}
			function := librarySource(test, state, source)
			for range 2 {
				if _, err := state.Call(function, nil, nil); !errors.Is(err, ErrInstructionLimit) {
					test.Fatalf("error %v, want the instruction limit", err)
				}
				if state.current != &state.thread || len(state.thread.frames) != 0 || state.thread.hostDepth != 0 {
					test.Fatal("the interrupted call left state behind")
				}
			}
			collectTestState(test, state)
			verifyHeap(test, state)
		})
	}
}

func TestCoroutinesAreBoundedByMemory(test *testing.T) {
	state := limitedState(test, 1<<20)
	run := func(source string) error {
		_, err := state.Call(librarySource(test, state, source), nil, nil)
		return err
	}
	err := run(`local kept = {}
		for i = 1, 100000 do local co = coroutine.create(function() coroutine.yield() end)
			coroutine.resume(co); kept[i] = co end`)
	if !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for coroutines that are all kept", err)
	}
	collectTestState(test, state)
	// a coroutine that has finished holds no stack, however long it is kept.
	if err := run(`local kept = {}
		for i = 1, 2000 do local co = coroutine.create(function() local a, b, c = 1, 2, 3 end)
			coroutine.resume(co); kept[i] = co end`); err != nil {
		test.Fatalf("finished coroutines must cost little: %v", err)
	}
	collectTestState(test, state)
	var settled uint64
	abandon := librarySource(test, state, `for i = 1, 20000 do
		local co = coroutine.create(function(...) coroutine.yield(...) end); coroutine.resume(co, 1, 2, 3) end`)
	deep := librarySource(test, state,
		`local function deep(n) return 1 + deep(n + 1) end; return coroutine.wrap(deep)(1)`)
	for round := range 3 {
		if _, err := state.Call(abandon, nil, nil); err != nil {
			test.Fatalf("abandoned coroutines must be collected: %v", err)
		}
		collectTestState(test, state)
		used, _ := state.MemoryUsage()
		if round != 0 && used != settled {
			test.Fatalf("%d bytes charged after the coroutines were collected; %d the round before", used, settled)
		}
		settled = used
	}
	_, err = state.Call(deep, nil, nil)
	if !errors.Is(err, ErrMemoryLimit) && !errors.Is(err, ErrFrameLimit) {
		test.Fatalf("error %v, want a limit for unbounded recursion in a coroutine", err)
	}
	collectTestState(test, state)
	if used, _ := state.MemoryUsage(); used > settled+4096 {
		test.Fatalf("%d bytes charged after a coroutine ran into a limit; %d before", used, settled)
	}
}

// resuming nests a go call, so the depth of resumes is bounded, and reported as an error a
// program can catch.
func TestResumeDepthIsBounded(test *testing.T) {
	state := newTestState(test)
	if err := state.SetLimits(10_000_000, 100); err != nil {
		test.Fatal(err)
	}
	function := librarySource(test, state, `local depth = 0
		local function nest() depth = depth + 1; local ok, message = coroutine.resume(coroutine.create(nest))
			if not ok then error(message, 0) end end
		local ok, message = pcall(nest); return ok, message, depth`)
	values, err := state.Call(function, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	message, _ := state.Text(values[1])
	if values[0].Truth() || message != "C stack overflow" || values[2] != Integer(maximumResumeDepth+1) {
		test.Fatalf("got %v %q at depth %v", values[0].Truth(), message, values[2])
	}
}

func TestClosingAStateWithSuspendedCoroutines(test *testing.T) {
	state := NewState()
	environment, err := state.NewEnvironment(Base, Coroutine)
	if err != nil {
		test.Fatal(err)
	}
	program, err := Compile("suspended.lua", `kept = {}
		for i = 1, 50 do kept[i] = coroutine.create(function() local t = {i}; coroutine.yield(t) end)
			coroutine.resume(kept[i]) end
		return kept[1]`)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	function, _ := loaded.Function(0)
	values, err := state.Call(function, nil, nil)
	if err != nil || values[0].Kind() != ThreadKind {
		test.Fatalf("%v: %v", values, err)
	}
	loaded.Close()
	if _, err := state.Close(); err != nil {
		test.Fatal(err)
	}
	if used, _ := state.MemoryUsage(); used != 0 {
		test.Fatalf("%d bytes charged after the state closed", used)
	}
}

// these drive the collector one step at a time and move a value between two holders at every
// point of a cycle. the value is created before the cycle, so nothing but a barrier or a second
// look at a stack keeps it once the holder it moves to has been traversed.
func TestCoroutineWritesDuringMarking(test *testing.T) {
	// the value starts in the last table the cycle reaches: marking takes the most recently
	// found table first, and this one is found first of twenty thousand. no local refers to it,
	// and what it moves to is declared after the heap, so that it is traversed before it.
	prelude := `local function heap() local big = {}; for i = 1, 20000 do big[i] = {i} end
			big[1].x = {"moved"}; return big end
		local function finish() while not collectgarbage("step") do end
			local junk = {}; for i = 1, 400 do junk[i] = {i, "junk"} end; return junk end
		`
	sources := map[string]string{
		// a table written from a coroutine that existed when the cycle began. the write is to
		// an element by a computed index, the path that asks the running thread whether to mark.
		"a thread that existed": `local function trial(steps)
				collectgarbage(); collectgarbage("stop")
				local big = heap(); local holder = {false}
				local function move() local k = 1; holder[k], big[1].x = big[1].x, nil end
				local co = coroutine.wrap(function() coroutine.yield(); move(); coroutine.yield() end)
				co(); collectgarbage("step")
				for _ = 1, steps do collectgarbage("step") end
				co(); finish()
				return holder[1][1] == "moved" and #big == 20000
			end
			for steps = 0, 30 do assert(trial(steps), steps) end`,
		// a table written from a coroutine created while the cycle was under way.
		"a thread born marking": `local function trial(steps)
				collectgarbage(); collectgarbage("stop")
				local big = heap(); local holder = {false}
				collectgarbage("step")
				for _ = 1, steps do collectgarbage("step") end
				coroutine.wrap(function() local k = 1; holder[k], big[1].x = big[1].x, nil end)()
				finish()
				return holder[1][1] == "moved" and #big == 20000
			end
			for steps = 0, 30 do assert(trial(steps), steps) end`,
		// a value taken onto the stack of a coroutine the cycle has already traversed.
		"a stack traversed early": `local function trial(steps)
				collectgarbage(); collectgarbage("stop")
				local big = heap()
				local co = coroutine.wrap(function() coroutine.yield()
					local mine = big[1].x; big[1].x = nil; coroutine.yield(); return mine[1] end)
				co(); collectgarbage("step")
				for _ = 1, steps do collectgarbage("step") end
				co(); finish()
				return co() == "moved" and #big == 20000
			end
			for steps = 0, 30 do assert(trial(steps), steps) end`,
		// a variable of a coroutine nothing refers to any more, written through a closure.
		"a variable of a lost thread": `local function trial(steps)
				collectgarbage(); collectgarbage("stop")
				local big = heap()
				local set, get
				do
					local co = coroutine.create(function() local slot
						set, get = function(v) slot = v end, function() return slot end; coroutine.yield() end)
					coroutine.resume(co)
				end
				collectgarbage("step")
				for _ = 1, steps do collectgarbage("step") end
				set(big[1].x); big[1].x = nil; finish()
				return get()[1] == "moved" and #big == 20000
			end
			for steps = 0, 30 do assert(trial(steps), steps) end`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := newTestState(test)
			if err := state.SetLimits(1<<40, 100); err != nil {
				test.Fatal(err)
			}
			if _, err := state.Call(librarySource(test, state, prelude+source), nil, nil); err != nil {
				test.Fatal(err)
			}
			verifyHeap(test, state)
		})
	}
}

// compileCoroutineSource is compileControlSource for a program that uses the coroutine library.
func compileCoroutineSource(test testing.TB, state *State, source string) Value {
	test.Helper()
	program, err := Compile("coroutines.lua", source)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, newTestEnvironment(test, state, Base, Coroutine))
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(loaded.Close)
	function, err := loaded.Function(0)
	if err != nil {
		test.Fatal(err)
	}
	return function
}

// what coroutine.wrap charges for comes back when its function and its coroutine are collected.
func TestWrappedCoroutinesGiveTheirChargeBack(test *testing.T) {
	state := newTestState(test)
	function := compileCoroutineSource(test, state, `for index = 1, 500 do
			local ended = coroutine.wrap(function(a) return a end)
			ended(index)
			local unrun = coroutine.wrap(function(a) return a end)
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
