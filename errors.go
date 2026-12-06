package lua

import (
	"errors"
	"fmt"
	"strconv"
)

// Error owns a root for an arbitrary Lua error value. Close it when handled or discarded.
// Returning it from a HostFunction transfers that root back to the interpreter.
// Unwrap preserves Go causes and SourceError diagnostics independently of the Lua payload.
type Error struct {
	root  *Reference
	cause error
	// handled says the message handler of an enclosing xpcall has already been given this error.
	handled bool
	// trace is the stack the error was raised at, when nothing in the script stood to catch it.
	trace *stackTrace
}

// the text is built only when asked for: an error a host inspects by value never pays for it.
func (failure *Error) Error() string         { return failure.cause.Error() }
func (failure *Error) Unwrap() error         { return failure.cause }
func (failure *Error) Value() (Value, error) { return failure.root.Value() }
func (failure *Error) Close()                { failure.root.Close() }

// runtimeError carries the message C Lua gives a failed operation; its cause keeps errors.Is
// working for the Go sentinel.
type runtimeError struct {
	message string
	cause   error
	// call marks a failed call whose message still lacks the origin of the called value: only
	// the frame that made the call can supply it.
	call bool
}

func (failure *runtimeError) Error() string { return failure.message }
func (failure *runtimeError) Unwrap() error { return failure.cause }

// typeError names the type of the value an operation could not be applied to. origin is what
// variableInfo found out about where the value came from.
func (state *State) typeError(cause error, operation string, culprit Value, origin string) error {
	return &runtimeError{
		message: "attempt to " + operation + " a " + state.objectTypeName(culprit) + " value" + origin, cause: cause,
	}
}

// objectTypeName prefers the __name of a table's metatable, as C Lua's error messages do. a
// value of another type is named by its type there, whatever metatable the type has.
func (state *State) objectTypeName(value Value) string {
	if value.Kind() != TableKind && value.Kind() != UserdataKind {
		return value.TypeName()
	}
	return state.namedType(value)
}

// namedType is the name an argument error gives a value's type: the __name of its metatable,
// which any value may have.
func (state *State) namedType(value Value) string {
	if named := state.handler(value, eventName); named.Kind() == StringKind {
		return state.strings.at(named.index()).value.text
	}
	if value.Kind() == LightUserdataKind {
		return "light userdata"
	}
	return value.TypeName()
}

// scriptMessage is the text a script sees for an error: C Lua's "source:line: message", without
// the column that Go callers get.
func scriptMessage(cause error) string {
	if located, ok := cause.(*SourceError); ok {
		if located.Location.Line == 0 {
			return located.Location.Source + ":?: " + located.Cause.Error()
		}
		return located.Location.Source + ":" + strconv.Itoa(located.Location.Line) + ": " + located.Cause.Error()
	}
	return cause.Error()
}

// raisedError is a lua value on its way up as an error. most are caught by a script, which
// wants only the value, so the go error that describes one is made when something asks. the
// state and a position are what making it takes. a string that error gave a position has it in
// its text, prefix bytes long; any other value gets the position it was raised at when it is
// described as a failure.
type raisedError struct {
	value       Value
	cause       error
	state       *State
	routine     *loadedRoutine
	instruction int32
	prefix      int32
}

func (failure *raisedError) describe() error {
	if failure.cause == nil && failure.state != nil {
		// a raised error is borrowed for one callback. kept longer, its string may be gone.
		if failure.value.Kind() == StringKind && failure.state.strings.find(failure.value) == nil {
			failure.cause = errors.New("Lua error: the value no longer exists")
			return failure.cause
		}
		text := failure.state.errorMessage(failure.value)
		if failure.prefix == 0 {
			failure.cause = errors.New(text)
		} else {
			failure.cause = &SourceError{
				Location: failure.routine.Location(int(failure.instruction) - 1),
				Cause:    errors.New(text[min(int(failure.prefix), len(text)):]),
			}
		}
	}
	return failure.cause
}

func (failure *raisedError) Error() string { return failure.describe().Error() }
func (failure *raisedError) Unwrap() error { return failure.describe() }

// executionFailure is an error with the position it happened at. for a raised value that
// position stays in the raised error until a description is asked for.
type executionFailure struct {
	value  Value
	cause  error
	raised *raisedError
	// handled says a message handler has been given this failure, and its value is what the
	// handler returned.
	handled bool
	// absent marks the stand-in for no error at all, with which a coroutine that did not fail
	// is closed: a __close handler is then given no error value, not nil for one.
	absent bool
	// trace is the stack at the place the failure was first seen with no protected call to
	// catch it.
	trace *stackTrace
}

func (failure *executionFailure) describe() error {
	if raised := failure.raised; failure.cause == nil && raised != nil {
		failure.cause = raised
		if raised.prefix == 0 && raised.routine != nil {
			failure.cause = &SourceError{Location: raised.routine.Location(int(raised.instruction) - 1), Cause: raised}
		}
	}
	return failure.cause
}

func (failure *executionFailure) Error() string { return failure.describe().Error() }
func (failure *executionFailure) Unwrap() error { return failure.describe() }

func executionInterrupted(err error) bool {
	// Raise creates a Lua payload, never a resource-limit or embedding interruption.
	if _, raised := err.(*raisedError); raised {
		return false
	}
	return errors.Is(err, ErrInstructionLimit) || errors.Is(err, ErrMemoryLimit) || errors.Is(err, errWatched) ||
		errors.Is(err, ErrInactiveCallContext) || errors.Is(err, ErrInvalidValue) || errors.Is(err, ErrClosedState)
}

func (thread *executionThread) describeFailure(err error) *executionFailure {
	switch failure := err.(type) {
	case *executionFailure:
		return failure
	case *raisedError:
		if failure.cause == nil {
			if failure.prefix == 0 {
				failure.routine, failure.instruction = thread.raisedPosition()
			}
			return &executionFailure{value: failure.value, raised: failure}
		}
		cause := err
		if _, located := failure.cause.(*SourceError); !located {
			cause = thread.executionError(cause)
		}
		return &executionFailure{value: failure.value, cause: cause}
	default:
		return thread.describeWrappedFailure(err)
	}
}

// Generic Go wrappers can supply Is/As/Unwrap behavior. Keep that inspection outside the
// interpreter's own typed error path so its temporary reflection targets do not escape.
func (thread *executionThread) describeWrappedFailure(err error) *executionFailure {
	var existing *executionFailure
	if errors.As(err, &existing) {
		return existing
	}
	var raised *raisedError
	cause := err
	var located *SourceError
	if !errors.As(cause, &located) {
		cause = thread.executionError(cause)
	}
	if errors.As(err, &raised) {
		return &executionFailure{value: raised.value, cause: cause}
	}
	return &executionFailure{value: thread.intern(scriptMessage(cause)), cause: cause}
}

// giveValue gives an error that was raised with no value the value the reference gives it. it
// is called once a message handler, if the error has one, has been shown that there was none.
func (thread *executionThread) giveValue(failure *executionFailure) {
	if failure.value.Kind() != NilKind || failure.absent {
		return
	}
	failure.value = thread.intern("<no error object>")
	if failure.raised != nil {
		failure.raised.value = failure.value
	}
}

func (thread *executionThread) exportError(err error) error {
	failure, ok := err.(*executionFailure)
	if !ok {
		return thread.stoppedAt(err)
	}
	root, err := thread.Retain(failure.value)
	if err != nil {
		return err
	}
	// a string is described while it is certainly alive: a host may read the text after closing
	// the error. any other value describes itself without the state.
	if raised := failure.raised; raised != nil && raised.value.Kind() == StringKind {
		raised.describe()
	}
	return &Error{root: root, cause: failure.describe(), handled: failure.handled, trace: failure.trace}
}

// raisedPosition is the frame executionError would name for a raised value: the function that
// raised it, or for a host function its caller.
func (thread *executionThread) raisedPosition() (*loadedRoutine, int32) {
	index := len(thread.frames) - 1
	if index > 0 && thread.frames[index].routine == nil {
		index--
	}
	if index >= 0 {
		frame := &thread.frames[index]
		if frame.routine != nil && len(frame.routine.Positions) != 0 && frame.instruction > 0 {
			return frame.routine, int32(frame.instruction)
		}
	}
	return nil, 0
}

func (state *State) errorMessage(value Value) string {
	switch value.Kind() {
	case StringKind:
		return state.strings.at(value.index()).value.text
	case NilKind:
		return "Lua error: nil"
	case BooleanKind:
		return fmt.Sprintf("Lua error: %t", value.Truth())
	case IntegerKind:
		return fmt.Sprintf("Lua error: %d", int64(value.payload))
	default:
		return "Lua error: non-string value"
	}
}
