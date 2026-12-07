package lua_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
)

func coroutineFunction(test *testing.T, state *lua.State, source string) lua.Value {
	test.Helper()
	environment, err := state.NewEnvironment(lua.Base, lua.Coroutine, lua.Debug, library.String)
	if err != nil {
		test.Fatal(err)
	}
	results, err := runHostSource(test, state, environment, source)
	if err != nil {
		test.Fatal(err)
	}
	return results[0]
}

// a host resumes a coroutine for each value it yields, passes values in, and sees it finish.
func TestAHostDrivesACoroutine(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	function := coroutineFunction(test, state, `return function(first, second)
		local total = first + second
		for step = 1, 3 do
			total = total + coroutine.yield(step, total)
		end
		return "done", total
	end`)
	coroutine, err := state.NewCoroutine(function)
	if err != nil {
		test.Fatal(err)
	}
	kept, _ := state.Retain(coroutine)
	defer kept.Close()
	if status, _ := state.CoroutineStatus(coroutine); status != "suspended" || coroutine.Kind() != lua.ThreadKind {
		test.Fatalf("a new coroutine is %s", status)
	}
	results, finished, err := state.Resume(coroutine, []lua.Value{lua.Integer(1), lua.Integer(2)}, nil)
	for step := int64(1); step <= 3; step++ {
		if err != nil || finished || len(results) != 2 || results[0] != lua.Integer(step) {
			test.Fatalf("step %d yielded %v, finished %v: %v", step, results, finished, err)
		}
		if _, err := state.Collect(); err != nil {
			test.Fatal(err)
		}
		results, finished, err = state.Resume(coroutine, []lua.Value{lua.Integer(10)}, results[:0])
	}
	if err != nil || !finished || len(results) != 2 || hostText(test, state, results[0]) != "done" ||
		results[1] != lua.Integer(33) {
		test.Fatalf("the coroutine returned %v, finished %v: %v", results, finished, err)
	}
	if status, _ := state.CoroutineStatus(coroutine); status != "dead" {
		test.Fatalf("a finished coroutine is %s", status)
	}
	if _, finished, err := state.Resume(coroutine, nil, nil); err == nil || !finished ||
		err.Error() != "cannot resume dead coroutine" {
		test.Fatalf("resuming a dead coroutine: %v", err)
	}
}

// a coroutine that fails is dead, its error is the host's to read and close, and its stack
// stays for a traceback until the coroutine is closed.
func TestACoroutinesErrorReachesTheHost(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	values := coroutineFunction(test, state, `closed = {}
		return function()
			local guard <close> = setmetatable({}, {__close = function(_, e) closed[#closed + 1] = tostring(e) end})
			local function inner() error("failed inside", 0) end
			inner()
		end`)
	coroutine, _ := state.NewCoroutine(values)
	kept, _ := state.Retain(coroutine)
	defer kept.Close()
	_, finished, err := state.Resume(coroutine, nil, nil)
	var failure *lua.Error
	if !errors.As(err, &failure) || !finished {
		test.Fatalf("a failing coroutine: finished %v, %v", finished, err)
	}
	value, _ := failure.Value()
	if hostText(test, state, value) != "failed inside" {
		test.Fatal("the error value is not what the coroutine raised")
	}
	failure.Close()
	environment, _ := state.NewEnvironment(lua.Debug)
	key, _ := state.String("co")
	if err := state.Set(environment, key, coroutine); err != nil {
		test.Fatal(err)
	}
	trace, err := runHostSource(test, state, environment, `return debug.traceback(co)`)
	if err != nil || !strings.Contains(hostText(test, state, trace[0]), "in local 'inner'") {
		test.Fatalf("the traceback of a failed coroutine: %v %v", trace, err)
	}
	err = state.CloseCoroutine(coroutine)
	if !errors.As(err, &failure) {
		test.Fatalf("closing a failed coroutine returned %v", err)
	}
	failure.Close()
	if err := state.CloseCoroutine(coroutine); err != nil {
		test.Fatalf("closing a closed coroutine: %v", err)
	}
}

func TestClosingASuspendedCoroutine(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	environment, _ := state.NewEnvironment(lua.Base, lua.Coroutine)
	made, err := runHostSource(test, state, environment, `log = {}
		return function()
			local first <close> = setmetatable({}, {__close = function() log[#log + 1] = "first" end})
			local second <close> = setmetatable({}, {__close = function() log[#log + 1] = "second" end})
			coroutine.yield("waiting")
			log[#log + 1] = "never"
		end, coroutine.create(function() return "made by the script" end)`)
	if err != nil {
		test.Fatal(err)
	}
	coroutine, _ := state.NewCoroutine(made[0])
	kept, _ := state.Retain(coroutine)
	defer kept.Close()
	scripted, _ := state.Retain(made[1])
	defer scripted.Close()
	if results, finished, err := state.Resume(coroutine, nil, nil); err != nil || finished ||
		hostText(test, state, results[0]) != "waiting" {
		test.Fatalf("the first resume: %v", err)
	}
	if err := state.CloseCoroutine(coroutine); err != nil {
		test.Fatal(err)
	}
	log, err := runHostSource(test, state, environment, `return log[1], log[2], log[3]`)
	if err != nil || hostText(test, state, log[0]) != "second" || hostText(test, state, log[1]) != "first" ||
		log[2] != lua.Nil() {
		test.Fatalf("variables closed in the wrong order, or the coroutine ran on: %v %v", log, err)
	}
	if status, _ := state.CoroutineStatus(coroutine); status != "dead" {
		test.Fatalf("a closed coroutine is %s", status)
	}
	// a coroutine a script made is the host's to resume as well.
	value, _ := scripted.Value()
	results, finished, err := state.Resume(value, nil, nil)
	if err != nil || !finished || hostText(test, state, results[0]) != "made by the script" {
		test.Fatalf("resuming a script's coroutine: %v %v", results, err)
	}
}

func TestCoroutinesAndTheLimitsOfTheHost(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	spinning := coroutineFunction(test, state, `return function() while true do end end`)
	if err := state.SetLimits(10_000, 100); err != nil {
		test.Fatal(err)
	}
	coroutine, _ := state.NewCoroutine(spinning)
	if _, finished, err := state.Resume(coroutine, nil, nil); !errors.Is(err, lua.ErrInstructionLimit) || !finished {
		test.Fatalf("a coroutine that never yields: finished %v, %v", finished, err)
	}
	if _, err := state.NewCoroutine(lua.Integer(1)); !errors.Is(err, lua.ErrFunctionExpected) {
		test.Fatalf("a coroutine of a number: %v", err)
	}
	if _, _, err := state.Resume(lua.Integer(1), nil, nil); !errors.Is(err, lua.ErrCoroutineExpected) {
		test.Fatalf("resuming a number: %v", err)
	}
	if _, err := state.CoroutineStatus(spinning); !errors.Is(err, lua.ErrCoroutineExpected) {
		test.Fatalf("the status of a function: %v", err)
	}
	inside, err := state.NewHostFunction(func(call lua.CallContext) (int, error) {
		_, _, err := call.State().Resume(call.Argument(0), nil, nil)
		return 1, call.SetResult(0, lua.Boolean(errors.Is(err, lua.ErrReentrantCall)))
	})
	if err != nil {
		test.Fatal(err)
	}
	other, _ := state.NewCoroutine(spinning)
	results, err := state.Call(inside, []lua.Value{other}, nil)
	if err != nil || !results[0].Truth() {
		test.Fatalf("a host function being called resumed a coroutine on its own: %v", err)
	}
}
