package lua

// fixedEntryRegisters is the largest register window enterFixed initializes. above this measured
// size, the general entry's bulk copy and clear are faster than loops. most functions are far smaller.
const fixedEntryRegisters = 128

// enterFixed is the common verified Lua-to-Lua path. host callbacks, variable arguments, large
// register windows, and tail replacement retain the general entry path with the same
// result-delivery contract.
func (thread *executionThread) enterFixed(function Value, arguments, count, returnBase, expected int) error {
	if function.Kind() != FunctionKind {
		return thread.enter(function, nil, arguments, count, returnBase, expected, false)
	}
	object := &thread.functions.at(function.index()).value
	routine := object.routine
	if routine == nil {
		return thread.callHost(function, object, arguments, count, returnBase, expected)
	}
	// one test finds every call that is not the usual one. each of them ends this function, so
	// that the usual call makes none of its own and keeps what it works with in registers.
	depth, base := len(thread.frames), thread.stackTop
	top := base + routine.registers
	if routine.generalEntry || depth >= thread.frameLimit || depth == cap(thread.frames) ||
		top+registerWindow > len(thread.stack) {
		return thread.enterUnusual(function, object, arguments, count, returnBase, expected)
	}
	thread.stackTop = top
	// even trusted bytecode may read a register before writing it. stale storage is not nil.
	// the window is small, so loops avoid the fixed cost of a bulk copy and a bulk clear.
	stack := thread.stack
	window, available := stack[base:top], min(count, routine.parameters)
	for index := 0; index < available; index++ {
		window[index] = stack[arguments+index]
	}
	for index := available; index < len(window); index++ {
		window[index] = Nil()
	}
	// the frame is written where it stands, field by field: built first and then stored, it is
	// copied through the collector's check of every pointer in it.
	thread.frames = thread.frames[:depth+1]
	frame := &thread.frames[depth]
	frame.function, frame.routine, frame.base, frame.instruction = function, routine, base, 0
	frame.returnBase, frame.variableCount, frame.top, frame.expectedResults = returnBase, 0, 0, int32(expected)
	frame.continuation, frame.tail, frame.extraArguments, frame.marks = continuationNone, false, 0, 0
	return nil
}

// enterUnusual is the rest of enterFixed: a routine that takes the general entry, a stack of
// frames that is full, and storage that has to grow. once there is room the call is the usual
// one.
//
//go:noinline
func (thread *executionThread) enterUnusual(function Value, object *functionObject,
	arguments, count, returnBase, expected int) error {
	routine := object.routine
	if routine.generalEntry {
		return thread.enter(function, object, arguments, count, returnBase, expected, false)
	}
	if len(thread.frames) >= thread.frameLimit {
		return thread.overflow()
	}
	if len(thread.frames) == cap(thread.frames) {
		thread.growFrames()
	}
	top := thread.stackTop
	thread.resizeStack(top + routine.Registers)
	thread.stackTop = top
	return thread.enterFixed(function, arguments, count, returnBase, expected)
}
