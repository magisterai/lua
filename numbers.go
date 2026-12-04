package lua

import (
	"errors"
	"math"
)

var (
	ErrNumberExpected = errors.New("numeric operands required")
	ErrDivisionByZero = errors.New("attempt to divide by zero")
	errModuloByZero   = &runtimeError{message: "attempt to perform 'n%0'", cause: ErrDivisionByZero}
)

// The integer rules below are the only implementations of wrapping integer arithmetic and
// ordering. They inline, so the interpreter applies them directly and the complete public
// operations begin with the same call. Each reports whether both operands were integers.
func integerSum(left, right Value) (Value, bool) {
	if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
		return Integer(int64(left.payload + right.payload)), true
	}
	return Nil(), false
}

func integerDifference(left, right Value) (Value, bool) {
	if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
		return Integer(int64(left.payload - right.payload)), true
	}
	return Nil(), false
}

func integerProduct(left, right Value) (Value, bool) {
	if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
		return Integer(int64(left.payload * right.payload)), true
	}
	return Nil(), false
}

// floatOperand is an arithmetic operand as a float: a float, or an integer converted as the
// language converts one, rounding if it must. it follows the integer rules in the interpreter,
// so it sees a pair of integers only when their own rule does not apply.
func floatOperand(value Value) (float64, bool) {
	if value.Kind() == FloatKind {
		return math.Float64frombits(value.payload), true
	}
	return float64(int64(value.payload)), value.Kind() == IntegerKind
}

// exactFloatOperand is a comparison operand as a float: a float, or an integer that a float
// holds exactly. a larger integer is left to the complete rule, which compares without rounding.
func exactFloatOperand(value Value) (float64, bool) {
	if value.Kind() == FloatKind {
		return math.Float64frombits(value.payload), true
	}
	integer := int64(value.payload)
	return float64(integer), value.Kind() == IntegerKind && uint64(integer+1<<53) <= 1<<54
}

// integerQuotient and integerRemainder are floor division for a positive divisor, the usual
// one: it cannot be zero and cannot overflow.
func integerQuotient(left, right Value) (Value, bool) {
	if left.Kind() == IntegerKind && right.Kind() == IntegerKind && int64(right.payload) > 0 {
		dividend, divisor := int64(left.payload), int64(right.payload)
		quotient := dividend / divisor
		if dividend-quotient*divisor < 0 {
			quotient--
		}
		return Integer(quotient), true
	}
	return Nil(), false
}

func integerRemainder(left, right Value) (Value, bool) {
	if left.Kind() == IntegerKind && right.Kind() == IntegerKind && int64(right.payload) > 0 {
		remainder := int64(left.payload) % int64(right.payload)
		if remainder < 0 {
			remainder += int64(right.payload)
		}
		return Integer(remainder), true
	}
	return Nil(), false
}

// The float rules mirror the integer rules for two float operands.
func floatSum(left, right Value) (Value, bool) {
	if left.Kind() == FloatKind && right.Kind() == FloatKind {
		return Float(math.Float64frombits(left.payload) + math.Float64frombits(right.payload)), true
	}
	return Nil(), false
}

func floatDifference(left, right Value) (Value, bool) {
	if left.Kind() == FloatKind && right.Kind() == FloatKind {
		return Float(math.Float64frombits(left.payload) - math.Float64frombits(right.payload)), true
	}
	return Nil(), false
}

func floatProduct(left, right Value) (Value, bool) {
	if left.Kind() == FloatKind && right.Kind() == FloatKind {
		return Float(math.Float64frombits(left.payload) * math.Float64frombits(right.payload)), true
	}
	return Nil(), false
}

func integerLess(left, right Value) (less, integers bool) {
	if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
		return int64(left.payload) < int64(right.payload), true
	}
	return false, false
}

func integerLessEqual(left, right Value) (lessEqual, integers bool) {
	if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
		return int64(left.payload) <= int64(right.payload), true
	}
	return false, false
}

func AddValues(left, right Value) (Value, error) {
	if sum, integers := integerSum(left, right); integers {
		return sum, nil
	}
	if sum, floats := floatSum(left, right); floats {
		return sum, nil
	}
	leftNumber, rightNumber, valid := numericOperands(left, right)
	if !valid {
		return Nil(), ErrNumberExpected
	}
	return Float(leftNumber + rightNumber), nil
}

func SubtractValues(left, right Value) (Value, error) {
	if difference, integers := integerDifference(left, right); integers {
		return difference, nil
	}
	if difference, floats := floatDifference(left, right); floats {
		return difference, nil
	}
	leftNumber, rightNumber, valid := numericOperands(left, right)
	if !valid {
		return Nil(), ErrNumberExpected
	}
	return Float(leftNumber - rightNumber), nil
}

func MultiplyValues(left, right Value) (Value, error) {
	if product, integers := integerProduct(left, right); integers {
		return product, nil
	}
	if product, floats := floatProduct(left, right); floats {
		return product, nil
	}
	leftNumber, rightNumber, valid := numericOperands(left, right)
	if !valid {
		return Nil(), ErrNumberExpected
	}
	return Float(leftNumber * rightNumber), nil
}

func DivideValues(left, right Value) (Value, error) {
	leftNumber, rightNumber, valid := numericOperands(left, right)
	if !valid {
		return Nil(), ErrNumberExpected
	}
	return Float(leftNumber / rightNumber), nil
}

func FloorDivideValues(left, right Value) (Value, error) {
	if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
		dividend, divisor := int64(left.payload), int64(right.payload)
		if divisor == 0 {
			return Nil(), ErrDivisionByZero
		}
		quotient, remainder := dividend/divisor, dividend%divisor
		if remainder != 0 && (remainder < 0) != (divisor < 0) {
			quotient--
		}
		return Integer(quotient), nil
	}
	leftNumber, rightNumber, valid := numericOperands(left, right)
	if !valid {
		return Nil(), ErrNumberExpected
	}
	return Float(math.Floor(leftNumber / rightNumber)), nil
}

func ModuloValues(left, right Value) (Value, error) {
	if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
		dividend, divisor := int64(left.payload), int64(right.payload)
		if divisor == 0 {
			return Nil(), errModuloByZero
		}
		remainder := dividend % divisor
		if remainder != 0 && (remainder < 0) != (divisor < 0) {
			remainder += divisor
		}
		return Integer(remainder), nil
	}
	leftNumber, rightNumber, valid := numericOperands(left, right)
	if !valid {
		return Nil(), ErrNumberExpected
	}

	remainder := math.Mod(leftNumber, rightNumber)
	if remainder != 0 && (remainder < 0) != (rightNumber < 0) {
		remainder += rightNumber
	}
	return canonicalFloat(remainder), nil
}

func LessThanValues(left, right Value) (bool, error) {
	if less, integers := integerLess(left, right); integers {
		return less, nil
	}
	if left.Kind() == IntegerKind && right.Kind() == FloatKind {
		return integerLessThanFloat(int64(left.payload), math.Float64frombits(right.payload)), nil
	}
	if left.Kind() == FloatKind && right.Kind() == IntegerKind {
		number := math.Float64frombits(left.payload)
		if math.IsNaN(number) {
			return false, nil
		}
		return !integerLessThanFloat(int64(right.payload), number) && !left.Equal(right), nil
	}
	leftNumber, rightNumber, valid := numericOperands(left, right)
	if !valid {
		return false, ErrNumberExpected
	}
	return leftNumber < rightNumber, nil
}

func integerLessThanFloat(integer int64, number float64) bool {
	if math.IsNaN(number) || number < -0x1p63 {
		return false
	}
	if number >= 0x1p63 {
		return true
	}
	truncated := int64(number)
	if integer != truncated {
		return integer < truncated
	}
	return float64(integer) < number
}

func numericOperands(left, right Value) (float64, float64, bool) {
	leftNumber, leftValid := left.Number()
	rightNumber, rightValid := right.Number()
	return leftNumber, rightNumber, leftValid && rightValid
}
