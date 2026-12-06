package lua

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

func runDebugSource(test *testing.T, state *State, name, source string, bindings map[string]Value) ([]Value, error) {
	test.Helper()
	environment := fullEnvironment(test, state)
	for global, value := range bindings {
		key, _ := state.String(global)
		requireSet(test, state, environment, key, value)
	}
	program, err := Compile(name, source)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(loaded.Close)
	function, _ := loaded.Function(0)
	return state.Call(function, nil, nil)
}

// a traceback is the reference's, line for line, except that nothing stands for the host: the
// reference ends every traceback with the C function that started the script. like the
// reference's, it shows ten levels and the last eleven, and counts one fewer than it leaves out.
func TestTracebackForm(test *testing.T) {
	state := newTestState(test)
	values, err := runDebugSource(test, state, "trace.lua", `local function fail() error("deep") end
local function recurse(n) if n == 0 then fail() end recurse(n - 1) end
local t = {}
function t.method(self) return debug.traceback("in a method") end
local shallow = t:method()
local ok, deep = xpcall(function() recurse(30) end, debug.traceback)
return shallow, deep`, nil)
	if err != nil {
		test.Fatal(err)
	}
	requireText(test, state, values[0], "in a method\nstack traceback:\n"+
		"\ttrace.lua:4: in method 'method'\n\ttrace.lua:5: in main chunk")
	expected := "trace.lua:1: deep\nstack traceback:\n\t[C]: in global 'error'\n\ttrace.lua:1: in upvalue 'fail'\n" +
		strings.Repeat("\ttrace.lua:2: in upvalue 'recurse'\n", 8) + "\t...\t(skipping 14 levels)\n" +
		strings.Repeat("\ttrace.lua:2: in upvalue 'recurse'\n", 8) +
		"\ttrace.lua:6: in function <trace.lua:6>\n\t[C]: in global 'xpcall'\n\ttrace.lua:6: in main chunk"
	requireText(test, state, values[1], expected)
}

func TestFunctionSources(test *testing.T) {
	state := newTestState(test)
	values, err := runDebugSource(test, state, "sources.lua", `local here = debug.getinfo(1, "S")
		local named = debug.getinfo(load("return 1", "=named"), "S")
		local file = debug.getinfo(load("return 1", "@dir/file.lua"), "S")
		local text = debug.getinfo(load("return 1 -- a chunk without a name"), "S")
		return here.source, here.short_src, named.source, named.short_src, file.source, file.short_src,
			text.source, text.short_src`, nil)
	if err != nil {
		test.Fatal(err)
	}
	for index, expected := range []string{
		"@sources.lua", "sources.lua", "=named", "named", "@dir/file.lua", "dir/file.lua",
		"return 1 -- a chunk without a name", `[string "return 1 -- a chunk without a name"]`,
	} {
		requireText(test, state, values[index], expected)
	}
}

// a finalizer's error is reported to the host, so the message handler of the script that happened
// to be running is not asked about it, and the finalizer is named as one.
func TestFinalizersAreApartFromMessageHandlers(test *testing.T) {
	state := newTestState(test)
	values, err := runDebugSource(test, state, "finalizers.lua", `local handled, named = 0
		local ok = xpcall(function()
			setmetatable({}, {__gc = function()
				local info = debug.getinfo(1, "n")
				named = info.namewhat .. ":" .. tostring(info.name)
				error("in a finalizer")
			end})
			collectgarbage()
			return true
		end, function(m) handled = handled + 1; return m end)
		return ok, handled, named`, nil)
	if err != nil {
		test.Fatal(err)
	}
	if !values[0].Truth() || values[1] != Integer(0) {
		test.Fatalf("a finalizer's error reached a message handler %v times", values[1])
	}
	requireText(test, state, values[2], "metamethod:__gc")
}

// a host function that calls lua gets the error after the message handler has seen it, with the
// frames of what it called still there, and returning the error does not run the handler again.
func TestMessageHandlerSeesThroughHostCalls(test *testing.T) {
	state := newTestState(test)
	swallowed := 0
	passing, err := state.NewHostFunction(func(call CallContext) (int, error) {
		_, err := call.Call(call.Argument(0), nil, nil)
		return 0, err
	})
	if err != nil {
		test.Fatal(err)
	}
	swallowing, err := state.NewHostFunction(func(call CallContext) (int, error) {
		_, err := call.Call(call.Argument(0), nil, nil)
		var failure *Error
		if errors.As(err, &failure) {
			failure.Close()
			swallowed++
			return 0, nil
		}
		return 0, err
	})
	if err != nil {
		test.Fatal(err)
	}
	values, err := runDebugSource(test, state, "host.lua", `local handled, depth = 0
		local function fail() error("below the host", 0) end
		local ok, message = xpcall(function() passing(fail) end, function(m)
			handled = handled + 1
			depth = debug.getinfo(2, "n").name .. " at line " .. debug.getinfo(3, "l").currentline
			return "seen: " .. m
		end)
		local kept = xpcall(function() swallowing(fail); return true end, function(m) handled = handled + 1 end)
		return ok, message, handled, depth, kept`, map[string]Value{"passing": passing, "swallowing": swallowing})
	if err != nil {
		test.Fatal(err)
	}
	if values[0].Truth() || values[2] != Integer(2) || !values[4].Truth() || swallowed != 1 {
		test.Fatalf("results %v, with %d errors swallowed", values, swallowed)
	}
	requireText(test, state, values[1], "seen: below the host")
	requireText(test, state, values[3], "error at line 2")
}

func TestUpvalueIdentitiesAreNotKept(test *testing.T) {
	var identities upvalueIdentities
	shared := new(upvalue)
	first := identities.of(shared)
	for range 1000 {
		identities.of(new(upvalue))
	}
	// a cell is gone when go's collector says so, and on a busy machine one collection is not
	// always enough: a cell made while a cycle was under way outlives that cycle.
	remembered := []int{len(identities.numbers)}
	for attempt := 0; attempt < 20 && remembered[len(remembered)-1] > 200; attempt++ {
		runtime.GC()
		identities.sweep()
		remembered = append(remembered, len(identities.numbers))
	}
	if left := remembered[len(remembered)-1]; left > 200 {
		test.Fatalf("%d identities are remembered for cells that are gone, after %d collections: %v", left,
			len(remembered)-1, remembered)
	}
	for range 100 {
		identities.of(new(upvalue))
	}
	if identities.of(shared) != first {
		test.Fatal("a cell that is still held changed its identity")
	}
	runtime.KeepAlive(shared)
}
