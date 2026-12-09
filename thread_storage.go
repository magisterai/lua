package lua

// the stack and the frames of a thread that has ended are kept for the next thread, as the
// storage of a freed table is for the next table: a program that makes a coroutine for each of
// many small jobs is given the stack it has just used. the thread of a coroutine the collector
// frees is kept too. they are part of the state's one reserve, within its one bound.

// maximumSpareStack and maximumSpareFrames are the largest stack, in values, and the largest
// frame storage, in frames, that are kept. a thread that ran deep leaves more, which goes back.
const (
	maximumSpareStack  = 1024
	maximumSpareFrames = 64
)

// threadBytes is what a kept thread counts for in the reserve.
const threadBytes = 512

// spareRuns keeps pieces of storage of any size. what was put last is taken first.
type spareRuns[Run any] struct {
	runs []sizedRun[Run]
	// idle is how many at the front nothing has taken since the last sweep began.
	idle int
	// held is the sum of the sizes of what is kept.
	held int
}

type sizedRun[Run any] struct {
	run  Run
	size int
}

// take gives what was put last and its size, or nothing and no size.
func (list *spareRuns[Run]) take() (Run, int) {
	last := len(list.runs) - 1
	if last < 0 {
		var none Run
		return none, 0
	}
	kept := list.runs[last]
	list.runs[last] = sizedRun[Run]{}
	list.runs = list.runs[:last]
	list.idle = min(list.idle, last)
	list.held -= kept.size
	return kept.run, kept.size
}

func (list *spareRuns[Run]) put(run Run, size int) {
	list.runs = append(list.runs, sizedRun[Run]{run, size})
	list.held += size
}

// age lets go of what nothing has taken since the last sweep began.
func (list *spareRuns[Run]) age() {
	idle := list.idle
	if idle == 0 {
		list.idle = len(list.runs)
		return
	}
	for _, kept := range list.runs[:idle] {
		list.held -= kept.size
	}
	kept := copy(list.runs, list.runs[idle:])
	clear(list.runs[kept:])
	list.runs, list.idle = list.runs[:kept], kept
}

// takeStack gives an empty stack with room for size values, or nil. a kept stack that is too
// small for what is asked is let go of.
func (spare *spareStorage) takeStack(size int) []Value {
	if spare == nil {
		return nil
	}
	stack, capacity := spare.stacks.take()
	if capacity < size {
		return nil
	}
	return stack[:0]
}

// takeFrames gives empty frame storage, or nil.
func (spare *spareStorage) takeFrames() []callFrame {
	if spare == nil {
		return nil
	}
	frames, _ := spare.frames.take()
	return frames[:0]
}

// takeThread gives a thread as new, or nil.
func (spare *spareStorage) takeThread() *executionThread {
	if spare == nil {
		return nil
	}
	thread, _ := spare.threads.take()
	return thread
}

// keepThreadStorage takes the stack and the frames of a thread that has ended, while there is
// room for them. nothing may refer to either: the thread's captured variables are closed.
func (state *State) keepThreadStorage(stack []Value, frames []callFrame) {
	if cap(stack) > maximumSpareStack {
		stack = nil
	}
	if cap(frames) > maximumSpareFrames {
		frames = nil
	}
	size := cap(stack)*valueBytes + cap(frames)*frameBytes
	if size == 0 || state.spare.bytes()+size > state.spareBound() {
		return
	}
	if state.spare == nil {
		state.spare = new(spareStorage)
	}
	if cap(stack) != 0 {
		state.spare.stacks.put(stack, cap(stack))
	}
	if cap(frames) != 0 {
		// a frame holds pointers, which would keep what they point to.
		clear(frames[:cap(frames)])
		state.spare.frames.put(frames, cap(frames))
	}
}

// keepThread takes the thread of a coroutine the collector is freeing, while there is room for
// it. nothing but that coroutine referred to it: a coroutine that runs or resumes another is
// not freed, and the thread's captured variables are closed.
func (state *State) keepThread(thread *executionThread) {
	if state.spare.bytes()+threadBytes > state.spareBound() {
		return
	}
	if state.spare == nil {
		state.spare = new(spareStorage)
	}
	// the host calls of the next coroutine are numbered on from those of this one, so that a
	// call context a host kept from one of them stays inactive.
	*thread = executionThread{nextHost: thread.nextHost}
	state.spare.threads.put(thread, 1)
}
