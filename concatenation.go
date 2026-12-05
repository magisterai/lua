package lua

import (
	"strings"

	"magisterai/lua/internal/bytecode"
)

// a concatenation of three or more values, or one written over several lines, is one
// instruction over consecutive registers, as in the reference: ConcatenateRun joins the values
// from the right, every run of strings and numbers at once, where an instruction for each
// operator made a string for each pair.
//
// the instruction may stop part of the way: a value that is neither a string nor a number is
// left to its __concat handler, which is a frame like any other and may yield, and room for a
// result may only be found by a collection. it then runs again, and must know how far it got.
// the values left are always the first so many, so the count of them is all there is to know.
// it is kept in the register of the last operand, which holds nothing once any two values have
// become one, and the frame's continuation says that it is there.

// concatenateRun joins total values, which begin at stack index first, into the one at stack
// index destination: the operands of a ConcatenateRun.
func (thread *executionThread) concatenateRun(frame *callFrame, destination, first, total int) error {
	thread.pace()
	if thread.finalizersDue() {
		return errFinalize
	}
	count := thread.concatenationLeft(frame, first, total)
	frame.continuation = continuationNone
	err := thread.joinStrings(first, &count)
	if err == nil {
		thread.stack[destination] = thread.stack[first]
		return nil
	}
	if count < total {
		thread.stack[first+total-1] = Integer(int64(count))
		frame.continuation = continuationConcatenate
	}
	return err
}

// concatenationLeft is how many operands of a concatenation are still to be joined.
func (thread *executionThread) concatenationLeft(frame *callFrame, first, total int) int {
	if frame.continuation == continuationConcatenate {
		return int(thread.stack[first+total-1].payload)
	}
	return total
}

// joinStrings joins count values from the right for as long as the last two are strings or
// numbers, and reports ErrConcatenateOperands when one of them is neither.
func (thread *executionThread) joinStrings(first int, count *int) error {
	var storage [8]string
	for *count > 1 {
		texts, length := storage[:0], 0
		for position := first + *count - 1; position >= first; position-- {
			value := thread.stack[position]
			text, spelled := "", false
			if value.Kind() == StringKind {
				text, spelled = thread.strings.at(value.index()).value.text, true
			} else {
				text, spelled = numberText(value)
			}
			if !spelled {
				break
			}
			texts, length = append(texts, text), length+len(text)
		}
		if len(texts) < 2 {
			return ErrConcatenateOperands
		}
		if err := thread.reserve(length); err != nil {
			return err
		}
		var joined strings.Builder
		joined.Grow(length)
		for index := len(texts) - 1; index >= 0; index-- {
			joined.WriteString(texts[index])
		}
		*count -= len(texts) - 1
		thread.stack[first+*count-1] = thread.intern(joined.String())
	}
	return nil
}

// concatenationFallback gives the last two operands of an unfinished concatenation to the
// __concat handler of one of them. the handler's value takes their place, and when it has
// returned the instruction runs again for what is left.
func (thread *executionThread) concatenationFallback(frame *callFrame, instruction bytecode.Instruction,
	cause error) error {
	if cause != ErrConcatenateOperands {
		return cause
	}
	first, total := frame.base+instruction.Left(), instruction.Right()
	count := thread.concatenationLeft(frame, first, total)
	left, right := thread.stack[first+count-2], thread.stack[first+count-1]
	handler := thread.eitherHandler(left, right, eventConcatenate)
	if handler.Kind() == NilKind {
		// the operand at fault is the left one unless only the right one is unusable.
		culprit, register := right, count-1
		if _, number := numberText(left); left.Kind() != StringKind && !number {
			culprit, register = left, count-2
		}
		return thread.typeError(cause, "concatenate", culprit, thread.variableInfo(frame, instruction.Left()+register))
	}
	// the frame waits as it does for a comparison's handler: completeComparison sees which
	// instruction it is, and steps back to it.
	thread.stack[first+total-1] = Integer(int64(count - 1))
	frame.continuation = continuationComparison
	return thread.callHandler(handler, first+count-2, 1, left, right)
}
