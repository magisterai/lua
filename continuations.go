package lua

// Continuations belong to the receiving frame. No Go callback or Go stack frame is retained
// while a protected Lua call runs. The discriminator fits in the existing 64-byte call frame.
type continuationKind uint8

const (
	continuationNone continuationKind = iota
	continuationProtectedWaiting
	continuationProtectedReady
	continuationComparison
	// an xpcall frame waits for its callee, and after a failure for its message handler.
	continuationHandledWaiting
	continuationHandlerRunning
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
	case continuationProtectedWaiting, continuationHandledWaiting, continuationHandlerRunning:
		if caller.continuation == continuationHandlerRunning && thread.stack[frame.returnBase].Kind() == NilKind {
			thread.stack[frame.returnBase] = thread.intern("<no error object>")
		}
		if caller.continuation == continuationHandlerRunning {
			thread.settle()
		}
		thread.protectedDepth--
		thread.stack[caller.base] = Boolean(caller.continuation != continuationHandlerRunning)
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
	// the routine is the one pointer a frame holds. the rest of a discarded frame is never read.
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
		if err == errYield || err == errCloseSelf {
			return 0, 0, err
		}
		if executionInterrupted(err) {
			thread.interrupted = err
			return 0, 0, thread.executionError(err)
		}
		failure := thread.describeFailure(err)
		thread.pendingFailure = failure
		caught := false
		for position := len(thread.frames) - 1; position >= boundary; position-- {
			kind := thread.frames[position].continuation
			if kind != continuationProtectedWaiting && kind != continuationHandledWaiting &&
				kind != continuationHandlerRunning {
				continue
			}
			base := thread.frames[position].base
			if len(thread.closing) != 0 {
				if failure, err = thread.closeOnError(base, failure); err != nil {
					thread.interrupted = err
					return 0, 0, thread.executionError(err)
				}
				thread.pendingFailure = failure
			}
			if value, handled := thread.handlerArgument(kind, base, failure); handled {
				// the handler runs after unwinding, with the error value as its argument, and
				// its first result replaces that value. the slot above counts its attempts.
				handler, attempts := thread.stack[base+1], Integer(0)
				if kind == continuationHandlerRunning {
					attempts = Integer(int64(thread.stack[base+3].payload) + 1)
				}
				thread.unwind(position+1, base+4)
				thread.stack[base+2], thread.stack[base+3] = value, attempts
				thread.frames[position].continuation = continuationHandlerRunning
				thread.pendingFailure = nil
				err := thread.enter(handler, nil, base+2, 1, base+1, 1, false)
				if err == nil {
					caught = true
					break
				}
				if executionInterrupted(err) {
					thread.interrupted = err
					return 0, 0, thread.executionError(err)
				}
				// there is no room left even for the handler.
				kind = continuationHandlerRunning
			}
			value := failure.value
			if kind == continuationHandlerRunning {
				value = thread.intern("error in error handling")
			}
			thread.unwind(position+1, base+2)
			thread.settle()
			thread.protectedDepth--
			thread.stack[base], thread.stack[base+1] = Boolean(false), value
			frame := &thread.frames[position]
			frame.top, frame.continuation = 2, continuationProtectedReady
			thread.pendingFailure = nil
			caught = true
			break
		}
		if !caught {
			// a coroutine that fails keeps its variables until it is closed.
			if len(thread.closing) != 0 && boundary < len(thread.frames) && (boundary != 0 || thread.resumer == nil) {
				first := &thread.frames[boundary]
				if failure, err = thread.closeOnError(first.base-int(first.variableCount), failure); err != nil {
					thread.interrupted = err
					return 0, 0, thread.executionError(err)
				}
				thread.pendingFailure = failure
			}
			return 0, 0, failure
		}
	}
}
