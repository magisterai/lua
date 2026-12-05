package lua

import (
	"strings"

	"magisterai/lua/internal/bytecode"
)

// a hook is a function a script asks to have called as a thread runs: when a function is called
// or returns, when execution reaches a new line, and every so many instructions. the interpreter
// loop has no check for it: a thread with a hook runs its budget a slice at a time, one
// instruction for the events that depend on where execution is, and the hook is called where a
// slice is spent.
type hookState struct {
	function Value
	mask     uint8
	// count is how many instructions pass between count events, and countdown how many are left.
	count, countdown int
	// running is set while the hook function runs, which is not itself hooked.
	running bool
	// position is the instruction the line event last looked at, in the function it was in, and
	// depth the number of frames then: a return to a caller is not a new line.
	position, depth int
	// frame is one more than the index of the frame a hook function runs in, or zero.
	frame int
	// again says the instruction the thread stands at is being run a second time, after a
	// collection made room for it: the hook has been told of it already.
	again bool
}

const (
	hookCall uint8 = 1 << iota
	hookReturn
	hookLine
	hookCount
)

// frame marks: closer is a __close handler run at the end of a scope, and entered says the call
// event of the frame has been given.
const (
	frameCloser uint8 = 1 << iota
	frameEntered
	// frameUnwound is on a frame an error has left, while the variables below it are closed.
	frameUnwound
	// frameUnwinder is on the frame a __close handler returns to while an error unwinds.
	frameUnwinder
)

// stopForHook gives the events that are due where a hooked thread's slice was spent.
func (thread *executionThread) stopForHook() error {
	hook := &thread.hook
	index := len(thread.frames) - 1
	frame := &thread.frames[index]
	lua := frame.routine != nil
	if lua {
		// a hook finds the function at the instruction it is about to run, as in the reference,
		// where the instruction has been fetched when the hook is called.
		frame.instruction++
	}
	var err error
	if again := hook.again; !again {
		err = thread.hookEvents(index)
	}
	hook.again = false
	if lua && err == nil {
		thread.frames[index].instruction--
	}
	if err != nil {
		// the thread goes on under its hook wherever the error is caught.
		thread.armSlice()
		return err
	}
	hook.depth = len(thread.frames)
	thread.armSliceAfter(1)
	return errResume
}

// hookEvents gives the events due at the frame on top of the stack.
func (thread *executionThread) hookEvents(index int) error {
	hook := &thread.hook
	if hook.count > 0 && hook.countdown <= 0 {
		hook.countdown = hook.count
		if err := thread.callHook("count", -1); err != nil {
			return err
		}
	}
	frame := &thread.frames[index]
	routine := frame.routine
	position := 0
	if routine != nil {
		position = frame.instruction - 1
	}
	entering := frame.marks&frameEntered == 0 && position == 0 && frame.continuation != continuationProtectedReady
	if entering {
		frame.marks |= frameEntered
		if hook.mask&hookCall != 0 {
			event := "call"
			if frame.tail {
				event = "tail call"
			}
			if err := thread.callHook(event, -1); err != nil {
				return err
			}
		}
	}
	if routine == nil {
		// pcall and xpcall return in a step of their own, after what they called.
		if frame := &thread.frames[index]; frame.continuation == continuationProtectedReady &&
			frame.marks&frameUnwinder == 0 && hook.mask&hookReturn != 0 {
			return thread.callHook("return", -1)
		}
		return nil
	}
	if hook.mask&hookLine != 0 && len(routine.Positions) != 0 {
		if len(thread.frames) < hook.depth {
			// back in a caller: the call it made is where the line was last looked at.
			hook.position = position - 1
		}
		line := routine.Positions[position].Line
		previous := min(max(hook.position, 0), len(routine.Positions)-1)
		if entering || position <= hook.position || line != routine.Positions[previous].Line {
			if err := thread.callHook("line", int(line)); err != nil {
				return err
			}
		}
		hook.position = position
	}
	operation := routine.Instructions[position].Operation()
	if hook.mask&hookReturn != 0 && (operation == bytecode.Return || operation == bytecode.ReturnAll) {
		return thread.callHook("return", -1)
	}
	return nil
}

// hostReturned gives the return event of a host function, which returns in the step that ran it.
func (thread *executionThread) hostReturned() error {
	hook := &thread.hook
	if hook.mask&hookReturn == 0 || hook.running {
		return nil
	}
	thread.disarmSlice()
	err := thread.callHook("return", -1)
	thread.armSlice()
	return err
}

// callHook runs the hook function above the frame the event is about, with the thread's whole
// budget. an error it raises is an error of the code it interrupted.
func (thread *executionThread) callHook(event string, line int) error {
	hook := &thread.hook
	if hook.function.Kind() != FunctionKind {
		return nil
	}
	argument := Nil()
	if line >= 0 {
		argument = Integer(int64(line))
	}
	outer := hook.frame
	hook.running, hook.frame = true, len(thread.frames)+1
	// the hook function runs unhooked, and sliced only for a context.
	thread.armSlice()
	err := thread.nestedCall(hook.function, thread.intern(event), argument)
	thread.disarmSlice()
	hook.running, hook.frame = false, outer
	if err == nil {
		return nil
	}
	if thread.interrupted != nil {
		return thread.interrupted
	}
	return thread.receiveHostError(err)
}

// setHook installs or, with a nil function or an empty mask, removes a thread's hook.
func (thread *executionThread) setHook(function Value, mask uint8, count int) {
	hook := &thread.hook
	thread.disarmSlice()
	if function.Kind() != FunctionKind || mask == 0 {
		function, mask, count = Nil(), 0, 0
	}
	hook.function, hook.mask, hook.count, hook.countdown, hook.again = function, mask, count, count, false
	// the function that is setting the hook is on top: returning from it is not a new line.
	hook.depth, hook.position = len(thread.frames), 0
	if thread.marking {
		thread.barrier(function)
	}
	if thread.State.current == thread && thread.executing || thread.resumer != nil {
		thread.armSlice()
	}
}

func debugSetHook(call CallContext) (int, error) {
	thread, offset := call.debugThread()
	function := call.argument(offset)
	if function.Kind() == NilKind {
		thread.setHook(Nil(), 0, 0)
		return 0, nil
	}
	events, err := call.StringArgument(offset + 1)
	if err != nil {
		return 0, err
	}
	if function.Kind() != FunctionKind {
		return 0, call.ArgumentTypeError(offset, "function")
	}
	count, err := call.OptionalInteger(offset+2, 0)
	if err != nil {
		return 0, err
	}
	var mask uint8
	for event, bit := range map[byte]uint8{'c': hookCall, 'r': hookReturn, 'l': hookLine} {
		if strings.IndexByte(events, event) >= 0 {
			mask |= bit
		}
	}
	if count > 0 {
		mask |= hookCount
	}
	thread.setHook(function, mask, int(max(min(count, 1<<30), 0)))
	if thread == call.thread && mask&hookReturn != 0 {
		// the function that set the hook returns under it, as in the reference.
		return 0, thread.hostReturned()
	}
	return 0, nil
}

func debugGetHook(call CallContext) (int, error) {
	thread, _ := call.debugThread()
	hook := &thread.hook
	if hook.mask == 0 {
		return call.setResults(Nil())
	}
	var events []byte
	for _, event := range []struct {
		bit    uint8
		letter byte
	}{{hookCall, 'c'}, {hookReturn, 'r'}, {hookLine, 'l'}} {
		if hook.mask&event.bit != 0 {
			events = append(events, event.letter)
		}
	}
	return call.setResults(hook.function, call.thread.intern(string(events)), Integer(int64(hook.count)))
}
