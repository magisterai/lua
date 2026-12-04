package lua

import (
	"math"
	"math/rand/v2"
)

// OpenMath installs the math library in environment as the table "math". its functions that go
// through go's math package may differ from a C library's in the last bit of a result.
func (state *State) OpenMath(environment Value) error {
	table, err := state.table(environment)
	if err != nil {
		return err
	}
	library, err := state.NewTable(0)
	if err != nil {
		return err
	}
	if err := state.store(table, state.intern("math"), library); err != nil {
		return err
	}
	functions := &state.tables.at(library.index()).value
	if err := state.install(functions, "math.", []libraryFunction{
		{"abs", mathAbs}, {"ceil", mathCeil}, {"floor", mathFloor}, {"fmod", mathFmod}, {"modf", mathModf},
		{"sqrt", mathUnary(math.Sqrt)}, {"exp", mathUnary(math.Exp)}, {"log", mathLog},
		{"sin", mathUnary(math.Sin)}, {"cos", mathUnary(math.Cos)}, {"tan", mathUnary(math.Tan)},
		{"asin", mathUnary(math.Asin)}, {"acos", mathUnary(math.Acos)}, {"atan", mathAtan},
		{"deg", mathUnary(func(x float64) float64 { return x * (180 / math.Pi) })},
		{"rad", mathUnary(func(x float64) float64 { return x * (math.Pi / 180) })},
		{"tointeger", mathToInteger}, {"type", mathType}, {"ult", mathUnsignedLess},
		{"max", mathMaximum}, {"min", mathMinimum}, {"frexp", mathFrexp}, {"ldexp", mathLdexp},
		{"random", mathRandom}, {"randomseed", mathRandomSeed},
	}); err != nil {
		return err
	}
	for name, value := range map[string]Value{
		"pi": Float(math.Pi), "huge": Float(math.Inf(1)), "maxinteger": Integer(math.MaxInt64),
		"mininteger": Integer(math.MinInt64),
	} {
		if err := state.store(functions, state.intern(name), value); err != nil {
			return err
		}
	}
	if state.random == (randomState{}) {
		state.random.seed(rand.Uint64(), 0)
	}
	return nil
}

// numberOrInteger returns a float as an integer when it has an integer value that fits, as the
// reference's rounding functions do.
func numberOrInteger(number float64) Value {
	if integer, exact := exactInteger(number); exact {
		return Integer(integer)
	}
	return canonicalFloat(number)
}

func mathUnary(function func(float64) float64) HostFunction {
	return func(call CallContext) (int, error) {
		number, err := call.numberArgument(0)
		if err != nil {
			return 0, err
		}
		value, _ := number.Number()
		return call.setResults(canonicalFloat(function(value)))
	}
}

func mathAbs(call CallContext) (int, error) {
	if integer, isInteger := call.argument(0).Integer(); isInteger {
		if integer < 0 {
			integer = -integer
		}
		return call.setResults(Integer(integer))
	}
	number, err := call.numberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	return call.setResults(Float(math.Abs(value)))
}

func mathRound(call CallContext, round func(float64) float64) (int, error) {
	if value := call.argument(0); value.Kind() == IntegerKind {
		return call.setResults(value)
	}
	number, err := call.numberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	return call.setResults(numberOrInteger(round(value)))
}

func mathFloor(call CallContext) (int, error) { return mathRound(call, math.Floor) }
func mathCeil(call CallContext) (int, error)  { return mathRound(call, math.Ceil) }

func mathFmod(call CallContext) (int, error) {
	dividend, divisor := call.argument(0), call.argument(1)
	if dividend.Kind() == IntegerKind && divisor.Kind() == IntegerKind {
		if divisor.payload == 0 {
			return 0, call.argumentError(2, "zero")
		}
		// go defines the remainder by minus one as zero, the case C has to avoid.
		return call.setResults(Integer(int64(dividend.payload) % int64(divisor.payload)))
	}
	first, err := call.numberArgument(0)
	if err != nil {
		return 0, err
	}
	second, err := call.numberArgument(1)
	if err != nil {
		return 0, err
	}
	left, _ := first.Number()
	right, _ := second.Number()
	return call.setResults(canonicalFloat(math.Mod(left, right)))
}

func mathModf(call CallContext) (int, error) {
	if value := call.argument(0); value.Kind() == IntegerKind {
		return call.setResults(value, Float(0))
	}
	number, err := call.numberArgument(0)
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
	return call.setResults(numberOrInteger(whole), Float(fraction))
}

func mathLog(call CallContext) (int, error) {
	number, err := call.numberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	if call.argument(1).Kind() == NilKind {
		return call.setResults(canonicalFloat(math.Log(value)))
	}
	baseNumber, err := call.numberArgument(1)
	if err != nil {
		return 0, err
	}
	switch base, _ := baseNumber.Number(); base {
	case 2:
		return call.setResults(canonicalFloat(math.Log2(value)))
	case 10:
		return call.setResults(canonicalFloat(math.Log10(value)))
	default:
		return call.setResults(canonicalFloat(math.Log(value) / math.Log(base)))
	}
}

func mathAtan(call CallContext) (int, error) {
	first, err := call.numberArgument(0)
	if err != nil {
		return 0, err
	}
	x := 1.0
	if call.argument(1).Kind() != NilKind {
		second, err := call.numberArgument(1)
		if err != nil {
			return 0, err
		}
		x, _ = second.Number()
	}
	y, _ := first.Number()
	return call.setResults(Float(math.Atan2(y, x)))
}

func mathToInteger(call CallContext) (int, error) {
	if err := call.requireValue(0); err != nil {
		return 0, err
	}
	if integer, valid := call.integerArgument(0); valid {
		return call.setResults(Integer(integer))
	}
	return call.setResults(Nil())
}

func mathType(call CallContext) (int, error) {
	if err := call.requireValue(0); err != nil {
		return 0, err
	}
	switch call.argument(0).Kind() {
	case IntegerKind:
		return call.setResults(call.thread.intern("integer"))
	case FloatKind:
		return call.setResults(call.thread.intern("float"))
	}
	return call.setResults(Nil())
}

func mathUnsignedLess(call CallContext) (int, error) {
	first, err := call.requiredInteger(0)
	if err != nil {
		return 0, err
	}
	second, err := call.requiredInteger(1)
	if err != nil {
		return 0, err
	}
	return call.setResults(Boolean(uint64(first) < uint64(second)))
}

// mathExtreme returns the argument no other is beyond, as the reference does: the value itself,
// so an integer stays an integer, and the first of equals. like the reference it compares with
// the < operator and does not ask that the arguments be numbers.
func mathExtreme(call CallContext, minimum bool) (int, error) {
	if err := call.requireValue(0); err != nil {
		return 0, err
	}
	best := 0
	for index := 1; index < call.argumentCount; index++ {
		left, right := call.argument(best), call.argument(index)
		if minimum {
			left, right = right, left
		}
		less, err := call.lessThan(left, right)
		if err != nil {
			return 0, err
		}
		if less {
			best = index
		}
	}
	return call.setResults(call.argument(best))
}

func mathMaximum(call CallContext) (int, error) { return mathExtreme(call, false) }
func mathMinimum(call CallContext) (int, error) { return mathExtreme(call, true) }

func mathFrexp(call CallContext) (int, error) {
	number, err := call.numberArgument(0)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	fraction, exponent := math.Frexp(value)
	return call.setResults(Float(fraction), Integer(int64(exponent)))
}

func mathLdexp(call CallContext) (int, error) {
	number, err := call.numberArgument(0)
	if err != nil {
		return 0, err
	}
	exponent, err := call.requiredInteger(1)
	if err != nil {
		return 0, err
	}
	value, _ := number.Number()
	return call.setResults(Float(math.Ldexp(value, int(max(min(exponent, math.MaxInt32), math.MinInt32)))))
}
