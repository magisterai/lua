package lua

// Continuations belong to the receiving frame. No Go callback or Go stack frame is retained
// while a protected Lua call runs. The discriminator fits in the existing 64-byte call frame.
type continuationKind uint8

const (
	continuationNone continuationKind = iota
	continuationProtectedWaiting
	continuationProtectedReady
	continuationComparison
)

func (thread *executionThread) finish(start, count, boundary int) (bool, int, int) {
	frame := &thread.frames[len(thread.frames)-1]
	if len(thread.openUpvalues) != 0 {
		thread.closeUpvalues(frame.base)
	}
	if len(thread.frames) == boundary+1 {
		return true, start, count
	}
	expected := int(frame.expectedResults)
	if expected < 0 {
		expected = count
	}
	if expected == 1 && count != 0 {
		// The usual single result needs neither a block copy nor nil padding.
		thread.stack[frame.returnBase] = thread.stack[start]
	} else {
		available := min(count, expected)
		copy(thread.stack[frame.returnBase:frame.returnBase+available], thread.stack[start:start+available])
		clear(thread.stack[frame.returnBase+available : frame.returnBase+expected])
	}
	caller := &thread.frames[len(thread.frames)-2]
	end := frame.returnBase + expected
	switch caller.continuation {
	case continuationProtectedWaiting:
		thread.stack[caller.base] = Boolean(true)
		caller.top = int32(end - caller.base)
		caller.continuation = continuationProtectedReady
	case continuationComparison:
		caller.continuation = continuationNone
		thread.completeComparison(caller, thread.stack[frame.returnBase].Truth())
		end = caller.base + caller.routine.Registers
	default:
		if frame.expectedResults < 0 {
			caller.top = int32(end - caller.base)
		}
		end = max(caller.base+caller.routine.Registers, end)
	}
	thread.stackTop = end
	thread.frames[len(thread.frames)-1] = callFrame{}
	thread.frames = thread.frames[:len(thread.frames)-1]
	return false, 0, 0
}

// Close captures before discarding or overwriting any activation. The same operation serves
// protected failures, host boundaries, outer calls, and panic cleanup.
func (thread *executionThread) unwind(depth, top int) {
	if len(thread.frames) > depth {
		first := thread.frames[depth].base - int(thread.frames[depth].variableCount)
		thread.closeUpvalues(first)
		clear(thread.frames[depth:])
		thread.frames = thread.frames[:depth]
	}
	thread.resizeStack(top)
}

func (thread *executionThread) run(boundary int) (int, int, error) {
	for {
		start, count, err := thread.execute(boundary)
		if err == nil {
			return start, count, nil
		}
		if err == errResume {
			continue
		}
		if executionInterrupted(err) {
			thread.interrupted = err
			return 0, 0, thread.executionError(err)
		}
		failure := thread.describeFailure(err)
		thread.pendingFailure = failure
		caught := false
		for position := len(thread.frames) - 1; position >= boundary; position-- {
			if thread.frames[position].continuation != continuationProtectedWaiting {
				continue
			}
			base := thread.frames[position].base
			thread.unwind(position+1, base+2)
			thread.stack[base], thread.stack[base+1] = Boolean(false), failure.value
			frame := &thread.frames[position]
			frame.top, frame.continuation = 2, continuationProtectedReady
			thread.pendingFailure = nil
			caught = true
			break
		}
		if !caught {
			return 0, 0, failure
		}
	}
}
