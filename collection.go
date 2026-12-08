package lua

import (
	"errors"
	"math"
	"sort"
)

var ErrCollectionActive = errors.New("collection cannot run recursively or during state shutdown")

// Finalizer is a host callback for a table or a full userdata, set with SetFinalizer; a script's
// __gc metamethod is separate and needs none. It runs when a collection finds its object
// unreachable, which with automatic collection is during a later Call. It must not call Lua or collect. Its error is
// reported in the next Collect's Warnings.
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

// a registration is where an object keeps its finalizer: a table and a userdata each hold these
// four fields, and the collector treats the two alike through them.
type registration struct {
	callback *Finalizer
	order    *uint64
	// scripted marks a finalizer that calls lua, which an automatic cycle has to defer.
	scripted, tracked *bool
}

// registrationOf finds the finalizer fields of a live table or userdata.
func (state *State) registrationOf(value Value) (registration, bool) {
	switch value.Kind() {
	case TableKind:
		if slot := state.tables.find(value); slot != nil {
			object := &slot.value
			return registration{&object.finalizer, &object.finalizerOrder, &object.scripted, &object.finalizerTracked}, true
		}
	case UserdataKind:
		if slot := state.userdata.find(value); slot != nil {
			object := &slot.value
			return registration{&object.finalizer, &object.finalizerOrder, &object.scripted, &object.finalizerTracked}, true
		}
	}
	return registration{}, false
}

// register gives an object a finalizer and puts it among those a cycle looks at.
func (state *State) register(value Value, entry registration, finalizer Finalizer, scripted bool) {
	state.collection.finalizerOrder++
	*entry.callback, *entry.order, *entry.scripted = finalizer, state.collection.finalizerOrder, scripted
	if finalizer != nil && !*entry.tracked {
		state.collection.finalizable = append(state.collection.finalizable, value)
		*entry.tracked = true
	}
}

// SetFinalizer sets or, with nil, removes the host's finalizer of a table or a full userdata.
func (state *State) SetFinalizer(value Value, finalizer Finalizer) error {
	if err := state.validate(value); err != nil {
		return err
	}
	entry, found := state.registrationOf(value)
	if !found {
		return ErrTableExpected
	}
	state.register(value, entry, finalizer, false)
	return nil
}

// Collect finishes a full collection before returning and runs pending finalizers. A cycle that
// automatic collection had started is abandoned and restarted, so the result is exact.
func (state *State) Collect() (CollectionStats, error) {
	if state.closed {
		return CollectionStats{}, ErrClosedState
	}
	if state.collection.running {
		return CollectionStats{}, ErrCollectionActive
	}
	defer state.finishShutdown()
	// handlers an automatic cycle queued run first: they were found first. an interruption they
	// cause stops the surrounding execution when the callback that asked for this returns.
	_ = state.thread.runQueuedFinalizers()
	state.collection.running = true
	defer func() { state.collection.running = false }()
	live := func() int {
		return state.strings.live + state.tables.live + state.functions.live + state.coroutines.live +
			state.userdata.live
	}
	before := live()
	// a full collection the host or a script asked for leaves nothing kept for later.
	state.spare.drop()
	pending := state.fullCycle(true)
	stats := state.collection.deferred
	state.collection.deferred = CollectionStats{}
	stats.Released = before - live()
	state.runFinalizers(pending, &stats)
	return stats, nil
}

func (state *State) pendingFinalizers(includeLive bool) []finalization {
	var pending []finalization
	for _, value := range state.collection.finalizable {
		entry, found := state.registrationOf(value)
		if !found || *entry.callback == nil || *state.markOf(value) && !includeLive {
			continue
		}
		pending = append(pending, finalization{value: value, callback: *entry.callback, order: *entry.order})
	}
	sort.Slice(pending, func(left, right int) bool { return pending[left].order > pending[right].order })
	return pending
}

func (state *State) runFinalizers(pending []finalization, stats *CollectionStats) {
	for _, finalizer := range pending {
		// clear the old registration before running code that may register it again.
		if entry, found := state.registrationOf(finalizer.value); found {
			*entry.callback, *entry.scripted = nil, false
		}
		state.collection.finalizing = finalizer.value
		// a handler that asks for the state to be closed is stopped by that, which is no warning.
		if err := finalizer.callback(state, finalizer.value); err != nil && !errors.Is(err, ErrClosedState) {
			stats.Warnings = append(stats.Warnings, err)
		}
		stats.Finalized++
	}
	state.collection.finalizing = Nil()
}

// Close runs registered finalizers and releases state-owned storage. Call it explicitly.
func (state *State) Close() (CollectionStats, error) {
	if state.closed {
		return CollectionStats{}, nil
	}
	if state.collection.running || state.thread.executing {
		return CollectionStats{}, ErrCollectionActive
	}
	_ = state.thread.runQueuedFinalizers()
	state.collection.running = true
	stats := state.collection.deferred
	state.collection.deferred = CollectionStats{}
	state.runFinalizers(state.pendingFinalizers(true), &stats)
	finished := state.shutdown
	// nothing of a closed state is read again but its identity, which keeps its values foreign
	// to every other state.
	*state = State{owner: state.owner, closed: true}
	state.thread.State, state.current = state, &state.thread
	if finished != nil {
		finished()
	}
	return stats, nil
}

// finishShutdown closes a state that a function asked to be closed, once the call the host made
// is over and nothing of the script is running.
func (state *State) finishShutdown() {
	if state.shutdown == nil || state.closed || state.thread.executing || state.collection.running {
		return
	}
	_, _ = state.Close()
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
	case UserdataKind:
		if slot := tracer.state.userdata.find(value); slot != nil {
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
	marked := tracer.state.markOf(value)
	return marked != nil && *marked
}

func weakCollectible(value Value) bool {
	// Lua strings have value identity and do not disappear solely because an edge is weak.
	return value.Kind() == TableKind || value.Kind() == FunctionKind || value.Kind() == ThreadKind ||
		value.Kind() == UserdataKind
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
		case UserdataKind:
			userdata := &tracer.state.userdata.find(value).value
			tracer.mark(userdata.metatable)
			for _, kept := range userdata.userValues {
				tracer.mark(kept)
			}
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
		for _, handle := range tracer.state.collection.weakTables {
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
	for _, handle := range tracer.state.collection.weakTables {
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
	for _, handle := range tracer.state.collection.weakTables {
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
