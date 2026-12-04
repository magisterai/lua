package lua

import "errors"

// OpenCoroutine installs the coroutine library in environment as the table "coroutine".
func (state *State) OpenCoroutine(environment Value) error {
	table, err := state.table(environment)
	if err != nil {
		return err
	}
	library, err := state.NewTable(0)
	if err != nil {
		return err
	}
	if err := state.store(table, state.intern("coroutine"), library); err != nil {
		return err
	}
	return state.install(&state.tables.at(library.index()).value, "coroutine.", []libraryFunction{
		{"create", coroutineCreate}, {"resume", coroutineResume}, {"yield", coroutineYield},
		{"status", coroutineStatusName}, {"wrap", coroutineWrap}, {"isyieldable", coroutineYieldable},
		{"running", coroutineRunningThread}, {"close", coroutineClose},
	})
}

func (call CallContext) coroutineArgument(index int) (Value, *coroutineObject, error) {
	value := call.argument(index)
	coroutine := call.thread.coroutine(value)
	if coroutine == nil {
		return Nil(), nil, call.typeMismatch(index, "thread")
	}
	return value, coroutine, nil
}

func coroutineCreate(call CallContext) (int, error) {
	if call.argument(0).Kind() != FunctionKind {
		return 0, call.typeMismatch(0, "function")
	}
	if err := call.thread.reserveForHost(coroutineOverheadBytes); err != nil {
		return 0, err
	}
	return call.setResults(call.thread.newCoroutine(call.argument(0)))
}

// receive copies values a coroutine passed out into this function's results, after offset.
func (call CallContext) receive(child *executionThread, start, count, offset int) (int, error) {
	thread := call.thread
	if offset+count > maximumCallValues {
		return 0, errors.New("too many results to resume")
	}
	required := call.base + offset + count
	if required > thread.stackTop {
		previous := thread.stackTop
		thread.resizeStack(required)
		clear(thread.stack[previous:required])
	}
	copy(thread.stack[call.base+offset:required], child.stack[start:start+count])
	thread.hostExtent = max(thread.hostExtent, required)
	return offset + count, nil
}

// resumeInto resumes a coroutine with this function's arguments from first on. the values the
// coroutine passes out become results after offset. failed carries the error value of a
// coroutine that raised one, or a plain message when it could not be resumed. a coroutine that
// failed keeps its stack, and with it the variables still to be closed, unless closing is asked.
func (call CallContext) resumeInto(target Value, first, offset int, closing bool) (results int,
	failed *executionFailure, err error) {
	thread := call.thread
	coroutine := thread.coroutine(target)
	child := coroutine.thread
	count := max(call.argumentCount-first, 0)
	start, produced, err := thread.resume(target, call.base+first, count)
	if err != nil {
		if thread.interrupted != nil {
			return 0, nil, thread.interrupted
		}
		failure, raised := err.(*executionFailure)
		if !raised {
			return 0, &executionFailure{value: thread.intern(err.Error()), cause: err}, nil
		}
		if closing {
			if failure, err = thread.closeCoroutine(coroutine, failure); err != nil {
				return 0, nil, err
			}
		}
		return 0, failure, nil
	}
	results, err = call.receive(child, start, produced, offset)
	if coroutine.status == coroutineDead {
		child.retire()
	}
	return results, nil, err
}

func coroutineResume(call CallContext) (int, error) {
	target, _, err := call.coroutineArgument(0)
	if err != nil {
		return 0, err
	}
	results, failed, err := call.resumeInto(target, 1, 1, false)
	if err != nil {
		return 0, err
	}
	if failed != nil {
		return call.setResults(Boolean(false), failed.value)
	}
	call.thread.stack[call.base] = Boolean(true)
	return results, nil
}

func coroutineYield(call CallContext) (int, error) { return call.yield() }

func coroutineWrap(call CallContext) (int, error) {
	if call.argument(0).Kind() != FunctionKind {
		return 0, call.typeMismatch(0, "function")
	}
	state := call.thread.State
	if err := state.reserveForHost(coroutineOverheadBytes + functionBytes + captureBytes); err != nil {
		return 0, err
	}
	target := state.hold(state.newCoroutine(call.argument(0)))
	function := state.hold(state.newFunction(functionObject{
		host: func(call CallContext) (int, error) {
			results, failed, err := call.resumeInto(target, 0, 0, true)
			if err != nil {
				return 0, err
			}
			if failed != nil {
				// an error passes through as if raised here: a message gains this position.
				return 0, call.raiseAt(failed.value, 1)
			}
			return results, nil
		},
		// the coroutine is held as a captured value, which is how the collector finds it.
		upvalues: []*upvalue{{value: target}},
	}))
	state.charge(captureBytes)
	return call.setResults(function)
}

func (thread *executionThread) statusOf(coroutine *coroutineObject) string {
	switch {
	case coroutine.status == coroutineDead:
		return "dead"
	case coroutine.thread == thread.State.current:
		return "running"
	case coroutine.thread.resumer != nil || coroutine.thread == &thread.State.thread:
		return "normal"
	}
	return "suspended"
}

func coroutineStatusName(call CallContext) (int, error) {
	_, coroutine, err := call.coroutineArgument(0)
	if err != nil {
		return 0, err
	}
	return call.setResults(call.thread.intern(call.thread.statusOf(coroutine)))
}

func coroutineYieldable(call CallContext) (int, error) {
	thread := call.thread
	if call.argumentCount != 0 {
		_, coroutine, err := call.coroutineArgument(0)
		if err != nil {
			return 0, err
		}
		thread = coroutine.thread
	}
	yieldable := thread != &thread.State.thread && thread.boundary == 0 && thread.hostDepth == 0
	return call.setResults(Boolean(yieldable))
}

func coroutineRunningThread(call CallContext) (int, error) {
	thread := call.thread
	if thread == &thread.State.thread {
		return call.setResults(thread.mainCoroutine(), Boolean(true))
	}
	return call.setResults(thread.self, Boolean(false))
}

// coroutineClose ends a coroutine, running the __close handlers of the variables it still
// holds. it reports true, or false and the error: the one that stopped the coroutine, or one a
// handler raised. a coroutine that closes itself does not return; its resume does.
func coroutineClose(call CallContext) (int, error) {
	thread := call.thread
	coroutine := thread.coroutine(thread.self)
	if call.argumentCount != 0 {
		var err error
		if _, coroutine, err = call.coroutineArgument(0); err != nil {
			return 0, err
		}
	} else if thread == &thread.State.thread {
		coroutine = thread.coroutine(thread.mainCoroutine())
	}
	switch status := thread.statusOf(coroutine); {
	case status == "normal":
		return 0, thread.raiseText("cannot close a normal coroutine")
	case status == "running" && coroutine.thread == &thread.State.thread:
		return 0, thread.raiseText("cannot close main thread")
	case status == "running" && (thread.boundary != 0 || thread.hostDepth != 0):
		return 0, errCloseAcrossHost
	case status == "running":
		return 0, errCloseSelf
	}
	// a handler that closes another coroutine nests a go call, as a resume does.
	if thread.resumeDepth >= maximumResumeDepth && len(coroutine.thread.closing) != 0 {
		return 0, errCStackOverflow
	}
	failure, err := thread.closeCoroutine(coroutine, coroutine.thread.pendingFailure)
	if err != nil {
		return 0, err
	}
	if failure != nil {
		return call.setResults(Boolean(false), failure.value)
	}
	return call.setResults(Boolean(true))
}
