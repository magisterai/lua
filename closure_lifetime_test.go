package lua

import (
	"errors"
	"testing"
)

func TestClosuresSurviveCollectionAndProgramRelease(test *testing.T) {
	state := newTestState(test)
	loaded, function := compileTestSource(test, state, `
		local function make()
			local object={value=40}
			return function() object.value=object.value+1; return object.value end,
				function() return object.value end
		end
		return make()
	`)
	results, err := state.Call(function, nil, nil)
	if err != nil || len(results) != 2 {
		test.Fatal("closure factory failed", err)
	}
	first, _ := state.Retain(results[0])
	second, _ := state.Retain(results[1])
	defer first.Close()
	defer second.Close()
	loaded.Close()
	collectTestState(test, state)
	if state.Objects().Functions != 2 || state.Objects().Tables != 1 {
		test.Fatalf("unexpected retained objects: %+v", state.Objects())
	}
	actual, err := state.Call(results[0], nil, nil)
	requireResults(test, actual, []Value{Integer(41)}, err)
	collectTestState(test, state)
	actual, err = state.Call(results[1], nil, nil)
	requireResults(test, actual, []Value{Integer(41)}, err)
	first.Close()
	collectTestState(test, state)
	if state.Objects().Functions != 1 {
		test.Fatal("retained closure kept its sibling alive")
	}
	second.Close()
	collectTestState(test, state)
	if state.Objects() != (ObjectCounts{}) {
		test.Fatalf("captured cycle or constants leaked: %+v", state.Objects())
	}
}

func TestOpenCaptureAcrossStackGrowthAndCollection(test *testing.T) {
	state := newTestState(test)
	environment := newTestTable(test, state, 0)
	retainTestValue(test, state, environment)
	collect, err := state.NewHostFunction(func(call CallContext) (int, error) {
		collectTestState(test, state)
		return 0, nil
	})
	if err != nil {
		test.Fatal(err)
	}
	key, _ := state.String("collect")
	requireSet(test, state, environment, key, collect)
	program, err := Compile("growth.lua", `
		local object={value=12}
		local read=function() return object.value end
		local function grow(n)
			if n==0 then collect(); return read() end
			return grow(n-1)+1
		end
		return grow(400),read
	`)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	defer loaded.Close()
	function, _ := loaded.Function(0)
	results, err := state.Call(function, nil, nil)
	if err != nil || len(results) != 2 || !results[0].Equal(Integer(412)) {
		test.Fatal("capture changed during stack growth", err)
	}
	retainTestValue(test, state, results[1])
	collectTestState(test, state)
	actual, err := state.Call(results[1], nil, nil)
	requireResults(test, actual, []Value{Integer(12)}, err)
}

func TestErrorUnwindClosesEscapedCapture(test *testing.T) {
	state := newTestState(test)
	environment := newTestTable(test, state, 0)
	retainTestValue(test, state, environment)
	program, err := Compile("unwind.lua", `local x={value=23}; saved=function() return x.value end; local f=nil; f()`)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	function, _ := loaded.Function(0)
	_, err = state.Call(function, nil, nil)
	if !errors.Is(err, ErrFunctionExpected) {
		test.Fatal("expected call failure", err)
	}
	loaded.Close()
	collectTestState(test, state)
	key, _ := state.String("saved")
	escaped, err := state.Get(environment, key)
	if err != nil {
		test.Fatal(err)
	}
	actual, err := state.Call(escaped, nil, nil)
	requireResults(test, actual, []Value{Integer(23)}, err)
	if len(state.thread.openUpvalues) != 0 || len(state.thread.frames) != 0 || state.thread.stackTop != 0 {
		test.Fatal("unwind left open execution state")
	}
}

func TestSourceTailCallsReuseFrame(test *testing.T) {
	state := newTestState(test)
	_, chunk := compileTestSource(test, state, `
		local function loop(n,...) if n==0 then return ... end; return loop(n-1,...) end
		return loop
	`)
	results, err := state.Call(chunk, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	retainTestValue(test, state, results[0])
	if err := state.SetLimits(1_000_000, 1); err != nil {
		test.Fatal(err)
	}
	actual, err := state.Call(results[0], []Value{Integer(20_000), Integer(7), Nil(), Integer(9)}, nil)
	requireResults(test, actual, []Value{Integer(7), Nil(), Integer(9)}, err)
}

func TestOpenResultsBeyondRegisterWindow(test *testing.T) {
	state := newTestState(test)
	_, chunk := compileTestSource(test, state, `
		local function pass(...) return ... end
		return function(...) local first=pass(...); return first,pass(...) end
	`)
	functions, err := state.Call(chunk, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	for _, count := range []int{600, maximumCallValues - 1} {
		arguments := make([]Value, count)
		for index := range arguments {
			arguments[index] = Integer(int64(index))
		}
		expected := append([]Value{Integer(0)}, arguments...)
		actual, err := state.Call(functions[0], arguments, nil)
		requireResults(test, actual, expected, err)
	}
	if _, err := state.Call(functions[0], make([]Value, maximumCallValues), nil); err == nil {
		test.Fatal("open return exceeded the dynamic value limit")
	}
}

func TestMalformedOpenRangesReturnErrors(test *testing.T) {
	for _, operation := range []Operation{ReturnAll, CallWithTailArguments, CallAllWithTailArguments, SetListAll} {
		state := newTestState(test)
		function := loadTestProgram(test, state, []Routine{{Registers: 4, Instructions: []Instruction{
			Encode(operation, 1, 1, 1), Encode(Return, 0, 0, 0),
		}}})
		if _, err := state.Call(function, nil, nil); err == nil {
			test.Fatalf("accepted malformed open range for %d", operation)
		}
	}
}
