package lua

// executionThread is one stack of activations: the main thread, or a coroutine. the embedded state
// is the heap, the collector and the limits every thread of that state shares, so a field reached
// through it belongs to the state, not to this thread. the instruction budget belongs to the call
// in progress: resume hands it to the coroutine and takes it back.
type executionThread struct {
	*State
	stack        []Value
	stackTop     int
	frames       []callFrame
	openUpvalues []*upvalue
	// closing holds the stack indices of pending to-be-closed variables, innermost last.
	closing         []int
	argumentScratch []Value
	executing       bool
	// marking mirrors the collector's marking phase so writes can test it with one load.
	marking          bool
	instructionLimit uint64
	frameLimit       int
	remaining        uint64
	interrupted      error
	activeHost       uint64
	nextHost         uint64
	hostDepth        int
	// unwound counts the frames an error has left that are still on the stack, and unwinds are
	// the protected calls that are closing the variables of such frames, innermost last.
	unwound   int
	unwinds   []unwinding
	hostRoots []Value
	// hostExtent is one past the highest stack slot the running host function has been given or
	// has written. a function called in place shares its caller's registers, and only this much
	// of them is in use.
	hostExtent     int
	pendingFailure *executionFailure
	// reclaimed is the budget remaining when a full collection last retried an instruction.
	reclaimed uint64
	// overflowing is set while the headroom for handling a stack overflow is open, and swollen
	// until the storage an overflow left behind has been given back.
	overflowing, swollen bool
	protectedDepth       int
	// stackExhausted says the growth that set the budget aside passed the stack's value limit.
	stackExhausted bool
	// suspended is the budget that growth past the memory limit set aside when it stopped execution.
	suspended uint64
	// self is the coroutine this thread belongs to; the main thread has one only once a program
	// has asked for it.
	self Value
	// boundary is the frame depth the innermost run of the loop returns at. a coroutine can
	// yield only from its outermost run: any other was entered by a go call that cannot be left.
	boundary int
	// transferBase and transferCount locate the values a yield passes out, on this stack.
	transferBase, transferCount int
	resumeDepth                 int
	// resumer is the thread whose resume this coroutine is running under.
	resumer *executionThread
	// handling counts the message handlers running, one inside another: a handler that fails
	// is given its own error.
	handling int
	hook     hookState
	slice    budgetSlice
	// finalizing is one more than the index of the frame a finalizer is running in, or zero. a
	// finalizer's errors are reported to the host, so no message handler below it is theirs.
	finalizing int
	// abandoned is how many frames a coroutine that is being closed had left. they will not run
	// again, so a message handler among them is not for an error one of its __close handlers raises.
	abandoned int
}
