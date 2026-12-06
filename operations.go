package lua

import (
	"math"
	"strconv"
	"strings"
)

func negateValue(value Value) (Value, error) {
	if integer, ok := value.Integer(); ok {
		return Integer(-integer), nil
	}
	if number, ok := value.Float(); ok {
		return Float(-number), nil
	}
	return Nil(), ErrNumberExpected
}

func (state *State) lessThan(left, right Value) (bool, error) {
	// the interpreter decides two integers itself, so what arrives is usually two strings, two
	// floats, or a float and a small integer. one test of the left operand's type picks the rule.
	switch left.Kind() {
	case StringKind:
		if right.Kind() == StringKind {
			return state.strings.at(left.index()).value.text < state.strings.at(right.index()).value.text, nil
		}
	case FloatKind:
		if second, numeric := exactFloatOperand(right); numeric {
			return math.Float64frombits(left.payload) < second, nil
		}
	case IntegerKind:
		if first, exact := exactFloatOperand(left); exact && right.Kind() == FloatKind {
			return first < math.Float64frombits(right.payload), nil
		}
	}
	return LessThanValues(left, right)
}

// lessEqual is the only implementation of raw <=, for the instruction and the fused branch.
func (state *State) lessEqual(left, right Value) (bool, error) {
	if lessEqual, integers := integerLessEqual(left, right); integers {
		return lessEqual, nil
	}
	switch left.Kind() {
	case FloatKind:
		if second, numeric := exactFloatOperand(right); numeric {
			return math.Float64frombits(left.payload) <= second, nil
		}
	case IntegerKind:
		if first, exact := exactFloatOperand(left); exact && right.Kind() == FloatKind {
			return first <= math.Float64frombits(right.payload), nil
		}
	}
	less, err := state.lessThan(left, right)
	return less || left.Equal(right), err
}

func (state *State) length(value Value) (Value, error) {
	if value.Kind() == StringKind {
		return Integer(int64(len(state.strings.at(value.index()).value.text))), nil
	}
	if value.Kind() != TableKind {
		return Nil(), ErrTableExpected
	}
	table := &state.tables.at(value.index()).value
	if table.metatable.Kind() != NilKind {
		return Nil(), errMetamethod
	}
	return Integer(table.length()), nil
}

// joinBuffer is how long a string a concatenation builds in a buffer on the stack, where it
// can be looked up before any memory is asked for.
const joinBuffer = 128

func (state *State) concatenate(left, right Value) (Value, error) {
	if left.Kind() == StringKind {
		// a long string with something appended is the usual way a long string grows, and is
		// joined at once: there is no looking it up before it is made.
		if first := state.strings.at(left.index()).value.text; len(first) > joinBuffer {
			second := ""
			if right.Kind() == StringKind {
				second = state.strings.at(right.index()).value.text
			} else {
				var storage [32]byte
				number, spelled := state.appendText(storage[:0], right)
				if !spelled {
					return Nil(), ErrConcatenateOperands
				}
				second = string(number)
			}
			if err := state.reserve(len(first) + len(second)); err != nil {
				return Nil(), err
			}
			return state.intern(first + second), nil
		}
	}
	values := [2]Value{left, right}
	return state.joinValues(values[:])
}

// joinValues makes one string of strings and numbers, and reports ErrConcatenateOperands if a
// value is neither. a short result is put together on the stack and looked up among the
// strings that exist, so that one which exists costs no memory; a long one is built once, in
// the memory it keeps.
func (state *State) joinValues(values []Value) (Value, error) {
	// the longest a number is written: an integer in twenty bytes, a float in twenty-four.
	const numberLength = 24
	length, bound := 0, 0
	for _, value := range values {
		switch value.Kind() {
		case StringKind:
			length += len(state.strings.at(value.index()).value.text)
		case IntegerKind, FloatKind:
			bound += numberLength
		default:
			return Nil(), ErrConcatenateOperands
		}
	}
	if length+bound <= joinBuffer {
		var storage [joinBuffer]byte
		joined := storage[:0]
		for _, value := range values {
			joined, _ = state.appendText(joined, value)
		}
		return state.internBytes(joined)
	}
	if err := state.reserve(length); err != nil {
		return Nil(), err
	}
	if len(values) == 2 {
		// two pieces are joined by go's own concatenation, which is one allocation of the right
		// size; a number is written on the stack first.
		var storage [numberLength]byte
		left, right := values[0], values[1]
		if left.Kind() != StringKind {
			number, _ := state.appendText(storage[:0], left)
			return state.intern(string(number) + state.strings.at(right.index()).value.text), nil
		}
		first := state.strings.at(left.index()).value.text
		if right.Kind() != StringKind {
			number, _ := state.appendText(storage[:0], right)
			return state.intern(first + string(number)), nil
		}
		return state.intern(first + state.strings.at(right.index()).value.text), nil
	}
	var joined strings.Builder
	joined.Grow(length + bound)
	for _, value := range values {
		if value.Kind() == StringKind {
			joined.WriteString(state.strings.at(value.index()).value.text)
			continue
		}
		var storage [numberLength]byte
		number, _ := state.appendText(storage[:0], value)
		joined.Write(number)
	}
	return state.intern(joined.String()), nil
}

// appendText appends what a string or a number is in a concatenation, and reports false for
// any other value.
func (state *State) appendText(text []byte, value Value) ([]byte, bool) {
	switch value.Kind() {
	case StringKind:
		return append(text, state.strings.at(value.index()).value.text...), true
	case IntegerKind:
		return strconv.AppendInt(text, int64(value.payload), 10), true
	case FloatKind:
		return appendFloat(text, math.Float64frombits(value.payload)), true
	}
	return text, false
}
