package lua

import "github.com/magisterai/lua/internal/bytecode"

// what follows describes the activations of a thread for the debug library and for tracebacks.
// a level counts frames from the top of a thread's stack: level 0 is the function running.

// frameAt returns the frame at a level, or nil when the stack is not that deep.
func (thread *executionThread) frameAt(level int64) (*callFrame, int) {
	if level < 0 || level >= int64(len(thread.frames)-thread.unwound) {
		return nil, -1
	}
	index := len(thread.frames) - 1 - int(level)
	if thread.unwound != 0 {
		// frames an error has left are still on the stack, and are not counted.
		index = len(thread.frames)
		for remaining := level; remaining >= 0; remaining-- {
			for index--; thread.frames[index].marks&frameUnwound != 0; index-- {
			}
		}
	}
	return &thread.frames[index], index
}

// currentLine is the line a frame is at, or -1 for a host function.
func (frame *callFrame) currentLine() int {
	if frame.routine == nil || len(frame.routine.Positions) == 0 {
		return -1
	}
	return int(frame.routine.Positions[max(frame.instruction-1, 0)].Line)
}

// a callOrigin is a way a function comes to run that no instruction of a caller explains.
type callOrigin uint8

const (
	originNone callOrigin = iota
	originFinalizer
	originCloser
	originHook
)

// originNames are the kind and name the reference gives each origin.
var originNames = [...][2]string{{"", ""}, {"metamethod", "__gc"}, {"metamethod", "close"}, {"hook", "?"}}

// calledAs says how the function of the frame at index was called, in the reference's terms:
// what kind of name it was called by ("global", "local", "method", "field", "upvalue",
// "constant", "metamethod", "for iterator") and the name. both are empty when nothing can tell:
// a function called by host code or by a tail call was named by no instruction that is left.
func (thread *executionThread) calledAs(index int) (kind, name string) {
	caller, position, origin := thread.callSite(index)
	if caller != nil {
		return caller.calledBy(position)
	}
	return originNames[origin][0], originNames[origin][1]
}

// callSite finds what says how the function of the frame at index was called: the instruction
// of its caller that called it, or the thread itself, for what no instruction calls.
func (thread *executionThread) callSite(index int) (caller *loadedRoutine, position int, origin callOrigin) {
	if index+1 == thread.finalizing {
		return nil, 0, originFinalizer
	}
	if thread.frames[index].marks&frameCloser != 0 {
		return nil, 0, originCloser
	}
	if index+1 == thread.hook.frame {
		return nil, 0, originHook
	}
	if index <= 0 || thread.frames[index].tail {
		return nil, 0, originNone
	}
	frame := &thread.frames[index-1]
	if frame.routine == nil || frame.instruction <= 0 {
		return nil, 0, originNone
	}
	return frame.routine, frame.instruction - 1, originNone
}

// calledBy is the name the instruction at a position calls a function by.
func (routine *loadedRoutine) calledBy(position int) (kind, name string) {
	instruction := routine.Instructions[position]
	switch operation := instruction.Operation(); {
	case operation == bytecode.GenericForCall:
		return "for iterator", "for iterator"
	case operation.Calls():
		return routine.objectName(position, instruction.Destination(), 0)
	}
	if event := instructionEvent(instruction); event != eventCount {
		return "metamethod", eventNames[event][2:]
	}
	return "", ""
}

// functionSource is where a function was defined: its chunk's name, the form of it messages
// show, and its first and last line. a host function is "=[C]" with no lines.
func (state *State) functionSource(function Value) (source, short string, first, last int) {
	object := &state.functions.at(function.index()).value
	if object.routine == nil {
		return "=[C]", "[C]", -1, -1
	}
	return object.code.program.ChunkName, object.routine.Source, object.routine.LineDefined,
		object.routine.LastLineDefined
}
