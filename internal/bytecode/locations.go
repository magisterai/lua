package bytecode

import "fmt"

// SourceLocation is separate from executable instructions. Lines and columns are one-based.
type SourceLocation struct {
	Source string
	Line   int
	Column int
}

type SourceError struct {
	Location SourceLocation
	Cause    error
}

// a location without a line is that of a function loaded without its positions.
func (failure *SourceError) Error() string {
	if failure.Location.Line == 0 {
		return fmt.Sprintf("%s:?: %v", failure.Location.Source, failure.Cause)
	}
	return fmt.Sprintf("%s:%d:%d: %v",
		failure.Location.Source, failure.Location.Line, failure.Location.Column, failure.Cause)
}

func (failure *SourceError) Unwrap() error { return failure.Cause }

// Position stores a line and column without repeating the routine's source name.
// The parser's 1 MiB source limit keeps both comfortably within uint32.
type Position struct{ Line, Column uint32 }

func (routine *Routine) Location(index int) SourceLocation {
	position := routine.Positions[index]
	return SourceLocation{Source: routine.Source, Line: int(position.Line), Column: int(position.Column)}
}
