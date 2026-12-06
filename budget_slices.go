package lua

// the interpreter loop tests one thing between instructions: whether the thread's budget is
// spent. anything else that must happen between instructions is made to look like that. a thread
// with a reason to stop is handed its budget a slice at a time and the rest is kept in reserve;
// when the slice is spent the thread stops as if out of budget, does what it stopped for, and
// goes on with another slice. a thread with no such reason never comes here.
//
// there are two reasons. a hook has events to give, some of them at every instruction. and a
// call that was given a context looks every so often whether the context is done.
type budgetSlice struct {
	// armed says the budget is divided: granted is the part of it the thread was given to run
	// with, and reserve the rest.
	armed            bool
	granted, reserve uint64
}

// budget is the instructions the running call has left, whoever holds them.
func (thread *executionThread) budget() uint64 { return thread.remaining + thread.slice.reserve }

// lendBudget hands the running call's budget to a thread about to run in its place, and
// takeBudget takes back what that thread left.
func (thread *executionThread) lendBudget(other *executionThread) {
	thread.disarmSlice()
	other.slice = budgetSlice{}
	other.remaining = thread.remaining
	other.armSlice()
}

func (thread *executionThread) takeBudget(other *executionThread) {
	other.disarmSlice()
	thread.remaining = other.remaining
	thread.armSlice()
}

// armSlice divides the budget of a thread that has a reason to stop. a hooked thread stops
// before its next instruction, or for a hook that only counts, when the count is up: nothing has
// yet looked at where the thread is.
func (thread *executionThread) armSlice() { thread.armSliceAfter(0) }

// armSliceAfter lets a hooked thread run so many instructions first: one, once the hook has
// dealt with the instruction the thread stands at. a hook function is not itself hooked.
func (thread *executionThread) armSliceAfter(instructions uint64) {
	hook, slice := &thread.hook, &thread.slice
	hooked, watched := hook.mask != 0 && !hook.running, thread.watched != 0
	if slice.armed || !hooked && !watched {
		return
	}
	switch {
	case !hooked:
		instructions = contextInterval
	case hook.mask&(hookCall|hookReturn|hookLine) == 0:
		instructions = uint64(max(hook.countdown, 1))
		if watched {
			instructions = min(instructions, contextInterval)
		}
	}
	slice.granted = min(instructions, thread.remaining)
	slice.reserve = thread.remaining - slice.granted
	thread.remaining, slice.armed = slice.granted, true
}

// disarmSlice gives a thread its whole budget back, counting what it used of its slice towards
// the count of a hook.
func (thread *executionThread) disarmSlice() {
	slice := &thread.slice
	if !slice.armed {
		return
	}
	if hook := &thread.hook; !hook.running {
		hook.countdown -= int(slice.granted - min(slice.granted, thread.remaining))
	}
	thread.remaining += slice.reserve
	*slice = budgetSlice{}
}

// sliceSpent is where a thread arrives when its slice is spent: before the next instruction of a
// lua function, or before a host function is run. it does what the thread stopped for and sends
// it on with another slice.
func (thread *executionThread) sliceSpent() error {
	thread.disarmSlice()
	if thread.remaining == 0 {
		if err := thread.memoryError(); err != nil {
			return err
		}
		return ErrInstructionLimit
	}
	if err := thread.contextDone(); err != nil {
		// a call from a host function may be all that ends, and the thread goes on sliced.
		thread.armSlice()
		return err
	}
	if err := thread.contextRaised(); err != nil {
		thread.armSlice()
		return err
	}
	if hook := &thread.hook; hook.mask == 0 || hook.running {
		thread.armSlice()
		return errResume
	}
	return thread.stopForHook()
}
