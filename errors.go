package lua

import (
	"errors"
	"fmt"
)

// LuaError owns a root for an arbitrary Lua error value. Close it when handled or discarded.
// Returning it from a HostFunction transfers that root back to the interpreter.
// Unwrap preserves Go causes and SourceError diagnostics independently of the Lua payload.
type LuaError struct {
	root    *Reference
	cause   error
	message string
}

func (failure *LuaError) Error() string         { return failure.message }
func (failure *LuaError) Unwrap() error         { return failure.cause }
func (failure *LuaError) Value() (Value, error) { return failure.root.Value() }
func (failure *LuaError) Close()                { failure.root.Close() }

type raisedError struct {
	value Value
	cause error
}

func (failure *raisedError) Error() string { return failure.cause.Error() }
func (failure *raisedError) Unwrap() error { return failure.cause }

type executionFailure struct {
	value Value
	cause error
}

func (failure *executionFailure) Error() string { return failure.cause.Error() }
func (failure *executionFailure) Unwrap() error { return failure.cause }

func executionInterrupted(err error) bool {
	// Raise creates a Lua payload, never a resource-limit or embedding interruption.
	if _, raised := err.(*raisedError); raised {
		return false
	}
	return errors.Is(err, ErrInstructionLimit) || errors.Is(err, ErrFrameLimit) || errors.Is(err, ErrMemoryLimit) ||
		errors.Is(err, ErrHostCallLimit) || errors.Is(err, ErrInactiveCallContext) ||
		errors.Is(err, ErrInvalidValue) || errors.Is(err, ErrClosedState)
}

func (thread *executionThread) describeFailure(err error) *executionFailure {
	switch failure := err.(type) {
	case *executionFailure:
		return failure
	case *raisedError:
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
	return &executionFailure{value: thread.intern(cause.Error()), cause: cause}
}

func (thread *executionThread) exportError(err error) error {
	failure, ok := err.(*executionFailure)
	if !ok {
		return err
	}
	root, err := thread.Retain(failure.value)
	if err != nil {
		return err
	}
	return &LuaError{root: root, cause: failure.cause, message: failure.Error()}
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
