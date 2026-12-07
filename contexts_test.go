package lua_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
)

// a watchedScript is a script and the functions through which these tests end it and see what
// it did. stop ends the context of the outermost call, from inside the script, so that nothing
// here depends on how long anything takes.
type watchedScript struct {
	state *lua.State
	chunk lua.Value
	stop  context.CancelFunc
	notes []string
	// inner ends the context of the call limited is making.
	inner context.CancelFunc
}

type contextKey struct{}

func newWatchedScript(test *testing.T, source string) (*watchedScript, context.Context) {
	test.Helper()
	state := lua.NewState()
	test.Cleanup(func() { state.Close() })
	if err := state.SetLimits(1<<60, 200); err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), contextKey{}, "outer"))
	test.Cleanup(cancel)
	script := &watchedScript{state: state, stop: cancel}
	// limited calls a function under a context of its own, and reports whether that context
	// ended the call. raising gives the error back to the script instead.
	nested := func(call lua.CallContext) ([]lua.Value, error) {
		ctx, cancel := context.WithCancel(context.WithValue(call.Context(), contextKey{}, "inner"))
		defer cancel()
		outer := script.inner
		script.inner = cancel
		defer func() { script.inner = outer }()
		return call.CallWithContext(ctx, call.Argument(0), nil, nil)
	}
	host := lua.NewLibrary("", func(state *lua.State, members lua.Value) error {
		return state.SetFunctions(members, map[string]lua.HostFunction{
			"stop":      func(call lua.CallContext) (int, error) { script.stop(); return 0, nil },
			"stopInner": func(call lua.CallContext) (int, error) { script.inner(); return 0, nil },
			"note": func(call lua.CallContext) (int, error) {
				text, err := call.StringArgument(0)
				script.notes = append(script.notes, text)
				return 0, err
			},
			"budget": func(call lua.CallContext) (int, error) {
				return call.Return(lua.Integer(int64(call.Budget())))
			},
			"named": func(call lua.CallContext) (int, error) {
				name, _ := call.Context().Value(contextKey{}).(string)
				return call.ReturnString(name)
			},
			"work": func(call lua.CallContext) (int, error) {
				for {
					if err := call.Spend(100); err != nil {
						return 0, err
					}
				}
			},
			"limited": func(call lua.CallContext) (int, error) {
				results, err := nested(call)
				if errors.Is(err, lua.ErrContextDone) {
					return call.Return(lua.Boolean(false))
				}
				if err != nil {
					return 0, err
				}
				return call.Return(append([]lua.Value{lua.Boolean(true)}, results...)...)
			},
			"raising": func(call lua.CallContext) (int, error) {
				_, err := nested(call)
				return 0, err
			},
		})
	})
	environment, err := state.NewEnvironment(lua.Base, lua.Coroutine, lua.Debug, library.String, host)
	if err != nil {
		test.Fatal(err)
	}
	program, err := lua.Compile("watched.lua", source)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(loaded.Close)
	if script.chunk, err = loaded.Function(0); err != nil {
		test.Fatal(err)
	}
	return script, ctx
}

func (script *watchedScript) run(ctx context.Context) ([]lua.Value, error) {
	return script.state.CallWithContext(ctx, script.chunk, nil, nil)
}

func TestADeadlineEndsACall(test *testing.T) {
	script, parent := newWatchedScript(test, "local count = 0\nwhile true do count = count + 1 end")
	ctx, cancel := context.WithTimeout(parent, 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := script.run(ctx)
	if !errors.Is(err, lua.ErrContextDone) || !errors.Is(err, context.DeadlineExceeded) {
		test.Fatalf("a call that outlived its deadline: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		test.Fatalf("the call ended %v after a deadline of 20ms", elapsed)
	}
	if text := err.Error(); !strings.HasPrefix(text, "watched.lua:2:") ||
		!strings.HasSuffix(text, ": context deadline exceeded") {
		test.Fatalf("the error reads %q", text)
	}
	// the state is as usable as after any other error, and a context that is done runs nothing.
	if _, err := script.run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		test.Fatalf("a call whose deadline had passed: %v", err)
	}
	other, _ := newWatchedScript(test, "return 1 + 1")
	if results, err := other.run(parent); err != nil || results[0] != lua.Integer(2) {
		test.Fatalf("a call under a context that is not done: %v, %v", results, err)
	}
	if results, err := other.run(nil); err != nil || results[0] != lua.Integer(2) {
		test.Fatalf("a call under no context: %v, %v", results, err)
	}
}

func TestACallIsCancelledFromAnotherGoroutine(test *testing.T) {
	script, parent := newWatchedScript(test, "stop() while true do end")
	cause := errors.New("the user closed the window")
	ctx, cancel := context.WithCancelCause(parent)
	started := make(chan struct{})
	// the script says when it is running, and it is another goroutine that ends it.
	script.stop = func() { close(started) }
	go func() {
		<-started
		cancel(cause)
	}()
	_, err := script.run(ctx)
	if !errors.Is(err, lua.ErrContextDone) || !errors.Is(err, context.Canceled) || !errors.Is(err, cause) {
		test.Fatalf("a cancelled call: %v", err)
	}
	if !strings.HasSuffix(err.Error(), cause.Error()) {
		test.Fatalf("the error does not give the cause: %v", err)
	}
}

func TestNothingInAScriptOutlivesItsContext(test *testing.T) {
	for name, source := range map[string]string{
		"a protected call": `while true do pcall(function() stop() while true do end end) note("caught") end`,
		"a variable to close": `do
				local guard <close> = setmetatable({}, {__close = function() note("closed") end})
				stop()
				while true do end
			end`,
		"a function that charges for its work": `stop() work() note("returned")`,
		"a pattern that takes forever": `stop()
			note(tostring(string.find(string.rep("a", 60), string.rep("a*", 60) .. "b")))`,
		// each match is short, and the charge it ends with is one nothing looks at.
		"a charge nothing looks at": `local subject = string.rep("a", 30)
			stop()
			while true do string.find(subject, "(a*)*b") end`,
		"a coroutine":          `coroutine.wrap(function() stop() while true do end end)() note("resumed")`,
		"a hook that counts":   `debug.sethook(function() end, "", 1000000000) stop() while true do end`,
		"a hook at every line": `debug.sethook(function() end, "l") stop() while true do end`,
		"a hook function": `debug.sethook(function() stop() while true do end end, "l")
			local x = 1
			note("on")`,
		"a call that swallows it":  `limited(function() stop() while true do end end) note("after")`,
		"a call that passes it on": `pcall(raising, function() stop() while true do end end) note("after")`,
		"a message handler":        `xpcall(error, function() stop() while true do end end) note("handled")`,
		"a metamethod": `local t = setmetatable({}, {__index = function() stop() while true do end end})
			note(t.x)`,
		"a context that ends first": `limited(function() stopInner() stop() while true do end end) note("after")`,
	} {
		script, ctx := newWatchedScript(test, source)
		_, err := script.run(ctx)
		if !errors.Is(err, lua.ErrContextDone) || !errors.Is(err, context.Canceled) || len(script.notes) != 0 {
			test.Errorf("%s: %v, having noted %q", name, err, script.notes)
		}
	}
}

// a host function gives part of a script a context of its own. when that context is done the
// part ends and the rest goes on, and the error is an ordinary one if the function returns it.
func TestAHostFunctionLimitsPartOfAScript(test *testing.T) {
	script, ctx := newWatchedScript(test, `
		local spinning = limited(function() stopInner() while true do end end)
		local returning, value = limited(function() return "done" end)
		local resuming = limited(function()
			coroutine.wrap(function() stopInner() while true do end end)()
		end)
		local nested = limited(function()
			return limited(function() stopInner() while true do end end), named()
		end)
		local caught, message = pcall(raising, function() stopInner() work() end)
		local before = limited(function() stopInner() end)
		return spinning, returning, value, resuming, nested, caught, message, before, named(),
			limited(function() return named() end), select(2, limited(function() return named() end))`)
	results, err := script.run(ctx)
	if err != nil {
		test.Fatal(err)
	}
	for index, expected := range map[int]lua.Value{0: lua.Boolean(false), 1: lua.Boolean(true),
		3: lua.Boolean(false), 4: lua.Boolean(true), 5: lua.Boolean(false), 7: lua.Boolean(true),
		9: lua.Boolean(true)} {
		if results[index] != expected {
			test.Errorf("result %d is %v, expected %v", index, results[index], expected)
		}
	}
	for index, expected := range map[int]string{2: "done", 8: "outer", 10: "inner"} {
		if text := hostText(test, script.state, results[index]); text != expected {
			test.Errorf("result %d is %q, expected %q", index, text, expected)
		}
	}
	if text := hostText(test, script.state, results[6]); !strings.HasSuffix(text, "context canceled") {
		test.Errorf("the error a script caught reads %q", text)
	}
}

// the instructions a call may run, and the events a hook is given, are the same watched or not.
func TestAContextChangesNothingElse(test *testing.T) {
	source := `local count, before = 0, budget()
		debug.sethook(function() count = count + 1 end, "", 30000)
		for index = 1, 200000 do end
		debug.sethook()
		local spent = before - budget()
		local lines = 0
		debug.sethook(function() lines = lines + 1 end, "l")
		for index = 1, 100 do
			lines = lines + 0
		end
		debug.sethook()
		return count, spent, lines`
	plain, _ := newWatchedScript(test, source)
	expected, err := plain.state.Call(plain.chunk, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	watched, ctx := newWatchedScript(test, source)
	results, err := watched.run(ctx)
	if err != nil {
		test.Fatal(err)
	}
	for index := range expected {
		if results[index] != expected[index] {
			test.Errorf("result %d is %v watched and %v not", index, results[index], expected[index])
		}
	}
	if expected[0] != lua.Integer(6) {
		test.Errorf("a hook that counts was called %v times", expected[0])
	}
	// the limit holds under a context, and after a context has ended part of the script.
	for _, source := range []string{
		"while true do end",
		"limited(function() stopInner() while true do end end) while true do end",
		"limited(function() while true do end end) note('after')",
	} {
		spinning, ctx := newWatchedScript(test, source)
		if err := spinning.state.SetLimits(100_000, 200); err != nil {
			test.Fatal(err)
		}
		_, err := spinning.run(ctx)
		if !errors.Is(err, lua.ErrInstructionLimit) || errors.Is(err, lua.ErrContextDone) || len(spinning.notes) != 0 {
			test.Errorf("a watched call that ran out of instructions in %q: %v", source, err)
		}
	}
}

func TestAResumeEndsWithItsContext(test *testing.T) {
	script, ctx := newWatchedScript(test, `return function(first)
			local second = coroutine.yield(first + 1)
			stop()
			while true do end
		end`)
	results, err := script.run(ctx)
	if err != nil {
		test.Fatal(err)
	}
	state := script.state
	coroutine, err := state.NewCoroutine(results[0])
	if err != nil {
		test.Fatal(err)
	}
	kept, _ := state.Retain(coroutine)
	defer kept.Close()
	yielded, finished, err := state.ResumeWithContext(ctx, coroutine, []lua.Value{lua.Integer(1)}, nil)
	if err != nil || finished || yielded[0] != lua.Integer(2) {
		test.Fatalf("a coroutine that yields under a context: %v, finished %v, %v", yielded, finished, err)
	}
	_, finished, err = state.ResumeWithContext(ctx, coroutine, nil, nil)
	if !errors.Is(err, lua.ErrContextDone) || !finished {
		test.Fatalf("a coroutine that outlived its context: finished %v, %v", finished, err)
	}
	if status, _ := state.CoroutineStatus(coroutine); status != "dead" {
		test.Fatalf("a coroutine its context ended is %s", status)
	}
	if _, _, err := state.ResumeWithContext(ctx, coroutine, nil, nil); !errors.Is(err, context.Canceled) {
		test.Fatalf("a resume under a context that is done: %v", err)
	}
}
