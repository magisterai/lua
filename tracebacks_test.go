package lua_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/magisterai/lua"
)

// tracedScript runs a chunk named host.lua with the base and coroutine libraries and the given
// host functions, and returns its error.
func tracedScript(test *testing.T, functions map[string]lua.HostFunction, source string) (*lua.State, error) {
	test.Helper()
	state := lua.NewState()
	test.Cleanup(func() { state.Close() })
	host := lua.NewLibrary("", func(state *lua.State, members lua.Value) error {
		return state.SetFunctions(members, functions)
	})
	environment, err := state.NewEnvironment(lua.Base, lua.Coroutine, host)
	if err != nil {
		test.Fatal(err)
	}
	_, err = runHostSource(test, state, environment, source)
	return state, err
}

func expectTraceback(test *testing.T, err error, lines ...string) {
	test.Helper()
	expected := "stack traceback:\n\t" + strings.Join(lines, "\n\t")
	if traceback := lua.Traceback(err); traceback != expected {
		test.Fatalf("the traceback of %v:\n%s\nexpected:\n%s", err, traceback, expected)
	}
}

func TestAnErrorThatReachesTheHostHasItsStack(test *testing.T) {
	_, err := tracedScript(test, nil, `local function check(value)
			if not value then error("bad value") end
		end
		local job = {}
		function job.run(value) check(value) return 1 end
		local function start(value) local result = job.run(value) return result end
		start(false)`)
	expectTraceback(test, err, "[C]: in global 'error'", "host.lua:2: in upvalue 'check'",
		"host.lua:5: in field 'run'", "host.lua:6: in local 'start'", "host.lua:7: in main chunk")
	var failure *lua.Error
	if !errors.As(err, &failure) || failure.Traceback() != lua.Traceback(err) {
		test.Fatalf("the error does not give its own traceback: %v", err)
	}

	// an operation that fails raises where it stands, with no function above it.
	_, err = tracedScript(test, nil, `local function read(record) return record.name end
		return (read(nil))`)
	expectTraceback(test, err, "host.lua:1: in local 'read'", "host.lua:2: in main chunk")

	// a tail call left no frame, and a function called by none of the script's code no name.
	_, err = tracedScript(test, nil, `local function fail() error("gone") end
		local function hand() return fail() end
		pcall(error)
		return select(2, pcall(pcall, error)), hand()`)
	expectTraceback(test, err, "[C]: in global 'error'", "host.lua:1: in function <host.lua:1>",
		"(...tail calls...)", "host.lua:4: in main chunk")
}

// a host function that runs part of a script is handed the stack the part failed with, its own
// callers included, and the error keeps that stack when the function returns it.
func TestATracebackIsTakenWhereTheErrorWasRaised(test *testing.T) {
	var inside []string
	functions := map[string]lua.HostFunction{
		"relay": func(call lua.CallContext) (int, error) {
			results, err := call.Call(call.Argument(0), nil, nil)
			if err != nil {
				inside = append(inside, lua.Traceback(err))
				return 0, err
			}
			return call.Return(results...)
		},
	}
	_, err := tracedScript(test, functions, `local function fail() error("inside") end
		local function part() fail() end
		relay(part)`)
	lines := []string{"[C]: in global 'error'", "host.lua:1: in upvalue 'fail'", "host.lua:2: in function <host.lua:2>",
		"[C]: in global 'relay'", "host.lua:3: in main chunk"}
	expectTraceback(test, err, lines...)
	if len(inside) != 1 || inside[0] != lua.Traceback(err) {
		test.Fatalf("the host function was handed %q", inside)
	}

	// under a protected call the error may never reach the host, and has no stack. raised
	// again, it has the stack of where that was done.
	inside = nil
	_, err = tracedScript(test, functions, `local function fail() error("inside", 0) end
		local caught, message = pcall(relay, fail)
		local function again() error(message, 0) end
		again()`)
	if len(inside) != 1 || inside[0] != "" {
		test.Fatalf("a host function under a protected call was handed %q", inside)
	}
	expectTraceback(test, err, "[C]: in global 'error'", "host.lua:3: in local 'again'", "host.lua:4: in main chunk")
}

// an error of a __close handler takes the place of the one being raised, and is traced from
// the handler: the calls that failed are still below it.
func TestAnErrorOfACloseHandlerIsTracedFromTheHandler(test *testing.T) {
	_, err := tracedScript(test, nil, `local function guarded()
			local resource <close> = setmetatable({}, {__close = function() error("closing") end})
			error("first")
		end
		guarded()`)
	if !strings.HasSuffix(err.Error(), "closing") {
		test.Fatal(err)
	}
	expectTraceback(test, err, "[C]: in global 'error'", "host.lua:2: in function <host.lua:2>",
		"[C]: in global 'error'", "host.lua:3: in local 'guarded'", "host.lua:5: in main chunk")
}

func TestADeepStackIsTracedAtBothEnds(test *testing.T) {
	_, err := tracedScript(test, nil, `local function descend(depth)
			if depth == 0 then error("bottom") end
			return 1 + descend(depth - 1)
		end
		descend(100)`)
	lines := strings.Split(lua.Traceback(err), "\n\t")
	if len(lines) != 23 || lines[1] != "[C]: in global 'error'" || lines[11] != "...\t(skipping 81 levels)" ||
		lines[21] != "host.lua:3: in local 'descend'" || lines[22] != "host.lua:5: in main chunk" {
		test.Fatalf("a deep stack:\n%s", strings.Join(lines, "\n\t"))
	}
	// a stack that overflows is traced as cheaply.
	_, err = tracedScript(test, nil, `local function descend() return 1 + descend() end descend()`)
	if !errors.Is(err, lua.ErrFrameLimit) || strings.Count(lua.Traceback(err), "\n") != 22 {
		test.Fatalf("a stack overflow: %v\n%s", err, lua.Traceback(err))
	}
}

// a call that is stopped by its limit or its context says where the script was, which is what
// a host that gave a script too little time wants to know. the error is what it was otherwise.
func TestACallThatIsStoppedSaysWhereItWas(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	if err := state.SetLimits(10_000, 200); err != nil {
		test.Fatal(err)
	}
	environment, err := state.NewEnvironment(lua.Base, lua.Coroutine)
	if err != nil {
		test.Fatal(err)
	}
	_, err = runHostSource(test, state, environment, `local function spin() while true do end end
		local function guarded() return pcall(spin) end
		guarded()`)
	// the position is the script's, and not that of what called into it from further out.
	var located *lua.SourceError
	if !errors.Is(err, lua.ErrInstructionLimit) || !errors.As(err, &located) || err != error(located) {
		test.Fatalf("a script that ran out of instructions: %#v", err)
	}
	if err.Error() != "host.lua:1:23: instruction limit exceeded" {
		test.Fatal(err)
	}
	expectTraceback(test, err, "host.lua:1: in function <host.lua:1>", "[C]: in global 'pcall'",
		"host.lua:2: in local 'guarded'", "host.lua:3: in main chunk")

	// the coroutine that was running is the stack that is given.
	_, err = runHostSource(test, state, environment, `local function spin() while true do end end
		local step = coroutine.wrap(function() spin() end)
		step()`)
	expectTraceback(test, err, "host.lua:1: in upvalue 'spin'", "host.lua:2: in function <host.lua:2>")
	if err.Error() != "host.lua:1:23: instruction limit exceeded" {
		test.Fatal(err)
	}

	if err := state.SetLimits(1<<40, 200); err != nil {
		test.Fatal(err)
	}
	if err := state.SetMemoryLimit(1 << 20); err != nil {
		test.Fatal(err)
	}
	_, err = runHostSource(test, state, environment, `local function hoard()
			local kept = {}
			while true do kept[#kept + 1] = {} end
		end
		hoard()`)
	if !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatal(err)
	}
	expectTraceback(test, err, "host.lua:3: in local 'hoard'", "host.lua:5: in main chunk")

	script, ctx := newWatchedScript(test, `local function wait() stop() while true do end end
		local function serve() wait() end
		serve()`)
	_, err = script.run(ctx)
	if !errors.Is(err, lua.ErrContextDone) {
		test.Fatal(err)
	}
	expectTraceback(test, err, "watched.lua:1: in upvalue 'wait'", "watched.lua:2: in local 'serve'",
		"watched.lua:3: in main chunk")

	// a host function that is stopped where it charges for its work is the top of the stack.
	script, ctx = newWatchedScript(test, `local function busy() stop() work() end
		busy()`)
	_, err = script.run(ctx)
	expectTraceback(test, err, "[C]: in global 'work'", "watched.lua:1: in local 'busy'", "watched.lua:2: in main chunk")
}

// a script that is stopped between two instructions is placed at the one it would have run, for
// every budget it can be given: stopped at the head of a loop, where the instruction before is
// not the one that ran last, it was placed on the line before the loop.
func TestAStoppedLoopIsPlacedInTheLoop(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	environment, err := state.NewEnvironment(lua.Base)
	if err != nil {
		test.Fatal(err)
	}
	for budget := uint64(1); budget <= 64; budget++ {
		if err := state.SetLimits(budget, 200); err != nil {
			test.Fatal(err)
		}
		_, err := runHostSource(test, state, environment, "local total = 0\nwhile true do\n\ttotal = total + 1\nend")
		var located *lua.SourceError
		if !errors.As(err, &located) || !errors.Is(err, lua.ErrInstructionLimit) {
			test.Fatalf("with %d instructions: %v", budget, err)
		}
		if line := located.Location.Line; line != 3 {
			test.Errorf("with %d instructions the script was placed on line %d: %v", budget, line, err)
		}
		if trace := lua.Traceback(err); trace != "stack traceback:\n\thost.lua:3: in main chunk" {
			test.Errorf("with %d instructions: %s", budget, trace)
		}
	}
}

// a part of a script that a host function stopped has the stack it was stopped at, and that
// stack is not the one a later stop is given.
func TestEachStopHasItsOwnStack(test *testing.T) {
	script, ctx := newWatchedScript(test, `local function tool() stopInner() while true do end end
		local finished = limited(tool)
		local function rest() stop() while true do end end
		rest()`)
	_, err := script.run(ctx)
	expectTraceback(test, err, "watched.lua:3: in local 'rest'", "watched.lua:4: in main chunk")

	script, ctx = newWatchedScript(test, `local function tool() stopInner() while true do end end
		local function use() raising(tool) end
		use()`)
	_, err = script.run(ctx)
	if !errors.Is(err, lua.ErrContextDone) {
		test.Fatal(err)
	}
	expectTraceback(test, err, "watched.lua:1: in function <watched.lua:1>", "[C]: in global 'raising'",
		"watched.lua:2: in local 'use'", "watched.lua:3: in main chunk")
}

// a coroutine the host resumes fails to the host, with the stack of the coroutine.
func TestACoroutineTheHostResumesIsTraced(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	function := coroutineFunction(test, state, `local function inner(wait)
			if wait then coroutine.yield() end
			error("failed inside")
		end
		return function(wait) inner(wait) end`)
	for _, wait := range []bool{false, true} {
		coroutine, err := state.NewCoroutine(function)
		if err != nil {
			test.Fatal(err)
		}
		kept, _ := state.Retain(coroutine)
		_, finished, err := state.Resume(coroutine, []lua.Value{lua.Boolean(wait)}, nil)
		if wait && err == nil && !finished {
			_, finished, err = state.Resume(coroutine, nil, nil)
		}
		if err == nil || !finished {
			test.Fatalf("a coroutine that fails: finished %v, %v", finished, err)
		}
		expectTraceback(test, err, "[C]: in global 'error'", "host.lua:3: in upvalue 'inner'",
			"host.lua:5: in function <host.lua:5>")
		kept.Close()
	}

	// one that is stopped says where it was, as a call does.
	if err := state.SetLimits(10_000, 200); err != nil {
		test.Fatal(err)
	}
	coroutine, err := state.NewCoroutine(coroutineFunction(test, state, `local function spin() while true do end end
		return function() spin() end`))
	if err != nil {
		test.Fatal(err)
	}
	kept, _ := state.Retain(coroutine)
	defer kept.Close()
	_, _, err = state.Resume(coroutine, nil, nil)
	if !errors.Is(err, lua.ErrInstructionLimit) {
		test.Fatal(err)
	}
	expectTraceback(test, err, "host.lua:1: in upvalue 'spin'", "host.lua:2: in function <host.lua:2>")
}

// a traceback is text about code, and can be read when the error and the state are closed.
func TestATracebackOutlivesItsState(test *testing.T) {
	state := lua.NewState()
	environment, err := state.NewEnvironment(lua.Base)
	if err != nil {
		test.Fatal(err)
	}
	_, err = runHostSource(test, state, environment, `local function fail() error({}) end fail()`)
	var failure *lua.Error
	if !errors.As(err, &failure) {
		test.Fatal(err)
	}
	failure.Close()
	state.Close()
	expectTraceback(test, err, "[C]: in global 'error'", "host.lua:1: in local 'fail'", "host.lua:1: in main chunk")
}

func TestAnErrorNoScriptRaisedHasNoTraceback(test *testing.T) {
	_, compileError := lua.Compile("host.lua", "return +")
	for _, err := range []error{nil, errors.New("plain"), compileError, lua.ErrInstructionLimit} {
		if traceback := lua.Traceback(err); traceback != "" {
			test.Errorf("the traceback of %v is %q", err, traceback)
		}
	}
}
