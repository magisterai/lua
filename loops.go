package lua

import (
	"errors"
	"math"

	"github.com/magisterai/lua/internal/bytecode"
)

var (
	ErrLoopStepZero       = errors.New("'for' step is zero")
	ErrLoopNumberExpected = errors.New("'for' initial value, limit, and step must be numbers")
)

func loopOperandError(role string, value Value) error {
	return &runtimeError{
		message: "bad 'for' " + role + " (number expected, got " + value.TypeName() + ")", cause: ErrLoopNumberExpected,
	}
}

// prepareNumericLoop receives start, limit, and step, and leaves the remaining iteration count
// (or the float limit), the step, and the control variable. counting iterations up front keeps
// an integer loop from wrapping around. it reports whether the body runs at all.
func prepareNumericLoop(control *[3]Value) (bool, error) {
	start, limit, step := control[0], control[1], control[2]
	if start.Kind() == IntegerKind && step.Kind() == IntegerKind {
		first, stride := int64(start.payload), int64(step.payload)
		if stride == 0 {
			return false, ErrLoopStepZero
		}
		last, skip, err := integerLoopLimit(first, limit, stride)
		if err != nil || skip {
			return false, err
		}
		var count uint64
		if stride > 0 {
			count = (uint64(last) - uint64(first)) / uint64(stride)
		} else {
			// stride+1 avoids negating the minimum integer.
			count = (uint64(first) - uint64(last)) / (uint64(-(stride + 1)) + 1)
		}
		control[0], control[1], control[2] = Integer(int64(count)), step, start
		return true, nil
	}
	first, validStart := start.Number()
	last, validLimit := limit.Number()
	stride, validStep := step.Number()
	// C Lua checks them in this order.
	switch {
	case !validLimit:
		return false, loopOperandError("limit", limit)
	case !validStep:
		return false, loopOperandError("step", step)
	case !validStart:
		return false, loopOperandError("initial value", start)
	}
	if stride == 0 {
		return false, ErrLoopStepZero
	}
	if stride > 0 && last < first || !(stride > 0) && first < last {
		return false, nil
	}
	control[0], control[1], control[2] = Float(last), Float(stride), Float(first)
	return true, nil
}

// integerLoopLimit clips a float limit to the integer range in the direction the loop moves.
func integerLoopLimit(first int64, limit Value, stride int64) (last int64, skip bool, err error) {
	switch limit.Kind() {
	case IntegerKind:
		last = int64(limit.payload)
	case FloatKind:
		number := math.Float64frombits(limit.payload)
		rounded := math.Floor(number)
		if stride < 0 {
			rounded = math.Ceil(number)
		}
		if rounded >= -0x1p63 && rounded < 0x1p63 {
			last = int64(rounded)
		} else if number > 0 {
			if stride < 0 {
				return 0, true, nil
			}
			last = math.MaxInt64
		} else {
			if stride > 0 {
				return 0, true, nil
			}
			last = math.MinInt64
		}
	default:
		return 0, false, loopOperandError("limit", limit)
	}
	if stride > 0 {
		return last, first > last, nil
	}
	return last, first < last, nil
}

// advanceIntegerLoop is the per-iteration step of an integer loop and inlines into the interpreter.
// it reports whether the loop continues and whether the loop was an integer loop at all.
// all three kinds are checked, although compiled code always prepares them: adjusting the payload
// of any other kind of value would forge an object handle.
func advanceIntegerLoop(control *[3]Value) (again, integers bool) {
	if control[0].Kind() != IntegerKind || control[1].Kind() != IntegerKind || control[2].Kind() != IntegerKind {
		return false, false
	}
	if control[0].payload == 0 {
		return false, true
	}
	control[0].payload--
	control[2].payload += control[1].payload
	return true, true
}

func advanceFloatLoop(control *[3]Value) bool {
	limit, stride := math.Float64frombits(control[0].payload), math.Float64frombits(control[1].payload)
	index := math.Float64frombits(control[2].payload) + stride
	if stride > 0 && index <= limit || !(stride > 0) && limit <= index {
		control[2] = Float(index)
		return true
	}
	return false
}

// iterate advances a generic loop whose iterator, state, and control value start at stack index
// first. ipairs' and pairs' own iterators step here without a host call; any other iterator, or a
// step that needs a handler or fails, is called, with the three values moved up one window so its
// results land on the loop variables. it reports whether a frame was entered.
func (thread *executionThread) iterate(first, variables int) (entered bool, err error) {
	window := thread.stack[first : first+2+max(variables, 3)]
	iterator, subject, control := window[0], window[1], window[2]
	key, value, stepped := Nil(), Nil(), false
	switch {
	case iterator.Kind() != FunctionKind:
	case iterator == thread.libraries.iterators.array && control.Kind() == IntegerKind:
		key = Integer(int64(control.payload) + 1)
		if value, err = thread.read(subject, key, false); err == nil {
			stepped = true
			if value.Kind() == NilKind {
				key = Nil()
			}
		}
	case iterator == thread.libraries.iterators.next:
		var found bool
		if key, value, found, err = thread.Next(subject, control); err == nil {
			stepped = true
			if !found {
				key, value = Nil(), Nil()
			}
		}
	}
	if !stepped {
		window[4], window[3], window[2] = control, subject, iterator
		return true, thread.enterFixed(iterator, first+3, 2, first+2, variables)
	}
	clear(window[2 : 2+variables])
	window[2] = key
	if variables > 1 {
		window[3] = value
	}
	return false, nil
}

// coerceLoopOperands is what a numeric loop does when one of its three operands is not a number:
// a string that spells a number stands for it, as in the reference. the loop counts in integers
// only when its start and step are integers themselves, so a start or a step that was a string
// makes all three floats. the instruction then runs again, and an operand that is still no
// number is the error.
func (thread *executionThread) coerceLoopOperands(frame *callFrame, instruction bytecode.Instruction,
	cause error) error {
	if failure, known := cause.(*runtimeError); !known || failure.cause != ErrLoopNumberExpected {
		return cause
	}
	first := frame.base + instruction.Destination()
	control := thread.stack[first : first+3]
	integers := control[0].Kind() == IntegerKind && control[2].Kind() == IntegerKind
	changed := false
	for index, operand := range control {
		number, spelled := thread.coerced(operand)
		if operand.Kind() != StringKind && integers || !spelled {
			continue
		}
		if value, _ := number.Number(); !integers {
			number = Float(value)
		}
		if number != operand {
			control[index], changed = number, true
		}
	}
	if !changed {
		// the message names a type as an argument error does, which the loop's own rule, having
		// no state to ask, could not.
		for _, operand := range []struct {
			role  string
			value Value
		}{{"limit", control[1]}, {"step", control[2]}, {"initial value", control[0]}} {
			if _, isNumber := operand.value.Number(); !isNumber {
				return &runtimeError{
					message: "bad 'for' " + operand.role + " (number expected, got " +
						thread.State.namedType(operand.value) + ")",
					cause: ErrLoopNumberExpected,
				}
			}
		}
		return cause
	}
	frame.instruction--
	thread.hook.again = thread.hook.mask != 0
	return nil
}
