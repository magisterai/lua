package lua

import (
	"errors"
	"fmt"
	"testing"
)

func TestHostReentrySurvivesFrameGrowthAndCollection(test *testing.T) {
	state := newTestState(test)
	_, nested := compileTestSource(test, state, `local function sum(depth)
		if depth==0 then return 0 end; return depth+sum(depth-1) end; return sum(2000)`)
	var expired CallContext
	host, _ := state.NewHostFunction(func(call CallContext) (int, error) {
		expired = call
		results, err := call.Call(nested, nil, nil)
		if err != nil {
			return 0, err
		}
		collectTestState(test, state)
		return 1, call.SetResult(0, results[0])
	})
	values, err := state.Call(host, nil, nil)
	requireResults(test, values, []Value{Integer(2001000)}, err)
	if _, err := expired.Call(nested, nil, nil); !errors.Is(err, ErrInactiveCallContext) {
		test.Fatal("expired callback reentered Lua")
	}
	if err := expired.SetResult(0, Integer(1)); !errors.Is(err, ErrInactiveCallContext) {
		test.Fatal("expired callback wrote stack")
	}
	if !expired.Argument(0).Equal(Nil()) {
		test.Fatal("expired callback read stack")
	}
}

func TestNestedCallbackCannotUseSuspendedContext(test *testing.T) {
	state := newTestState(test)
	var outer CallContext
	inner, _ := state.NewHostFunction(func(call CallContext) (int, error) {
		if err := outer.SetResult(0, Integer(99)); !errors.Is(err, ErrInactiveCallContext) {
			test.Fatal("suspended context remained active")
		}
		return 1, call.SetResult(0, Integer(7))
	})
	retainTestValue(test, state, inner)
	host, _ := state.NewHostFunction(func(call CallContext) (int, error) {
		outer = call
		results, err := call.Call(inner, nil, nil)
		if err != nil {
			return 0, err
		}
		return 1, call.SetResult(0, results[0])
	})
	values, err := state.Call(host, nil, nil)
	requireResults(test, values, []Value{Integer(7)}, err)
}

func TestReentryErrorsTransferAndPreserveCauses(test *testing.T) {
	state := newTestState(test)
	original := errors.New("host failure")
	inner, _ := state.NewHostFunction(func(CallContext) (int, error) { return 0, original })
	retainTestValue(test, state, inner)
	before := len(state.roots)
	host, _ := state.NewHostFunction(func(call CallContext) (int, error) {
		_, err := call.Call(inner, nil, nil)
		collectTestState(test, state)
		return 0, err
	})
	_, err := state.Call(host, nil, nil)
	var failure *LuaError
	if !errors.Is(err, original) || !errors.As(err, &failure) {
		test.Fatalf("lost cause: %v", err)
	}
	failure.Close()
	if len(state.roots) != before {
		test.Fatal("transferred nested error leaked a root")
	}
}

func TestProtectedReentryPreservesPayloadAndClosedCapture(test *testing.T) {
	state := newTestState(test)
	bridge, _ := state.NewHostFunction(func(call CallContext) (int, error) {
		_, err := call.Call(call.Argument(0), nil, nil)
		collectTestState(test, state)
		return 0, err
	})
	collect, _ := state.NewHostFunction(func(CallContext) (int, error) {
		collectTestState(test, state)
		return 0, nil
	})
	function := compileControlSource(test, state, `local read
		local function fail() local value={field=23}
			read=function() return value end; error(value) end
		local ok,reason=pcall(bridge,fail); collect()
		return ok,reason==read(),read().field`, map[string]Value{"bridge": bridge, "collect": collect})
	roots := len(state.roots)
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Boolean(false), Boolean(true), Integer(23)}, err)
	if len(state.roots) != roots {
		test.Fatal("protected reentry leaked an error root")
	}
}

func TestWrappedHostFailuresPreserveValuesAndInterruptions(test *testing.T) {
	state := newTestState(test)
	var raised error
	var payload Value
	host, _ := state.NewHostFunction(func(call CallContext) (int, error) {
		payload = newTestTable(test, state, 0)
		raised = call.Raise(payload)
		collectTestState(test, state)
		return 0, fmt.Errorf("host context: %w", raised)
	})
	_, err := state.Call(host, nil, nil)
	var failure *LuaError
	if !errors.As(err, &failure) || !errors.Is(err, raised) {
		test.Fatalf("wrapped raised error lost its cause: %v", err)
	}
	if value, err := failure.Value(); err != nil || value != payload {
		test.Fatal("wrapped raised error lost its payload")
	}
	host, _ = state.NewHostFunction(func(CallContext) (int, error) {
		return 0, errors.Join(failure, ErrInstructionLimit)
	})
	function := compileControlSource(test, state, `return pcall(host)`, map[string]Value{"host": host})
	_, err = state.Call(function, nil, nil)
	if !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("wrapped interruption became catchable: %v", err)
	}
	if _, err := failure.Value(); !errors.Is(err, ErrReleasedRoot) {
		test.Fatal("wrapped transferred error leaked its root")
	}
}

func TestReentrySharesLimitsEvenWhenHostHandlesError(test *testing.T) {
	state := newTestState(test)
	_, loop := compileTestSource(test, state, `while true do end`)
	if err := state.SetLimits(30, 20); err != nil {
		test.Fatal(err)
	}
	host, _ := state.NewHostFunction(func(call CallContext) (int, error) {
		_, err := call.Call(loop, nil, nil)
		if !errors.Is(err, ErrInstructionLimit) {
			test.Fatalf("inner budget: %v", err)
		}
		return 0, nil // A host must not erase a configured execution interruption.
	})
	_, err := state.Call(host, nil, nil)
	if !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("outer budget: %v", err)
	}
	function := compileControlSource(test, state, `return pcall(function() while true do end end)`, nil)
	_, err = state.Call(function, nil, nil)
	if !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("protected budget: %v", err)
	}
}

func TestHostRecursionIsBoundedAndPanicCleansUp(test *testing.T) {
	state := newTestState(test)
	var recursive Value
	recursive, _ = state.NewHostFunction(func(call CallContext) (int, error) {
		_, err := call.Call(recursive, nil, nil)
		return 0, err
	})
	_, err := state.Call(recursive, nil, nil)
	if !errors.Is(err, ErrHostCallLimit) {
		test.Fatalf("host recursion: %v", err)
	}
	panicHost, _ := state.NewHostFunction(func(CallContext) (int, error) { panic("host panic") })
	func() {
		defer func() {
			if recover() != "host panic" {
				test.Fatal("Go panic was swallowed")
			}
		}()
		_, _ = state.Call(panicHost, nil, nil)
	}()
	if state.thread.executing || state.thread.activeHost != 0 || len(state.thread.frames) != 0 ||
		state.thread.stackTop != 0 || len(state.thread.hostRoots) != 0 {
		test.Fatal("panic left active execution")
	}
}

func TestHostCannotReturnForeignOrExpiredErrorValues(test *testing.T) {
	state, other := newTestState(test), newTestState(test)
	foreign, _ := other.NewHostFunction(func(call CallContext) (int, error) {
		return 0, call.Raise(newTestTable(test, other, 0))
	})
	_, foreignError := other.Call(foreign, nil, nil)
	var owned *LuaError
	if !errors.As(foreignError, &owned) {
		test.Fatal(foreignError)
	}
	defer owned.Close()
	host, _ := state.NewHostFunction(func(CallContext) (int, error) { return 0, foreignError })
	if _, err := state.Call(host, nil, nil); !errors.Is(err, ErrInvalidValue) {
		test.Fatalf("foreign error accepted: %v", err)
	}
	if _, err := owned.Value(); err != nil {
		test.Fatal("rejected error lost its owner's root")
	}
	var borrowed error
	producer, _ := state.NewHostFunction(func(call CallContext) (int, error) {
		borrowed = call.Raise(newTestTable(test, state, 0))
		return 0, nil
	})
	if _, err := state.Call(producer, nil, nil); err != nil {
		test.Fatal(err)
	}
	collectTestState(test, state)
	host, _ = state.NewHostFunction(func(CallContext) (int, error) { return 0, borrowed })
	if _, err := state.Call(host, nil, nil); !errors.Is(err, ErrInvalidValue) {
		test.Fatalf("expired borrowed error accepted: %v", err)
	}
}

func TestReentryKeepsBudgetAfterRecoveredHostPanic(test *testing.T) {
	state := newTestState(test)
	panicHost, _ := state.NewHostFunction(func(CallContext) (int, error) { panic("recoverable host panic") })
	function := compileControlSource(test, state,
		`local index=0; while index<10 do index=index+1 end; crash()`, map[string]Value{"crash": panicHost})
	if err := state.SetLimits(60, 100); err != nil {
		test.Fatal(err)
	}
	outer, _ := state.NewHostFunction(func(call CallContext) (int, error) {
		for range 4 {
			var err error
			func() {
				defer func() { _ = recover() }()
				_, err = call.Call(function, nil, nil)
			}()
			if err != nil {
				return 0, err
			}
		}
		return 0, nil
	})
	_, err := state.Call(outer, nil, nil)
	if !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("panic restored consumed budget: %v", err)
	}
}
