package lua

import "errors"

// errFinalize asks the interpreter to run queued __gc handlers before the instruction that
// noticed them allocates. it never leaves this package.
var errFinalize = errors.New("finalizers are pending")

// scriptedFinalizer is the finalizer of an object whose metatable had __gc when it was assigned.
// it calls whatever __gc the object's metatable holds when it runs.
func scriptedFinalizer(state *State, value Value) error {
	warning, interruption := state.thread.callFinalizer(value)
	if interruption != nil {
		return interruption
	}
	return warning
}

// markForFinalization registers a table or a userdata when it receives a metatable with a __gc
// field. as in C Lua, adding the field to the metatable afterwards does not register it.
func (state *State) markForFinalization(value Value, metatable *tableObject) {
	entry, found := state.registrationOf(value)
	if !found || *entry.callback != nil || metatable.get(state.events[eventFinalize]).Kind() == NilKind {
		return
	}
	state.register(value, entry, scriptedFinalizer, true)
}

// callFinalizer runs an object's __gc handler. an error it raises is a warning; an interruption of
// the surrounding execution is returned separately so that it can stop that execution.
func (thread *executionThread) callFinalizer(value Value) (warning, interruption error) {
	handler := thread.handler(value, eventFinalize)
	if handler.Kind() != FunctionKind {
		return nil, nil
	}
	executing, outer := thread.executing, thread.finalizing
	thread.finalizing = len(thread.frames) + 1
	err := thread.nestedCall(handler, value)
	thread.finalizing = outer
	if err == nil {
		return nil, nil
	}
	if executing && thread.interrupted != nil {
		return nil, thread.interrupted
	}
	var raised *Error
	if errors.As(err, &raised) {
		// the error is a warning to whoever listens for them, in the reference's words.
		message := "error object is not a string"
		if value, invalid := raised.Value(); invalid == nil && value.Kind() == StringKind {
			message = thread.strings.at(value.index()).value.text
		}
		thread.warn("error in __gc (" + message + ")")
		raised.Close()
	}
	return err, nil
}

// runQueuedFinalizers runs the __gc handlers an automatic cycle found. the collector does not
// step while a handler runs, as in C Lua, so a handler cannot start another round of them.
func (thread *executionThread) runQueuedFinalizers() error {
	if thread.collection.running {
		return nil
	}
	for len(thread.collection.finalizeQueue) != 0 {
		value := thread.collection.finalizeQueue[0]
		thread.collection.finalizeQueue = thread.collection.finalizeQueue[1:]
		thread.collection.running = true
		warning, interruption := thread.callFinalizer(value)
		thread.collection.running = false
		thread.collection.deferred.Finalized++
		if interruption != nil {
			return interruption
		}
		if warning != nil && len(thread.collection.deferred.Warnings) < maximumDeferredWarnings {
			thread.collection.deferred.Warnings = append(thread.collection.deferred.Warnings, warning)
		}
	}
	thread.collection.finalizeQueue = nil
	return nil
}
