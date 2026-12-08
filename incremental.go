package lua

import (
	"math"

	"github.com/magisterai/lua/internal/bytecode"
)

type collectionPhase uint8

const (
	collectionPaused collectionPhase = iota
	collectionMarking
	collectionSweeping
)

// the pacing follows c lua's incremental collector. a cycle starts when the charge reaches the
// pause parameter's share of what survived the last cycle; each further stepBytes of allocation
// then buys stepWork slots of marking or sweeping. with the default parameters the collector
// finishes before the heap doubles.
const minimumThreshold = 64 << 10

// collection is everything the collector keeps: the cycle under way, its pacing, and the tables
// it treats specially. it belongs to the state, whichever thread reaches it. outside a cycle every
// slot is unmarked. while marking, a marked slot is live; the work list holds marked objects not
// yet traversed. while sweeping, arenas are swept in order and sweptKind/position say how far.
type collection struct {
	phase     collectionPhase
	automatic bool
	// stress makes every allocating instruction run one single-slot step. tests use it to put a
	// collector step between as many pairs of writes as possible.
	stress    bool
	tracer    collector
	sweptKind Kind
	position  uint32
	threshold uint64
	// parameters are the encoded values collectgarbage("param") reads and writes. stepBytes and
	// stepWork are derived from them.
	parameters [parameterCount]uint8
	stepBytes  uint64
	stepWork   int
	// generational is the mode a program asked for. it is a name: there is one collector.
	generational bool
	// running is set while a full collection or a finalizer runs, neither of which may start another.
	running bool
	// weakTables and finalizable, the tables and userdata that have a finalizer, are what a cycle
	// treats specially. they are handles the collector does not trace, compacted when a cycle
	// begins.
	weakTables     []Value
	finalizable    []Value
	finalizerOrder uint64
	// finalizeQueue holds objects whose __gc an automatic cycle found pending. they run at the
	// next point where the interpreter can call lua, and are roots until then.
	finalizeQueue []Value
	// finalizing is the object whose finalizer a collection is running. it is a root, so that a
	// full cycle the finalizer needs when memory runs out leaves it be. the objects whose turn
	// has not come are kept by that cycle as every object with a finalizer is.
	finalizing Value
	// deferred holds what automatic finalization did since the last Collect reported it.
	deferred CollectionStats
}

// SetAutomaticCollection enables or disables collection during Lua execution. It is enabled by
// default. Collection never runs while only host code is running: a value the host holds between
// calls must be retained, and values created or received inside a callback stay alive until it returns.
func (state *State) SetAutomaticCollection(enabled bool) error {
	if state.closed {
		return ErrClosedState
	}
	state.collection.automatic = enabled
	return nil
}

// markStack marks the live part of the stack. a lua frame waiting for a call it made has
// nothing live above the called function's register: the compiler places a call's operands at
// the top of the registers in use, and the callee works on its own copy of the arguments. those
// dead registers are cleared, so that a value last held by one is collected, as C Lua does.
// every other frame is marked whole.
func (state *State) markStack(thread *executionThread) {
	tracer := &state.collection.tracer
	limit := thread.stackTop
	for position := len(thread.frames) - 1; position >= 0; position-- {
		frame := &thread.frames[position]
		first, live := frame.base-int(frame.variableCount), limit
		if position+1 == len(thread.frames) && frame.routine == nil {
			// a running host function may be working in its caller's registers.
			live = min(limit, max(frame.base+int(frame.top), thread.hostExtent))
		}
		if position+1 < len(thread.frames) && frame.routine != nil && frame.instruction > 0 {
			call := frame.routine.Instructions[frame.instruction-1]
			function := frame.base + call.Destination()
			// a frame resumed for a metamethod or a finalizer is not waiting at a call, whatever
			// instruction precedes the one it will run next: its callee returns elsewhere.
			if call.Operation().Calls() && thread.frames[position+1].returnBase == function {
				live = min(limit, function+1)
			}
		}
		for _, value := range thread.stack[first:live] {
			tracer.mark(value)
		}
		clear(thread.stack[live:limit])
		limit = first
	}
	for _, value := range thread.stack[:limit] {
		tracer.mark(value)
	}
}

func (state *State) markRoots() {
	tracer := &state.collection.tracer
	for _, value := range state.roots {
		tracer.mark(value)
	}
	state.markExecution(&state.thread)
	// every thread in the chain of resumes is running, whether or not anything refers to it.
	for thread := state.current; thread != &state.thread && thread != nil; thread = thread.resumer {
		tracer.mark(thread.self)
	}
	tracer.mark(state.thread.self)
	// a coroutine traversed earlier in the cycle may have run since, and its stack is written
	// without a barrier, so every reachable one is traversed again.
	for index := uint32(0); index < state.coroutines.count; index++ {
		if slot := state.coroutines.at(index); slot.occupied && slot.marked {
			state.markThread(&slot.value)
		}
	}
	tracer.mark(state.libraries.iterators.next)
	tracer.mark(state.libraries.iterators.array)
	tracer.mark(state.libraries.registry)
	for _, metatable := range state.sharedMetatables {
		tracer.mark(metatable)
	}
	for _, value := range state.collection.finalizeQueue {
		tracer.mark(value)
	}
	tracer.mark(state.collection.finalizing)
	if state.events != nil {
		for _, name := range state.events {
			tracer.mark(name)
		}
	}
}

// markExecution marks what a thread holds: its stack, the functions it is running, the values
// its host functions hold, and an error on its way to a handler.
func (state *State) markExecution(thread *executionThread) {
	tracer := &state.collection.tracer
	state.markStack(thread)
	for _, frame := range thread.frames {
		tracer.mark(frame.function)
	}
	for _, value := range thread.hostRoots {
		tracer.mark(value)
	}
	if failure := thread.pendingFailure; failure != nil {
		tracer.mark(failure.value)
	}
	for _, record := range thread.unwinds {
		tracer.mark(record.failure.value)
	}
}

func (state *State) markThread(coroutine *coroutineObject) {
	state.collection.tracer.mark(coroutine.function)
	if coroutine.thread != &state.thread {
		state.markExecution(coroutine.thread)
	}
}

func (state *State) beginCycle() {
	state.beginMarking()
	state.markRoots()
}

// beginMarking leaves the roots unmarked. a cycle that runs to completion at once starts here:
// finishMarking marks the roots anyway, and nothing can change between the two.
func (state *State) beginMarking() {
	state.compactTrackedTables()
	state.collection.tracer = collector{state: state, work: state.collection.tracer.work[:0]}
	state.collection.phase = collectionMarking
	state.setMarking(true)
}

// abandonCycle returns to the unmarked state from any phase.
func (state *State) abandonCycle() {
	if state.collection.phase == collectionPaused {
		return
	}
	state.strings.clearMarks()
	state.tables.clearMarks()
	state.functions.clearMarks()
	state.coroutines.clearMarks()
	state.userdata.clearMarks()
	state.collection.tracer.work = state.collection.tracer.work[:0]
	state.collection.phase = collectionPaused
	state.setMarking(false)
}

// finishMarking is the one atomic part of a cycle. the stack and the other roots carry no write
// barrier, so they are marked again here; then weak tables are settled and sweeping can begin.
// without finalize, every table that has a finalizer is kept alive and none is run: an emergency
// cycle can happen inside a callback, where another host callback must not start.
func (state *State) finishMarking(finalize bool) []finalization {
	tracer := &state.collection.tracer
	state.markRoots()
	tracer.converge()
	tracer.clearWeakValues()
	var pending []finalization
	if finalize {
		pending = state.pendingFinalizers(false)
		for _, finalizer := range pending {
			tracer.mark(finalizer.value)
		}
	} else {
		for _, value := range state.collection.finalizable {
			tracer.mark(value)
		}
	}
	tracer.converge()
	// finalization may have made previously unreachable weak tables reachable. clear their dead
	// values too, before those values' handles are swept.
	tracer.clearWeakValues()
	tracer.clearWeakKeys()
	state.collection.phase = collectionSweeping
	state.spare.age()
	state.setMarking(false)
	state.collection.sweptKind, state.collection.position = StringKind, 0
	return pending
}

// sweepStep sweeps about budget slots and reports whether the cycle has ended.
func (state *State) sweepStep(budget int) bool {
	cycle := &state.collection
	for budget > 0 && cycle.sweptKind <= UserdataKind {
		count, limit := uint32(min(budget, 1<<30)), uint32(0)
		switch cycle.sweptKind {
		case StringKind:
			limit = state.strings.count
			cycle.position, _ = state.strings.sweepRange(cycle.position, count, func(object *stringObject) {
				delete(state.interned, object.text)
				state.release(stringOverheadBytes + len(object.text))
			})
		case TableKind:
			limit = state.tables.count
			cycle.position, _ = state.tables.sweepRange(cycle.position, count, func(object *tableObject) {
				footprint := object.footprint()
				state.release(tableOverheadBytes + footprint)
				// a full collection that was asked for, which runs with the collector marked as
				// running, keeps nothing: it is asked for to give memory back.
				if footprint != 0 && !state.collection.running {
					state.keepStorage(object)
				}
			})
		case FunctionKind:
			limit = state.functions.count
			cycle.position, _ = state.functions.sweepRange(cycle.position, count, func(object *functionObject) {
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
			limit = state.userdata.count
			cycle.position, _ = state.userdata.sweepRange(cycle.position, count, func(object *userdataObject) {
				state.release(userdataOverheadBytes + object.bytes)
			})
		case ThreadKind:
			limit = state.coroutines.count
			cycle.position, _ = state.coroutines.sweepRange(cycle.position, count, func(object *coroutineObject) {
				// a closure may outlive the coroutine whose local it captured.
				thread := object.thread
				thread.closeUpvalues(0)
				state.release(coroutineOverheadBytes + cap(thread.stack)*valueBytes + cap(thread.frames)*frameBytes +
					len(thread.hostRoots)*valueBytes)
			})
		}
		budget -= int(count)
		if cycle.position >= limit {
			cycle.sweptKind, cycle.position = cycle.sweptKind+1, 0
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

// unswept reports whether the current sweep has yet to reach a slot.
func (state *State) unswept(value Value) bool {
	cycle := &state.collection
	return cycle.phase == collectionSweeping &&
		(value.Kind() > cycle.sweptKind || value.Kind() == cycle.sweptKind && value.index() >= cycle.position)
}

// born gives a new object the color its cycle needs. while marking it is marked and queued for
// traversal, because nothing else would find what it comes to reference. ahead of the sweep it is
// marked so the sweep keeps it; behind the sweep it stays unmarked like every other survivor.
func (state *State) born(value Value) {
	if state.collection.phase != collectionPaused {
		state.color(value)
	}
}

func (state *State) color(value Value) {
	if state.collection.phase == collectionMarking {
		state.collection.tracer.mark(value)
	} else if state.unswept(value) {
		state.setMark(value)
	}
}

func (state *State) setMark(value Value) {
	if marked := state.markOf(value); marked != nil {
		*marked = true
	}
}

// barrier keeps marking correct when a reference is stored into an object that may already
// have been traversed: the stored value is marked. callers test thread.marking first.
// barrier and the paced operations below stay out of line: inlined into the interpreter loop,
// their checks made every call-heavy workload 5-7% slower.
//
//go:noinline
func (state *State) barrier(value Value) {
	state.collection.tracer.mark(value)
}

// pace lets the collector work when allocation has reached the next threshold. it is called by
// allocating instructions before they allocate, when every live value is in a register or
// reachable from one.
func (thread *executionThread) pace() {
	if (thread.memoryUsed >= thread.collection.threshold || thread.collection.stress) && thread.collection.automatic {
		thread.repay()
	}
}

// maximumStepsPerPace bounds the pause after one large allocation.
const maximumStepsPerPace = 64

// repay runs one step for each stepBytes allocated since the collector last worked. most
// allocations are small and owe one step; a large one, such as a loaded chunk, owes in proportion.
func (state *State) repay() {
	steps := 1
	debt := state.memoryUsed - min(state.memoryUsed, state.collection.threshold)
	if stepBytes := state.collection.stepBytes; debt >= stepBytes && stepBytes != 0 && !state.collection.stress {
		steps = int(min(debt/stepBytes+1, maximumStepsPerPace))
	}
	for ; steps > 0 && !state.collection.running; steps-- {
		state.step()
		if state.collection.phase == collectionPaused {
			return
		}
	}
}

func (state *State) step() {
	if state.collection.running {
		return
	}
	cycle := &state.collection
	work := cycle.stepWork
	if cycle.stress {
		work = 1
	}
	if work == 0 {
		// a step size or multiplier of zero asks for a whole cycle in every step.
		state.completeCycle()
		return
	}
	switch cycle.phase {
	case collectionPaused:
		state.beginCycle()
	case collectionMarking:
		cycle.tracer.drain(work)
		if cycle.tracer.idle() {
			state.finalizeAutomatically(state.finishMarking(true))
		}
	case collectionSweeping:
		if state.sweepStep(work) {
			return
		}
	}
	cycle.threshold = state.memoryUsed + cycle.stepBytes
}

// completeCycle starts a cycle if none is under way and runs it to its end.
func (state *State) completeCycle() {
	cycle := &state.collection
	if cycle.phase == collectionPaused {
		state.beginCycle()
	}
	if cycle.phase == collectionMarking {
		cycle.tracer.drain(math.MaxInt)
		state.finalizeAutomatically(state.finishMarking(true))
	}
	for !state.sweepStep(math.MaxInt) {
	}
}

// maximumDeferredWarnings bounds the finalizer errors kept for the next Collect to report.
const maximumDeferredWarnings = 64

// finalizeAutomatically runs finalizers at the end of an automatic cycle's marking. their tables
// were marked, so they survive this cycle. what a finalizer creates is rooted only while it runs.
func (state *State) finalizeAutomatically(pending []finalization) {
	if len(pending) == 0 {
		return
	}
	thread := state.current
	roots := len(thread.hostRoots)
	state.collection.running = true
	defer func() {
		state.collection.running = false
		thread.dropRoots(roots)
	}()
	// a __gc handler has to call lua, which cannot happen inside a collector step: it is queued,
	// unregistered so that the next cycle does not find it again.
	immediate := pending[:0]
	for _, finalizer := range pending {
		if entry, found := state.registrationOf(finalizer.value); found && *entry.scripted {
			*entry.callback, *entry.scripted = nil, false
			state.collection.finalizeQueue = append(state.collection.finalizeQueue, finalizer.value)
		} else {
			immediate = append(immediate, finalizer)
		}
	}
	state.runFinalizers(immediate, &state.collection.deferred)
	if len(state.collection.deferred.Warnings) > maximumDeferredWarnings {
		state.collection.deferred.Warnings = state.collection.deferred.Warnings[:maximumDeferredWarnings]
	}
}

// reclaim finishes a full automatic cycle at once. it reports false when it is not allowed to run.
// it runs no finalizer, so it may run under one, as C Lua's emergency collection does.
func (state *State) reclaim() bool {
	if !state.collection.automatic {
		return false
	}
	state.fullCycle(false)
	return true
}

// fullCycle runs one cycle from its start to its end, abandoning any that was under way, and
// returns the finalizers it found pending. finalize is finishMarking's.
func (state *State) fullCycle(finalize bool) []finalization {
	state.abandonCycle()
	state.beginMarking()
	pending := state.finishMarking(finalize)
	for !state.sweepStep(math.MaxInt) {
	}
	return pending
}

// finalizersDue reports that __gc handlers are waiting and none is running. an allocating
// instruction that finds this after pacing reports errFinalize and runs again after them.
func (thread *executionThread) finalizersDue() bool {
	return len(thread.collection.finalizeQueue) != 0 && !thread.collection.running
}

//go:noinline
func (thread *executionThread) pacedFunction(enclosing Value, routine int) (Value, error) {
	thread.pace()
	if thread.finalizersDue() {
		return Nil(), errFinalize
	}
	return thread.plainFunction(thread.functions.at(enclosing.index()).value.code, routine), thread.memoryError()
}

//go:noinline
func (thread *executionThread) pacedClosure(enclosing Value, routine, base int) (Value, error) {
	thread.pace()
	if thread.finalizersDue() {
		return Nil(), errFinalize
	}
	return thread.closure(enclosing, routine, base), thread.memoryError()
}

//go:noinline
func (thread *executionThread) pacedTable(room int) (Value, error) {
	thread.pace()
	if thread.finalizersDue() {
		return Nil(), errFinalize
	}
	listItems, keys := bytecode.TableRoom(room)
	return thread.newTableWithRoom(listItems, keys), thread.memoryError()
}

//go:noinline
func (thread *executionThread) pacedConcatenate(left, right Value) (Value, error) {
	thread.pace()
	if thread.finalizersDue() {
		return Nil(), errFinalize
	}
	return thread.concatenate(left, right)
}
