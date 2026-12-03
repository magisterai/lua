package lua

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"unsafe"
)

func TestValueLayoutAndScalars(test *testing.T) {
	if unsafe.Sizeof(Value{}) != 16 {
		test.Fatalf("value size = %d, want 16", unsafe.Sizeof(Value{}))
	}
	representation := reflect.TypeOf(Value{})
	for position := range representation.NumField() {
		if representation.Field(position).Type.Kind() != reflect.Uint64 {
			test.Fatal("value representation must contain only integer words")
		}
	}
	for _, number := range []int64{0, 1, -1, math.MinInt64, math.MaxInt64, 1<<53 + 1} {
		actual, valid := Integer(number).Integer()
		if !valid || actual != number {
			test.Fatalf("integer roundtrip: %d -> %d", number, actual)
		}
	}
	for _, bits := range []uint64{0, 1 << 63, 0x7ff0000000000000, 0x7ff8000000000042, 1} {
		actual, valid := Float(math.Float64frombits(bits)).Float()
		if !valid || math.Float64bits(actual) != bits {
			test.Fatalf("float bit roundtrip failed: %x", bits)
		}
	}
	for _, value := range []Value{Integer(0), Float(0), Boolean(true)} {
		if !value.Truth() {
			test.Fatal("zero and true must be truthy")
		}
	}
	if Nil().Truth() || Boolean(false).Truth() {
		test.Fatal("nil and false must be falsey")
	}
}

func TestNumericEqualityAndOrdering(test *testing.T) {
	cases := []struct {
		left, right Value
		equal, less bool
	}{
		{Integer(1), Float(1), true, false},
		{Integer(1<<53 + 1), Float(1 << 53), false, false},
		{Integer(1 << 53), Float(1<<53 + 2), false, true},
		{Integer(math.MaxInt64), Float(0x1p63), false, true},
		{Integer(math.MinInt64), Float(-0x1p63), true, false},
		{Integer(-2), Float(-1.5), false, true},
		{Integer(-1), Float(-1.5), false, false},
		{Float(math.Copysign(0, -1)), Float(0), true, false},
		{Float(math.NaN()), Integer(0), false, false},
		{Integer(0), Float(math.NaN()), false, false},
		{Integer(0), Float(math.Inf(1)), false, true},
		{Float(math.Inf(-1)), Integer(math.MinInt64), false, true},
	}
	for _, scenario := range cases {
		if scenario.left.Equal(scenario.right) != scenario.equal {
			test.Fatalf("equality failed: %+v", scenario)
		}
		actual, err := LessThanValues(scenario.left, scenario.right)
		if err != nil || actual != scenario.less {
			test.Fatalf("ordering failed: %+v; %v", scenario, err)
		}
	}
}

func TestArithmeticSemantics(test *testing.T) {
	cases := []struct {
		name      string
		operation func(Value, Value) (Value, error)
		left      Value
		right     Value
		expected  Value
	}{
		{"addition wraps", AddValues, Integer(math.MaxInt64), Integer(1), Integer(math.MinInt64)},
		{"subtraction wraps", SubtractValues, Integer(math.MinInt64), Integer(1), Integer(math.MaxInt64)},
		{"multiplication wraps", MultiplyValues, Integer(math.MaxInt64), Integer(2), Integer(-2)},
		{"mixed addition", AddValues, Integer(3), Float(0.25), Float(3.25)},
		{"division returns float", DivideValues, Integer(7), Integer(2), Float(3.5)},
		{"floor negative dividend", FloorDivideValues, Integer(-7), Integer(3), Integer(-3)},
		{"floor negative divisor", FloorDivideValues, Integer(7), Integer(-3), Integer(-3)},
		{"floor wraps", FloorDivideValues, Integer(math.MinInt64), Integer(-1), Integer(math.MinInt64)},
		{"modulo negative dividend", ModuloValues, Integer(-7), Integer(3), Integer(2)},
		{"modulo negative divisor", ModuloValues, Integer(7), Integer(-3), Integer(-2)},
		{"modulo minimum", ModuloValues, Integer(math.MinInt64), Integer(-1), Integer(0)},
		{"floating floor", FloorDivideValues, Float(-7), Float(3), Float(-3)},
		{"floating modulo", ModuloValues, Float(-7), Float(3), Float(2)},
	}
	for _, scenario := range cases {
		test.Run(scenario.name, func(test *testing.T) {
			actual, err := scenario.operation(scenario.left, scenario.right)
			if err != nil || actual.Kind() != scenario.expected.Kind() || !actual.Equal(scenario.expected) {
				test.Fatalf("result = %+v, error = %v, want %+v", actual, err, scenario.expected)
			}
		})
	}
	if _, err := FloorDivideValues(Integer(1), Integer(0)); err != ErrDivisionByZero {
		test.Fatal("integer division by zero must fail")
	}
	if _, err := ModuloValues(Integer(1), Integer(0)); !errors.Is(err, ErrDivisionByZero) {
		test.Fatal("integer modulo by zero must fail")
	}
	if _, err := AddValues(Boolean(true), Integer(1)); err != ErrNumberExpected {
		test.Fatal("invalid arithmetic must fail")
	}
	infinity, err := DivideValues(Integer(1), Integer(0))
	number, _ := infinity.Float()
	if err != nil || !math.IsInf(number, 1) {
		test.Fatal("floating division by zero must return infinity")
	}
}

func FuzzIntegerArithmetic(fuzz *testing.F) {
	fuzz.Add(int64(7), int64(-3))
	fuzz.Add(int64(math.MinInt64), int64(-1))
	fuzz.Fuzz(func(test *testing.T, left, right int64) {
		actual, err := AddValues(Integer(left), Integer(right))
		integer, valid := actual.Integer()
		if err != nil || !valid || uint64(integer) != uint64(left)+uint64(right) {
			test.Fatal("integer addition changed bits")
		}
		if right == 0 {
			return
		}
		quotient, _ := FloorDivideValues(Integer(left), Integer(right))
		remainder, _ := ModuloValues(Integer(left), Integer(right))
		quotientNumber, _ := quotient.Integer()
		remainderNumber, _ := remainder.Integer()
		if uint64(quotientNumber)*uint64(right)+uint64(remainderNumber) != uint64(left) {
			test.Fatal("division identity failed")
		}
		if remainderNumber != 0 && (remainderNumber < 0) != (right < 0) {
			test.Fatal("remainder has the wrong sign")
		}
	})
}
