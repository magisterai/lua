package lua_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
)

// a handledScript runs scripts with functions through which a host function calls back into the
// script under a message handler, interrupts it, closes the state under it and takes notes.
type handledScript struct {
	state       *lua.State
	environment lua.Value
	notes       []string
	// interrupt cancels the context the script is running under.
	interrupt context.CancelCauseFunc
	finished  int
}

func newHandledScript(test *testing.T) *handledScript {
	test.Helper()
	script := &handledScript{state: lua.NewState(), interrupt: func(error) {}}
	if err := script.state.SetLimits(1<<40, 200); err != nil {
		test.Fatal(err)
	}
	host := lua.NewLibrary("host", func(state *lua.State, members lua.Value) error {
		return state.SetFunctions(members, map[string]lua.HostFunction{
			// handled(handler, function, ...) returns true and the results, or false and what
			// the handler made of the error.
			"handled": func(call lua.CallContext) (int, error) {
				arguments := make([]lua.Value, 0, call.ArgumentCount())
				for index := 2; index < call.ArgumentCount(); index++ {
					arguments = append(arguments, call.Argument(index))
				}
				results, err := call.CallHandled(call.Context(), call.Argument(0), call.Argument(1), arguments, nil)
				var failure *lua.Error
				if errors.As(err, &failure) {
					value, invalid := failure.Value()
					if invalid != nil {
						return 0, invalid
					}
					return call.Return(lua.Boolean(false), value)
				}
				if err != nil {
					return 0, err
				}
				return call.Return(append([]lua.Value{lua.Boolean(true)}, results...)...)
			},
			"note": func(call lua.CallContext) (int, error) {
				text, err := call.StringArgument(0)
				script.notes = append(script.notes, text)
				return 0, err
			},
			"interrupt": func(call lua.CallContext) (int, error) {
				script.interrupt(errors.New("interrupted!"))
				return 0, nil
			},
			"quit": func(call lua.CallContext) (int, error) {
				return 0, call.CloseState(func() { script.finished++ })
			},
		})
	})
	environment, err := script.state.NewEnvironment(lua.Base, lua.Coroutine, lua.Debug, library.String,
		library.Table, host)
	if err != nil {
		test.Fatal(err)
	}
	script.environment = environment
	return script
}

func (script *handledScript) texts(test *testing.T, values []lua.Value) []string {
	test.Helper()
	texts := make([]string, len(values))
	for index, value := range values {
		text, isText := script.state.ToText(value)
		switch {
		case isText:
			texts[index] = text
		case value.Kind() == lua.BooleanKind:
			texts[index] = map[bool]string{true: "true", false: "false"}[value.Truth()]
		default:
			texts[index] = value.TypeName()
		}
	}
	return texts
}

// a host function has a message handler for the call it makes, which is called where the error
// is raised and adds no function of its own to the stack.
func TestAHostCallGivesItsErrorsToAHandler(test *testing.T) {
	for _, each := range []struct{ name, source, expected string }{
		{"the handler's result is the error", `return host.handled(function(m) return "H:" .. m end, error, "x")`,
			"false|H:x"},
		{"results pass through", `return host.handled(error, function(...) return ... end, 1, "two")`, "true|1|two"},
		{"the stack is still there", `local function inner() error("deep", 0) end
			local ok, traced = host.handled(function(m) return debug.traceback(m, 2) end, function() inner() end)
			return ok, (traced:gsub("\n%s*", " | "))`,
			"false|deep | stack traceback: | [C]: in global 'error' | host.lua:1: in upvalue 'inner' | " +
				"host.lua:2: in function <host.lua:2> | [C]: in field 'handled' | host.lua:2: in main chunk"},
		{"a protected call in between has no handler", `local calls = 0
			local ok, value = host.handled(function(m) calls = calls + 1 return m end, function()
				return pcall(error, "caught")
			end)
			return ok, value, calls`, "true|false|0"},
		{"a function called from go is under it", `local calls = 0
			local ok, message = host.handled(function(m) calls = calls + 1 return m end, table.sort, {3, 2, 1},
				function() error("in sort", 0) end)
			return ok, message, calls`, "false|in sort|1"},
		{"an error with no value", `return host.handled(function(m) return type(m) end, error)`, "false|nil"},
		{"a handler that returns nothing", `return host.handled(function() end, error, "x")`,
			"false|<no error object>"},
		{"the nearer handler is the one called", `local outer, inner = 0, 0
			local ok, message = xpcall(function()
				host.handled(function(m) inner = inner + 1 return m end, error, "first")
				error("second", 0)
			end, function(m) outer = outer + 1 return m end)
			return ok, message, outer, inner`, "false|second|1|1"},
		{"a script's own handler is nearer still", `local host_calls = 0
			local ok, value, message = host.handled(function(m) host_calls = host_calls + 1 return m end, function()
				return xpcall(error, function(m) return "script: " .. m end, "x")
			end)
			return ok, value, message, host_calls`, "true|false|script: x|0"},
		{"a handler that fails is given its own error", `local calls = 0
			local ok, message = host.handled(function(m)
				calls = calls + 1
				if calls < 3 then error("again", 0) end
				return m .. " after " .. calls
			end, error, "x")
			return ok, message`, "false|again after 3"},
	} {
		test.Run(each.name, func(test *testing.T) {
			script := newHandledScript(test)
			defer script.state.Close()
			results, err := runHostSource(test, script.state, script.environment, each.source)
			if err != nil {
				test.Fatal(err)
			}
			if actual := strings.Join(script.texts(test, results), "|"); actual != each.expected {
				test.Fatalf("\nactual:   %s\nexpected: %s", actual, each.expected)
			}
		})
	}
	script := newHandledScript(test)
	defer script.state.Close()
	if _, err := runHostSource(test, script.state, script.environment, `host.handled(1, error)`); !errors.Is(err,
		lua.ErrFunctionExpected) {
		test.Fatalf("a handler that is not a function: %v", err)
	}
}

// a context marked as raising does not end the call: the script is given an error it can catch,
// once, and goes on.
func TestARaisingContextRaisesAnErrorTheScriptCatches(test *testing.T) {
	run := func(test *testing.T, mark func(context.Context) context.Context, source string) (*handledScript,
		[]lua.Value, error) {
		script := newHandledScript(test)
		test.Cleanup(func() { script.state.Close() })
		ctx, cancel := context.WithCancelCause(context.Background())
		test.Cleanup(func() { cancel(nil) })
		script.interrupt = cancel
		program, err := lua.Compile("host.lua", source)
		if err != nil {
			test.Fatal(err)
		}
		loaded, err := script.state.LoadWithEnvironment(program, script.environment)
		if err != nil {
			test.Fatal(err)
		}
		test.Cleanup(loaded.Close)
		chunk, _ := loaded.Function(0)
		results, err := script.state.CallWithContext(mark(ctx), chunk, nil, nil)
		return script, results, err
	}
	const caught = `local ok, message = pcall(function()
			host.interrupt()
			while true do end
		end)
		local count = 0
		for index = 1, 200000 do count = count + 1 end
		return ok, message, count`
	test.Run("caught", func(test *testing.T) {
		script, results, err := run(test, lua.Raising, caught)
		if err != nil {
			test.Fatal(err)
		}
		if actual := strings.Join(script.texts(test, results), "|"); actual != "false|host.lua:3: interrupted!|200000" {
			test.Fatal(actual)
		}
	})
	test.Run("not caught", func(test *testing.T) {
		_, _, err := run(test, lua.Raising, `host.interrupt() while true do end`)
		var failure *lua.Error
		if !errors.As(err, &failure) || !errors.Is(err, lua.ErrContextDone) || !errors.Is(err, context.Canceled) {
			test.Fatalf("the error of an interrupt nothing caught: %v", err)
		}
		defer failure.Close()
		if !strings.HasSuffix(err.Error(), "interrupted!") {
			test.Fatal(err)
		}
	})
	test.Run("a context made from it ends the call", func(test *testing.T) {
		derived := func(ctx context.Context) context.Context {
			return context.WithValue(lua.Raising(ctx), contextKey{}, "derived")
		}
		_, results, err := run(test, derived, caught)
		var failure *lua.Error
		if len(results) != 0 || errors.As(err, &failure) || !errors.Is(err, lua.ErrContextDone) {
			test.Fatalf("a context that is not marked: %v", err)
		}
	})
}

// a function closes the state from inside a call: the script stops, the variables the main
// thread holds are closed with no error, then every finalizer runs, and the host is told.
func TestAFunctionClosesTheState(test *testing.T) {
	const source = `local function closer(name)
			return setmetatable({}, {__close = function(_, problem) host.note("close " .. name .. " " .. tostring(problem)) end})
		end
		local function finalized(name)
			return setmetatable({}, {__gc = function() host.note("finalize " .. name) end})
		end
		local first, second = finalized("first"), finalized("second")
		local outer <close> = closer("outer")
		local routine = coroutine.wrap(function()
			local held <close> = closer("of a coroutine")
			coroutine.yield()
		end)
		routine()
		local function inner()
			local nearer <close> = closer("inner")
			pcall(function()
				local nearest <close> = closer("innermost")
				table.sort({3, 2, 1}, function() host.quit() end)
				host.note("not reached")
			end)
			host.note("not reached")
		end
		inner()
		host.note("not reached")`
	expected := []string{"close innermost nil", "close inner nil", "close outer nil", "finalize second", "finalize first"}
	script := newHandledScript(test)
	_, err := runHostSource(test, script.state, script.environment, source)
	if !errors.Is(err, lua.ErrClosedState) {
		test.Fatalf("the call that closed the state: %v", err)
	}
	if !slices.Equal(script.notes, expected) || script.finished != 1 {
		test.Fatalf("finished %d times after %q", script.finished, script.notes)
	}
	if _, err := script.state.Call(lua.Nil(), nil, nil); !errors.Is(err, lua.ErrClosedState) {
		test.Fatalf("a call in a state a function closed: %v", err)
	}

	test.Run("under a context", func(test *testing.T) {
		script := newHandledScript(test)
		program, _ := lua.Compile("host.lua", `local held <close> = setmetatable({}, {__close = function()
				host.note("closed") end})
			host.quit()`)
		loaded, err := script.state.LoadWithEnvironment(program, script.environment)
		if err != nil {
			test.Fatal(err)
		}
		chunk, _ := loaded.Function(0)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_, err = script.state.CallWithContext(ctx, chunk, nil, nil)
		if !errors.Is(err, lua.ErrClosedState) || !slices.Equal(script.notes, []string{"closed"}) || script.finished != 1 {
			test.Fatalf("finished %d times after %q: %v", script.finished, script.notes, err)
		}
	})
	const finalizers = `setmetatable({}, {__gc = function() host.note("last") end})
		setmetatable({}, {__gc = function()
			host.note("asks")
			host.quit()
			host.note("not reached")
		end})
		setmetatable({}, {__gc = function() host.note("first") end})`
	test.Run("from a finalizer while the host closes the state", func(test *testing.T) {
		script := newHandledScript(test)
		if _, err := runHostSource(test, script.state, script.environment, finalizers); err != nil {
			test.Fatal(err)
		}
		statistics, err := script.state.Close()
		if err != nil || len(statistics.Warnings) != 0 || script.finished != 1 ||
			!slices.Equal(script.notes, []string{"first", "asks", "last"}) {
			test.Fatalf("finished %d times after %q: %v %v", script.finished, script.notes, err, statistics.Warnings)
		}
	})
	test.Run("from a finalizer while the host collects", func(test *testing.T) {
		script := newHandledScript(test)
		if _, err := runHostSource(test, script.state, script.environment, finalizers); err != nil {
			test.Fatal(err)
		}
		if _, err := script.state.Collect(); err != nil {
			test.Fatal(err)
		}
		if script.finished != 1 || !slices.Equal(script.notes, []string{"first", "asks", "last"}) {
			test.Fatalf("finished %d times after %q", script.finished, script.notes)
		}
		if _, err := script.state.Collect(); !errors.Is(err, lua.ErrClosedState) {
			test.Fatalf("a collection in a state a finalizer closed: %v", err)
		}
	})
}
