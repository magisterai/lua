package lua

import (
	"math"
	"math/rand/v2"
)

// OpenMath installs the math library in environment as the table "math". its functions that go
// through go's math package may differ from a C library's in the last bit of a result.
func OpenMath(state *State, environment Value) error {
	random := new(randomState)
	random.seed(rand.Uint64(), 0)
	library, err := state.OpenLibrary(environment, "math", []LibraryFunction{
		{"abs", mathAbs}, {"ceil", mathCeil}, {"floor", mathFloor}, {"fmod", mathFmod}, {"modf", mathModf},
		{"sqrt", mathUnary(math.Sqrt)}, {"exp", mathUnary(math.Exp)}, {"log", mathLog},
		{"sin", mathUnary(math.Sin)}, {"cos", mathUnary(math.Cos)}, {"tan", mathUnary(math.Tan)},
		{"asin", mathUnary(math.Asin)}, {"acos", mathUnary(math.Acos)}, {"atan", mathAtan},
		{"deg", mathUnary(func(x float64) float64 { return x * (180 / math.Pi) })},
		{"rad", mathUnary(func(x float64) float64 { return x * (math.Pi / 180) })},
		{"tointeger", mathToInteger}, {"type", mathType}, {"ult", mathUnsignedLess},
		{"max", mathMaximum}, {"min", mathMinimum}, {"frexp", mathFrexp}, {"ldexp", mathLdexp},
		{"random", random.random}, {"randomseed", random.reseed},
	})
	if err != nil {
		return err
	}
	return setFields(state, library, map[string]Value{
		"pi": Float(math.Pi), "huge": Float(math.Inf(1)), "maxinteger": Integer(math.MaxInt64),
		"mininteger": Integer(math.MinInt64),
	})
}

// setFields stores a library's constants in its table.
func setFields(state *State, library Value, fields map[string]Value) error {
	for name, value := range fields {
		key, err := state.String(name)
		if err != nil {
			return err
		}
		if err := state.Set(library, key, value); err != nil {
			return err
		}
	}
	return nil
}

// numberOrInteger returns a float as an integer when it has an integer value that fits, as the
// reference's rounding functions do.
func numberOrInteger(number float64) Value {
	if integer, exact := Float(number).ToInteger(); exact {
		return Integer(integer)
	}
	return CanonicalFloat(number)
}

func mathUnary(function func(float64) float64) HostFunction {
	return func(call CallContext) (int, error) {
		number, err := call.NumberArgument(0)
		if err != nil {
			return 0, err
		}
		value, _ := number.Number()
		return call.Return(CanonicalFloat(function(value)))
	}
}

func mathAbs(call CallContext) (int, error) {
	if integer, isInteger := call.Argument(0).Integer(); isInteger {
		if integer < 0 {
			integer = -integer
		}
		return call.Return(Integer(integer))
	}
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	return call.Return(Float(math.Abs(value)))
}

func mathRound(call CallContext, round func(float64) float64) (int, error) {
	if value := call.Argument(0); value.Kind() == IntegerKind {
		return call.Return(value)
	}
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	return call.Return(numberOrInteger(round(value)))
}

func mathFloor(call CallContext) (int, error) { return mathRound(call, math.Floor) }
func mathCeil(call CallContext) (int, error)  { return mathRound(call, math.Ceil) }

func mathFmod(call CallContext) (int, error) {
	dividend, divisor := call.Argument(0), call.Argument(1)
	if numerator, integers := dividend.Integer(); integers && divisor.Kind() == IntegerKind {
		denominator, _ := divisor.Integer()
		if denominator == 0 {
			return 0, call.ArgumentError(1, "zero")
		}
		// go defines the remainder by minus one as zero, the case C has to avoid.
		return call.Return(Integer(numerator % denominator))
	}
	first, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	second, err := call.NumberArgument(1)
	if err != nil {
		return 0, err
	}
	left, _ := first.Number()
	right, _ := second.Number()
	return call.Return(CanonicalFloat(math.Mod(left, right)))
}

func mathModf(call CallContext) (int, error) {
	if value := call.Argument(0); value.Kind() == IntegerKind {
		return call.Return(value, Float(0))
	}
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	whole := math.Trunc(value)
	fraction := value - whole
	if value == whole {
		// this also keeps an infinity from yielding not-a-number.
		fraction = 0
	}
	return call.Return(numberOrInteger(whole), Float(fraction))
}

func mathLog(call CallContext) (int, error) {
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	if call.Argument(1).Kind() == NilKind {
		return call.Return(CanonicalFloat(math.Log(value)))
	}
	baseNumber, err := call.NumberArgument(1)
	if err != nil {
		return 0, err
	}
	switch base, _ := baseNumber.Number(); base {
	case 2:
		return call.Return(CanonicalFloat(math.Log2(value)))
	case 10:
		return call.Return(CanonicalFloat(math.Log10(value)))
	default:
		return call.Return(CanonicalFloat(math.Log(value) / math.Log(base)))
	}
}

func mathAtan(call CallContext) (int, error) {
	first, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	x := 1.0
	if call.Argument(1).Kind() != NilKind {
		second, err := call.NumberArgument(1)
		if err != nil {
			return 0, err
		}
		x, _ = second.Number()
	}
	y, _ := first.Number()
	return call.Return(Float(math.Atan2(y, x)))
}

func mathToInteger(call CallContext) (int, error) {
	if err := call.RequireArgument(0); err != nil {
		return 0, err
	}
	if number, numeric := call.State().ToNumber(call.Argument(0)); numeric {
		if integer, exact := number.ToInteger(); exact {
			return call.Return(Integer(integer))
		}
	}
	return call.Return(Nil())
}

func mathType(call CallContext) (int, error) {
	if err := call.RequireArgument(0); err != nil {
		return 0, err
	}
	switch call.Argument(0).Kind() {
	case IntegerKind:
		return call.ReturnString("integer")
	case FloatKind:
		return call.ReturnString("float")
	}
	return call.Return(Nil())
}

func mathUnsignedLess(call CallContext) (int, error) {
	first, err := call.IntegerArgument(0)
	if err != nil {
		return 0, err
	}
	second, err := call.IntegerArgument(1)
	if err != nil {
		return 0, err
	}
	return call.Return(Boolean(uint64(first) < uint64(second)))
}

// mathExtreme returns the argument no other is beyond, as the reference does: the value itself,
// so an integer stays an integer, and the first of equals. like the reference it compares with
// the < operator and does not ask that the arguments be numbers.
func mathExtreme(call CallContext, minimum bool) (int, error) {
	if err := call.RequireArgument(0); err != nil {
		return 0, err
	}
	best := 0
	for index := 1; index < call.ArgumentCount(); index++ {
		left, right := call.Argument(best), call.Argument(index)
		if minimum {
			left, right = right, left
		}
		less, err := call.LessThan(left, right)
		if err != nil {
			return 0, err
		}
		if less {
			best = index
		}
	}
	return call.Return(call.Argument(best))
}

func mathMaximum(call CallContext) (int, error) { return mathExtreme(call, false) }
func mathMinimum(call CallContext) (int, error) { return mathExtreme(call, true) }

func mathFrexp(call CallContext) (int, error) {
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	fraction, exponent := math.Frexp(value)
	return call.Return(Float(fraction), Integer(int64(exponent)))
}

func mathLdexp(call CallContext) (int, error) {
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	exponent, err := call.IntegerArgument(1)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	return call.Return(Float(math.Ldexp(value, int(max(min(exponent, math.MaxInt32), math.MinInt32)))))
}
