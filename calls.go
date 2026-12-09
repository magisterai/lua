package lua

import (
	"errors"
	"fmt"
	"slices"
)

var (
	ErrFunctionExpected = errors.New("function value required")
	ErrReentrantCall    = errors.New("use the active CallContext to call Lua from a host callback")
	ErrInstructionLimit = errors.New("instruction limit exceeded")
	ErrFrameLimit       = errors.New("call frame limit exceeded")
)

type callFrame struct {
	function    Value
	routine     *loadedRoutine
	base        int
	instruction int
	returnBase  int
	// Counts and relative offsets fit within MaximumCallValues plus 256 fixed registers.
	// top is relative to base; stack indices themselves remain full-width integers.
	variableCount   int32
	top             int32
	expectedResults int32
	continuation    continuationKind
	// tail says the frame took the place of its caller's, so nothing says how it was called.
	tail bool
	// extraArguments is how many values __call handlers put before the arguments.
	extraArguments uint8
	// marks says that the frame is a __close handler run at the end of a scope, whose caller is
	// stepped back to run its instruction again, and that a hook has been told of the call.
	marks uint8
}

// HostFunction writes results through CallContext and returns their count.
// CallContext.Call supports synchronous, non-yieldable reentry with shared limits.
type HostFunction func(CallContext) (int, error)

// CallContext is borrowed for one host call; do not retain it after the callback returns.
type CallContext struct {
	thread        *executionThread
	base          int
	argumentCount int
	activation    uint64
}

func (call CallContext) ArgumentCount() int {
	if !call.active() {
		return 0
	}
	return call.argumentCount
}

func (call CallContext) Argument(index int) Value {
	if !call.active() || index < 0 || index >= call.argumentCount {
		return Nil()
	}
	return call.thread.stack[call.base+index]
}

func (call CallContext) SetResult(index int, value Value) error {
	if !call.active() {
		return ErrInactiveCallContext
	}
	if index < 0 || index >= MaximumCallValues {
		return fmt.Errorf("host result index exceeds the result limit")
	}
	if err := call.thread.validate(value); err != nil {
		return err
	}
	if required := call.base + index + 1; required > call.thread.stackTop {
		previous := call.thread.stackTop
		call.thread.resizeStack(required)
		clear(call.thread.stack[previous:required])
	}
	call.thread.stack[call.base+index] = value
	call.thread.hostExtent = max(call.thread.hostExtent, call.base+index+1)
	return nil
}

func (call CallContext) State() *State { return call.thread.State }

// capturedFew is what a host function that captures one or two values keeps them in.
type capturedFew struct {
	cells    [2]upvalue
	pointers [2]*upvalue
}

// NewHostFunction makes a Lua function of a go one. the values in captured live as long as the
// function does, and the function reads them with CallContext.Captured. a function keeps what it
// needs this way: a value it only remembered in a go variable could be collected under it.
func (state *State) NewHostFunction(function HostFunction, captured ...Value) (Value, error) {
	if state.closed {
		return Nil(), ErrClosedState
	}
	if function == nil {
		return Nil(), fmt.Errorf("host function is nil")
	}
	for _, value := range captured {
		if err := state.validate(value); err != nil {
			return Nil(), err
		}
	}
	object := functionObject{host: function}
	if err := state.reserveForHost(functionBytes + len(captured)*captureBytes); err != nil {
		return Nil(), err
	}
	if count := len(captured); count != 0 && count <= len(capturedFew{}.cells) {
		// one or two values and the pointers to them are one allocation.
		few := new(capturedFew)
		object.upvalues = few.pointers[:count]
		for index, value := range captured {
			few.cells[index].value, few.pointers[index] = value, &few.cells[index]
		}
	} else if count != 0 {
		cells := make([]upvalue, count)
		object.upvalues = make([]*upvalue, count)
		for index, value := range captured {
			cells[index].value, object.upvalues[index] = value, &cells[index]
		}
	}
	return state.hold(state.newFunction(object)), nil
}

// SetLimits configures positive per-call instruction and frame limits. Running out of instructions
// stops the call. Running out of frames is a stack overflow, a Lua error a script can catch; uncaught,
// it reaches the host as an Error that errors.Is matches with ErrFrameLimit.
func (state *State) SetLimits(instructions uint64, frames int) error {
	if state.closed {
		return ErrClosedState
	}
	if state.thread.executing || instructions == 0 || frames < 1 {
		return fmt.Errorf("limits must be positive and changed outside execution")
	}
	state.thread.instructionLimit, state.thread.frameLimit = instructions, frames
	return nil
}

// Call appends all results to destination. Preallocate destination to avoid result allocations.
// Returned objects are borrowed until collection; Retain them to establish host ownership.
// Lua execution failures return an Error with an owned root; close it when handled or discarded.
// The function is checked before its arguments.
func (state *State) Call(function Value, arguments, destination []Value) ([]Value, error) {
	if state.thread.executing {
		return destination, ErrReentrantCall
	}
	slot := resolveSlot(state, &state.functions, function, FunctionKind)
	if slot == nil {
		return destination, state.objectError(function, ErrFunctionExpected)
	}
	if len(arguments) != 0 {
		if err := state.checkArguments(arguments); err != nil {
			return destination, err
		}
	}
	return state.thread.invoke(function, &slot.value, arguments, destination)
}

func (state *State) checkArguments(arguments []Value) error {
	if len(arguments) > MaximumCallValues {
		return fmt.Errorf("argument count exceeds the limit")
	}
	for _, argument := range arguments {
		if err := state.validate(argument); err != nil {
			return err
		}
	}
	return nil
}

// invoke establishes a boundary without replacing an active caller. It also handles panic cleanup.
func (thread *executionThread) invoke(function Value, object *functionObject,
	arguments, destination []Value) ([]Value, error) {
	depth, top := len(thread.frames), thread.stackTop
	if depth == 0 {
		thread.executing = true
		thread.remaining, thread.suspended, thread.stackExhausted = thread.instructionLimit, 0, false
		thread.interrupted, thread.stopped = nil, nil
		thread.slice = budgetSlice{}
		thread.armSlice()
	}
	activation, roots := thread.activeHost, len(thread.hostRoots)
	pending, boundary, protected := thread.pendingFailure, thread.boundary, thread.protectedDepth
	thread.boundary = depth
	defer func() {
		thread.unwind(depth, top)
		thread.activeHost, thread.boundary, thread.protectedDepth = activation, boundary, protected
		thread.dropRoots(roots)
		thread.pendingFailure = pending
		if depth == 0 {
			thread.executing = false
			thread.settle()
			if thread.memoryError() != nil || thread.swollen {
				thread.shedStack()
			}
			if thread.shutdown != nil {
				thread.State.finishShutdown()
			}
		}
	}()
	thread.resizeStack(top + len(arguments))
	copy(thread.stack[top:], arguments)
	var err error
	if depth != 0 && object != nil && object.routine != nil {
		// a callback calling a lua function: the entry a lua caller would use.
		err = thread.enterFixed(function, top, len(arguments), top, -1)
	} else {
		err = thread.enter(function, object, top, len(arguments), top, -1, depth == 0)
	}
	if err != nil {
		if executionInterrupted(err) {
			thread.interrupted = err
			return destination, err
		}
		// a host function called from go raised the error, and no handler stands between.
		failure := thread.describeFailure(err)
		thread.giveValue(failure)
		return destination, thread.exportError(failure)
	}
	start, count, err := thread.run(depth)
	if err != nil {
		if thread.shutdown != nil {
			thread.closeForShutdown(top)
		}
		return destination, thread.exportError(err)
	}
	return append(destination, thread.stack[start:start+count]...), nil
}

// stack retains its high-water storage; only [0:stackTop] is live to Lua and its collector.
// Callers initialize newly activated registers before execution or collection can observe them.
// The stack's top rises here and in enterFixed, which makes the same test of the storage and
// leaves the growing to this function. growStack is the only place the stack grows. Storage
// always extends one register window beyond the top, so every frame base can address a complete
// window. The common case, with storage already present, stays small enough to inline.
func (thread *executionThread) resizeStack(size int) {
	if size+registerWindow > len(thread.stack) {
		thread.growStack(size + registerWindow)
	}
	thread.stackTop = size
}

// growFrames keeps frame storage inside the memory limit. like growStack, it reports a
// refusal by spending the instruction budget.
//
//go:noinline
func (thread *executionThread) growFrames() {
	before := cap(thread.frames)
	if before == 0 {
		thread.frames = thread.spare.takeFrames()
	}
	thread.frames = slices.Grow(thread.frames, 1)
	thread.charge((cap(thread.frames) - before) * frameBytes)
	if thread.memoryError() != nil {
		thread.suspend()
	}
}

// shedStack gives back the stack and frame storage of a finished outer call. storage is
// otherwise kept at its high-water mark, which after a call that ran into the memory limit
// would leave the state over the limit with nothing a collection could release.
func (thread *executionThread) shedStack() {
	thread.release(cap(thread.stack)*valueBytes + cap(thread.frames)*frameBytes)
	thread.keepThreadStorage(thread.stack, thread.frames)
	thread.stack, thread.frames, thread.stackTop, thread.swollen = nil, nil, 0, false
}

// stackHeadroom is the spare capacity, in values, reserved whenever the stack allocates.
const stackHeadroom = 64

// growStack must stay out of line: inlining it would push resizeStack past the inlining budget.
//
//go:noinline
func (thread *executionThread) growStack(required int) {
	before := cap(thread.stack)
	if required > before {
		// a new thread's first call asks twice, for its arguments and then its registers.
		// without headroom the second request would reallocate the first allocation.
		if before == 0 {
			thread.stack = thread.spare.takeStack(required + stackHeadroom)
		}
		if required > cap(thread.stack) {
			thread.stack = slices.Grow(thread.stack, required-len(thread.stack)+stackHeadroom)
		}
	}
	// what lies past the top is never read before it is written, so a stack another thread has
	// used is not cleared.
	thread.stack = thread.stack[:required]
	thread.charge((cap(thread.stack) - before) * valueBytes)
	if required > thread.stackValueLimit()+registerWindow && thread.budget() != 0 {
		thread.stackExhausted = true
		thread.suspend()
	} else if thread.memoryError() != nil {
		thread.suspend()
	}
}

// Call may supply its already checked object; bytecode calls pass nil for resolution here.
// No callback or function-arena allocation occurs while the resolved object is borrowed.
func (thread *executionThread) enter(function Value, object *functionObject,
	arguments, count, returnBase, expected int, reuse bool) error {
	if object == nil {
		if function.Kind() != FunctionKind {
			return thread.enterCallable(function, arguments, count, returnBase, expected, reuse)
		}
		object = &thread.functions.at(function.index()).value
	}
	if reuse && object.host != nil {
		// a host function called in tail position keeps the calling frame, as in C Lua: its
		// errors are reported at the caller, and the instruction after the call returns its results.
		reuse = false
	}
	if !reuse && len(thread.frames) >= thread.frameLimit {
		return thread.overflow()
	}
	if count < 0 || count > MaximumCallValues || arguments < 0 || arguments+count > thread.stackTop {
		return fmt.Errorf("argument range outside stack")
	}
	registers, parameters := max(count, expected, 1), count
	variableCount := 0
	var routine *loadedRoutine
	if object.host == nil {
		routine = object.routine
		registers, parameters = routine.Registers, routine.Parameters
		if routine.Variadic {
			variableCount = max(0, count-parameters)
		}
	}
	stackBase := thread.stackTop
	var saved []Value
	if reuse {
		stackBase = 0
		if len(thread.frames) != 0 {
			previous := thread.frames[len(thread.frames)-1]
			stackBase = previous.base - int(previous.variableCount)
			returnBase, expected = previous.returnBase, int(previous.expectedResults)
			if len(thread.openUpvalues) != 0 {
				thread.closeUpvalues(previous.base)
			}
		}
		if variableCount != 0 {
			thread.argumentScratch = append(thread.argumentScratch[:0], thread.stack[arguments:arguments+count]...)
			saved = thread.argumentScratch
		} else {
			// Preserve arguments before shrinking a reused register window.
			copied := min(count, parameters)
			copy(thread.stack[stackBase:stackBase+copied], thread.stack[arguments:arguments+copied])
		}
	}
	base := stackBase + variableCount
	thread.resizeStack(base + registers)
	if !reuse {
		if variableCount != 0 {
			copy(thread.stack[stackBase:base], thread.stack[arguments+parameters:arguments+count])
		}
		copy(thread.stack[base:], thread.stack[arguments:arguments+min(count, parameters)])
	} else if saved != nil {
		copy(thread.stack[stackBase:base], saved[parameters:])
		copy(thread.stack[base:], saved[:min(count, parameters)])
		clear(saved)
		thread.argumentScratch = thread.argumentScratch[:0]
	}
	clear(thread.stack[base+min(count, parameters) : base+registers])
	// the frame is written where it stands, as enterFixed writes it.
	depth := len(thread.frames)
	replaces := reuse && depth != 0
	if replaces {
		depth--
	} else {
		if depth == cap(thread.frames) {
			thread.growFrames()
		}
		thread.frames = thread.frames[:depth+1]
	}
	top := 0
	if routine == nil {
		top = count
	}
	frame := &thread.frames[depth]
	frame.function, frame.routine, frame.base, frame.instruction = function, routine, base, 0
	frame.returnBase, frame.variableCount, frame.top = returnBase, int32(variableCount), int32(top)
	frame.expectedResults, frame.continuation, frame.tail = int32(expected), continuationNone, replaces
	frame.extraArguments, frame.marks = 0, 0
	return nil
}

// MaximumCallValues is the most values one call may pass or return. it is C Lua's limit on the
// size of its stack, so that a program which unpacks a large table behaves the same in both.
const MaximumCallValues = 1_000_000

func (thread *executionThread) openCount(frame *callFrame, start int) (int, error) {
	count := int(frame.top) - (start - frame.base)
	if count < 0 || count > MaximumCallValues || frame.base+int(frame.top) > thread.stackTop {
		return 0, fmt.Errorf("open result range outside stack")
	}
	return count, nil
}

func (thread *executionThread) variableArguments(frame *callFrame, destination, count int) {
	if count < 0 {
		count = int(frame.variableCount)
		frame.top = int32(destination + count - frame.base)
	}
	if end := destination + count; end > thread.stackTop {
		thread.resizeStack(end)
	}
	available := min(count, int(frame.variableCount))
	first := frame.base - int(frame.variableCount)
	copy(thread.stack[destination:destination+available], thread.stack[first:first+available])
	clear(thread.stack[destination+available : destination+count])
}
