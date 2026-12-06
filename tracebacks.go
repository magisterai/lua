package lua

import (
	"errors"
	"strconv"
)

// a traceback is taken in two steps. what it will say is copied out of the frames, which costs
// little and is all an error that reaches the host pays; the text is made from the copy when
// something asks for it, by which time the frames are gone. the copy holds code and names only,
// none of it a value of the state's, so it is good for as long as the error is, on any goroutine.

// the reference shows the first ten and the last eleven levels of a deep stack.
const (
	tracebackFirstLevels = 10
	tracebackLastLevels  = 11
)

// a tracedFrame is what a traceback says of one activation.
type tracedFrame struct {
	// routine is the function's code, nil for a host function, and line the line it was at.
	routine *loadedRoutine
	// the instruction that called the function, when one did. working out the name it called by
	// reads the caller's code, and is left for when the text is made.
	caller   *loadedRoutine
	position int32
	line     int32
	tail     bool
	// origin is how the function was called when the thread says and no instruction does.
	origin callOrigin
	// installed is the name a library gave the function.
	installed string
}

type stackTrace struct {
	frames []tracedFrame
	// the frames from gap on are the last of a deep stack: a count of levels left out goes
	// before them. gap is -1 for a stack shown whole.
	gap, skipped int32
}

// trace copies the stack of a thread from a level down into frames, which is grown as needed.
func (thread *executionThread) trace(frames []tracedFrame, level int64) stackTrace {
	trace := stackTrace{frames: frames, gap: -1}
	depth := int64(len(thread.frames) - thread.unwound)
	if level < 0 || level >= depth {
		return trace
	}
	count, resume := depth-level, depth
	if count > tracebackFirstLevels+tracebackLastLevels+1 {
		// the reference counts one level fewer than it leaves out, and so does this.
		trace.gap, trace.skipped = tracebackFirstLevels, int32(count-tracebackFirstLevels-tracebackLastLevels-1)
		count, resume = tracebackFirstLevels+tracebackLastLevels, level+tracebackFirstLevels
	}
	if int64(cap(trace.frames)) < count {
		trace.frames = make([]tracedFrame, 0, count)
	}
	for ; level < depth; level++ {
		if level == resume {
			level = depth - tracebackLastLevels
		}
		frame, index := thread.frameAt(level)
		caller, position, origin := thread.callSite(index)
		trace.frames = trace.frames[:len(trace.frames)+1]
		traced := &trace.frames[len(trace.frames)-1]
		traced.routine, traced.line, traced.tail = frame.routine, int32(frame.currentLine()), frame.tail
		traced.caller, traced.position, traced.origin = caller, int32(position), origin
		if origin == originNone && (frame.routine == nil || frame.routine.LineDefined != 0) {
			traced.installed = thread.libraries.functionNames[frame.function]
		}
	}
	return trace
}

// describe is how a traceback names the function of a frame: by how it was called, as the main
// chunk, by where a library installed it, or by where it was defined.
func (frame *tracedFrame) describe(text []byte) []byte {
	kind, name := originNames[frame.origin][0], originNames[frame.origin][1]
	if frame.caller != nil {
		kind, name = frame.caller.calledBy(int(frame.position))
	}
	switch {
	case kind != "":
		text = append(append(append(append(text, kind...), " '"...), name...), '\'')
	case frame.routine != nil && frame.routine.LineDefined == 0:
		text = append(text, "main chunk"...)
	case frame.installed != "":
		text = append(append(append(text, "function '"...), frame.installed...), '\'')
	case frame.routine != nil:
		text = append(append(append(text, "function <"...), frame.routine.Source...), ':')
		text = append(strconv.AppendInt(text, int64(frame.routine.LineDefined), 10), '>')
	default:
		text = append(text, '?')
	}
	return text
}

// append writes a traceback in the reference's form.
func (trace *stackTrace) append(text []byte) []byte {
	text = append(text, "stack traceback:"...)
	for index := range trace.frames {
		if index == int(trace.gap) {
			text = append(text, "\n\t...\t(skipping "...)
			text = append(strconv.AppendInt(text, int64(trace.skipped), 10), " levels)"...)
		}
		frame := &trace.frames[index]
		text = append(text, "\n\t"...)
		switch {
		case frame.line > 0:
			text = append(append(text, frame.routine.Source...), ':')
			text = strconv.AppendInt(text, int64(frame.line), 10)
		case frame.routine != nil:
			text = append(text, frame.routine.Source...)
		default:
			text = append(text, "[C]"...)
		}
		text = frame.describe(append(text, ": in "...))
		if frame.tail {
			text = append(text, "\n\t(...tail calls...)"...)
		}
	}
	return text
}

// traceback appends the stack of a thread from a level down, in the reference's form.
func (thread *executionThread) traceback(text []byte, level int64) []byte {
	var frames [tracebackFirstLevels + tracebackLastLevels]tracedFrame
	trace := thread.trace(frames[:0], level)
	return trace.append(text)
}

// stackTraced is the stack of a thread where it stands, kept for an error. the copy is one
// allocation, the frames with their header: every error that reaches the host makes one, and
// most stacks are a few functions deep.
func (thread *executionThread) stackTraced() *stackTrace {
	var trace *stackTrace
	switch depth := len(thread.frames) - thread.unwound; {
	case depth <= 2:
		block := new(struct {
			stackTrace
			frames [2]tracedFrame
		})
		trace, block.stackTrace.frames = &block.stackTrace, block.frames[:0]
	case depth <= 4:
		block := new(struct {
			stackTrace
			frames [4]tracedFrame
		})
		trace, block.stackTrace.frames = &block.stackTrace, block.frames[:0]
	case depth <= 8:
		block := new(struct {
			stackTrace
			frames [8]tracedFrame
		})
		trace, block.stackTrace.frames = &block.stackTrace, block.frames[:0]
	default:
		block := new(struct {
			stackTrace
			frames [tracebackFirstLevels + tracebackLastLevels]tracedFrame
		})
		trace, block.stackTrace.frames = &block.stackTrace, block.frames[:0]
	}
	*trace = thread.trace(trace.frames, 0)
	return trace
}

// traceFor is the stack an error that nothing catches is given: where it stands, unless it is
// the error of a call a host function had stopped, which has the stack of that.
func (thread *executionThread) traceFor(failure *executionFailure) *stackTrace {
	if failure.cause != nil {
		var stopped *stoppedError
		if errors.As(failure.cause, &stopped) {
			return stopped.trace
		}
	}
	return thread.stackTraced()
}

// Traceback is the stack a script had when err ended it, in the form of debug.traceback:
//
//	stack traceback:
//		[C]: in function 'error'
//		job.lua:7: in upvalue 'check'
//		job.lua:12: in main chunk
//
// The function that failed comes first. It is the empty string for an error that no script
// raised, and for one that a host function was given while a protected call of the script's
// stood to catch it.
func Traceback(err error) string {
	var traced interface{ Traceback() string }
	if errors.As(err, &traced) {
		return traced.Traceback()
	}
	return ""
}

// Traceback is the stack the script had where the error was raised; see the function Traceback.
// It can be read after the error is closed, and after the state is.
func (failure *Error) Traceback() string {
	if failure.trace == nil {
		return Traceback(failure.cause)
	}
	return string(failure.trace.append(nil))
}

// a stoppedError is the cause of a call that was stopped from outside, by a limit or a context,
// with the stack it was stopped at. it reads and matches as the cause does.
type stoppedError struct {
	cause error
	trace *stackTrace
}

func (failure *stoppedError) Error() string     { return failure.cause.Error() }
func (failure *stoppedError) Unwrap() error     { return failure.cause }
func (failure *stoppedError) Traceback() string { return string(failure.trace.append(nil)) }

// interrupt stops a thread for an error that nothing in a script catches. the stack is kept
// from where the error is first seen: every call on the way out sees it again, with less.
func (thread *executionThread) interrupt(err error) error {
	if state := thread.State; state.stopped == nil {
		state.stopped = thread.stackTraced()
	}
	// the position is likewise the first one: a call further out that sees the error leaves it.
	if _, located := err.(*SourceError); !located {
		err = thread.executionError(err)
	}
	thread.interrupted = err
	return err
}

// stoppedAt gives the error of a call that was stopped the stack it was stopped at. the error
// has a position when the stack had a lua function to name, and only then is it given one.
func (state *State) stoppedAt(err error) error {
	located, ok := err.(*SourceError)
	if !ok || state.stopped == nil {
		return err
	}
	if _, traced := located.Cause.(*stoppedError); traced {
		return err
	}
	stopped := &stoppedError{cause: located.Cause, trace: state.stopped}
	return &SourceError{Location: located.Location, Cause: stopped}
}

// leavesFunction says that an error which stops a thread between two instructions ends the
// function it stopped in: a limit or a context that ends the call, or the error a context
// raises. it is a function of its own, and here, for the sake of the code that comes before it:
// written out where it is used, it made method calls a fifth slower by moving what follows.
//
//go:noinline
func leavesFunction(err error) bool {
	if _, raised := err.(*contextRaise); raised {
		return true
	}
	return executionInterrupted(err)
}
