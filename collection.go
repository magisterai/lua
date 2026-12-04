package lua

import (
	"errors"
	"math"
	"sort"
)

var ErrCollectionActive = errors.New("collection cannot run recursively or during state shutdown")

// Finalizer is an experimental host callback, not yet a Lua __gc metamethod. It runs when a
// collection finds its table unreachable, which with automatic collection is during a later Call.
// It must not call Lua or collect. Its error is reported in the next Collect's Warnings.
type Finalizer func(*State, Value) error

type CollectionStats struct {
	Released  int
	Finalized int
	Warnings  []error
}

type finalization struct {
	value    Value
	callback Finalizer
	order    uint64
}

func (state *State) SetFinalizer(tableValue Value, finalizer Finalizer) error {
	table, err := state.table(tableValue)
	if err != nil {
		return err
	}
	state.finalizerOrder++
	table.finalizer, table.finalizerOrder = finalizer, state.finalizerOrder
	if finalizer != nil && !table.finalizerTracked {
		state.finalizerTables = append(state.finalizerTables, tableValue)
		table.finalizerTracked = true
	}
	return nil
}

// Collect finishes a full collection before returning and runs pending finalizers. A cycle that
// automatic collection had started is abandoned and restarted, so the result is exact.
func (state *State) Collect() (CollectionStats, error) {
	if state.closed {
		return CollectionStats{}, ErrClosedState
	}
	if state.collecting {
		return CollectionStats{}, ErrCollectionActive
	}
	// handlers an automatic cycle queued run first: they were found first. an interruption they
	// cause stops the surrounding execution when the callback that asked for this returns.
	_ = state.thread.runQueuedFinalizers()
	state.collecting = true
	defer func() { state.collecting = false }()
	live := func() int {
		return state.strings.live + state.tables.live + state.functions.live + state.coroutines.live
	}
	before := live()
	state.abandonCycle()
	state.beginMarking()
	pending := state.finishMarking(true)
	for !state.sweepStep(math.MaxInt) {
	}
	stats := state.deferred
	state.deferred = CollectionStats{}
	stats.Released = before - live()
	state.runFinalizers(pending, &stats)
	return stats, nil
}

func (state *State) pendingFinalizers(includeLive bool) []finalization {
	var pending []finalization
	for _, value := range state.finalizerTables {
		slot := state.tables.find(value)
		if slot == nil || slot.value.finalizer == nil || slot.marked && !includeLive {
			continue
		}
		pending = append(pending, finalization{
			value:    value,
			callback: slot.value.finalizer, order: slot.value.finalizerOrder,
		})
	}
	sort.Slice(pending, func(left, right int) bool { return pending[left].order > pending[right].order })
	return pending
}

func (state *State) runFinalizers(pending []finalization, stats *CollectionStats) {
	for _, finalizer := range pending {
		slot := state.tables.find(finalizer.value)
		// Clear the old registration before running code that may register it again.
		slot.value.finalizer, slot.value.scripted = nil, false
		if err := finalizer.callback(state, finalizer.value); err != nil {
			stats.Warnings = append(stats.Warnings, err)
		}
		stats.Finalized++
	}
}

// Close runs registered finalizers and releases state-owned storage. Call it explicitly.
func (state *State) Close() (CollectionStats, error) {
	if state.closed {
		return CollectionStats{}, nil
	}
	if state.collecting || state.thread.executing {
		return CollectionStats{}, ErrCollectionActive
	}
	_ = state.thread.runQueuedFinalizers()
	state.collecting = true
	stats := state.deferred
	state.deferred = CollectionStats{}
	state.runFinalizers(state.pendingFinalizers(true), &stats)
	state.closed, state.collecting = true, false
	state.strings = arena[stringObject]{}
	state.tables = arena[tableObject]{}
	state.functions = arena[functionObject]{}
	state.coroutines, state.current = arena[coroutineObject]{}, &state.thread
	state.interned, state.roots, state.thread.stack, state.thread.frames = nil, nil, nil, nil
	state.thread.openUpvalues, state.thread.argumentScratch, state.thread.closing = nil, nil, nil
	state.weakTables, state.finalizerTables, state.finalizeQueue = nil, nil, nil
	state.stringIndexSlot, state.stringIndexStorage = nil, nil
	state.thread.hostRoots, state.thread.pendingFailure = nil, nil
	state.memoryUsed = 0
	return stats, nil
}

type collector struct {
	state *State
	work  []Value
	codes map[*loadedCode]bool
	// partial is the table whose traversal a step's budget interrupted. it stays marked and off
	// the work list, and is always continued before anything else.
	partial tableTraversal
}

// tableTraversal is a position in a table's array and then its hash slots. the storage pointers
// detect a repartition, which moves entries without a write barrier: traversal then starts over.
// a write into the same storage needs no such care, because the barrier marks what it stores.
type tableTraversal struct {
	table    Value
	array    *Value
	slots    *tableEntry
	position int
}

// traversalChunk is the least a step traverses of a table, whatever is left of its budget. a
// small table is then finished by the step that reaches it, so marking always outpaces a program
// that allocates one small object per step.
const traversalChunk = 64

func (tracer *collector) idle() bool {
	return len(tracer.work) == 0 && tracer.partial.table.Kind() == NilKind
}

func (tracer *collector) mark(value Value) bool {
	if !value.isObject() || value.owner() != tracer.state.owner {
		return false
	}
	var marked *bool
	switch value.Kind() {
	case StringKind:
		if slot := tracer.state.strings.find(value); slot != nil {
			marked = &slot.marked
		}
	case TableKind:
		if slot := tracer.state.tables.find(value); slot != nil {
			marked = &slot.marked
		}
	case FunctionKind:
		if slot := tracer.state.functions.find(value); slot != nil {
			marked = &slot.marked
		}
	case ThreadKind:
		if slot := tracer.state.coroutines.find(value); slot != nil {
			marked = &slot.marked
		}
	}
	if marked == nil || *marked {
		return false
	}
	*marked = true
	tracer.work = append(tracer.work, value)
	return true
}

func (tracer *collector) marked(value Value) bool {
	if !value.isObject() {
		return true
	}
	switch value.Kind() {
	case StringKind:
		slot := tracer.state.strings.find(value)
		return slot != nil && slot.marked
	case TableKind:
		slot := tracer.state.tables.find(value)
		return slot != nil && slot.marked
	case FunctionKind:
		slot := tracer.state.functions.find(value)
		return slot != nil && slot.marked
	case ThreadKind:
		slot := tracer.state.coroutines.find(value)
		return slot != nil && slot.marked
	default:
		return false
	}
}

func weakCollectible(value Value) bool {
	// Lua strings have value identity and do not disappear solely because an edge is weak.
	return value.Kind() == TableKind || value.Kind() == FunctionKind || value.Kind() == ThreadKind
}

// drain traverses gray objects until the work list is empty or about budget slots were visited.
func (tracer *collector) drain(budget int) {
	for budget > 0 {
		if tracer.partial.table.Kind() != NilKind {
			budget = min(budget, tracer.traverse(max(budget, traversalChunk)))
			continue
		}
		if len(tracer.work) == 0 {
			return
		}
		value := tracer.work[len(tracer.work)-1]
		tracer.work = tracer.work[:len(tracer.work)-1]
		budget--
		switch value.Kind() {
		case ThreadKind:
			tracer.state.markThread(&tracer.state.coroutines.find(value).value)
		case FunctionKind:
			function := &tracer.state.functions.find(value).value
			if function.code != nil && !tracer.codes[function.code] {
				if tracer.codes == nil {
					tracer.codes = make(map[*loadedCode]bool)
				}
				tracer.codes[function.code] = true
				for _, routine := range function.code.routines {
					for _, constant := range routine.constants {
						tracer.mark(constant)
					}
				}
			}
			for _, capture := range function.upvalues {
				tracer.mark(capturedValue(capture))
			}
		case TableKind:
			tracer.mark(tracer.state.tables.find(value).value.metatable)
			tracer.partial = tableTraversal{table: value}
			budget = min(budget, tracer.traverse(max(budget, traversalChunk)))
		}
	}
}

func storage[Element any](elements []Element) *Element {
	if len(elements) == 0 {
		return nil
	}
	return &elements[0]
}

// traverse marks up to budget slots of the partial table and returns the budget left over.
func (tracer *collector) traverse(budget int) int {
	partial := &tracer.partial
	table := &tracer.state.tables.find(partial.table).value
	array, slots := table.array, table.entries.slots
	if partial.array != storage(array) || partial.slots != storage(slots) {
		partial.array, partial.slots, partial.position = storage(array), storage(slots), 0
	}
	position := partial.position
	for ; position < len(array) && budget > 0; position, budget = position+1, budget-1 {
		if element := array[position]; !table.weakValues || !weakCollectible(element) {
			tracer.mark(element)
		}
	}
	for ; position < len(array)+len(slots) && budget > 0; position, budget = position+1, budget-1 {
		entry := slots[position-len(array)]
		if entry.value.Kind() == NilKind {
			continue
		}
		key, element := entry.key, entry.value
		if !table.weakKeys || !weakCollectible(key) {
			tracer.mark(key)
		}
		strongValue := !table.weakValues && (!table.weakKeys || tracer.marked(key))
		if strongValue || !weakCollectible(element) {
			tracer.mark(element)
		}
	}
	if position >= len(array)+len(slots) {
		*partial = tableTraversal{}
	} else {
		partial.position = position
	}
	return budget
}

func (tracer *collector) converge() {
	for {
		tracer.drain(math.MaxInt)
		changed := false
		for _, handle := range tracer.state.weakTables {
			slot := tracer.state.tables.find(handle)
			if slot == nil || !slot.marked || !slot.value.weakKeys || slot.value.weakValues {
				continue
			}
			for _, entry := range slot.value.entries.slots {
				if entry.value.Kind() == NilKind {
					continue
				}
				key, value := entry.key, entry.value
				if tracer.marked(key) && tracer.mark(value) {
					changed = true
				}
			}
		}
		if !changed {
			return
		}
	}
}

func (tracer *collector) clearWeakValues() {
	for _, handle := range tracer.state.weakTables {
		slot := tracer.state.tables.find(handle)
		if slot == nil || !slot.marked || !slot.value.weakValues {
			continue
		}
		for position, value := range slot.value.array {
			if weakCollectible(value) && !tracer.marked(value) {
				slot.value.array[position] = Nil()
			}
		}
		for position, entry := range slot.value.entries.slots {
			if entry.value.Kind() == NilKind {
				continue
			}
			value := entry.value
			if weakCollectible(value) && !tracer.marked(value) {
				slot.value.entries.remove(position)
			}
		}
	}
}

func (tracer *collector) clearWeakKeys() {
	for _, handle := range tracer.state.weakTables {
		slot := tracer.state.tables.find(handle)
		if slot == nil || !slot.marked || !slot.value.weakKeys {
			continue
		}
		for position, entry := range slot.value.entries.slots {
			if entry.value.Kind() == NilKind {
				continue
			}
			key := entry.key
			if weakCollectible(key) && !tracer.marked(key) {
				slot.value.entries.remove(position)
			}
		}
	}
}
