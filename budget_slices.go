package lua

// the interpreter loop tests one thing between instructions: whether the thread's budget is
// spent. anything else that must happen between instructions is made to look like that. a thread
// with a reason to stop is handed its budget a slice at a time and the rest is kept in reserve;
// when the slice is spent the thread stops as if out of budget, does what it stopped for, and
// goes on with another slice. a thread with no such reason never comes here.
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

// armSlice divides the budget of a thread that has a reason to stop, so that it stops before its
// next instruction, or for a hook that only counts, when the count is up. nothing has yet looked
// at where the thread is.
func (thread *executionThread) armSlice() { thread.armSliceAfter(0) }

// armSliceAfter lets the thread run so many instructions first: one, once a hook has dealt with
// the instruction the thread stands at.
func (thread *executionThread) armSliceAfter(instructions uint64) {
	hook, slice := &thread.hook, &thread.slice
	if hook.mask == 0 || hook.running || slice.armed {
		return
	}
	if hook.mask&(hookCall|hookReturn|hookLine) == 0 {
		instructions = uint64(max(hook.countdown, 1))
	}
	slice.granted = min(instructions, thread.remaining)
	slice.reserve = thread.remaining - slice.granted
	thread.remaining, slice.armed = slice.granted, true
}

// disarmSlice gives a thread its whole budget back, counting what it used of its slice.
func (thread *executionThread) disarmSlice() {
	slice := &thread.slice
	if !slice.armed {
		return
	}
	thread.hook.countdown -= int(slice.granted - min(slice.granted, thread.remaining))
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
	return thread.stopForHook()
}
