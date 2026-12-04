package lua

import (
	"errors"
	"testing"
)

// a host function called with a fixed argument count runs in its caller's registers. these
// cases cover what that must not disturb: the caller's locals, results longer than the
// arguments, reentry, errors, and a collection in the middle of the call.
func TestHostFunctionsRunInPlace(test *testing.T) {
	state := newTestState(test)
	bindings := map[string]Value{
		"spread": mustHost(test, state, func(call CallContext) (int, error) {
			for index := range 40 {
				if err := call.SetResult(index, Integer(int64(index+1))); err != nil {
					return 0, err
				}
			}
			return 40, nil
		}),
		"nothing": mustHost(test, state, func(CallContext) (int, error) { return 0, nil }),
		// echo returns its arguments, which are already where results go.
		"echo": mustHost(test, state, func(call CallContext) (int, error) {
			return call.ArgumentCount(), nil
		}),
		"reenter": mustHost(test, state, func(call CallContext) (int, error) {
			arguments := []Value{call.Argument(1), call.Argument(2)}
			results, err := call.Call(call.Argument(0), arguments, nil)
			if err != nil {
				return 0, err
			}
			for index, value := range results {
				if err := call.SetResult(index, value); err != nil {
					return 0, err
				}
			}
			return len(results), nil
		}),
		"fail": mustHost(test, state, func(CallContext) (int, error) { return 0, errors.New("host failure") }),
		"collect": mustHost(test, state, func(call CallContext) (int, error) {
			created, err := call.State().NewTable(0)
			if err != nil {
				return 0, err
			}
			if err := call.SetResult(3, created); err != nil {
				return 0, err
			}
			if _, err := call.State().Collect(); err != nil {
				return 0, err
			}
			if call.State().validate(created) != nil || call.State().validate(call.Argument(0)) != nil {
				return 0, errors.New("a collection released a value the running function holds")
			}
			for index := range 3 {
				if err := call.SetResult(index, call.Argument(0)); err != nil {
					return 0, err
				}
			}
			return 4, nil
		}),
	}
	sources := map[string]string{
		"locals survive": `local a, b, c = 1, 2, 3; local x = spread(); local y = echo(7, 8, 9)
			return a + b + c + x + y`,
		"more results than arguments": `local a, b, c, d = spread(1); return a + b + c + d`,
		"all results":                 `local t = {spread()}; return #t + t[40]`,
		"fewer results than wanted": `local a, b, c = nothing(1, 2, 3); local d, e = echo(5)
			return (a or 10) + (b or 20) + d + (e or 30)`,
		"nested in arguments": `return echo(echo(1, 2), spread(), echo(3)) + select("#", echo(1, 2, 3))`,
		"reentry": `local function add(x, y) local t = {x, y}; return t[1] + t[2], x end
			local total = 0
			for index = 1, 50 do local sum, first = reenter(add, index, 1); total = total + sum + first end
			return total`,
		"errors": `local a, b = 1, 2; local ok, message = pcall(function() local c = 3; fail(4, 5); return c end)
			return a + b + (ok and 100 or 0) + #message`,
		"collection inside": `local keep = {1}; local a, b, c, d = collect({2}); local e = collect("x")
			return keep[1] + a[1] + b[1] + c[1] + (type(d) == "table" and 10 or 0) + #e`,
		"in a loop with captures": `local fns = {}
			for index = 1, 5 do local captured = echo(index, index); fns[index] = function() return captured + index end end
			return fns[1]() + fns[5]()`,
		"generic for": `local count = 0
			local function step(_, i) if i < 3 then return echo(i + 1, 0), (spread()) end end
			for a, b in step, nil, 0 do count = count + a + b end
			return count`,
	}
	expected := map[string]int64{
		"locals survive": 1 + 2 + 3 + 1 + 7, "more results than arguments": 10, "all results": 80,
		"fewer results than wanted": 10 + 20 + 5 + 30, "nested in arguments": 1 + 3,
		"reentry": 50*51/2 + 50 + 50*51/2, "errors": 3 + int64(len("control.lua:1:71: host failure")) - 3,
		"collection inside": 1 + 2 + 2 + 2 + 10 + 1, "in a loop with captures": 1 + 1 + 5 + 5,
		"generic for": 1 + 1 + 2 + 1 + 3 + 1,
	}
	for name, source := range sources {
		for _, stress := range []bool{false, true} {
			test.Run(name, func(test *testing.T) {
				state.collection.stress = stress
				values, err := state.Call(compileControlSource(test, state, source, bindings), nil, nil)
				if name == "errors" {
					if err != nil || len(values) != 1 {
						test.Fatal(err)
					}
					return
				}
				requireResults(test, values, []Value{Integer(expected[name])}, err)
				verifyHeap(test, state)
				if thread := &state.thread; len(thread.frames) != 0 || thread.hostDepth != 0 || len(thread.hostRoots) != 0 {
					test.Fatal("execution did not unwind")
				}
			})
		}
	}
}

// the in-place path defers to the general one whenever the call cannot simply proceed, so the
// limits are reported exactly as before.
func TestInPlaceHostCallsRespectLimits(test *testing.T) {
	state := newTestState(test)
	host := mustHost(test, state, func(call CallContext) (int, error) { return 0, nil })
	function := compileControlSource(test, state, `for index = 1, 100 do host(index) end; return 1`,
		map[string]Value{"host": host})
	if err := state.SetLimits(1<<40, 100); err != nil {
		test.Fatal(err)
	}
	if _, err := state.Call(function, nil, nil); err != nil {
		test.Fatal(err)
	}
	exact := state.thread.instructionLimit - state.thread.remaining
	// every smaller budget runs out somewhere, including exactly at a host call.
	for budget := uint64(1); budget <= exact; budget++ {
		if err := state.SetLimits(budget, 100); err != nil {
			test.Fatal(err)
		}
		_, err := state.Call(function, nil, nil)
		if budget == exact && err != nil || budget != exact && !errors.Is(err, ErrInstructionLimit) {
			test.Fatalf("budget %d of %d: %v", budget, exact, err)
		}
	}
	if err := state.SetLimits(1<<40, 1); err != nil {
		test.Fatal(err)
	}
	if _, err := state.Call(function, nil, nil); !errors.Is(err, ErrFrameLimit) {
		test.Fatalf("error %v, want the frame limit: a host call needs a frame", err)
	}
}
