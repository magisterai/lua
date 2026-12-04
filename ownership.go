package lua

import (
	"errors"
	"io"
	"os"
	"sync/atomic"
)

var (
	ErrInvalidValue = errors.New("invalid, stale, or foreign Lua value")
	ErrClosedState  = errors.New("Lua state is closed")
	ErrReleasedRoot = errors.New("Lua reference has been released")
	nextOwner       atomic.Uint64
)

type stringObject struct{ text string }

// State is an experimental execution and object-ownership domain. Its methods require one execution owner.
type State struct {
	owner      uint64
	closed     bool
	strings    arena[stringObject]
	tables     arena[tableObject]
	functions  arena[functionObject]
	coroutines arena[coroutineObject]
	// current is the thread that is running: the main one, or the coroutine resumed last.
	current         *executionThread
	interned        map[string]Value
	roots           map[uint64]Value
	nextRoot        uint64
	finalizerOrder  uint64
	weakTables      []Value
	finalizerTables []Value
	collecting      bool
	iterators       baseIterators
	utf8            utf8Iterators
	// globals is the environment the base library was last opened in: load's default environment.
	globals  Value
	output   io.Writer
	warnings warnings
	// functionNames names library functions by where they were installed, for error messages
	// about a function called from host code.
	functionNames map[Value]string
	// stringMetatable is the metatable every string shares once the string library is open.
	stringMetatable Value
	// stringArithmetic holds the library's arithmetic metamethods as installed, by event. they
	// are only compared with, so they are not roots: a handle to a collected function equals no
	// live value.
	stringArithmetic [eventCount]Value
	matchers         []*patternMatcher
	random           randomState
	// the slot of the string metatable that held __index when it was last looked up.
	stringIndexSlot, stringIndexStorage *tableEntry
	events                              *[eventCount]Value
	cycle                               collectionCycle
	// finalizeQueue holds tables whose __gc an automatic cycle found pending. they run at the
	// next point where the interpreter can call lua, and are roots until then.
	finalizeQueue []Value
	// deferred holds what automatic finalization did since the last Collect reported it.
	deferred    CollectionStats
	memoryUsed  uint64
	memoryLimit uint64
	thread      executionThread
}

func NewState() *State {
	owner := nextOwner.Add(1)
	if owner >= 1<<56 {
		panic("Lua state identities exhausted")
	}
	state := &State{
		owner: owner, interned: make(map[string]Value), roots: make(map[uint64]Value),
		cycle:  collectionCycle{automatic: true, threshold: minimumThreshold},
		output: os.Stdout,
	}
	state.thread = executionThread{State: state, instructionLimit: 1_000_000, frameLimit: 200_000}
	state.current = &state.thread
	state.resetCollectionParameters()
	return state
}

func (state *State) validate(value Value) error {
	if state.closed {
		return ErrClosedState
	}
	if !value.isObject() {
		return nil
	}
	if value.owner() != state.owner {
		return ErrInvalidValue
	}
	valid := false
	switch value.Kind() {
	case StringKind:
		valid = state.strings.find(value) != nil
	case TableKind:
		valid = state.tables.find(value) != nil
	case FunctionKind:
		valid = state.functions.find(value) != nil
	case ThreadKind:
		valid = state.coroutines.find(value) != nil
	}
	if !valid {
		return ErrInvalidValue
	}
	return nil
}

func (state *State) String(text string) (Value, error) {
	if state.closed {
		return Nil(), ErrClosedState
	}
	if err := state.reserveForHost(len(text)); err != nil {
		return Nil(), err
	}
	return state.hold(state.intern(text)), nil
}

func (state *State) intern(text string) Value {
	if value, found := state.interned[text]; found {
		if state.unswept(value) {
			// the string may be garbage the sweep has not reached. it is in use again.
			state.setMark(value)
		}
		return value
	}
	value := state.strings.allocate(stringObject{text: text}, StringKind, state.owner)
	state.interned[text] = value
	state.charge(stringOverheadBytes + len(text))
	state.born(value)
	return value
}

func (state *State) Text(value Value) (string, error) {
	slot := resolveSlot(state, &state.strings, value, StringKind)
	if slot == nil {
		return "", state.objectError(value, ErrStringExpected)
	}
	return slot.value.text, nil
}

// Reference explicitly roots a value in its state. Close it when the host no longer needs the value.
type Reference struct {
	state *State
	index uint64
}

func (state *State) Retain(value Value) (*Reference, error) {
	if err := state.validate(value); err != nil {
		return nil, err
	}
	state.nextRoot++
	if state.nextRoot == 0 {
		panic("Lua root identities exhausted")
	}
	state.roots[state.nextRoot] = value
	return &Reference{state: state, index: state.nextRoot}, nil
}

func (reference *Reference) Value() (Value, error) {
	if reference == nil || reference.state == nil {
		return Nil(), ErrReleasedRoot
	}
	if reference.state.closed {
		return Nil(), ErrClosedState
	}
	value, found := reference.state.roots[reference.index]
	if !found {
		return Nil(), ErrReleasedRoot
	}
	return value, nil
}

func (reference *Reference) Close() {
	if reference != nil && reference.state != nil {
		delete(reference.state.roots, reference.index)
		reference.state = nil
	}
}

type ObjectCounts struct {
	Strings   int
	Tables    int
	Functions int
}

func (state *State) Objects() ObjectCounts {
	return ObjectCounts{state.strings.live, state.tables.live, state.functions.live}
}
