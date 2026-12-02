package lua

// fixedEntryRegisters is the largest register window enterFixed initializes. Above this measured
// size, the general entry's bulk copy and clear are faster than loops. Most functions are far smaller.
const fixedEntryRegisters = 128

// enterFixed is the common verified Lua-to-Lua path. Host callbacks, variable arguments, large
// register windows, and tail replacement retain the general entry path with the same
// result-delivery contract.
func (thread *executionThread) enterFixed(function Value, arguments, count, returnBase, expected int) error {
	if function.Kind() != FunctionKind {
		return ErrFunctionExpected
	}
	object := &thread.functions.at(function.index()).value
	routine := object.routine
	if routine == nil || routine.generalEntry {
		return thread.enter(function, object, arguments, count, returnBase, expected, false)
	}
	if len(thread.frames) >= thread.frameLimit {
		return ErrFrameLimit
	}
	base := thread.stackTop
	thread.resizeStack(base + routine.Registers)
	// Even trusted bytecode may read a register before writing it. Stale storage is not nil.
	// The window is small, so loops avoid the fixed cost of a bulk copy and a bulk clear.
	window, available := thread.stack[base:base+routine.Registers], min(count, routine.Parameters)
	for index := 0; index < available; index++ {
		window[index] = thread.stack[arguments+index]
	}
	for index := available; index < len(window); index++ {
		window[index] = Nil()
	}
	if len(thread.frames) == cap(thread.frames) {
		thread.growFrames()
	}
	thread.frames = append(thread.frames, callFrame{
		function: function, routine: routine, base: base,
		returnBase: returnBase, expectedResults: int32(expected),
	})
	return nil
}
