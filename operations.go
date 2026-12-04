package lua

import "math"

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

func (state *State) concatenate(left, right Value) (Value, error) {
	text := func(value Value) (string, error) {
		if value.Kind() == StringKind {
			return state.strings.at(value.index()).value.text, nil
		}
		if text, number := numberText(value); number {
			return text, nil
		}
		return "", ErrConcatenateOperands
	}
	first, err := text(left)
	if err != nil {
		return Nil(), err
	}
	second, err := text(right)
	if err != nil {
		return Nil(), err
	}
	if err := state.reserve(len(first) + len(second)); err != nil {
		return Nil(), err
	}
	return state.intern(first + second), nil
}
