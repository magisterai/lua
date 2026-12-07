package library

import (
	"math"
	"math/rand/v2"

	"github.com/magisterai/lua"
)

// Math is the math library, the table "math". its functions that go through go's math package
// may differ from a C library's in the last bit of a result. each environment has a random
// sequence of its own.
var Math = lua.NewLibrary("math", func(state *lua.State, members lua.Value) error {
	random := new(randomState)
	random.seed(rand.Uint64(), 0)
	if err := state.SetFunctions(members, map[string]lua.HostFunction{
		"abs": mathAbs, "ceil": mathCeil, "floor": mathFloor, "fmod": mathFmod, "modf": mathModf,
		"sqrt": mathUnary(math.Sqrt), "exp": mathUnary(math.Exp), "log": mathLog,
		"sin": mathUnary(math.Sin), "cos": mathUnary(math.Cos), "tan": mathUnary(math.Tan),
		"asin": mathUnary(math.Asin), "acos": mathUnary(math.Acos), "atan": mathAtan,
		"deg":       mathUnary(func(x float64) float64 { return x * (180 / math.Pi) }),
		"rad":       mathUnary(func(x float64) float64 { return x * (math.Pi / 180) }),
		"tointeger": mathToInteger, "type": mathType, "ult": mathUnsignedLess,
		"max": mathMaximum, "min": mathMinimum, "frexp": mathFrexp, "ldexp": mathLdexp,
		"random": random.random, "randomseed": random.reseed,
	}); err != nil {
		return err
	}
	return setFields(state, members, map[string]lua.Value{
		"pi": lua.Float(math.Pi), "huge": lua.Float(math.Inf(1)), "maxinteger": lua.Integer(math.MaxInt64),
		"mininteger": lua.Integer(math.MinInt64),
	})
})

// numberOrInteger returns a float as an integer when it has an integer value that fits, as the
// reference's rounding functions do.
func numberOrInteger(number float64) lua.Value {
	if integer, exact := lua.Float(number).ToInteger(); exact {
		return lua.Integer(integer)
	}
	return lua.CanonicalFloat(number)
}

func mathUnary(function func(float64) float64) lua.HostFunction {
	return func(call lua.CallContext) (int, error) {
		number, err := call.NumberArgument(0)
		if err != nil {
			return 0, err
		}
		value, _ := number.Number()
		return call.Return(lua.CanonicalFloat(function(value)))
	}
}

func mathAbs(call lua.CallContext) (int, error) {
	if integer, isInteger := call.Argument(0).Integer(); isInteger {
		if integer < 0 {
			integer = -integer
		}
		return call.Return(lua.Integer(integer))
	}
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	return call.Return(lua.Float(math.Abs(value)))
}

func mathRound(call lua.CallContext, round func(float64) float64) (int, error) {
	if value := call.Argument(0); value.Kind() == lua.IntegerKind {
		return call.Return(value)
	}
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	return call.Return(numberOrInteger(round(value)))
}

func mathFloor(call lua.CallContext) (int, error) { return mathRound(call, math.Floor) }
func mathCeil(call lua.CallContext) (int, error)  { return mathRound(call, math.Ceil) }

func mathFmod(call lua.CallContext) (int, error) {
	dividend, divisor := call.Argument(0), call.Argument(1)
	if numerator, integers := dividend.Integer(); integers && divisor.Kind() == lua.IntegerKind {
		denominator, _ := divisor.Integer()
		if denominator == 0 {
			return 0, call.ArgumentError(1, "zero")
		}
		// go defines the remainder by minus one as zero, the case C has to avoid.
		return call.Return(lua.Integer(numerator % denominator))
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
	return call.Return(lua.CanonicalFloat(math.Mod(left, right)))
}

func mathModf(call lua.CallContext) (int, error) {
	if value := call.Argument(0); value.Kind() == lua.IntegerKind {
		return call.Return(value, lua.Float(0))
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
	return call.Return(numberOrInteger(whole), lua.Float(fraction))
}

func mathLog(call lua.CallContext) (int, error) {
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	if call.Argument(1).Kind() == lua.NilKind {
		return call.Return(lua.CanonicalFloat(math.Log(value)))
	}
	baseNumber, err := call.NumberArgument(1)
	if err != nil {
		return 0, err
	}
	switch base, _ := baseNumber.Number(); base {
	case 2:
		return call.Return(lua.CanonicalFloat(math.Log2(value)))
	case 10:
		return call.Return(lua.CanonicalFloat(math.Log10(value)))
	default:
		return call.Return(lua.CanonicalFloat(math.Log(value) / math.Log(base)))
	}
}

func mathAtan(call lua.CallContext) (int, error) {
	first, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	x := 1.0
	if call.Argument(1).Kind() != lua.NilKind {
		second, err := call.NumberArgument(1)
		if err != nil {
			return 0, err
		}
		x, _ = second.Number()
	}
	y, _ := first.Number()
	return call.Return(lua.Float(math.Atan2(y, x)))
}

func mathToInteger(call lua.CallContext) (int, error) {
	if err := call.RequireArgument(0); err != nil {
		return 0, err
	}
	if number, numeric := call.State().ToNumber(call.Argument(0)); numeric {
		if integer, exact := number.ToInteger(); exact {
			return call.Return(lua.Integer(integer))
		}
	}
	return call.Return(lua.Nil())
}

func mathType(call lua.CallContext) (int, error) {
	if err := call.RequireArgument(0); err != nil {
		return 0, err
	}
	switch call.Argument(0).Kind() {
	case lua.IntegerKind:
		return call.ReturnString("integer")
	case lua.FloatKind:
		return call.ReturnString("float")
	}
	return call.Return(lua.Nil())
}

func mathUnsignedLess(call lua.CallContext) (int, error) {
	first, err := call.IntegerArgument(0)
	if err != nil {
		return 0, err
	}
	second, err := call.IntegerArgument(1)
	if err != nil {
		return 0, err
	}
	return call.Return(lua.Boolean(uint64(first) < uint64(second)))
}

// mathExtreme returns the argument no other is beyond, as the reference does: the value itself,
// so an integer stays an integer, and the first of equals. like the reference it compares with
// the < operator and does not ask that the arguments be numbers.
func mathExtreme(call lua.CallContext, minimum bool) (int, error) {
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

func mathMaximum(call lua.CallContext) (int, error) { return mathExtreme(call, false) }
func mathMinimum(call lua.CallContext) (int, error) { return mathExtreme(call, true) }

func mathFrexp(call lua.CallContext) (int, error) {
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	fraction, exponent := math.Frexp(value)
	return call.Return(lua.Float(fraction), lua.Integer(int64(exponent)))
}

func mathLdexp(call lua.CallContext) (int, error) {
	number, err := call.NumberArgument(0)
	if err != nil {
		return 0, err
	}
	exponent, err := call.IntegerArgument(1)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	return call.Return(lua.Float(math.Ldexp(value, int(max(min(exponent, math.MaxInt32), math.MinInt32)))))
}
