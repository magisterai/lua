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

// yieldingState is a state whose scripts have three host functions that yield: await yields its
// arguments, pause yields nothing, and ask yields a request that says how often it was called.
func yieldingState(test *testing.T) (*lua.State, lua.Value) {
	test.Helper()
	state := lua.NewState()
	test.Cleanup(func() { state.Close() })
	asked := int64(0)
	host := lua.NewLibrary("", func(state *lua.State, members lua.Value) error {
		return state.SetFunctions(members, map[string]lua.HostFunction{
			"await": func(call lua.CallContext) (int, error) {
				values := make([]lua.Value, call.ArgumentCount())
				for index := range values {
					values[index] = call.Argument(index)
				}
				return call.Yield(values...)
			},
			"pause": func(call lua.CallContext) (int, error) { return call.Yield() },
			"ask": func(call lua.CallContext) (int, error) {
				asked++
				text, err := call.State().String("request")
				if err != nil {
					return 0, err
				}
				return call.Yield(text, lua.Integer(asked), call.Argument(0), lua.Boolean(true), lua.Nil())
			},
			"yieldable": func(call lua.CallContext) (int, error) {
				return call.Return(lua.Boolean(call.Yieldable()))
			},
		})
	})
	environment, err := state.NewEnvironment(lua.Base, lua.Coroutine, lua.Debug, library.String, library.Table, host)
	if err != nil {
		test.Fatal(err)
	}
	return state, environment
}

func yieldingScript(test *testing.T, source string) string {
	test.Helper()
	state, environment := yieldingState(test)
	results, err := runHostSource(test, state, environment, source)
	if err != nil {
		test.Fatal(err)
	}
	texts := make([]string, len(results))
	for index, result := range results {
		texts[index] = hostText(test, state, result)
	}
	return strings.Join(texts, " | ")
}

// a host function yields as coroutine.yield does: its values go to the resume, and what the
// next resume passes are its results, to a script that called it as any function.
func TestAHostFunctionYieldsToAScript(test *testing.T) {
	for name, expected := range map[string]string{
		`local step = coroutine.wrap(function(first)
				local second, third = await(first, "more")
				return second + third
			end)
			local yielded = table.pack(step(1))
			return table.concat(yielded, ","), tostring(step(10, 20))`: "1,more | 30",
		`local co = coroutine.create(function() local got = table.pack(pause()) return got.n end)
			local yielded = table.pack(coroutine.resume(co))
			local status = coroutine.status(co)
			local count = select(2, coroutine.resume(co))
			return tostring(yielded.n), status, tostring(count), coroutine.status(co)`: "1 | suspended | 0 | dead",
		// more values out than came in, and fewer back.
		`local co = coroutine.wrap(function() return ask("x"), ask("y") end)
			local first = table.pack(co())
			local second = table.pack(co("one", "dropped"))
			return tostring(first.n), first[1] .. first[2] .. first[3], tostring(second[2]), tostring(second[5]),
				table.concat({co("two")}, ",")`: "5 | request1x | 2 | nil | one,two",
		// through a protected call, which is a frame and not a call from go.
		`local co = coroutine.wrap(function() return pcall(await, "in") end)
			return co(), table.concat({tostring(co("out", 2))}, ",")`: "in | true",
		// a loop of them, with locals alive across each.
		`local co = coroutine.wrap(function()
				local total = 0
				for index = 1, 100 do total = total + await(index) end
				return total
			end)
			local value = co()
			for index = 1, 100 do collectgarbage("step") value = co(value * 2) end
			return tostring(value)`: "10100",
		`local co = coroutine.wrap(function() return yieldable(), await(yieldable()) end)
			local inside = co()
			return tostring(yieldable()), tostring(inside),
				tostring(pcall(table.sort, {1, 2}, function() return yieldable() end))`: "false | true | true",
		// a traceback of a coroutine suspended in a host function names it.
		`local co = coroutine.create(function() local value = await(1) return value end)
			coroutine.resume(co)
			return (debug.traceback(co):gsub("%s+", " "))`: "stack traceback: [C]: in global 'await' " +
			"host.lua:1: in function <host.lua:1>",
	} {
		if actual := yieldingScript(test, name); actual != expected {
			test.Errorf("%s\nreturned %s\nexpected %s", name, actual, expected)
		}
	}
}

// a hook sees a host function that yields as it sees coroutine.yield, and a context given to
// each resume ends a coroutine that was suspended in one.
func TestAHostFunctionYieldsUnderAHookAndAContext(test *testing.T) {
	if actual, expected := yieldingScript(test, `local events = {}
		local co = coroutine.create(function() local value = await(1) return value end)
		debug.sethook(co, function(event) events[#events + 1] = event end, "cr")
		coroutine.resume(co)
		events[#events + 1] = "resumed"
		coroutine.resume(co, 2)
		return table.concat(events, " ")`), "call call resumed return return"; actual != expected {
		test.Fatalf("the events of a hook were %s, expected %s", actual, expected)
	}

	state, environment := yieldingState(test)
	if err := state.SetLimits(1<<60, 200); err != nil {
		test.Fatal(err)
	}
	results, err := runHostSource(test, state, environment, `return function() pause() while true do end end`)
	if err != nil {
		test.Fatal(err)
	}
	coroutine, err := state.NewCoroutine(results[0])
	if err != nil {
		test.Fatal(err)
	}
	kept, _ := state.Retain(coroutine)
	defer kept.Close()
	ctx, cancel := context.WithCancel(context.Background())
	if _, finished, err := state.ResumeWithContext(ctx, coroutine, nil, nil); err != nil || finished {
		test.Fatalf("finished %v, %v", finished, err)
	}
	cancel()
	second, cancelSecond := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancelSecond()
	_, finished, err := state.ResumeWithContext(second, coroutine, nil, nil)
	if !errors.Is(err, context.DeadlineExceeded) || !finished {
		test.Fatalf("a coroutine resumed under a deadline: finished %v, %v", finished, err)
	}
	if traceback := lua.Traceback(err); traceback != "stack traceback:\n\thost.lua:1: in function <host.lua:1>" {
		test.Fatal(traceback)
	}
}

// where a script cannot yield, a host function cannot either, and says so in the same words.
func TestAHostFunctionYieldsOnlyWhereAScriptCan(test *testing.T) {
	for source, expected := range map[string]string{
		`return select(2, pcall(await, 1))`: "attempt to yield from outside a coroutine",
		`local co = coroutine.wrap(function()
				return select(2, pcall(table.sort, {3, 1, 2}, function(a, b) await(a) return a < b end))
			end)
			return co()`: "attempt to yield across a C-call boundary",
		`local co = coroutine.wrap(function() return select(2, pcall(string.gsub, "a", "a", pause)) end)
			return co()`: "attempt to yield across a C-call boundary",
	} {
		if actual := yieldingScript(test, source); actual != expected {
			test.Errorf("%s\nreturned %s\nexpected %s", source, actual, expected)
		}
	}
}

// the host that resumes a coroutine is given what a host function yielded, and answers it: a
// function that waits for something the host fetches is written this way.
func TestAHostAnswersWhatAHostFunctionYields(test *testing.T) {
	state, environment := yieldingState(test)
	results, err := runHostSource(test, state, environment, `return function(name)
			local first = ask(name)
			local second = ask(first)
			return first .. second
		end`)
	if err != nil {
		test.Fatal(err)
	}
	coroutine, err := state.NewCoroutine(results[0])
	if err != nil {
		test.Fatal(err)
	}
	kept, _ := state.Retain(coroutine)
	defer kept.Close()
	name, _ := state.String("a")
	answers := []lua.Value{name}
	for round := int64(1); ; round++ {
		yielded, finished, err := state.Resume(coroutine, answers, nil)
		if err != nil {
			test.Fatal(err)
		}
		if finished {
			if round != 3 || hostText(test, state, yielded[0]) != "a1a11" {
				test.Fatalf("round %d finished with %v", round, yielded)
			}
			break
		}
		if len(yielded) != 5 || hostText(test, state, yielded[0]) != "request" || yielded[1] != lua.Integer(round) {
			test.Fatalf("round %d yielded %v", round, yielded)
		}
		// the answer is made of what the function was called with.
		answer, _ := state.String(hostText(test, state, yielded[2]) + "1")
		answers = []lua.Value{answer}
	}

	// a coroutine left suspended in a host function is closed like any other.
	waiting, err := state.NewCoroutine(results[0])
	if err != nil {
		test.Fatal(err)
	}
	keptWaiting, _ := state.Retain(waiting)
	defer keptWaiting.Close()
	if _, finished, err := state.Resume(waiting, []lua.Value{name}, nil); err != nil || finished {
		test.Fatalf("finished %v, %v", finished, err)
	}
	if status, _ := state.CoroutineStatus(waiting); status != "suspended" {
		test.Fatal(status)
	}
	if err := state.CloseCoroutine(waiting); err != nil {
		test.Fatal(err)
	}
	if status, _ := state.CoroutineStatus(waiting); status != "dead" {
		test.Fatal(status)
	}

	// called by the host with no coroutine, the function fails as it does for a script.
	await, _ := state.String("await")
	function, err := state.Get(environment, await)
	if err != nil {
		test.Fatal(err)
	}
	if _, err := state.Call(function, nil, nil); err == nil ||
		!strings.Contains(err.Error(), "attempt to yield from outside a coroutine") {
		test.Fatalf("a yield with nothing to yield to: %v", err)
	}
}
