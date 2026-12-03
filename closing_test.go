package lua

import (
	"errors"
	"testing"
)

const closerSource = `local log = ""
	local function closer(name)
		return setmetatable({}, {__close = function(self, err) log = log .. name .. ":" .. tostring(err) .. " " end})
	end
	`

func requireText(test *testing.T, state *State, value Value, expected string) {
	test.Helper()
	if text, err := state.Text(value); err != nil || text != expected {
		test.Fatalf("text %q (%v), want %q", text, err, expected)
	}
}

// an error that leaves the outermost call closes pending variables before the call returns.
func TestUncaughtErrorsCloseVariables(test *testing.T) {
	state := newTestState(test)
	environment := newTestTable(test, state, 0)
	if err := state.OpenBase(environment); err != nil {
		test.Fatal(err)
	}
	program, err := Compile("close.lua", `closed = ""
		local function mark(name)
			return setmetatable({}, {__close = function(_, err) closed = closed .. name .. "=" .. tostring(err) .. ";" end})
		end
		local function inner() local a <close> = mark("inner"); error("failed", 0) end
		local b <close> = mark("outer")
		inner()`)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	function, _ := loaded.Function(0)
	_, err = state.Call(function, nil, nil)
	var failure *LuaError
	if !errors.As(err, &failure) {
		test.Fatalf("error %v, want the raised failure", err)
	}
	failure.Close()
	key, _ := state.String("closed")
	closed, err := state.Get(environment, key)
	if err != nil {
		test.Fatal(err)
	}
	requireText(test, state, closed, "inner=failed;outer=failed;")
	if thread := &state.thread; len(thread.closing) != 0 || len(thread.frames) != 0 || len(thread.hostRoots) != 0 {
		test.Fatal("a failed call left closing state behind")
	}
}

// a host function that calls lua sees the error only after the variables below it are closed.
func TestHostReentryClosesVariables(test *testing.T) {
	state := newTestState(test)
	var observed string
	var logReader Value
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		_, err := call.Call(call.Argument(0), nil, nil)
		if err == nil {
			return 0, errors.New("the callee did not fail")
		}
		var failure *LuaError
		if errors.As(err, &failure) {
			failure.Close()
		}
		results, err := call.Call(logReader, nil, nil)
		if err != nil {
			return 0, err
		}
		observed, _ = call.State().Text(results[0])
		return 0, nil
	})
	if err != nil {
		test.Fatal(err)
	}
	setReader := mustHost(test, state, func(call CallContext) (int, error) {
		logReader = call.Argument(0)
		_, err := call.State().Retain(logReader)
		return 0, err
	})
	function := compileControlSource(test, state, closerSource+`setReader(function() return log end)
		reenter(function() local a <close> = closer("a"); local b <close> = closer("b"); error("x", 0) end)
		return log`, map[string]Value{"reenter": host, "setReader": setReader})
	values, err := state.Call(function, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	requireText(test, state, values[0], "b:x a:x ")
	if observed != "b:x a:x " {
		test.Fatalf("the host saw %q before its call returned", observed)
	}
}

func mustHost(test *testing.T, state *State, function HostFunction) Value {
	test.Helper()
	value, err := state.NewHostFunction(function)
	if err != nil {
		test.Fatal(err)
	}
	return value
}

// an interruption cannot run handlers: there is no budget left to run them with. the pending
// variables are dropped, and the state stays usable.
func TestInterruptionsSkipCloseHandlers(test *testing.T) {
	sources := map[string]string{
		"instruction limit in the body": `local a <close> = closer("a"); while true do end`,
		"instruction limit in a handler": `local spin = {__close = function() while true do end end}
			do local a <close> = setmetatable({}, spin) end`,
		"instruction limit while erroring": `local spin = {__close = function() while true do end end}
			local a <close> = setmetatable({}, spin); error("x")`,
		"frame limit": `local function deep(n) local a <close> = closer(n); return deep(n + 1) end
			deep(1)`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := newTestState(test)
			if err := state.SetLimits(20_000, 50); err != nil {
				test.Fatal(err)
			}
			function := compileControlSource(test, state, closerSource+source, nil)
			_, err := state.Call(function, nil, nil)
			if !errors.Is(err, ErrInstructionLimit) && !errors.Is(err, ErrFrameLimit) {
				test.Fatalf("error %v, want a limit", err)
			}
			if thread := &state.thread; len(thread.closing) != 0 || len(thread.frames) != 0 || thread.hostDepth != 0 {
				test.Fatal("an interrupted call left closing state behind")
			}
			values, err := state.Call(compileControlSource(test, state, closerSource+
				`do local a <close> = closer("again") end; return log`, nil), nil, nil)
			if err != nil {
				test.Fatal(err)
			}
			requireText(test, state, values[0], "again:nil ")
		})
	}
}

func TestClosingUnderCollection(test *testing.T) {
	sources := []string{
		closerSource + `for index = 1, 200 do
				local a <close> = closer("a" .. index)
				local garbage = {index, {index}}
				if index % 3 == 0 then goto continue end
				pcall(function() local b <close> = closer({index}); error({index}) end)
				::continue::
			end
			return #log`,
		closerSource + `local function iterate(limit)
				return function(_, c) if c < limit then return c + 1 end end, nil, 0, closer("i" .. limit)
			end
			local total = 0
			for round = 1, 60 do
				for index in iterate(round % 5) do total = total + index; local junk = {index} end
			end
			return total, #log`,
		`local total = 0
			for index = 1, 100 do
				local ok, message = pcall(function()
					local a <close> = setmetatable({}, {__close = function(_, e) error({e, index}) end})
					error({index})
				end)
				total = total + message[2] + message[1][1]
			end
			return total`,
	}
	for _, source := range sources {
		reference := newTestState(test)
		reference.SetAutomaticCollection(false)
		expected, err := runBaseSource(test, reference, source)
		if err != nil {
			test.Fatal(err)
		}
		state := newTestState(test)
		state.cycle.stress = true
		values, err := runBaseSource(test, state, source)
		requireResults(test, values, expected, err)
		verifyHeap(test, state)
		if len(state.thread.closing) != 0 {
			test.Fatal("variables stayed pending after the call")
		}
	}
}

// close handlers called while unwinding nest go calls, so their depth is bounded like host reentry.
func TestNestedClosingIsBounded(test *testing.T) {
	state := newTestState(test)
	if err := state.SetLimits(1<<30, 100_000); err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `local function nest(depth)
			local a <close> = setmetatable({}, {__close = function() nest(depth + 1) end})
			error("unwind", 0)
		end
		nest(1)`, nil)
	_, err := state.Call(function, nil, nil)
	if !errors.Is(err, ErrHostCallLimit) {
		test.Fatalf("error %v, want the nested call limit", err)
	}
	if thread := &state.thread; len(thread.closing) != 0 || thread.hostDepth != 0 || len(thread.frames) != 0 {
		test.Fatal("the bounded unwinding left state behind")
	}
}
