package lua

import (
	"errors"
	"testing"

	"magisterai/lua/internal/conformance"
)

func compileControlSource(test testing.TB, state *State, source string, bindings map[string]Value) Value {
	test.Helper()
	environment := newTestTable(test, state, 0)
	if err := state.OpenBase(environment); err != nil {
		test.Fatal(err)
	}
	for name, value := range bindings {
		key, err := state.String(name)
		if err != nil {
			test.Fatal(err)
		}
		requireSet(test, state, environment, key, value)
	}
	program, err := Compile("control.lua", source)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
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

var protectedCases = []sourceCase{
	{"success", `return pcall(function() return 1,nil,3 end)`, []Value{Boolean(true), Integer(1), Nil(), Integer(3)}},
	{"no results", `return pcall(function() end)`, []Value{Boolean(true)}},
	{"nil error", `local ok,reason=pcall(error,nil); return ok,reason=="<no error object>"`,
		[]Value{Boolean(false), Boolean(true)}},
	{"false error", `return pcall(error,false)`, []Value{Boolean(false), Boolean(false)}},
	{"number error", `return pcall(error,42)`, []Value{Boolean(false), Integer(42)}},
	{"table identity", `local value={}; local ok,reason=pcall(error,value); return ok,reason==value`,
		[]Value{Boolean(false), Boolean(true)}},
	{"nested protection", `return pcall(pcall,error,false)`, []Value{Boolean(true), Boolean(false), Boolean(false)}},
	{"invalid function", `local ok,reason=pcall(nil); return ok,#reason>0`, []Value{Boolean(false), Boolean(true)}},
	{"missing function", `local ok,reason=pcall(pcall); return ok,#reason>0`, []Value{Boolean(false), Boolean(true)}},
	{"runtime failure", `local ok,reason=pcall(function() return nil+1 end); return ok,#reason>0`,
		[]Value{Boolean(false), Boolean(true)}},
	{"closed capture", `local read; local function fail() local value=7
		read=function() return value end; error(false) end
		local ok,reason=pcall(fail); return ok,reason,read()`, []Value{Boolean(false), Boolean(false), Integer(7)}},
	{"tail unwind", `local function fail() return error(23) end; return pcall(fail)`,
		[]Value{Boolean(false), Integer(23)}},
	{"string level zero", `local ok,reason=pcall(error,"message",0); return ok,reason=="message"`,
		[]Value{Boolean(false), Boolean(true)}},
	{"error without arguments", `local ok,reason=pcall(error); return ok,reason=="<no error object>"`,
		[]Value{Boolean(false), Boolean(true)}},
	{"repeated recovery", `local count=0; while count<20 do
		local ok,reason=pcall(error,count); if ok or reason~=count then return -1 end
		count=count+1 end; return count`, []Value{Integer(20)}},
}

func TestProtectedCalls(test *testing.T) {
	for _, example := range protectedCases {
		test.Run(example.name, func(test *testing.T) {
			state := newTestState(test)
			function := compileControlSource(test, state, example.source, nil)
			values, err := state.Call(function, nil, nil)
			requireResults(test, values, example.expected, err)
		})
	}
}

func TestReferenceProtectedCalls(test *testing.T) {
	executable := conformance.ReferenceExecutable(test)
	for _, example := range protectedCases {
		test.Run(example.name, func(test *testing.T) {
			state := newTestState(test)
			function := compileControlSource(test, state, example.source, nil)
			values, err := state.Call(function, nil, nil)
			if err != nil {
				test.Fatal(err)
			}
			conformance.RequireReferenceOutput(test, executable, example.source, encodeResults(state, values))
		})
	}
}

func TestProtectedCallsUseExplicitFrames(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `local function nested(depth)
		if depth==0 then return 7 end; local ok,value=pcall(nested,depth-1)
		if ok then return value+1 end; return 0 end; return nested(150)`, nil)
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(157)}, err)
}

func TestProtectedOpenResults(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `local function pass(...) return ... end
		return pcall(pass,...)`, nil)
	arguments := make([]Value, 600)
	for index := range arguments {
		arguments[index] = Integer(int64(index))
	}
	values, err := state.Call(function, arguments, nil)
	if err != nil || len(values) != 601 || !values[0].Equal(Boolean(true)) {
		test.Fatalf("open results: %v", err)
	}
	for index, value := range arguments {
		if !values[index+1].Equal(value) {
			test.Fatal("open result lost")
		}
	}
}

func TestLuaErrorOwnsItsPayload(test *testing.T) {
	state := newTestState(test)
	var value Value
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		value = newTestTable(test, state, 0)
		failure := call.Raise(value)
		collectTestState(test, state)
		return 0, failure
	})
	if err != nil {
		test.Fatal(err)
	}
	_, err = state.Call(host, nil, nil)
	var failure *Error
	if !errors.As(err, &failure) {
		test.Fatalf("expected Error: %v", err)
	}
	collectTestState(test, state)
	payload, err := failure.Value()
	if err != nil || payload != value || state.validate(value) != nil {
		test.Fatal("error payload was not rooted")
	}
	failure.Close()
	collectTestState(test, state)
	if _, err := failure.Value(); !errors.Is(err, ErrReleasedRoot) {
		test.Fatal("released error retained its root")
	}
	if err := state.validate(value); !errors.Is(err, ErrInvalidValue) {
		test.Fatal("handled error retained its object")
	}
}

func TestProtectedFailedAssignments(test *testing.T) {
	for _, assignment := range failedAssignments {
		test.Run(assignment, func(test *testing.T) {
			state := newTestState(test)
			source := "local function create() " + assignmentFailureSource(assignment) +
				" end; local write,read=create(); local success=pcall(write); return success,read()"
			function := compileControlSource(test, state, source, nil)
			values, err := state.Call(function, nil, nil)
			requireResults(test, values, []Value{Boolean(false), Integer(23)}, err)
		})
	}
}

func FuzzProtectedExecution(fuzz *testing.F) {
	for _, examples := range [][]sourceCase{protectedCases, loopCases, metamethodCases} {
		for _, example := range examples {
			fuzz.Add(example.source)
		}
	}
	for _, sources := range conformanceSources {
		for _, source := range sources {
			fuzz.Add(source)
		}
	}
	fuzz.Fuzz(func(test *testing.T, source string) {
		if len(source) > 4096 {
			return
		}
		program, err := Compile("protected-fuzz.lua", source)
		if err != nil {
			return
		}
		state := newTestState(test)
		state.SetOutput(nil)
		if err := state.SetLimits(500, 16); err != nil {
			test.Fatal(err)
		}
		if err := state.SetMemoryLimit(1 << 20); err != nil {
			test.Fatal(err)
		}
		// a collector step at every allocation, starting from a phase the input chooses.
		state.collection.stress = true
		for range len(source) % 5 {
			state.step()
		}
		environment := newTestTable(test, state, 0)
		if err := state.OpenBase(environment); err != nil {
			test.Fatal(err)
		}
		loaded, err := state.LoadWithEnvironment(program, environment)
		if err != nil {
			test.Fatal(err)
		}
		defer loaded.Close()
		function, _ := loaded.Function(0)
		_, err = state.Call(function, nil, nil)
		var failure *Error
		if errors.As(err, &failure) {
			collectTestState(test, state)
			if value, err := failure.Value(); err != nil || state.validate(value) != nil {
				test.Fatal("invalid error payload")
			}
			failure.Close()
		}
		verifyHeap(test, state)
		collectTestState(test, state)
		verifyHeap(test, state)
		thread := &state.thread
		if len(thread.frames) != 0 || thread.stackTop != 0 || thread.executing || len(thread.closing) != 0 ||
			thread.hostDepth != 0 || len(thread.hostRoots) != 0 {
			test.Fatal("execution did not unwind")
		}
	})
}

// an error's text is read after the error is closed and its value collected, as a host that
// closes first and logs later does. the description is made late, but not that late.
func TestErrorTextOutlivesItsValue(test *testing.T) {
	for source, expected := range map[string]string{
		`error("made " .. "here")`:                 "control.lua:1:6: made here",
		`error("at level " .. 2, 2)`:               "control.lua:1:6: at level 2",
		`error("no position: " .. 1, 0)`:           "control.lua:1:6: no position: 1",
		`error(42)`:                                "control.lua:1:6: Lua error: 42",
		`error({})`:                                "control.lua:1:6: Lua error: non-string value",
		`local t = nil; return t.x`:                "control.lua:1:24: attempt to index a nil value (local 't')",
		`return select(2, pcall(error, "a" .. 1))`: "",
	} {
		state := newTestState(test)
		function := compileControlSource(test, state, source, nil)
		_, err := state.Call(function, nil, nil)
		if expected == "" {
			if err != nil {
				test.Fatalf("%s: %v", source, err)
			}
			continue
		}
		var failure *Error
		if !errors.As(err, &failure) {
			test.Fatalf("%s: expected Error: %v", source, err)
		}
		failure.Close()
		collectTestState(test, state)
		// reuse the freed string slots, so a late read of the value would find other text.
		filler := compileControlSource(test, state, `local t = {}
			for index = 1, 64 do t[index] = "filler " .. index end; return #t`, nil)
		if _, err := state.Call(filler, nil, nil); err != nil {
			test.Fatal(err)
		}
		if text := err.Error(); text != expected {
			test.Errorf("%s: error text %q, want %q", source, text, expected)
			continue
		}
		var located *SourceError
		if positioned := errors.As(err, &located); positioned != (expected[0] == 'c') {
			test.Fatalf("%s: position found %v", source, positioned)
		}
	}
}
