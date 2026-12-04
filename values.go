package lua

import "math"

// Kind identifies a value's representation. Integer and Float are both Lua numbers.
type Kind uint8

const (
	NilKind Kind = iota
	BooleanKind
	IntegerKind
	FloatKind
	StringKind
	TableKind
	FunctionKind
	// ThreadKind is a coroutine.
	ThreadKind
	// UserdataKind is a full userdata: an object that holds a value of the host's.
	UserdataKind
	// LightUserdataKind is a number of the host's with the type "userdata". it is not an object,
	// and stands after the kinds that are so that their numbers stay what they were.
	LightUserdataKind
)

// Value contains an inline scalar or a state-owned, generation-checked object handle.
// Object values are borrowed: retain them before a collection if they must remain alive.
// The zero value is Lua nil. Value deliberately contains no Go pointers.
type Value struct {
	payload    uint64
	descriptor uint64
}

func Nil() Value { return Value{} }

func Boolean(value bool) Value {
	if value {
		return Value{payload: 1, descriptor: uint64(BooleanKind)}
	}
	return Value{descriptor: uint64(BooleanKind)}
}

func Integer(value int64) Value {
	return Value{payload: uint64(value), descriptor: uint64(IntegerKind)}
}

func Float(value float64) Value {
	return Value{payload: math.Float64bits(value), descriptor: uint64(FloatKind)}
}

func (value Value) Kind() Kind { return Kind(value.descriptor & 0xff) }

func (value Value) Integer() (int64, bool) {
	return int64(value.payload), value.Kind() == IntegerKind
}

func (value Value) Float() (float64, bool) {
	return math.Float64frombits(value.payload), value.Kind() == FloatKind
}

// Number converts either numeric subtype to float64; Integer preserves all integer bits.
func (value Value) Number() (float64, bool) {
	switch value.Kind() {
	case IntegerKind:
		return float64(int64(value.payload)), true
	case FloatKind:
		return math.Float64frombits(value.payload), true
	default:
		return 0, false
	}
}

func (value Value) Boolean() (bool, bool) {
	return value.payload != 0, value.Kind() == BooleanKind
}

// Identity is a number that tells an object from every other object of its kind alive in its
// state, as the address does that tostring and %p print. A light userdata's is its number. Any
// other scalar has none and reports zero.
func (value Value) Identity() uint64 {
	if !value.isObject() && value.Kind() != LightUserdataKind {
		return 0
	}
	return value.payload
}

// ToInteger is the value as an integer: an integer, or a float that has an integer value.
func (value Value) ToInteger() (int64, bool) {
	switch value.Kind() {
	case IntegerKind:
		return int64(value.payload), true
	case FloatKind:
		return exactInteger(math.Float64frombits(value.payload))
	}
	return 0, false
}

// TypeName is what the type function of Lua calls the value: both kinds of number are "number".
func (value Value) TypeName() string {
	switch value.Kind() {
	case NilKind:
		return "nil"
	case BooleanKind:
		return "boolean"
	case IntegerKind, FloatKind:
		return "number"
	case StringKind:
		return "string"
	case TableKind:
		return "table"
	case ThreadKind:
		return "thread"
	case UserdataKind, LightUserdataKind:
		return "userdata"
	default:
		return "function"
	}
}

func (value Value) Truth() bool {
	return value.Kind() != NilKind && (value.Kind() != BooleanKind || value.payload != 0)
}

// Equal implements raw equality for valid values in the same state, without metamethods.
// Strings are interned per state. Cross-state object handles never compare equal.
func (value Value) Equal(other Value) bool {
	if equal, decided := identicalValues(value, other); decided {
		return equal
	}
	if value.Kind() == FloatKind && other.Kind() == IntegerKind {
		integer, exact := exactInteger(math.Float64frombits(value.payload))
		return exact && integer == int64(other.payload)
	}
	if value.Kind() == IntegerKind && other.Kind() == FloatKind {
		return other.Equal(value)
	}
	if value.descriptor != other.descriptor {
		return false
	}
	if value.Kind() == FloatKind {
		return math.Float64frombits(value.payload) == math.Float64frombits(other.payload)
	}
	return value.payload == other.payload
}

// identicalValues decides equality for two non-float values of the same kind and owner.
// It inlines into the interpreter; Equal begins with the same call and handles numbers.
func identicalValues(value, other Value) (equal, decided bool) {
	if value.descriptor == other.descriptor && value.Kind() != FloatKind {
		return value.payload == other.payload, true
	}
	return false, false
}

func exactInteger(number float64) (int64, bool) {
	// The upper bound is exclusive: float64(MaxInt64) rounds up to 2^63.
	if number < -0x1p63 || number >= 0x1p63 || math.IsNaN(number) || math.Trunc(number) != number {
		return 0, false
	}
	return int64(number), true
}

// the kinds that are objects are together, so one comparison tells.
func (value Value) isObject() bool { return value.Kind()-StringKind <= UserdataKind-StringKind }

func (value Value) index() uint32 { return uint32(value.payload) }

func (value Value) generation() uint32 { return uint32(value.payload >> 32) }

func (value Value) owner() uint64 { return value.descriptor >> 8 }

func objectValue(kind Kind, owner uint64, index, generation uint32) Value {
	return Value{
		payload:    uint64(generation)<<32 | uint64(index),
		descriptor: owner<<8 | uint64(kind),
	}
}
