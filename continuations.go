package lua

// Continuations belong to the receiving frame. No Go callback or Go stack frame is retained
// while a protected Lua call runs. The discriminator fits in the existing 64-byte call frame.
type continuationKind uint8

const (
	continuationNone continuationKind = iota
	continuationProtectedWaiting
	continuationProtectedReady
	continuationComparison
	// an xpcall frame waits for its callee as a pcall frame does. its second slot holds the
	// message handler, which is called where an error is raised, before anything is unwound.
	continuationHandledWaiting
	// a host frame that waits for a function it called in its own place, and returns that
	// function's results as its own: pairs with a __pairs handler, and dofile. the callee is a
	// frame like any other, so it can yield where a callback of a host function cannot.
	continuationResultsWaiting
	// a lua frame whose concatenation is part of the way: its instruction runs again, and finds
	// in the register of its last operand how many values are left to join. no frame returns
	// to one marked so: while a __concat handler runs, the frame waits as for a comparison's,
	// so that returning from a call has no case more to tell apart.
	continuationConcatenate
)

// finish returns from the innermost frame: count results from start go where the caller wants
// them. it reports true when the frame is the one at the boundary, whose results the caller of
// execute takes from the stack.
//
// the usual return, of a few results to a lua frame that waits for nothing else, makes no call:
// every other return ends in finishGenerally, so that nothing has to be kept for after one.
func (thread *executionThread) finish(start, count, boundary int) (bool, int, int) {
	if len(thread.openUpvalues) != 0 {
		thread.closeUpvalues(thread.frames[len(thread.frames)-1].base)
	}
	depth := len(thread.frames) - 1
	if depth == boundary {
		return true, start, count
	}
	frame, caller := &thread.frames[depth], &thread.frames[depth-1]
	expected, returnBase := int(frame.expectedResults), frame.returnBase
	if expected < 0 || expected > smallResults || returnBase > start || caller.continuation != continuationNone {
		return thread.finishGenerally(start, count)
	}
	stack := thread.stack
	if expected == 1 && count != 0 {
		// The usual single result needs neither a block copy nor nil padding.
		stack[returnBase] = stack[start]
	} else {
		// a few results are moved one by one, which costs less than asking for a block copy.
		available := min(count, expected)
		for index := 0; index < available; index++ {
			stack[returnBase+index] = stack[start+index]
		}
		for index := available; index < expected; index++ {
			stack[returnBase+index] = Nil()
		}
	}
	thread.stackTop = max(caller.base+caller.routine.registers, returnBase+expected)
	// the routine is the one pointer a frame holds. the rest of a discarded frame is never read.
	frame.routine = nil
	thread.frames = thread.frames[:depth]
	return false, 0, 0
}

// smallResults is the most results finish moves one by one.
const smallResults = 4

// finishGenerally is finish for every return but the usual one: of all the results there are,
// of many, or to a caller that waits with a continuation, which is a protected call, a host
// function that returns its callee's results, or a comparison whose handler has returned.
//
//go:noinline
func (thread *executionThread) finishGenerally(start, count int) (bool, int, int) {
	frame := &thread.frames[len(thread.frames)-1]
	expected := int(frame.expectedResults)
	if expected < 0 {
		expected = count
	}
	available := min(count, expected)
	copy(thread.stack[frame.returnBase:frame.returnBase+available], thread.stack[start:start+available])
	clear(thread.stack[frame.returnBase+available : frame.returnBase+expected])
	caller := &thread.frames[len(thread.frames)-2]
	end := frame.returnBase + expected
	switch caller.continuation {
	case continuationProtectedWaiting, continuationHandledWaiting:
		thread.protectedDepth--
		thread.stack[caller.base] = Boolean(true)
		caller.top = int32(end - caller.base)
		caller.continuation = continuationProtectedReady
	case continuationResultsWaiting:
		caller.top = int32(end - caller.base)
		caller.continuation = continuationProtectedReady
	case continuationComparison:
		caller.continuation = continuationNone
		thread.completeComparison(caller, thread.stack[frame.returnBase].Truth())
		end = caller.base + caller.routine.registers
	default:
		if frame.expectedResults < 0 {
			caller.top = int32(end - caller.base)
		}
		end = max(caller.base+caller.routine.registers, end)
	}
	thread.stackTop = end
	frame.routine = nil
	thread.frames = thread.frames[:len(thread.frames)-1]
	return false, 0, 0
}

// Close captures before discarding or overwriting any activation. The same operation serves
// protected failures, host boundaries, outer calls, and panic cleanup.
func (thread *executionThread) unwind(depth, top int) {
	if len(thread.frames) > depth {
		first := thread.frames[depth].base - int(thread.frames[depth].variableCount)
		thread.closeUpvalues(first)
		for index := depth; index < len(thread.frames); index++ {
			thread.frames[index].routine = nil
		}
		thread.frames = thread.frames[:depth]
	}
	// handlers that could run have run; an interruption leaves the rest uncalled.
	for last := len(thread.closing) - 1; last >= 0 && thread.closing[last] >= top; last-- {
		thread.closing = thread.closing[:last]
	}
	for last := len(thread.unwinds) - 1; last >= 0 && thread.unwinds[last].position >= depth; last-- {
		thread.unwound -= thread.unwinds[last].hidden
		thread.unwinds[last].failure, thread.unwinds = nil, thread.unwinds[:last]
	}
	thread.resizeStack(top)
}

// hideFrames marks the frames from depth up as failed, and returns how many it marked. they
// stay while the variables under a protected call are closed, because a __close handler runs
// in what room the failed calls left, as in the reference, where the handler also finds itself
// called by pcall: the debug library does not count a failed frame.
func (thread *executionThread) hideFrames(depth int) int {
	hidden := 0
	for index := depth; index < len(thread.frames); index++ {
		if frame := &thread.frames[index]; frame.marks&frameUnwound == 0 {
			frame.marks |= frameUnwound
			hidden++
		}
	}
	thread.unwound += hidden
	return hidden
}

// protectedFrame finds the protected call that catches an error raised now, down to a boundary:
// the nearest one waiting for its callee. below a frame that has failed there is none nearer
// than the call that is closing that frame's variables.
func (thread *executionThread) protectedFrame(boundary int) int {
	for position := len(thread.frames) - 1; position >= boundary; position-- {
		frame := &thread.frames[position]
		if frame.marks&frameUnwound != 0 {
			if position = thread.unwinds[len(thread.unwinds)-1].position; position < boundary {
				return -1
			}
			return position
		}
		if frame.continuation == continuationProtectedWaiting || frame.continuation == continuationHandledWaiting {
			return position
		}
	}
	return -1
}

func (thread *executionThread) run(boundary int) (int, int, error) {
	for {
		start, count, err := thread.execute(boundary)
		if err == nil {
			return start, count, nil
		}
		// an error that is caught may leave another: entering a __close handler can fail.
		for err != errResume {
			if err == errYield || err == errCloseSelf {
				return 0, 0, err
			}
			if executionInterrupted(err) {
				return 0, 0, thread.interrupt(err)
			}
			failure := thread.describeFailure(err)
			thread.pendingFailure = failure
			// the frames are all still here, which is what a message handler is called to look at.
			if failure, err = thread.handle(failure); err != nil {
				return 0, 0, thread.interrupt(err)
			}
			thread.giveValue(failure)
			thread.pendingFailure = failure
			position := thread.protectedFrame(boundary)
			if position < 0 {
				// nothing in the script catches the error, so its stack is kept for the host. a
				// coroutine's error goes to whatever resumed it.
				if failure.trace == nil && thread.protectedDepth == 0 && thread.resumer == nil {
					failure.trace = thread.traceFor(failure)
				}
				// a coroutine that fails keeps its variables until it is closed.
				if len(thread.closing) != 0 && boundary < len(thread.frames) && (boundary != 0 || thread.resumer == nil) {
					first := &thread.frames[boundary]
					if failure, err = thread.closeOnError(first.base-int(first.variableCount), failure); err != nil {
						return 0, 0, thread.interrupt(err)
					}
					thread.pendingFailure = failure
				}
				return 0, 0, failure
			}
			if err = thread.catch(position, failure); err == nil {
				err = errResume
			}
		}
	}
}
