package lua

import (
	"math/bits"
	"math/rand/v2"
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

func mathRandom(call CallContext) (int, error) {
	state := &call.thread.libraries.random
	value := state.next()
	low, high := int64(1), int64(0)
	switch call.argumentCount {
	case 0:
		return call.setResults(Float(float64(value>>11) * 0x1p-53))
	case 1:
		var err error
		if high, err = call.requiredInteger(0); err != nil {
			return 0, err
		}
		if high == 0 {
			return call.setResults(Integer(int64(value)))
		}
	case 2:
		var err error
		if low, err = call.requiredInteger(0); err != nil {
			return 0, err
		}
		if high, err = call.requiredInteger(1); err != nil {
			return 0, err
		}
	default:
		return 0, call.thread.raiseText("wrong number of arguments")
	}
	if low > high {
		return 0, call.argumentError(1, "interval is empty")
	}
	return call.setResults(Integer(int64(state.project(value, uint64(high)-uint64(low)) + uint64(low))))
}

func mathRandomSeed(call CallContext) (int, error) {
	state := &call.thread.libraries.random
	var first, second uint64
	if call.argumentCount == 0 {
		first, second = rand.Uint64(), state.next()
	} else {
		low, err := call.requiredInteger(0)
		if err != nil {
			return 0, err
		}
		high, err := call.optionalInteger(1, 0)
		if err != nil {
			return 0, err
		}
		first, second = uint64(low), uint64(high)
	}
	state.seed(first, second)
	return call.setResults(Integer(int64(first)), Integer(int64(second)))
}
