package lua

import "math"

// sweepStep sweeps about budget slots and reports whether the cycle has ended.
func (state *State) sweepStep(budget int) bool {
	cycle := &state.collection
	for budget > 0 && cycle.sweptKind <= UserdataKind {
		count := uint32(min(budget, 1<<30))
		switch cycle.sweptKind {
		case StringKind:
			cycle.position, _ = state.strings.sweepDown(cycle.position, count, func(object *stringObject) {
				delete(state.interned, object.text)
				state.release(stringOverheadBytes + len(object.text))
			})
		case TableKind:
			cycle.position, _ = state.tables.sweepDown(cycle.position, count, func(object *tableObject) {
				footprint := object.footprint()
				state.release(tableOverheadBytes + footprint)
				// a full collection that was asked for, which runs with the collector marked as
				// running, keeps nothing: it is asked for to give memory back.
				if footprint != 0 && !state.collection.running {
					state.keepStorage(object)
				}
			})
		case FunctionKind:
			cycle.position, _ = state.functions.sweepDown(cycle.position, count, func(object *functionObject) {
				state.release(object.footprint())
				if code := object.code; code != nil {
					if code.references--; code.references == 0 {
						state.release(code.bytes)
					}
				} else {
					state.libraries.collectedHostFunctions++
				}
			})
		case UserdataKind:
			cycle.position, _ = state.userdata.sweepDown(cycle.position, count, func(object *userdataObject) {
				state.release(userdataOverheadBytes + object.bytes)
			})
		case ThreadKind:
			cycle.position, _ = state.coroutines.sweepDown(cycle.position, count, func(object *coroutineObject) {
				// a closure may outlive the coroutine whose local it captured.
				thread := object.thread
				thread.closeUpvalues(0)
				state.release(coroutineOverheadBytes + cap(thread.stack)*valueBytes + cap(thread.frames)*frameBytes +
					len(thread.hostRoots)*valueBytes)
				stack, frames := thread.stack, thread.frames
				thread.stack, thread.frames = nil, nil
				// the main thread is part of the state and is no coroutine's to be given.
				if !state.collection.running && thread != &state.thread {
					state.keepThreadStorage(stack, frames)
					state.keepThread(thread)
				}
			})
		}
		budget -= int(count)
		if cycle.position == 0 {
			cycle.sweptKind++
			cycle.position = state.beginSweep(cycle.sweptKind)
		}
	}
	if cycle.sweptKind <= UserdataKind {
		return false
	}
	state.forgetCollectedNames()
	cycle.phase = collectionPaused
	cycle.threshold = state.pauseThreshold()
	if state.spare != nil {
		state.spare.share = int(min(state.memoryUsed/4, math.MaxInt32))
	}
	return true
}

// beginSweep makes the arena of a kind ready for its sweep and returns how many slots there are
// to sweep. the chunks at its high end that held nothing for a whole cycle are let go of.
func (state *State) beginSweep(kind Kind) uint32 {
	switch kind {
	case StringKind:
		return state.strings.trim()
	case TableKind:
		return state.tables.trim()
	case FunctionKind:
		return state.functions.trim()
	case ThreadKind:
		return state.coroutines.trim()
	case UserdataKind:
		return state.userdata.trim()
	}
	return 0
}

// unswept reports whether the current sweep has yet to reach a slot.
func (state *State) unswept(value Value) bool {
	cycle := &state.collection
	return cycle.phase == collectionSweeping &&
		(value.Kind() > cycle.sweptKind || value.Kind() == cycle.sweptKind && value.index() < cycle.position)
}
