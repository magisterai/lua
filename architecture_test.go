package lua

import (
	"errors"
	"testing"

	"github.com/magisterai/lua/internal/bytecode"
)

func TestArenaPointersSurviveGrowth(test *testing.T) {
	var storage arena[stringObject]
	value := storage.allocate(stringObject{text: "first"}, StringKind, 1)
	slot := storage.find(value)
	for range 4096 {
		storage.allocate(stringObject{text: "later"}, StringKind, 1)
	}
	if slot != storage.find(value) || slot.value.text != "first" {
		test.Fatal("arena growth moved a live slot")
	}
	storage.mark(value)
	storage.sweep(nil)
	if slot != storage.find(value) {
		test.Fatal("collection moved a rooted slot")
	}
}

func TestCapturesCloseInStackOrder(test *testing.T) {
	state := newTestState(test)
	thread := &state.thread
	thread.resizeStack(8)
	for index := range thread.stack {
		thread.stack[index] = Integer(int64(index))
	}
	last, first, middle := thread.captureLocal(7), thread.captureLocal(1), thread.captureLocal(4)
	if thread.captureLocal(4) != middle {
		test.Fatal("capture cell was not shared")
	}
	thread.closeUpvalues(4)
	if len(thread.openUpvalues) != 1 || first.thread != thread || middle.thread != nil || last.thread != nil {
		test.Fatal("closing a suffix affected the wrong captures")
	}
	thread.stack[4], thread.stack[7] = Nil(), Nil()
	if !capturedValue(middle).Equal(Integer(4)) || !capturedValue(last).Equal(Integer(7)) {
		test.Fatal("closed capture lost its value")
	}
	thread.closeUpvalues(0)
	thread.stackTop = 0
}

func TestInactiveStackIsNotRootedOrReactivated(test *testing.T) {
	state := newTestState(test)
	object := newTestTable(test, state, 0)
	thread := &state.thread
	thread.resizeStack(16)
	thread.stack[15] = object
	thread.stackTop = 0
	collectTestState(test, state)
	if err := state.validate(object); !errors.Is(err, ErrInvalidValue) {
		test.Fatalf("inactive slot retained object: %v", err)
	}
	// A verified hand-built callee can read a register before writing it.
	function := loadTestProgram(test, state, []Routine{
		{Registers: 2, Instructions: []Instruction{EncodeIndexed(LoadFunction, 0, 1), Encode(Call, 0, 0, 1),
			Encode(Return, 0, 1, 0)}},
		{Registers: 16, Instructions: []Instruction{Encode(Return, 13, 1, 0)}},
	})
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Nil()}, err)
}

func TestFusedBranchValidation(test *testing.T) {
	compare := bytecode.Encode(bytecode.CompareJump, bytecode.CompareLess, 0, 0)
	invalid := [][]Instruction{
		{compare},
		{compare, Encode(Return, 0, 0, 0)},
		{EncodeJump(1), compare, EncodeJump(0), Encode(Return, 0, 0, 0)},
		{compare, EncodeJump(-1), Encode(Return, 0, 0, 0)},
		{bytecode.Encode(bytecode.CompareJump, 3, 0, 0), EncodeJump(0), Encode(Return, 0, 0, 0)},
		{bytecode.Encode(bytecode.AddConstant, 0, 0, 1), Encode(Return, 0, 0, 0)},
	}
	for _, instructions := range invalid {
		if _, err := NewProgram([]Routine{{Registers: 1, Instructions: instructions}}); err == nil {
			test.Fatalf("accepted malformed fused instruction: %v", instructions)
		}
	}
	function := loadTestProgram(test, newTestState(test), []Routine{{Registers: 1,
		Instructions: []Instruction{compare, EncodeJump(0), Encode(Return, 0, 0, 0)}}})
	if function.Kind() != FunctionKind {
		test.Fatal("valid branch rejected")
	}
}

func TestLargeConstantPoolFallsBack(test *testing.T) {
	// Existing register-pressure coverage exercises compact operands. This exercises pool overflow.
	var source string
	for index := 0; index < 300; index++ {
		source += "do local value='" + string(rune(0x400+index)) + "' end;"
	}
	source += "local value=0; while value<3 do value=value+1 end; return value,({field=9}).field"
	state := newTestState(test)
	_, function := compileTestSource(test, state, source)
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(3), Integer(9)}, err)
}
