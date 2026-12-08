// Package lua is an implementation of Lua 5.5 for embedding in a Go program.
//
// A host compiles source to a Program, which belongs to no state and can be shared. A State is
// one Lua world: its heap, its threads, and its limits on instructions, call depth and memory. A
// state starts with no library. NewEnvironment makes the table of globals a script runs with from
// the libraries the host lists, whole or in part: Base, Coroutine, Debug and Package here, the
// string, table, math and utf8 libraries of package library, and the host's own. The host then loads a program with
// that environment and calls the function it gets.
//
// A Value is a number, a boolean or nil held inline, or a handle to an object of one state. A
// handle is borrowed: the collector may free the object once nothing in Lua reaches it, so a host
// that keeps one between calls retains it with State.Retain. A host function receives a
// CallContext, through which it reads and checks arguments, returns results, reads and writes
// values as a script would, calls back into Lua, raises errors, and charges the work it does to
// the instruction budget. The libraries of package library are written with that interface alone.
// An error that leaves Lua is an *Error holding the value raised.
//
// A state is for one goroutine at a time. Scripts run on an explicit stack of frames, never on
// the Go stack, so a deep recursion or a runaway loop ends in an error the host can handle. A
// call given a context with CallWithContext also ends when the context is cancelled or its
// deadline passes.
package lua

import (
	"errors"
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

// State is one Lua world: a heap of objects, the threads that run in it, and its limits. Values of one
// state mean nothing in another. A state is not safe for concurrent use: one goroutine at a time may call it.
type State struct {
	owner  uint64
	closed bool

	// the heap: every object lives in the arena of its kind, and a string is found by its text.
	strings    arena[stringObject]
	tables     arena[tableObject]
	functions  arena[functionObject]
	coroutines arena[coroutineObject]
	userdata   arena[userdataObject]
	interned   map[string]Value
	// memoryUsed is what the heap and the stacks are charged for; memoryLimit bounds it unless zero.
	memoryUsed  uint64
	memoryLimit uint64
	collection  collection

	// roots are the values the host holds through a Reference.
	roots    map[uint64]Value
	nextRoot uint64

	// thread is the main thread. current is the one running: the main one, or the coroutine
	// resumed last.
	thread  executionThread
	current *executionThread

	// events are the names of the metamethods, interned once a metatable is first assigned.
	events *[eventCount]Value
	// sharedMetatables are the metatables that all values of one kind share, by kind: strings
	// have one once the string library is open, and the debug library can give one to any other
	// type. a table has its own, so that slot is unused. the two kinds of number have the same.
	sharedMetatables [LightUserdataKind + 1]Value
	libraries        libraryState

	// watches are the contexts of the calls in progress, outermost first, and watched is how
	// many of them can be done.
	watches []*contextWatch
	watched int
	// spareWatch is the watch of a call that has returned, kept for the next one.
	spareWatch *contextWatch
	// stopped is the stack at which an error nothing catches stopped the call in progress.
	stopped *stackTrace
	// shutdown is set once a function has asked for the state to be closed, and is what to do
	// when it has been.
	shutdown func()
	// hostHandler is the message handler a host function gave the call it is making,
	// handlerThread the thread the function runs in, and handlerDepth how many frames that
	// thread had then. they are here and not in the thread, which the fields of a state that
	// the interpreter reads come after: a thread that grows moves them.
	hostHandler   Value
	handlerThread *executionThread
	handlerDepth  int
	// spare is the storage of freed tables, which the next ones are made of.
	spare *spareStorage
}

func NewState() *State {
	owner := nextOwner.Add(1)
	if owner >= 1<<56 {
		panic("Lua state identities exhausted")
	}
	state := &State{
		owner: owner, interned: make(map[string]Value), roots: make(map[uint64]Value),
		collection: collection{automatic: true, threshold: minimumThreshold},
		libraries:  libraryState{output: os.Stdout},
	}
	state.thread = executionThread{State: state, instructionLimit: 1_000_000, frameLimit: 200_000}
	state.current = &state.thread
	state.resetCollectionParameters()
	return state
}

// locate takes a handle of this state to the collector's flags for it when its kind is not known:
// it returns the flags of the chunk that holds the object and the object's bit in them, and a bit
// of zero when the object is gone. the collector's own marking, which is the busiest such place,
// repeats the switch.
func (state *State) locate(value Value) (*chunkFlags, uint32) {
	switch value.Kind() {
	case StringKind:
		return state.strings.locate(value)
	case TableKind:
		return state.tables.locate(value)
	case FunctionKind:
		return state.functions.locate(value)
	case ThreadKind:
		return state.coroutines.locate(value)
	case UserdataKind:
		return state.userdata.locate(value)
	}
	return nil, 0
}

// exists reports whether a handle of this state names an object that is still there.
func (state *State) exists(value Value) bool {
	switch value.Kind() {
	case StringKind:
		return state.strings.find(value) != nil
	case TableKind:
		return state.tables.find(value) != nil
	case FunctionKind:
		return state.functions.find(value) != nil
	case ThreadKind:
		return state.coroutines.find(value) != nil
	case UserdataKind:
		return state.userdata.find(value) != nil
	}
	return false
}

// isMarked reports whether the collector has marked the object a handle names. one that is gone
// is not marked.
func (state *State) isMarked(value Value) bool {
	flags, bit := state.locate(value)
	return bit != 0 && flags.marked&bit != 0
}

// validate is short enough to inline, so that checking a number or a boolean, which most values
// passed in are, costs a comparison and no call.
func (state *State) validate(value Value) error {
	if value.Kind() >= StringKind || state.closed {
		return state.validateObject(value)
	}
	return nil
}

func (state *State) validateObject(value Value) error {
	if state.closed {
		return ErrClosedState
	}
	if !value.isObject() {
		return nil
	}
	if value.owner() != state.owner {
		return ErrInvalidValue
	}
	if !state.exists(value) {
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
	return state.internNew(text)
}

// internNew makes the string object of a text that has none.
func (state *State) internNew(text string) Value {
	value := state.strings.allocate(stringObject{text: text}, StringKind, state.owner)
	state.interned[text] = value
	state.charge(stringOverheadBytes + len(text))
	state.born(value)
	return value
}

// internBytes is intern for a text built in a buffer, which is copied only if no string has it:
// a string made of pieces is very often one that exists, and then nothing is allocated. room is
// asked for only when a new string is to be made.
func (state *State) internBytes(text []byte) (Value, error) {
	if value, found := state.interned[string(text)]; found {
		if state.unswept(value) {
			state.setMark(value)
		}
		return value, nil
	}
	if err := state.reserve(len(text)); err != nil {
		return Nil(), err
	}
	return state.internNew(string(text)), nil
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
