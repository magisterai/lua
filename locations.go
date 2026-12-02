package lua

import "magisterai/lua/internal/bytecode"

type SourceLocation = bytecode.SourceLocation
type SourceError = bytecode.SourceError

func (thread *executionThread) executionError(err error) error {
	for index := len(thread.frames) - 1; index >= 0; index-- {
		frame := thread.frames[index]
		if frame.routine != nil && len(frame.routine.Positions) != 0 && frame.instruction > 0 {
			return &SourceError{Location: frame.routine.Location(frame.instruction - 1), Cause: err}
		}
	}
	return err
}
