package lua

import (
	"errors"
	"testing"
)

// a hooked thread is handed its budget a slice at a time, and the limits still hold: the same
// instructions are charged, an endless loop ends, and a recursion overflows as it does unhooked.
func TestLimitsHoldUnderAHook(test *testing.T) {
	spent := func(source string) uint64 {
		state := newTestState(test)
		if err := state.SetLimits(1_000_000, 200); err != nil {
			test.Fatal(err)
		}
		if _, err := runDebugSource(test, state, "budget.lua", source, nil); err != nil {
			test.Fatal(err)
		}
		return state.thread.instructionLimit - state.thread.budget()
	}
	const body = `local total = 0; for i = 1, 500 do total = total + ("x"):rep(i):len() end`
	plain := spent(body + `; debug.sethook()`)
	counted := spent(`debug.sethook(function() end, "", 1000000); ` + body + `; debug.sethook()`)
	if counted < plain || counted > plain+20 {
		test.Fatalf("%d instructions charged under a hook that never fires, %d without one", counted, plain)
	}
	for name, source := range map[string]string{
		"a loop":      `debug.sethook(function() end, "l"); while true do end`,
		"a host call": `debug.sethook(function() end, "cr"); while true do ("x"):rep(1000) end`,
		"the hook":    "debug.sethook(function() while true do end end, 'l')\nlocal a = 1",
	} {
		state := newTestState(test)
		if err := state.SetLimits(200_000, 200); err != nil {
			test.Fatal(err)
		}
		if _, err := runDebugSource(test, state, "limit.lua", source, nil); !errors.Is(err, ErrInstructionLimit) {
			test.Fatalf("%s under a hook ended with %v", name, err)
		}
		// the hook stays with the thread, and the next call starts with a whole budget. a hook
		// that never returns stops that call too, before it can take the hook away.
		_, err := runDebugSource(test, state, "next.lua", `debug.sethook(); return 1`, nil)
		if endless := name == "the hook"; endless != errors.Is(err, ErrInstructionLimit) || !endless && err != nil {
			test.Fatalf("the call after %s: %v", name, err)
		}
	}
	state := newTestState(test)
	if err := state.SetLimits(50_000_000, 2_000); err != nil {
		test.Fatal(err)
	}
	values, err := runDebugSource(test, state, "overflow.lua", `debug.sethook(function() end, "cr")
		local function recurse(n) return 1 + recurse(n + 1) end
		local ok, message = pcall(recurse, 1)
		debug.sethook()
		return ok, message`, nil)
	if err != nil || values[0].Truth() {
		test.Fatalf("a recursion under a hook: %v %v", values, err)
	}
	requireText(test, state, values[1], "overflow.lua:2: stack overflow")
	limited := limitedState(test, 1<<20)
	_, err = runDebugSource(test, limited, "memory.lua", `debug.sethook(function() end, "l")
		local kept = {}
		for i = 1, 1e6 do kept[i] = {i} end`, nil)
	if !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("a hooked script that fills memory ended with %v", err)
	}
}

// the hook function is kept alive by the thread it is set on, in a table whose keys are weak,
// and coroutines keep their own.
func TestHooksUnderCollection(test *testing.T) {
	state := newTestState(test)
	state.collection.stress = true
	values, err := runDebugSource(test, state, "collected.lua", `local lines = 0
		debug.sethook(function(event, line) lines = lines + 1; local junk = {line} end, "l")
		collectgarbage()
		local co = coroutine.wrap(function()
			debug.sethook(function(event, line) lines = lines + 1; local junk = {line} end, "l")
			for i = 1, 3 do
				coroutine.yield(i)
			end
		end)
		local total = co() + co() + co()
		collectgarbage()
		debug.sethook()
		return total, lines > 10`, nil)
	requireResults(test, values, []Value{Integer(6), Boolean(true)}, err)
	verifyHeap(test, state)
}
