package lua

import (
	"errors"
	"math"

	"github.com/magisterai/lua/internal/bytecode"
)

var ErrIntegerRepresentation = errors.New("number has no integer representation")

func PowerValues(left, right Value) (Value, error) {
	leftNumber, rightNumber, valid := numericOperands(left, right)
	if !valid {
		return Nil(), ErrNumberExpected
	}
	return CanonicalFloat(math.Pow(leftNumber, rightNumber)), nil
}

// CanonicalFloat is Float for the result of a library routine. it gives every not-a-number the
// bits the hardware produces for one, so a program cannot tell which routine made it.
func CanonicalFloat(number float64) Value {
	if number != number {
		return Value{payload: 0x7ff8000000000000, descriptor: uint64(FloatKind)}
	}
	return Float(number)
}

// integerOperands converts both operands of a bitwise operation. a value that is not a number
// reports ErrNumberExpected, so a metamethod is consulted before a float is found inexact.
func integerOperands(left, right Value) (int64, int64, error) {
	if _, _, numbers := numericOperands(left, right); !numbers {
		return 0, 0, ErrNumberExpected
	}
	first, firstExact := integerOperand(left)
	second, secondExact := integerOperand(right)
	if !firstExact || !secondExact {
		return 0, 0, ErrIntegerRepresentation
	}
	return first, second, nil
}

func integerOperand(value Value) (int64, bool) {
	if value.Kind() == IntegerKind {
		return int64(value.payload), true
	}
	return exactInteger(math.Float64frombits(value.payload))
}

// shiftLeft is a logical shift; a negative distance shifts right, and 64 or more bits clear the value.
func shiftLeft(value, distance int64) int64 {
	switch {
	case distance <= -64 || distance >= 64:
		return 0
	case distance >= 0:
		return int64(uint64(value) << uint(distance))
	default:
		return int64(uint64(value) >> uint(-distance))
	}
}

func bitNotValue(value Value) (Value, error) {
	operand, _, err := integerOperands(value, value)
	return Integer(^operand), err
}

// binaryArithmetic is every binary arithmetic and bitwise operation by its instruction. the
// interpreter has its own fast cases for the common ones and uses this for the rest.
func binaryArithmetic(operation bytecode.Operation, left, right Value) (Value, error) {
	switch operation {
	case bytecode.Add, bytecode.AddConstant:
		return AddValues(left, right)
	case bytecode.Subtract:
		return SubtractValues(left, right)
	case bytecode.Multiply:
		return MultiplyValues(left, right)
	case bytecode.Divide:
		return DivideValues(left, right)
	case bytecode.FloorDivide:
		return FloorDivideValues(left, right)
	case bytecode.Modulo:
		return ModuloValues(left, right)
	case bytecode.Power:
		return PowerValues(left, right)
	}
	first, second, err := integerOperands(left, right)
	if err != nil {
		return Nil(), err
	}
	switch operation {
	case bytecode.BitAnd:
		return Integer(first & second), nil
	case bytecode.BitOr:
		return Integer(first | second), nil
	case bytecode.BitXor:
		return Integer(first ^ second), nil
	case bytecode.ShiftLeft:
		return Integer(shiftLeft(first, second)), nil
	case bytecode.ShiftRight:
		if second == math.MinInt64 {
			return Integer(0), nil
		}
		return Integer(shiftLeft(first, -second)), nil
	}
	return Nil(), errUnknownOperation
}

// foldArithmetic computes an instruction applied to numeric constants for the compiler, with
// the functions that compute it for a program: a constant expression is then what the program
// would have found. it reports false where the program would find an error.
func foldArithmetic(operation bytecode.Operation, left, right bytecode.Constant) (bytecode.Constant, bool) {
	first, second := constantNumber(left), constantNumber(right)
	var result Value
	var err error
	switch operation {
	case bytecode.Negate:
		result, err = negateValue(first)
	case bytecode.BitNot:
		result, err = bitNotValue(first)
	default:
		result, err = binaryArithmetic(operation, first, second)
	}
	switch {
	case err != nil:
		return bytecode.Constant{}, false
	case result.Kind() == IntegerKind:
		return bytecode.Integer(int64(result.payload)), true
	case result.Kind() == FloatKind:
		return bytecode.Float(math.Float64frombits(result.payload)), true
	}
	return bytecode.Constant{}, false
}

func constantNumber(constant bytecode.Constant) Value {
	if constant.Kind == bytecode.FloatLiteral {
		return Float(math.Float64frombits(constant.Payload))
	}
	return Integer(int64(constant.Payload))
}
