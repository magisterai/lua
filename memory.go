package lua

import (
	"errors"
	"fmt"
)

var ErrMemoryLimit = errors.New("memory limit exceeded")

// accounting sizes are fixed estimates, not measurements of the go heap. each is at least
// the size of the storage it stands for, so the limit errs toward refusing.
const (
	valueBytes          = 16
	tableEntryBytes     = 2 * valueBytes
	stringOverheadBytes = 64
	tableOverheadBytes  = 128
	functionBytes       = 64
	routineBytes        = 128
	frameBytes          = 64
	captureBytes        = 32
)

// SetMemoryLimit bounds the bytes charged to this state's strings, tables, functions, and value
// stack. zero removes the limit. garbage stays charged until a collection releases it.
func (state *State) SetMemoryLimit(bytes uint64) error {
	if state.closed {
		return ErrClosedState
	}
	if state.thread.executing {
		return fmt.Errorf("limits must be changed outside execution")
	}
	state.memoryLimit = bytes
	return nil
}

func (state *State) MemoryUsage() (used, limit uint64) { return state.memoryUsed, state.memoryLimit }

func (state *State) charge(bytes int) { state.memoryUsed += uint64(bytes) }

func (state *State) release(bytes int) { state.memoryUsed -= uint64(bytes) }

func (state *State) memoryError() error {
	if state.memoryLimit != 0 && state.memoryUsed > state.memoryLimit {
		return ErrMemoryLimit
	}
	return nil
}

// reserve refuses an allocation whose size is known before it is made.
func (state *State) reserve(bytes int) error {
	if state.memoryLimit != 0 && state.memoryUsed+uint64(bytes) > state.memoryLimit {
		return ErrMemoryLimit
	}
	return nil
}

// reserveForHost is reserve for the allocating host API. inside a callback every value the host
// holds is rooted, so a full collection may run before the allocation is refused.
func (state *State) reserveForHost(bytes int) error {
	if state.memoryLimit != 0 && state.memoryUsed+uint64(bytes) > state.memoryLimit {
		return state.reserveAfterCollection(bytes)
	}
	return nil
}

func (state *State) reserveAfterCollection(bytes int) error {
	if state.thread.executing && state.reclaim() {
		return state.reserve(bytes)
	}
	return ErrMemoryLimit
}

func (table *tableObject) footprint() int {
	return cap(table.array)*valueBytes + len(table.entries.slots)*tableEntryBytes
}

func (function *functionObject) footprint() int {
	return functionBytes + len(function.upvalues)*captureBytes
}

func (state *State) newFunction(function functionObject) Value {
	if code := function.code; code != nil {
		if code.references == 0 {
			state.charge(code.bytes)
		}
		code.references++
	}
	state.charge(function.footprint())
	value := state.functions.allocate(function, FunctionKind, state.owner)
	state.born(value)
	return value
}

// exhaustion names the limit behind a spent budget. stack growth cannot return an error
// through its inlined caller, so growStack spends the budget instead and execution stops here.
func (thread *executionThread) exhaustion() error {
	if suspended := thread.suspended; suspended != 0 {
		// the growth has happened and the frame is entered, so every live value is reachable.
		// if a full collection makes room for it, execution continues where it stopped.
		thread.suspended = 0
		if thread.stackExhausted {
			thread.stackExhausted, thread.remaining = false, suspended
			return thread.overflowAtCaller()
		}
		if thread.memoryError() == nil || thread.reclaim() && thread.memoryError() == nil {
			thread.remaining = suspended
			return errResume
		}
	}
	if err := thread.memoryError(); err != nil {
		return err
	}
	return ErrInstructionLimit
}

func (thread *executionThread) suspend() {
	if thread.remaining != 0 {
		thread.suspended, thread.remaining = thread.remaining, 0
	}
}

// store is the accounted table write. growth is charged after it happens, so one write can
// exceed the limit by the storage that write allocated.
func (state *State) store(table *tableObject, key, value Value) error {
	if state.thread.marking {
		state.barrier(key)
		state.barrier(value)
	}
	if slot := table.arraySlot(key); slot != nil {
		*slot = value
		return nil
	}
	if length := len(table.array); key.Kind() == IntegerKind && key.payload == uint64(length)+1 &&
		length < cap(table.array) && table.entries.live == 0 && value.Kind() != NilKind {
		// an append into storage already charged for: set's own rule, without the accounting.
		table.array = table.array[:length+1]
		table.array[length] = value
		return nil
	}
	before := table.footprint()
	table.set(key, value)
	if after := table.footprint(); after != before {
		state.memoryUsed += uint64(after - before)
		return state.memoryError()
	}
	return nil
}
