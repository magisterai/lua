package library

import (
	"math/bits"
	"math/rand/v2"

	"github.com/magisterai/lua"
)

// randomState is xoshiro256**, the generator of the reference implementation, so that a seeded
// sequence is the same sequence there and here.
type randomState [4]uint64

func (state *randomState) next() uint64 {
	state0, state1 := state[0], state[1]
	state2, state3 := state[2]^state0, state[3]^state1
	result := bits.RotateLeft64(state1*5, 7) * 9
	state[0], state[1] = state0^state3, state1^state2
	state[2], state[3] = state2^(state1<<17), bits.RotateLeft64(state3, 45)
	return result
}

func (state *randomState) seed(first, second uint64) {
	*state = randomState{first, 0xff, second, 0}
	for range 16 {
		state.next()
	}
}

// project maps a random value into [0, limit] without bias: it masks to the smallest
// all-ones number that covers limit and draws again while the result is too large.
func (state *randomState) project(value, limit uint64) uint64 {
	mask := limit
	for shift := 1; mask&(mask+1) != 0; shift *= 2 {
		mask |= mask >> shift
	}
	for value &= mask; value > limit; value &= mask {
		value = state.next()
	}
	return value
}

// random and reseed are math.random and math.randomseed. each opened math library has a
// generator of its own, as in C Lua, where it is an upvalue of the two functions.
func (state *randomState) random(call lua.CallContext) (int, error) {
	value := state.next()
	low, high := int64(1), int64(0)
	switch call.ArgumentCount() {
	case 0:
		return call.Return(lua.Float(float64(value>>11) * 0x1p-53))
	case 1:
		var err error
		if high, err = call.IntegerArgument(0); err != nil {
			return 0, err
		}
		if high == 0 {
			return call.Return(lua.Integer(int64(value)))
		}
	case 2:
		var err error
		if low, err = call.IntegerArgument(0); err != nil {
			return 0, err
		}
		if high, err = call.IntegerArgument(1); err != nil {
			return 0, err
		}
	default:
		return 0, call.RaiseString("wrong number of arguments")
	}
	if low > high {
		return 0, call.ArgumentError(0, "interval is empty")
	}
	return call.Return(lua.Integer(int64(state.project(value, uint64(high)-uint64(low)) + uint64(low))))
}

func (state *randomState) reseed(call lua.CallContext) (int, error) {
	var first, second uint64
	if call.ArgumentCount() == 0 {
		first, second = rand.Uint64(), state.next()
	} else {
		low, err := call.IntegerArgument(0)
		if err != nil {
			return 0, err
		}
		high, err := call.OptionalInteger(1, 0)
		if err != nil {
			return 0, err
		}
		first, second = uint64(low), uint64(high)
	}
	state.seed(first, second)
	return call.Return(lua.Integer(int64(first)), lua.Integer(int64(second)))
}
