package lua

import (
	"errors"

	"magisterai/lua/internal/bytecode"
)

type SourceLocation = bytecode.SourceLocation
type SourceError = bytecode.SourceError

// executionError adds the position C Lua reports: where the failing lua function was, or for a
// host function where its caller was. a host function called by another host function, as
// through pcall, has no position.
func (thread *executionThread) executionError(err error) error {
	index := len(thread.frames) - 1
	if index > 0 && thread.frames[index].routine == nil {
		// the core's own errors, raised while a host function runs, have no position at all.
		var core *runtimeError
		if errors.As(err, &core) || errors.Is(err, ErrInvalidIterationKey) {
			return err
		}
		index--
	}
	if index >= 0 {
		frame := thread.frames[index]
		if frame.routine != nil && len(frame.routine.Positions) != 0 && frame.instruction > 0 {
			return &SourceError{Location: frame.routine.Location(frame.instruction - 1), Cause: err}
		}
	}
	return err
}
