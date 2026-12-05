package lua

import (
	"strconv"

	"magisterai/lua/internal/bytecode"
)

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

// calledAs says how the function of the frame at index was called, in the reference's terms:
// what kind of name it was called by ("global", "local", "method", "field", "upvalue",
// "constant", "metamethod", "for iterator") and the name. both are empty when nothing can tell:
// a function called by host code or by a tail call was named by no instruction that is left.
func (thread *executionThread) calledAs(index int) (kind, name string) {
	if index+1 == thread.finalizing {
		return "metamethod", "__gc"
	}
	if thread.frames[index].marks&frameCloser != 0 {
		return "metamethod", "close"
	}
	if index+1 == thread.hook.frame {
		return "hook", "?"
	}
	if index <= 0 || thread.frames[index].tail {
		return "", ""
	}
	caller := &thread.frames[index-1]
	if caller.routine == nil || caller.instruction <= 0 {
		return "", ""
	}
	position := caller.instruction - 1
	instruction := caller.routine.Instructions[position]
	switch operation := instruction.Operation(); {
	case operation == bytecode.GenericForCall:
		return "for iterator", "for iterator"
	case operation.Calls():
		return caller.routine.objectName(position, instruction.Destination(), 0)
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

// describeFunction is how a traceback names the function of a frame: by how it was called, as
// the main chunk, by where a library installed it, or by where it was defined.
func (thread *executionThread) describeFunction(index int) string {
	frame := &thread.frames[index]
	if kind, name := thread.calledAs(index); kind != "" {
		return kind + " '" + name + "'"
	}
	if frame.routine != nil && frame.routine.LineDefined == 0 {
		return "main chunk"
	}
	if installed, known := thread.libraries.functionNames[frame.function]; known {
		return "function '" + installed + "'"
	}
	if frame.routine != nil {
		return "function <" + frame.routine.Source + ":" + strconv.Itoa(frame.routine.LineDefined) + ">"
	}
	return "?"
}

// the reference shows the first ten and the last eleven levels of a deep stack.
const (
	tracebackFirstLevels = 10
	tracebackLastLevels  = 11
)

// traceback appends the stack of a thread from a level down, in the reference's form.
func (thread *executionThread) traceback(text []byte, level int64) []byte {
	text = append(text, "stack traceback:"...)
	depth := int64(len(thread.frames) - thread.unwound)
	shown := int64(-1)
	if depth-1-level > tracebackFirstLevels+tracebackLastLevels {
		shown = tracebackFirstLevels
	}
	for ; level >= 0 && level < depth; level++ {
		if shown == 0 {
			// the reference counts one level fewer than it leaves out, and so does this.
			resume := depth - tracebackLastLevels
			text = append(text, "\n\t...\t(skipping "...)
			text = strconv.AppendInt(text, resume-level-1, 10)
			text = append(text, " levels)"...)
			level = resume - 1
			shown--
			continue
		}
		shown--
		frame, index := thread.frameAt(level)
		text = append(text, "\n\t"...)
		if line := frame.currentLine(); line > 0 {
			text = append(text, frame.routine.Source...)
			text = append(text, ':')
			text = strconv.AppendInt(text, int64(line), 10)
		} else if frame.routine != nil {
			text = append(text, frame.routine.Source...)
		} else {
			text = append(text, "[C]"...)
		}
		text = append(text, ": in "...)
		text = append(text, thread.describeFunction(index)...)
		if frame.tail {
			text = append(text, "\n\t(...tail calls...)"...)
		}
	}
	return text
}
