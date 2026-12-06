package lua

import (
	"errors"
	"testing"
)

func loadTestProgram(test testing.TB, state *State, routines []Routine) Value {
	test.Helper()
	program, err := NewProgram(routines)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.Load(program)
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

func numericRoutine() Routine {
	return Routine{
		Registers: 5, Parameters: 1,
		Constants: []Constant{ScalarConstant(Integer(0)), ScalarConstant(Integer(1))},
		Instructions: []Instruction{
			EncodeIndexed(LoadConstant, 1, 0), EncodeIndexed(LoadConstant, 2, 0), EncodeIndexed(LoadConstant, 3, 1),
			Encode(LessThan, 4, 2, 0), EncodeBranch(JumpIfFalse, 4, 3),
			Encode(Add, 1, 1, 2), Encode(Add, 2, 2, 3), EncodeJump(-5), Encode(Return, 1, 1, 0),
		},
	}
}

func arrayRoutine() Routine {
	return Routine{
		Registers: 7, Parameters: 2,
		Constants: []Constant{ScalarConstant(Integer(0)), ScalarConstant(Integer(1))},
		Instructions: []Instruction{
			EncodeIndexed(LoadConstant, 2, 0), EncodeIndexed(LoadConstant, 3, 0), EncodeIndexed(LoadConstant, 4, 1),
			Encode(LessThan, 5, 3, 1), EncodeBranch(JumpIfFalse, 5, 4),
			Encode(Add, 3, 3, 4), Encode(GetTable, 6, 0, 3), Encode(Add, 2, 2, 6),
			EncodeJump(-6), Encode(Return, 2, 1, 0),
		},
	}
}

func fieldRoutine() Routine {
	return Routine{
		Registers: 8, Parameters: 2,
		Constants: []Constant{ScalarConstant(Integer(0)), ScalarConstant(Integer(1)), TextConstant("field")},
		Instructions: []Instruction{
			EncodeIndexed(LoadConstant, 2, 0), EncodeIndexed(LoadConstant, 3, 0), EncodeIndexed(LoadConstant, 4, 1),
			EncodeIndexed(LoadConstant, 6, 2),
			Encode(LessThan, 5, 3, 1), EncodeBranch(JumpIfFalse, 5, 4),
			Encode(GetTable, 7, 0, 6), Encode(Add, 2, 2, 7), Encode(Add, 3, 3, 4),
			EncodeJump(-6), Encode(Return, 2, 1, 0),
		},
	}
}

func callRoutines(host bool) []Routine {
	loadFunction := EncodeIndexed(LoadFunction, 2, 1)
	if host {
		loadFunction = Encode(Move, 2, 1, 0)
	}
	return []Routine{
		{
			Registers: 9, Parameters: 2,
			Constants: []Constant{ScalarConstant(Integer(0)), ScalarConstant(Integer(1))},
			Instructions: []Instruction{
				loadFunction, EncodeIndexed(LoadConstant, 3, 0), EncodeIndexed(LoadConstant, 4, 0),
				EncodeIndexed(LoadConstant, 5, 1),
				Encode(LessThan, 8, 4, 0), EncodeBranch(JumpIfFalse, 8, 6),
				Encode(Move, 6, 2, 0), Encode(Move, 7, 4, 0), Encode(Call, 6, 1, 1),
				Encode(Add, 3, 3, 6), Encode(Add, 4, 4, 5), EncodeJump(-8), Encode(Return, 3, 1, 0),
			},
		},
		{
			Registers: 2, Parameters: 1, Constants: []Constant{ScalarConstant(Integer(1))},
			Instructions: []Instruction{
				EncodeIndexed(LoadConstant, 1, 0), Encode(Add, 0, 0, 1), Encode(Return, 0, 1, 0),
			},
		},
	}
}

func TestKernelWorkloads(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 100)
	for index := 1; index <= 100; index++ {
		requireSet(test, state, table, Integer(int64(index)), Integer(int64(index)))
	}
	field, _ := state.String("field")
	requireSet(test, state, table, field, Integer(7))
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		value, err := AddValues(call.Argument(0), Integer(1))
		if err != nil {
			return 0, err
		}
		return 1, call.SetResult(0, value)
	})
	if err != nil {
		test.Fatal(err)
	}
	cases := []struct {
		name      string
		routines  []Routine
		arguments []Value
		expected  int64
	}{
		{"numeric", []Routine{numericRoutine()}, []Value{Integer(100)}, 4950},
		{"array", []Routine{arrayRoutine()}, []Value{table, Integer(100)}, 5050},
		{"field", []Routine{fieldRoutine()}, []Value{table, Integer(100)}, 700},
		{"Lua calls", callRoutines(false), []Value{Integer(100)}, 5050},
		{"host calls", callRoutines(true), []Value{Integer(100), host}, 5050},
	}
	for _, scenario := range cases {
		test.Run(scenario.name, func(test *testing.T) {
			function := loadTestProgram(test, state, scenario.routines)
			results, err := state.Call(function, scenario.arguments, nil)
			if err != nil || len(results) != 1 || !results[0].Equal(Integer(scenario.expected)) {
				test.Fatalf("results = %v, %v", results, err)
			}
		})
	}
}

func recursiveRoutine(tail bool) Routine {
	instructions := []Instruction{
		EncodeIndexed(LoadConstant, 1, 0), Encode(Equal, 2, 0, 1), EncodeBranch(JumpIfFalse, 2, 1),
		Encode(Return, 0, 1, 0), EncodeIndexed(LoadConstant, 3, 1), Encode(Subtract, 0, 0, 3),
		EncodeIndexed(LoadFunction, 5, 0), Encode(Move, 6, 0, 0), Encode(TailCall, 5, 1, 0), Encode(ReturnAll, 5, 0, 0),
	}
	if !tail {
		instructions[8], instructions[9] = Encode(Call, 5, 1, 1), Encode(Return, 5, 1, 0)
	}
	return Routine{
		Registers: 7, Parameters: 1,
		Constants:    []Constant{ScalarConstant(Integer(0)), ScalarConstant(Integer(1))},
		Instructions: instructions,
	}
}

func TestCallFramesAndTailCalls(test *testing.T) {
	state := newTestState(test)
	function := loadTestProgram(test, state, []Routine{recursiveRoutine(false)})
	results, err := state.Call(function, []Value{Integer(1000)}, nil)
	if err != nil || !results[0].Equal(Integer(0)) {
		test.Fatalf("deep call failed: %v", err)
	}
	if err := state.SetLimits(1_000_000, 1); err != nil {
		test.Fatal(err)
	}
	if _, err := state.Call(function, []Value{Integer(2)}, nil); !errors.Is(err, ErrFrameLimit) {
		test.Fatal("frame limit was not enforced")
	}
	tail := loadTestProgram(test, state, []Routine{recursiveRoutine(true)})
	results, err = state.Call(tail, []Value{Integer(20_000)}, results[:0])
	if err != nil || !results[0].Equal(Integer(0)) {
		test.Fatalf("tail call did not reuse its frame: %v", err)
	}
	small := loadTestProgram(test, state, []Routine{
		{Registers: 24, Parameters: 1, Instructions: []Instruction{
			EncodeIndexed(LoadFunction, 20, 1), Encode(Move, 21, 0, 0), Encode(TailCall, 20, 1, 0), Encode(ReturnAll, 20, 0, 0),
		}},
		{Registers: 1, Parameters: 1, Instructions: []Instruction{Encode(Return, 0, 1, 0)}},
	})
	results, err = state.Call(small, []Value{Integer(42)}, results[:0])
	if err != nil || !results[0].Equal(Integer(42)) {
		test.Fatal("tail-call shrinking lost arguments")
	}
}

func TestMultipleResultsAndNilPadding(test *testing.T) {
	state := newTestState(test)
	function := loadTestProgram(test, state, []Routine{
		{Registers: 4, Constants: []Constant{ScalarConstant(Integer(7)), ScalarConstant(Integer(8))},
			Instructions: []Instruction{
				EncodeIndexed(LoadFunction, 0, 1), EncodeIndexed(LoadConstant, 1, 0), EncodeIndexed(LoadConstant, 2, 1),
				Encode(Call, 0, 2, 3), Encode(Return, 0, 3, 0),
			}},
		{Registers: 2, Parameters: 2, Instructions: []Instruction{Encode(Return, 0, 2, 0)}},
	})
	results, err := state.Call(function, nil, []Value{Boolean(true)})
	if err != nil || len(results) != 4 || !results[1].Equal(Integer(7)) || !results[2].Equal(Integer(8)) {
		test.Fatalf("multiple return results = %v, %v", results, err)
	}
	if results[3].Kind() != NilKind || !results[0].Equal(Boolean(true)) {
		test.Fatal("result append or nil padding failed")
	}
}

func TestErrorRecoveryAndHostCollection(test *testing.T) {
	state := newTestState(test)
	loop := loadTestProgram(test, state, []Routine{{Registers: 1, Instructions: []Instruction{EncodeJump(-1)}}})
	if err := state.SetLimits(100, 10); err != nil {
		test.Fatal(err)
	}
	if _, err := state.Call(loop, nil, nil); !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("instruction limit was not enforced: %v", err)
	}
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		value := call.Argument(0)
		collectTestState(test, call.State())
		if _, err := call.State().Call(loop, nil, nil); err != ErrReentrantCall {
			test.Fatal("host reentry was allowed")
		}
		return 1, call.SetResult(0, value)
	})
	if err != nil {
		test.Fatal(err)
	}
	table := newTestTable(test, state, 0)
	results, err := state.Call(host, []Value{table}, nil)
	if err != nil || !results[0].Equal(table) {
		test.Fatal("active call did not root its arguments and function")
	}
	failure := errors.New("host failed")
	host, _ = state.NewHostFunction(func(CallContext) (int, error) { return 0, failure })
	if _, err := state.Call(host, nil, nil); !errors.Is(err, failure) {
		test.Fatal("host error not propagated")
	}
	if state.thread.executing || state.thread.stackTop != 0 || len(state.thread.frames) != 0 {
		test.Fatal("failed call left execution state active")
	}
}

func TestHostResultWindowGrowsOnDemand(test *testing.T) {
	state := newTestState(test)
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		if err := call.SetResult(255, Integer(42)); err != nil {
			return 0, err
		}
		return 256, nil
	})
	if err != nil {
		test.Fatal(err)
	}
	results, err := state.Call(host, nil, nil)
	if err != nil || len(results) != 256 || !results[255].Equal(Integer(42)) {
		test.Fatal("host result window did not grow safely")
	}
	for _, value := range results[:255] {
		if value.Kind() != NilKind {
			test.Fatal("new host result slots were not cleared")
		}
	}
	host, _ = state.NewHostFunction(func(CallContext) (int, error) { return 257, nil })
	if _, err := state.Call(host, nil, results[:0]); err == nil {
		test.Fatal("invalid host result count accepted")
	}
}
