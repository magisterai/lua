package lua

import (
	"strings"

	"github.com/magisterai/lua/internal/bytecode"
)

// a hook is a function a script asks to have called as a thread runs: when a function is called
// or returns, when execution reaches a new line, and every so many instructions. the interpreter
// loop has no check for it: a thread with a hook runs its budget a slice at a time, one
// instruction for the events that depend on where execution is, and the hook is called where a
// slice is spent.
//
// the function is not kept here. as in the reference, it is in a table of the registry that has
// the threads for its keys, and is looked up there for each event: a thread that was made by a
// hooked one has its events and count and no function, and a script that changes the table
// changes what is called.
type hookState struct {
	mask uint8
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
	// transferFirst and transferCount say where the values are that the call or return being
	// announced passes, as the debug library numbers the variables of that function.
	transferFirst, transferCount int
}

// hookTableName is the reference's name for the table of hook functions in the registry.
const hookTableName = "_HOOKKEY"

// identity is the value a thread is known by: its coroutine, or the main thread's.
func (thread *executionThread) identity() Value {
	if thread == &thread.State.thread {
		return thread.State.mainCoroutine()
	}
	return thread.self
}

// hookTable is the registry's table of hook functions, or nil when there is none and none is
// to be made. its keys are weak and it is its own metatable, as in the reference.
func (state *State) hookTable(create bool) (Value, error) {
	if state.libraries.registry.Kind() == NilKind && !create {
		return Nil(), nil
	}
	registry, err := state.Registry()
	if err != nil {
		return Nil(), err
	}
	name := state.intern(hookTableName)
	table, err := state.rawGet(registry, name)
	if err != nil || table.Kind() == TableKind || !create {
		return table, err
	}
	if table, err = state.NewTable(0); err != nil {
		return Nil(), err
	}
	if err = state.rawSet(table, state.intern("__mode"), state.intern("k")); err == nil {
		err = state.SetMetatable(table, table)
	}
	if err == nil {
		err = state.rawSet(registry, name, table)
	}
	return table, err
}

// hookFunction is the function to call for an event of this thread, or nil.
func (thread *executionThread) hookFunction() Value {
	table, err := thread.hookTable(false)
	if err != nil || table.Kind() != TableKind {
		return Nil()
	}
	function, _ := thread.rawGet(table, thread.identity())
	return function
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
		if err := thread.callHook("count", -1, 0, 0); err != nil {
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
			// what a call passes is its arguments: for a lua function, those its parameters name.
			passed := int(frame.top)
			if routine != nil {
				passed = routine.Parameters
			}
			if err := thread.callHook(event, -1, 1, passed); err != nil {
				return err
			}
		}
	}
	if routine == nil {
		// pcall and xpcall return in a step of their own, after what they called.
		if frame := &thread.frames[index]; frame.continuation == continuationProtectedReady &&
			frame.marks&frameUnwinder == 0 && hook.mask&hookReturn != 0 {
			return thread.callHook("return", -1, 1, int(frame.top))
		}
		return nil
	}
	if hook.mask&hookLine != 0 {
		if len(thread.frames) < hook.depth {
			// back in a caller: the call it made is where the line was last looked at.
			hook.position = position - 1
		}
		// a function loaded without its lines still gives the event, with no line, where it
		// would whatever the lines were: on entry and at a jump back.
		line, changed := -1, false
		if len(routine.Positions) != 0 {
			previous := min(max(hook.position, 0), len(routine.Positions)-1)
			line = int(routine.Positions[position].Line)
			changed = routine.Positions[position].Line != routine.Positions[previous].Line
		}
		if (entering || position <= hook.position || changed) && !routine.entersLoop(hook.position, position) {
			if err := thread.callHook("line", line, 0, 0); err != nil {
				return err
			}
		}
		hook.position = position
	}
	if hook.mask&hookReturn == 0 {
		return nil
	}
	// what a return passes is in the registers the instruction names.
	switch instruction := routine.Instructions[position]; instruction.Operation() {
	case bytecode.Return:
		return thread.callHook("return", -1, routine.variableNumber(instruction.Destination()), instruction.Left())
	case bytecode.ReturnAll:
		frame = &thread.frames[index]
		count, _ := thread.openCount(frame, frame.base+instruction.Destination())
		return thread.callHook("return", -1, routine.variableNumber(instruction.Destination()), count)
	}
	return nil
}

// hostReturned gives the return event of a host function, which returns in the step that ran
// it, with so many results at the bottom of its frame.
func (thread *executionThread) hostReturned(results int) error {
	hook := &thread.hook
	if hook.mask&hookReturn == 0 || hook.running {
		return nil
	}
	thread.disarmSlice()
	err := thread.callHook("return", -1, 1, results)
	thread.armSlice()
	return err
}

// callHook runs the hook function above the frame the event is about, with the thread's whole
// budget. an error it raises is an error of the code it interrupted.
func (thread *executionThread) callHook(event string, line, first, count int) error {
	hook := &thread.hook
	function := thread.hookFunction()
	if function.Kind() != FunctionKind {
		return nil
	}
	argument := Nil()
	if line >= 0 {
		argument = Integer(int64(line))
	}
	outer := hook.frame
	hook.running, hook.frame = true, len(thread.frames)+1
	hook.transferFirst, hook.transferCount = first, count
	// the hook function runs unhooked, and sliced only for a context.
	thread.armSlice()
	err := thread.nestedCall(function, thread.intern(event), argument)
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

// setHook installs or, with a nil function or an empty mask, removes a thread's hook. the
// function is recorded under the thread's value whether or not the mask lets it be called.
func (thread *executionThread) setHook(identity, function Value, mask uint8, count int) error {
	table, err := thread.hookTable(true)
	if err == nil {
		err = thread.rawSet(table, identity, function)
	}
	if err != nil {
		return err
	}
	hook := &thread.hook
	thread.disarmSlice()
	if function.Kind() != FunctionKind || mask == 0 {
		mask, count = 0, 0
	}
	hook.mask, hook.count, hook.countdown, hook.again = mask, count, count, false
	// the function that is setting the hook is on top: returning from it is not a new line.
	hook.depth, hook.position = len(thread.frames), 0
	if thread.State.current == thread && thread.executing || thread.resumer != nil {
		thread.armSlice()
	}
	return nil
}

func debugSetHook(call CallContext) (int, error) {
	thread, offset := call.debugThread()
	identity := thread.identity()
	function := call.argument(offset)
	if function.Kind() == NilKind {
		return 0, thread.setHook(identity, Nil(), 0, 0)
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
	if err := thread.setHook(identity, function, mask, int(max(min(count, 1<<30), 0))); err != nil {
		return 0, err
	}
	if thread == call.thread && mask&hookReturn != 0 {
		// the function that set the hook returns under it, as in the reference.
		return 0, thread.hostReturned(0)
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
	return call.setResults(thread.hookFunction(), call.thread.intern(string(events)), Integer(int64(hook.count)))
}

// entersLoop reports whether the instruction at position is the iterator call of a generic loop
// reached from the jump that enters the loop. the reference's instruction for entering a loop
// goes on into the call and the test without looking for a hook, so the line the call stands
// on, which is where the loop's expressions begin, is not given again as the loop is entered.
func (routine *loadedRoutine) entersLoop(from, position int) bool {
	if routine.Instructions[position].Operation() != bytecode.GenericForCall {
		return false
	}
	// the loop's test follows the call and branches back to the body, which begins after the
	// jump that entered.
	body := position + 2 + routine.Instructions[position+1].ConditionalDisplacement()
	return from == body-1
}
