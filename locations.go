package lua

import "github.com/magisterai/lua/internal/bytecode"

type SourceLocation = bytecode.SourceLocation
type SourceError = bytecode.SourceError

// nameCalledValue completes the message of a failed call. the call was refused before a frame
// existed for it, so the frame that made it is on top and its instruction says which register
// held the value.
func (thread *executionThread) nameCalledValue(frame *callFrame, err error) {
	failure, failed := err.(*runtimeError)
	if !failed || !failure.call || frame != &thread.frames[len(thread.frames)-1] {
		return
	}
	failure.call = false
	instruction := frame.routine.Instructions[frame.instruction-1]
	switch {
	case instruction.Operation() == bytecode.GenericForCall:
		failure.message += " (for iterator 'for iterator')"
	case instruction.Operation().Calls():
		failure.message += thread.variableInfo(frame, instruction.Destination())
	default:
		// any other instruction calls only a metamethod.
		if event := instructionEvent(instruction); event != eventCount {
			failure.message += " (metamethod '" + eventNames[event][2:] + "')"
		}
	}
}

// executionError adds the position C Lua reports: where the failing lua function was, or for a
// host function where its caller was. a host function called by another host function, as
// through pcall, has no position.
func (thread *executionThread) executionError(err error) error {
	index := len(thread.frames) - 1
	if index > 0 && thread.frames[index].routine == nil {
		// the core's own errors, raised while a host function runs, have no position at all. they
		// reach here unwrapped, and a type test keeps this path free of reflection.
		if _, core := err.(*runtimeError); core || err == ErrInvalidIterationKey {
			return err
		}
		index--
	}
	if index >= 0 {
		frame := &thread.frames[index]
		if frame.routine != nil && len(frame.routine.Positions) != 0 && frame.instruction > 0 {
			thread.nameCalledValue(frame, err)
			return &SourceError{Location: frame.routine.Location(frame.instruction - 1), Cause: err}
		}
		if frame.routine != nil && frame.instruction > 0 {
			// a function dumped without its positions: the reference says "?:?:" for it.
			thread.nameCalledValue(frame, err)
			return &SourceError{Location: SourceLocation{Source: frame.routine.Source}, Cause: err}
		}
	}
	return err
}
