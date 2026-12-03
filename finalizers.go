package lua

import "errors"

// errFinalize asks the interpreter to run queued __gc handlers before the instruction that
// noticed them allocates. it never leaves this package.
var errFinalize = errors.New("finalizers are pending")

// scriptedFinalizer is the finalizer of a table whose metatable had __gc when it was assigned.
// it calls whatever __gc the table's metatable holds when it runs.
func scriptedFinalizer(state *State, value Value) error {
	warning, interruption := state.thread.callFinalizer(value)
	if interruption != nil {
		return interruption
	}
	return warning
}

// markForFinalization registers a table when it receives a metatable with a __gc field. as in
// C Lua, adding the field to the metatable afterwards does not register the table.
func (state *State) markForFinalization(tableValue Value, table, metatable *tableObject) {
	if table.finalizer != nil || metatable.get(state.events[eventFinalize]).Kind() == NilKind {
		return
	}
	state.finalizerOrder++
	table.finalizer, table.finalizerOrder, table.scripted = scriptedFinalizer, state.finalizerOrder, true
	if !table.finalizerTracked {
		state.finalizerTables = append(state.finalizerTables, tableValue)
		table.finalizerTracked = true
	}
}

// callFinalizer runs a table's __gc handler. an error it raises is a warning; an interruption of
// the surrounding execution is returned separately so that it can stop that execution.
func (thread *executionThread) callFinalizer(value Value) (warning, interruption error) {
	handler := thread.handler(value, eventFinalize)
	if handler.Kind() != FunctionKind {
		return nil, nil
	}
	executing := thread.executing
	err := thread.nestedCall(handler, value)
	if err == nil {
		return nil, nil
	}
	if executing && (thread.interrupted != nil || errors.Is(err, ErrHostCallLimit)) {
		if thread.interrupted == nil {
			thread.interrupted = err
		}
		return nil, thread.interrupted
	}
	var raised *LuaError
	if errors.As(err, &raised) {
		raised.Close()
	}
	return err, nil
}

// runQueuedFinalizers runs the __gc handlers an automatic cycle found. the collector does not
// step while a handler runs, as in C Lua, so a handler cannot start another round of them.
func (thread *executionThread) runQueuedFinalizers() error {
	if thread.collecting {
		return nil
	}
	for len(thread.finalizeQueue) != 0 {
		value := thread.finalizeQueue[0]
		thread.finalizeQueue = thread.finalizeQueue[1:]
		thread.collecting = true
		warning, interruption := thread.callFinalizer(value)
		thread.collecting = false
		thread.deferred.Finalized++
		if interruption != nil {
			return interruption
		}
		if warning != nil && len(thread.deferred.Warnings) < maximumDeferredWarnings {
			thread.deferred.Warnings = append(thread.deferred.Warnings, warning)
		}
	}
	thread.finalizeQueue = nil
	return nil
}
