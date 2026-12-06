package lua

import (
	"errors"
	"fmt"
)

var ErrMemoryLimit = errors.New("memory limit exceeded")

// ErrTooLarge is the error for one string or table too large to build, whatever the memory limit:
// a script sees C Lua's "not enough memory". It is an ordinary error, which pcall catches, unlike
// ErrMemoryLimit.
var ErrTooLarge error = &runtimeError{message: "not enough memory"}

// MaximumStringBytes bounds one string a library function builds. a larger request fails with
// ErrTooLarge, as an allocation fails in C Lua, before go is asked for the memory.
const MaximumStringBytes = 1 << 30

var errTableOverflow = &runtimeError{message: "table overflow", cause: ErrTooLarge}

// accounting sizes are fixed estimates, not measurements of the go heap. each is at least
// the size of the storage it stands for, so the limit errs toward refusing.
const (
	valueBytes            = 16
	tableEntryBytes       = 2 * valueBytes
	stringOverheadBytes   = 64
	tableOverheadBytes    = 128
	userdataOverheadBytes = 96
	functionBytes         = 64
	routineBytes          = 128
	frameBytes            = 64
	captureBytes          = 32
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

// exhaustion names the limit behind a spent budget, for a thread that stopped before an
// instruction. a lua function that is stopped for good, by a limit or a context, is left standing
// at the instruction it would have run. an error and a traceback place a frame by the
// instruction before the one it stands at, which is the one that ran last only where nothing
// jumped: a script stopped at the head of a loop was placed on the line before the loop.
//
// it is kept out of line: the interpreter's loop calls it, and is laid out as it was.
//
//go:noinline
func (thread *executionThread) exhaustion() error {
	err := thread.spent()
	if err != errResume && executionInterrupted(err) {
		if frame := &thread.frames[len(thread.frames)-1]; frame.routine != nil {
			frame.instruction++
		}
	}
	return err
}

// spent is why the budget is spent. stack growth cannot return an error through its inlined
// caller, so growStack spends the budget instead and execution stops here.
func (thread *executionThread) spent() error {
	if suspended := thread.suspended; suspended != 0 {
		// the growth has happened and the frame is entered, so every live value is reachable.
		// if a full collection makes room for it, execution continues where it stopped.
		thread.suspended = 0
		if thread.stackExhausted {
			thread.stackExhausted, thread.remaining = false, suspended
			thread.armSlice()
			return thread.overflowAtCaller()
		}
		if thread.memoryError() == nil || thread.reclaim() && thread.memoryError() == nil {
			thread.remaining = suspended
			thread.armSlice()
			return errResume
		}
	}
	if thread.slice.armed {
		return thread.sliceSpent()
	}
	if err := thread.memoryError(); err != nil {
		return err
	}
	return ErrInstructionLimit
}

// suspend sets the budget aside, so that the thread stops before its next instruction and finds
// out why. a hooked thread that has used its slice still has its reserve to set aside.
func (thread *executionThread) suspend() {
	if thread.remaining == 0 && thread.slice.armed {
		thread.disarmSlice()
	}
	if thread.remaining != 0 {
		thread.suspended, thread.remaining = thread.remaining, 0
	}
}
